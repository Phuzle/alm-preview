package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/override"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/tmpl"
	"github.com/phuzle/alm-preview/internal/trust"
)

// ShareFlag is one --share SERVICE=PROJECT/SLUG[.SERVICE].
type ShareFlag struct {
	Service         string // the consumer's service it replaces
	Provider        string // the providing preview's ID
	ProviderService string // its service; default the same name
}

// ParseShare reads SERVICE=PROJECT/SLUG[.SERVICE].
func ParseShare(s string) (ShareFlag, error) {
	svc, target, ok := strings.Cut(s, "=")
	if !ok || svc == "" || target == "" {
		return ShareFlag{}, fmt.Errorf("--share %q: give SERVICE=PROJECT/SLUG, e.g. keycloak=sso/main", s)
	}
	id, psvc, _ := strings.Cut(target, ".")
	if _, _, ok := naming.SplitID(id); !ok {
		return ShareFlag{}, fmt.Errorf("--share %q: %q isn't a preview ID (PROJECT/SLUG)", s, id)
	}
	if psvc == "" {
		psvc = svc
	}
	return ShareFlag{Service: svc, Provider: id, ProviderService: psvc}, nil
}

// planShares works out which of m's services another preview provides:
// the ones already recorded for this preview, changed by --share and
// --unshare.
func planShares(st *state.State, m *manifest.Manifest, id string, flags []ShareFlag, unshare []string) (map[string]*state.Share, error) {
	out := map[string]*state.Share{}
	if old := st.Previews[id]; old != nil {
		for svc, sh := range old.Shares {
			c := *sh
			out[svc] = &c
		}
	}
	for _, svc := range unshare {
		if _, ok := out[svc]; !ok {
			return nil, fmt.Errorf("--unshare %s: %s doesn't use a shared %s", svc, id, svc)
		}
		delete(out, svc)
	}
	for _, f := range flags {
		if f.Provider == id {
			return nil, fmt.Errorf("--share %s: a preview can't use its own service", f.Service)
		}
		stub := override.Forwarder
		if s := m.Services[f.Service]; s != nil && s.Stub != "" {
			stub = s.Stub
		}
		prev := out[f.Service]
		sh := &state.Share{Provider: f.Provider, ProviderService: f.ProviderService, Stub: stub}
		if prev != nil && prev.Provider == f.Provider && prev.ProviderService == f.ProviderService {
			sh.Attached, sh.HookError = prev.Attached, prev.HookError
		}
		out[f.Service] = sh
	}
	// Check every provider now, and take its current address.
	for _, svc := range sortedKeys(out) {
		sh := out[svc]
		p := st.Previews[sh.Provider]
		if p == nil {
			return nil, fmt.Errorf("shared %s: no preview %s (see `alm pv share ls`)", svc, sh.Provider)
		}
		ps, ok := p.Services[sh.ProviderService]
		if !ok {
			return nil, fmt.Errorf("shared %s: %s has no service %s (it has %s)", svc, p.ID, sh.ProviderService, strings.Join(p.ServiceNames(), ", "))
		}
		if !ps.Shareable {
			return nil, fmt.Errorf("shared %s: %s's %s isn't shareable (`shareable: true` in its manifest)", svc, p.ID, sh.ProviderService)
		}
		alias := p.Joined[ps.ComposeService]
		if alias == "" || p.Status == "down" {
			return nil, fmt.Errorf("shared %s: %s isn't up on the shared network; run `alm pv up` in %s first", svc, p.ID, p.Dir)
		}
		if s := m.Services[svc]; s != nil && s.Stub == "" && sh.Stub == "" {
			sh.Stub = override.Forwarder
		}
		sh.Alias, sh.Port, sh.Host = alias, ps.ContainerPort, ps.Host
	}
	return out, nil
}

// sharedVars are the {{shared.*}} templates of consume_env.
func sharedVars(base tmpl.Vars, sh *state.Share) tmpl.Vars {
	v := tmpl.Vars{}
	for k, x := range base {
		v[k] = x
	}
	v["shared.url"] = naming.URL(sh.Host)
	v["shared.host"] = sh.Host
	v["shared.alias"] = sh.Alias
	v["shared.port"] = fmt.Sprint(sh.Port)
	v["shared.internal"] = fmt.Sprintf("http://%s:%d", sh.Alias, sh.Port)
	v["shared.id"] = sh.Provider
	return v
}

