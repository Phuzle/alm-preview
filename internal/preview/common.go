// Package preview does the work behind every command and MCP tool, so the
// CLI and MCP behave the same.
package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/trust"
)

// Env is what every operation needs.
type Env struct {
	Home string    // ALM_PLUGIN_HOME
	Out  io.Writer // progress, including docker compose's output
	// Confirm asks the user a yes/no question. Nil means no one can answer
	// (MCP, no terminal): anything that needs a yes is refused.
	Confirm func(question string) bool
	// Ask, when set, gets the text that goes with a question (what a delete
	// would remove, the manifest to trust), so it still shows with -q, when
	// Out is discarded.
	Ask io.Writer
	// WakePort is the API service's port, when it is the caller; others
	// read it from api.json.
	WakePort int
	// Cache, when set, answers the reads (List, Status, RouteList,
	// SharedServices) from memory (cache.go). Actions never use it.
	Cache *Cache
}

// NewEnv reads ALM_PLUGIN_HOME.
func NewEnv(out io.Writer, confirm func(string) bool) (*Env, error) {
	home := os.Getenv("ALM_PLUGIN_HOME")
	if home == "" {
		return nil, errors.New("ALM_PLUGIN_HOME isn't set: run this as `alm preview …` (or `alm pv …`)")
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return nil, err
	}
	return &Env{Home: home, Out: out, Confirm: confirm}, nil
}

func (e *Env) store() state.Store { return state.Store{Home: e.Home} }

func (e *Env) printf(f string, a ...any) {
	if e.Out != nil {
		fmt.Fprintf(e.Out, f, a...)
	}
}

// askf writes text that a question depends on.
func (e *Env) askf(f string, a ...any) {
	if e.Ask != nil {
		fmt.Fprintf(e.Ask, f, a...)
		return
	}
	e.printf(f, a...)
}

func (e *Env) out() io.Writer {
	if e.Out == nil {
		return io.Discard
	}
	return e.Out
}

// ErrUntrusted means the manifest's hash wasn't approved.
var ErrUntrusted = errors.New("manifest not trusted")

// checkTrust asks to approve m if its hash isn't trusted yet.
func (e *Env) checkTrust(m *manifest.Manifest) error {
	// One reading: the text shown is what the hash approves, even if an
	// override file changes while the question is open.
	h, text := m.TrustSnapshot()
	ok, err := trust.IsTrusted(e.Home, h)
	if err != nil || ok {
		return err
	}
	if e.Confirm == nil {
		return fmt.Errorf("%w: %s is new or changed since it was approved. Run `alm pv trust %s` in a terminal to review it", ErrUntrusted, m.Path, m.Root)
	}
	e.askf("This manifest runs code from the repository:\n  %s\n\n%s\n", m.Path, indent(text, "  "))
	if !e.Confirm("Trust it and run it?") {
		return fmt.Errorf("%w: not approved", ErrUntrusted)
	}
	return approveExact(e.Home, m, h, text)
}

// approveExact records hash as m's approved hash, with text: what was
// shown, read once with it (Manifest.TrustSnapshot), never read again.
// `alm pv trust`, the first up's question and the dashboard's Approve all
// end here.
func approveExact(home string, m *manifest.Manifest, hash, text string) error {
	return trust.ApproveText(home, hash, m.Name, m.Path, text)
}

// Trust shows a manifest's code-running parts and asks to approve it.
func (e *Env) Trust(dir string) (string, error) {
	m, err := manifest.Find(dir, e.Home)
	if err != nil {
		return "", err
	}
	if ok, _ := trust.IsTrusted(e.Home, m.TrustHash()); ok {
		return fmt.Sprintf("%s is already trusted", m.Path), nil
	}
	if err := e.checkTrust(m); err != nil {
		return "", err
	}
	return fmt.Sprintf("trusted %s", m.Path), nil
}

func indent(s, pre string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = pre + l
	}
	return strings.Join(lines, "\n")
}