// ensureNetwork creates the shared network when it's missing and records
// that preview created it, so only then may preview remove it.
func (e *Env) ensureNetwork(ctx context.Context) error {
	if dock.NetworkExists(ctx, naming.SharedNetwork) {
		return nil
	}
	if err := dock.CreateNetwork(ctx, naming.SharedNetwork); err != nil {
		return err
	}
	return e.store().Update(func(st *state.State) error {
		st.Network = &state.Network{Name: naming.SharedNetwork, Created: true}
		return nil
	})
}

// dropNetwork removes the shared network once nothing uses it, if preview
// created it.
func (e *Env) dropNetwork(ctx context.Context) {
	st, err := e.store().Load()
	if err != nil || st.Network == nil || !st.Network.Created || st.UsesNetwork() {
		return
	}
	if dock.NetworkInUse(ctx, naming.SharedNetwork) {
		return // something else still uses it; leave it
	}
	if err := dock.RemoveNetwork(ctx, naming.SharedNetwork); err != nil && dock.NetworkExists(ctx, naming.SharedNetwork) {
		e.printf("couldn't remove the network %s: %v\n", naming.SharedNetwork, err)
		return
	}
	_ = e.store().Update(func(st *state.State) error {
		st.Network = nil
		return nil
	})
}

// HookTimeout bounds one hook run.
const HookTimeout = 2 * time.Minute

// providerManifest loads the provider's manifest and checks it's trusted, so
// its hooks may run.
func (e *Env) providerManifest(p *state.Preview) (*manifest.Manifest, error) {
	src := "repo"
	if !strings.HasPrefix(p.Manifest, p.Dir+string(filepath.Separator)) {
		src = "local"
	}
	m, err := manifest.Load(p.Manifest, p.Dir, src)
	if err != nil {
		return nil, err
	}
	ok, err := trust.IsTrusted(e.Home, m.TrustHash())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: %s's manifest changed since it was approved, so its hooks don't run; `alm pv trust %s` in a terminal", ErrUntrusted, p.ID, p.Dir)
	}
	return m, nil
}

// HookEnv is the environment a hook gets on top of the user's.
func HookEnv(hook string, provider, consumer *state.Preview, service string, sh *state.Share, caFile string) []string {
	var urls []string
	main := ""
	for _, n := range consumer.ServiceNames() {
		if _, shared := consumer.Shares[n]; shared {
			continue
		}
		u := naming.URL(consumer.Services[n].Host)
		urls = append(urls, u)
		if consumer.Services[n].Public {
			main = u
		}
	}
	if main == "" && len(urls) > 0 {
		main = urls[0]
	}
	env := []string{
		"PV_HOOK=" + hook,
		"PV_PROVIDER_ID=" + provider.ID,
		"PV_PROVIDER_SERVICE=" + sh.ProviderService,
		"PV_SHARED_URL=" + naming.URL(sh.Host),
		"PV_SHARED_HOST=" + sh.Host,
		"PV_SHARED_ALIAS=" + sh.Alias,
		fmt.Sprintf("PV_SHARED_PORT=%d", sh.Port),
		"PV_CONSUMER_ID=" + consumer.ID,
		"PV_CONSUMER_PROJECT=" + consumer.Project,
		"PV_CONSUMER_SLUG=" + consumer.Slug,
		"PV_CONSUMER_SERVICE=" + service,
		"PV_CONSUMER_URL=" + main,
		"PV_CONSUMER_URLS=" + strings.Join(urls, " "),
	}
	if caFile != "" {
		env = append(env, "PV_ALM_CA="+caFile)
	}
	sort.Strings(env)
	return env
}

// runHook runs the provider's hook for one attachment. No hook is not an
// error.
func (e *Env) runHook(ctx context.Context, hook string, provider, consumer *state.Preview, service string, sh *state.Share) error {
	m, err := e.providerManifest(provider)
	if err != nil {
		return err
	}
	cmdline := m.Hook(hook)
	if cmdline == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, HookTimeout)
	defer cancel()
	e.printf("%s: %s's %s for %s\n", hook, provider.ID, sh.ProviderService, consumer.ID)
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdline)
	cmd.Dir = provider.Dir
	cmd.Env = append(os.Environ(), HookEnv(hook, provider, consumer, service, sh, almCA())...)
	var tail strings.Builder
	cmd.Stdout = e.out()
	cmd.Stderr = &teeTail{w: e.out(), b: &tail}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(tail.String())
		if len(msg) > 400 {
			msg = "…" + msg[len(msg)-400:]
		}
		if msg != "" {
			return fmt.Errorf("%s of %s failed: %v: %s", hook, provider.ID, err, msg)
		}
		return fmt.Errorf("%s of %s failed: %v", hook, provider.ID, err)
	}
	return nil
}

type teeTail struct {
	w interface{ Write([]byte) (int, error) }
	b *strings.Builder
}

func (t *teeTail) Write(p []byte) (int, error) {
	t.b.Write(p)
	return t.w.Write(p)
}

// attach runs on_attach for every share of the consumer and records the
// result. Failures are warnings: the preview runs, sign-in may not.
func (e *Env) attach(ctx context.Context, consumerID string, only func(svc string, sh *state.Share) bool) []string {
	st, err := e.store().Load()
	if err != nil {
		return []string{err.Error()}
	}
	c := st.Previews[consumerID]
	if c == nil {
		return nil
	}
	var warn []string
	results := map[string]string{}
	for _, svc := range sortedKeys(c.Shares) {
		sh := c.Shares[svc]
		if only != nil && !only(svc, sh) {
			continue
		}
		prov := st.Previews[sh.Provider]
		if prov == nil {
			continue
		}
		err := e.runHook(ctx, "on_attach", prov, c, svc, sh)
		results[svc] = ""
		if err != nil {
			results[svc] = err.Error()
			warn = append(warn, err.Error())
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	_ = e.store().Update(func(st *state.State) error {
		c := st.Previews[consumerID]
		if c == nil {
			return nil
		}
		for svc, msg := range results {
			if sh := c.Shares[svc]; sh != nil {
				sh.HookError = msg
				if msg == "" {
					sh.Attached = now
				}
			}
		}
		return nil
	})
	return warn
}

// reattach re-runs on_attach for every consumer still attached to provider:
// a provider recreated without its data has lost their registrations.
func (e *Env) reattach(ctx context.Context, providerID string) []string {
	st, err := e.store().Load()
	if err != nil {
		return []string{err.Error()}
	}
	var warn []string
	seen := map[string]bool{}
	for _, a := range st.Consumers(providerID) {
		if seen[a.Consumer] {
			continue
		}
		seen[a.Consumer] = true
		if c := st.Previews[a.Consumer]; c == nil || c.Status == "down" {
			continue
		}
		warn = append(warn, e.attach(ctx, a.Consumer, func(_ string, sh *state.Share) bool { return sh.Provider == providerID })...)
	}
	return warn
}

// detach runs on_detach for the given shares of consumer (all when svcs is
// nil). A missing or untrusted provider is a warning.
func (e *Env) detach(ctx context.Context, consumer *state.Preview, shares map[string]*state.Share) []string {
	st, err := e.store().Load()
	if err != nil {
		return []string{err.Error()}
	}
	var warn []string
	for _, svc := range sortedKeys(shares) {
		sh := shares[svc]
		prov := st.Previews[sh.Provider]
		if prov == nil {
			warn = append(warn, fmt.Sprintf("on_detach for %s skipped: %s is gone", svc, sh.Provider))
			continue
		}
		if err := e.runHook(ctx, "on_detach", prov, consumer, svc, sh); err != nil {
			warn = append(warn, err.Error())
		}
	}
	return warn
}

// almCA is alm's CA certificate, or "" when alm has none yet.
func almCA() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(home, ".config", "alm", "proxy", "ca.pem")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// ShareRow is one shareable service in `pv share ls`.
type ShareRow struct {
	Provider  string             `json:"provider"`
	Service   string             `json:"service"`
	URL       string             `json:"url"`
	Alias     string             `json:"alias,omitempty"` // on the shared network
	State     string             `json:"state"`
	Consumers []state.Attachment `json:"consumers"`
}

// ShareList is `pv share ls`: every shareable service and who uses it.
func (e *Env) ShareList(ctx context.Context, project string) ([]ShareRow, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	rows := []ShareRow{}
	for _, p := range st.Sorted(project) {
		for _, n := range p.ServiceNames() {
			s := p.Services[n]
			if !s.Shareable {
				continue
			}
			r := ShareRow{Provider: p.ID, Service: n, URL: naming.URL(s.Host), Alias: p.Joined[s.ComposeService], Consumers: []state.Attachment{}}
			r.State = p.Status
			if cs, err := dock.Containers(ctx, p.ComposeProject); err == nil {
				if c, ok := dock.ByService(cs)[s.ComposeService]; ok {
					r.State = c.State
					if c.Health != "" && c.Health != "none" {
						r.State += ", " + c.Health
					}
				} else {
					r.State = "no container"
				}
			}
			for _, a := range st.Consumers(p.ID) {
				if a.ProviderService == n {
					r.Consumers = append(r.Consumers, a)
				}
			}
			rows = append(rows, r)
		}
	}
	return rows, nil
}

var errNoCA = errors.New("alm's CA isn't set up yet (`alm proxy setup`); public_names needs it")

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