// claimHost refuses a hostname alm already links unless it's in this
// preview's own group, or it's a link from before groups that this plugin's
// state says it made: preview never relinks what it didn't create.
func claimHost(routes map[string]alm.Route, st *state.State, host, owner, group string) error {
	r, taken := routes[host]
	if !taken || r.Group == group {
		return nil
	}
	if r.Group != "" {
		return fmt.Errorf("%s is already linked by the alm proxy group %s; pick another --name", host, r.Group)
	}
	got := st.HostOwner(host)
	if got == "" {
		return fmt.Errorf("%s is already linked in alm and preview didn't make that link; remove it with `alm proxy rm %s` or pick another --name", host, host)
	}
	if got != owner {
		return fmt.Errorf("%s belongs to %s", host, got)
	}
	return nil
}

// composeArgs are the arguments that name a preview's compose project.
func composeArgs(p *state.Preview) []string {
	args := []string{"-p", p.ComposeProject}
	if !p.Command {
		for _, f := range p.ComposeFiles {
			args = append(args, "-f", f)
		}
	}
	return args
}

// composeDir is where compose commands for p run: its folder if it's still
// there, else anywhere (compose finds a project by name from its labels).
func composeDir(p *state.Preview) string {
	if st, err := os.Stat(p.Dir); err == nil && st.IsDir() {
		return p.Dir
	}
	return os.TempDir()
}

// projectArgs are compose arguments for commands that work from labels alone
// (stop, start, logs, down). Using only -p keeps them working when files have
// moved or the folder is gone.
func projectArgs(p *state.Preview) []string { return []string{"-p", p.ComposeProject} }

func overridePath(home, composeProject string) string {
	return filepath.Join(home, "overrides", composeProject+".yml")
}

// Resolve finds a preview by ID, or by slug when only one project has it.
func Resolve(st *state.State, key string) (*state.Preview, error) {
	if _, _, ok := naming.SplitID(key); ok {
		return st.Get(key)
	}
	var hits []*state.Preview
	for _, p := range st.Previews {
		if p.Slug == key {
			hits = append(hits, p)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return nil, fmt.Errorf("%w: %s (see `alm pv ls`)", state.ErrUnknown, key)
	}
	var ids []string
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return nil, fmt.Errorf("%s is ambiguous: %s", key, strings.Join(ids, ", "))
}

// ResolveHere finds the preview of the checkout holding dir.
func (e *Env) ResolveHere(st *state.State, dir string) (*state.Preview, error) {
	abs, _ := filepath.Abs(dir)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	var best *state.Preview
	for _, p := range st.Previews {
		if abs == p.Dir || strings.HasPrefix(abs, p.Dir+string(filepath.Separator)) {
			if best == nil || len(p.Dir) > len(best.Dir) {
				best = p
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no preview runs from %s: give an ID (see `alm pv ls`)", abs)
	}
	return best, nil
}

// Lookup resolves key, or the preview of the current folder when key is "".
func (e *Env) Lookup(key string) (*state.Preview, *state.State, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, nil, err
	}
	var p *state.Preview
	if key == "" {
		wd, _ := os.Getwd()
		p, err = e.ResolveHere(st, wd)
	} else {
		p, err = Resolve(st, key)
	}
	return p, st, err
}

// summarise turns a project's containers into one word.
func summarise(cs []dock.Container) string {
	if len(cs) == 0 {
		return "no containers"
	}
	// One-shot jobs that finished (exit 0) don't count while the rest runs:
	// a database setup job is done, not down.
	running, unhealthy, finished := 0, 0, 0
	for _, c := range cs {
		if c.State == "running" {
			running++
		}
		if c.Finished() {
			finished++
		}
		if c.Health == "unhealthy" {
			unhealthy++
		}
	}
	switch {
	case unhealthy > 0:
		return fmt.Sprintf("unhealthy (%d)", unhealthy)
	case running == len(cs), running > 0 && running+finished == len(cs):
		return "running"
	case running == 0:
		return "stopped"
	}
	return fmt.Sprintf("partial (%d/%d running)", running, len(cs)-finished)
}

func bg() context.Context { return context.Background() }
