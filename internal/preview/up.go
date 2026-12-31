package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/override"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/tmpl"
)

// UpOptions are `pv up`'s flags.
type UpOptions struct {
	Name     string      // slug; default from the folder
	NoBuild  bool        // don't build images
	Profiles []string    // extra compose profiles
	Share    []ShareFlag // services to take from another preview
	Unshare  []string    // services to run again instead of a shared one
	Only     []string    // recreate only these compose services (pv wire)

	// DataFrom seeds the new preview's copyable volumes from this preview
	// (PROJECT/SLUG or a slug of the same project) before it starts.
	DataFrom   string
	SourceMode SourceMode // what to do when DataFrom is running

	noStart bool // create containers and volumes only (for seeding)
}

// Plan is everything `pv up` works out before starting anything.
type Plan struct {
	Manifest *manifest.Manifest
	Slug     string
	ID       string
	Compose  string                  // compose project
	Hosts    map[string]string       // service → hostname (a shared one's is the provider's)
	Env      map[string]string       // what preview sets on top of the user's env
	Shares   map[string]*state.Share // services another preview provides
	Wires    map[string]map[string]string
	Join     map[string]string // compose service → alias on the shared network
	// Consumers are compose services that call shared services themselves.
	Consumers []string
	// Areas are what it keeps inside the shared services it uses.
	Areas []state.Area
}

// MakePlan works out names, hostnames and env for dir (steps 1–2 of `pv up`).
func (e *Env) MakePlan(dir string, o UpOptions) (*Plan, error) {
	m, err := manifest.Find(dir, e.Home)
	if err != nil {
		return nil, err
	}
	slug := o.Name
	if slug == "" {
		slug = naming.Slugify(filepath.Base(m.Checkout))
	} else if err := naming.CheckSlug(slug); err != nil {
		return nil, err
	}
	if slug == naming.ReservedSlug {
		return nil, fmt.Errorf("the name %q is reserved for the project's proxy group: give another with --name", slug)
	}
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	id := naming.ID(m.Name, slug)
	p := &Plan{Manifest: m, Slug: slug, ID: id, Compose: naming.ComposeProject(m.Name, slug), Hosts: map[string]string{}, Join: map[string]string{}}
	for _, f := range o.Share {
		if s := m.Services[f.Service]; s == nil {
			return nil, fmt.Errorf("--share %s: the manifest has no service %s (shared services must be listed under services:)", f.Service, f.Service)
		}
	}
	if p.Shares, err = planShares(st, m, id, o.Share, o.Unshare); err != nil {
		return nil, err
	}
	for _, name := range m.ServiceNames() {
		if sh, ok := p.Shares[name]; ok {
			p.Hosts[name] = sh.Host // {{url.SERVICE}} names the shared one
			continue
		}
		if h := m.FixedHost(name); h != "" {
			p.Hosts[name] = h
			continue
		}
		p.Hosts[name] = naming.Host(m.Name, slug, name, m.Services[name].Public)
	}
	own := map[string]string{} // a shared service's address is its provider's
	for name, h := range p.Hosts {
		if _, shared := p.Shares[name]; !shared {
			own[name] = h
		}
	}
	if err := hostsFree(st, id, own); err != nil {
		return nil, err
	}
	vars := tmpl.New(m.Name, slug, p.Hosts)
	env, err := vars.ExpandAll(m.Env)
	if err != nil {
		return nil, err
	}
	consumeEnv := map[string]map[string]string{}
	for _, name := range sortedKeys(p.Shares) {
		sh := p.Shares[name]
		ce, err := sharedVars(vars, sh).ExpandAll(m.Services[name].ConsumeEnv)
		if err != nil {
			return nil, fmt.Errorf("services.%s.consume_env: %w", name, err)
		}
		consumeEnv[name] = ce
		for k, v := range ce {
			env[k] = v
		}
		if sh.Stub == override.Inert {
			// Nothing answers under the service's own name: every other
			// service reaches the shared one directly.
			for _, other := range m.ServiceNames() {
				if _, shared := p.Shares[other]; !shared {
					p.Consumers = appendNew(p.Consumers, m.Services[other].Container(other))
				}
			}
		}
	}
	if p.Areas, err = planAreas(m, vars, p.Shares, consumeEnv); err != nil {
		return nil, err
	}
	// Shareable services join the shared network, and so do services a wire
	// pointed at; wired upstreams get the other preview's address.
	old := st.Previews[id]
	for _, name := range m.ServiceNames() {
		if _, shared := p.Shares[name]; !shared && m.Services[name].Shareable {
			p.Join[m.Services[name].Container(name)] = naming.Alias(m.Name, slug, name)
		}
	}
	if old != nil {
		for svc, alias := range old.Joined {
			if _, ok := p.Join[svc]; !ok {
				p.Join[svc] = alias
			}
		}
		p.Wires = old.Wires
	}
	for _, svc := range sortedKeys(p.Wires) {
		ms := m.Services[svc]
		if ms == nil {
			continue
		}
		for _, up := range sortedKeys(p.Wires[svc]) {
			v := ms.Upstreams[up]
			if v == "" {
				continue
			}
			addr, err := wireAddress(st, p.Wires[svc][up])
			if err != nil {
				return nil, fmt.Errorf("wire %s %s: %w", svc, up, err)
			}
			env[v] = addr
			p.Consumers = appendNew(p.Consumers, ms.Container(svc))
		}
	}
	env[m.Isolate.Project] = p.Compose
	if m.Isolate.ImageTag != "" {
		env[m.Isolate.ImageTag] = naming.ImageTag(slug)
	}
	for _, name := range m.ServiceNames() {
		if pe := m.Services[name].PortEnv; pe != "" {
			env[pe] = "0" // Docker picks a free host port
		}
	}
	p.Env = env
	return p, nil
}

func appendNew(xs []string, x string) []string {
	for _, y := range xs {
		if y == x {
			return xs
		}
	}
	return append(xs, x)
}

// environ is the user's environment with the plan's values on top.
func (p *Plan) environ() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, mine := p.Env[k]; !mine && k != "COMPOSE_FILE" && k != "COMPOSE_PROFILES" {
			out = append(out, kv)
		}
	}
	keys := make([]string, 0, len(p.Env))
	for k := range p.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+"="+p.Env[k])
	}
	return out
}

// UpResult is what `pv up` made.
type UpResult struct {
	ID       string            `json:"id"`
	Dir      string            `json:"dir"`
	URLs     map[string]string `json:"urls"`
	Public   string            `json:"public,omitempty"`
	Current  bool              `json:"current"`
	Warnings []string          `json:"warnings,omitempty"`
	Seeded   *SeedResult       `json:"seeded,omitempty"`
}

// Up starts (or updates) the preview of dir.
func (e *Env) Up(ctx context.Context, dir string, o UpOptions) (*UpResult, error) {
	plan, err := e.MakePlan(dir, o)
	if err != nil {
		return nil, err
	}
	m := plan.Manifest
	if err := e.checkTrust(m); err != nil {
		return nil, err
	}
	res := &UpResult{ID: plan.ID, Dir: m.Root, URLs: map[string]string{}, Public: m.Public()}

	// Refuse before starting anything if a hostname is taken.
	routes, err := alm.Routes(ctx)
	if err != nil {
		return nil, err
	}
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	old := st.Previews[plan.ID]
	if old != nil && old.Dir != m.Root {
		return nil, fmt.Errorf("%s already runs from %s; give this one another name with --name", plan.ID, old.Dir)
	}
	group := naming.Group(m.Name, plan.Slug)
	for _, name := range m.ServiceNames() {
		if _, shared := plan.Shares[name]; shared {
			continue
		}
		if err := claimHost(routes, st, plan.Hosts[name], plan.ID, group); err != nil {
			return nil, err
		}
	}
	if len(o.Only) > 0 && (old == nil || old.Status == "down") {
		return nil, fmt.Errorf("%s isn't up: start it with `alm pv up` first", plan.ID)
	}
	var sp *seedPlan
	if o.DataFrom != "" {
		if len(o.Only) > 0 {
			return nil, errors.New("--data-from can't be combined with recreating single services")
		}
		if sp, err = e.planSeed(ctx, st, plan, o.DataFrom, o.SourceMode); err != nil {
			return nil, err
		}
	}

	// Step 3: copy env_file from the main checkout.
	if f := m.Start.EnvFile; f != "" {
		if w, err := copyEnvFile(m.Checkout, m.Root, f); err != nil {
			return nil, err
		} else if w != "" {
			e.printf("%s\n", w)
		}
	}
	if len(plan.Join) > 0 || len(plan.Shares) > 0 || len(plan.Consumers) > 0 {
		if err := e.ensureNetwork(ctx); err != nil {
			return nil, err
		}
	}

	// Shares dropped by --unshare, or moved to another provider, detach.
	dropped := map[string]*state.Share{}
	if old != nil {
		for svc, sh := range old.Shares {
			if now, ok := plan.Shares[svc]; !ok || now.Provider != sh.Provider || now.ProviderService != sh.ProviderService {
				dropped[svc] = sh
			}
		}
	}

	// Record the preview before starting, so `pv logs` and `pv down` find it
	// even if the start fails.
	now := time.Now().UTC().Truncate(time.Second)
	err = e.store().Update(func(st *state.State) error {
		p := st.Previews[plan.ID]
		if p == nil {
			p = &state.Preview{ID: plan.ID, Created: now}
			st.Previews[plan.ID] = p
		}
		p.Project, p.Slug, p.Dir = m.Name, plan.Slug, m.Root
		p.Manifest, p.ManifestHash = m.Path, m.TrustHash()
		p.ComposeProject, p.ImageTag = plan.Compose, naming.ImageTag(plan.Slug)
		p.ComposeFiles, p.Command = m.ComposeFiles(), m.Start.Command != ""
		p.Branch, p.Commit = gitx.Branch(m.Root), gitx.Commit(m.Root)
		oldSvcs := p.Services
		p.Services = map[string]state.Service{}
		for _, name := range m.ServiceNames() {
			s := m.Services[name]
			ns := state.Service{ComposeService: s.Container(name), ContainerPort: s.ContainerPort, Host: plan.Hosts[name], Public: s.Public, Shareable: s.Shareable, HTTPCheck: s.HTTPCheck != ""}
			if len(o.Only) > 0 {
				ns.Container = oldSvcs[name].Container
			}
			p.Services[name] = ns
		}
		p.Shares = plan.Shares
		if len(p.Shares) == 0 {
			p.Shares = nil
		}
		p.Joined = plan.Join
		if len(p.Joined) == 0 {
			p.Joined = nil
		}
		if len(o.Only) == 0 {
			p.Status, p.Error, p.UpAt = "starting", "", now
		}
		p.Updated = now
		return nil
	})
	if err != nil {
		return nil, err
	}

	fail := func(err error) (*UpResult, error) {
		_ = e.store().Update(func(st *state.State) error {
			if p := st.Previews[plan.ID]; p != nil {
				p.Status, p.Error, p.Updated = "failed", err.Error(), time.Now().UTC().Truncate(time.Second)
			}
			return nil
		})
		return nil, fmt.Errorf("%w\n(containers are left for `alm pv logs %s`; `alm pv down %s` removes them)", err, plan.ID, plan.ID)
	}

	if len(dropped) > 0 {
		if old != nil {
			res.Warnings = append(res.Warnings, e.detach(ctx, old, dropped)...)
		}
	}

	// Seeding: compose creates the containers and volumes without starting
	// anything, the copyable volumes are filled, then the normal start.
	if sp != nil {
		ns := o
		ns.noStart = true
		if err := e.start(ctx, plan, ns); err != nil {
			return fail(err)
		}
		seeded, err := e.seed(ctx, plan, sp)
		if err != nil {
			return fail(fmt.Errorf("seeding from %s: %w", sp.src.ID, err))
		}
		res.Seeded = seeded
		o.NoBuild = true // just built
		_ = e.store().Update(func(st *state.State) error {
			if p := st.Previews[plan.ID]; p != nil {
				p.SeededFrom = sp.src.ID
			}
			return nil
		})
	}

	// Step 4: start.
	if err := e.start(ctx, plan, o); err != nil {
		return fail(err)
	}

	// Step 5: find containers, check them, then link them all in one step.
	cs, err := dock.Containers(ctx, plan.Compose)
	if err != nil {
		return fail(err)
	}
	if len(cs) == 0 {
		return fail(fmt.Errorf("no containers have the compose project %s; does start.command pass $%s to docker compose?", plan.Compose, m.Isolate.Project))
	}
	by := dock.ByService(cs)
	containers := map[string]string{}
	for _, name := range m.ServiceNames() {
		s := m.Services[name]
		if sh, shared := plan.Shares[name]; shared {
			res.URLs[name] = naming.URL(sh.Host)
			continue
		}
		c, ok := by[s.Container(name)]
		if !ok {
			return fail(fmt.Errorf("service %s: compose started no %q container (is it behind a profile?)", name, s.Container(name)))
		}
		containers[name] = c.Name
		res.URLs[name] = naming.URL(plan.Hosts[name])
		if dock.HostPort(ctx, c.Name, s.ContainerPort) == "" {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s publishes no host port for %d: set port_env and use ${%s:-PORT}:%d in compose", c.Name, s.ContainerPort, orDefault(s.PortEnv, "VAR"), s.ContainerPort))
		}
	}

	// Optional HTTP checks.
	for _, name := range m.ServiceNames() {
		s := m.Services[name]
		if _, shared := plan.Shares[name]; shared || s.HTTPCheck == "" {
			continue
		}
		e.printf("waiting for %s%s…\n", name, s.HTTPCheck)
		if err := httpCheck(ctx, containers[name], s.ContainerPort, s.HTTPCheck, time.Duration(m.Start.ReadyTimeout)*time.Second); err != nil {
			return fail(fmt.Errorf("service %s: %w", name, err))
		}
	}

	vols, _ := dock.Volumes(ctx, plan.Compose)
	imgs, _ := dock.Images(ctx, plan.Compose)
	err = e.store().Update(func(st *state.State) error {
		p := st.Previews[plan.ID]
		if p == nil {
			return errors.New("the preview vanished from state while starting")
		}
		for name, c := range containers {
			s := p.Services[name]
			s.Container = c
			p.Services[name] = s
		}
		p.Volumes = union(p.Volumes, vols)
		p.Images = union(p.Images, imgs)
		p.Areas = unionAreas(p.Areas, plan.Areas, time.Now())
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := e.applyPreview(ctx, plan.ID); err != nil {
		return fail(err)
	}
	err = e.store().Update(func(st *state.State) error {
		p := st.Previews[plan.ID]
		if p == nil {
			return errors.New("the preview vanished from state while starting")
		}
		p.Status, p.Error, p.Updated = "up", "", time.Now().UTC().Truncate(time.Second)
		res.Current = st.Projects[m.Name] != nil && st.Projects[m.Name].Current == plan.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The project's group points at containers by name; re-applying it brings
	// back rules on this preview's hostnames.
	if pr := st.Projects[m.Name]; pr != nil && (pr.Current != "" || len(pr.Rules) > 0) {
		warn, err := e.applyProject(ctx, m.Name)
		res.Warnings = append(res.Warnings, warn...)
		if err != nil {
			res.Warnings = append(res.Warnings, "project group: "+err.Error())
		}
	}
	// As a consumer: register with each provider. As a provider: every
	// consumer still attached registers again, since a recreated provider
	// may have lost them.
	res.Warnings = append(res.Warnings, e.attach(ctx, plan.ID, nil)...)
	res.Warnings = append(res.Warnings, e.reattach(ctx, plan.ID)...)
	if len(o.Only) == 0 {
		res.Warnings = append(res.Warnings, e.created(ctx, plan.ID, m)...)
	}
	if len(dropped) > 0 {
		e.dropNetwork(ctx)
	}
	return res, nil
}

func (e *Env) start(ctx context.Context, plan *Plan, o UpOptions) error {
	m := plan.Manifest
	env := plan.environ()
	if m.Start.Command != "" {
		e.printf("running %s\n", m.Start.Command)
		cmd := exec.CommandContext(ctx, "sh", "-c", m.Start.Command)
		cmd.Dir, cmd.Env = m.Root, env
		cmd.Stdout, cmd.Stderr = e.out(), e.out()
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("start.command failed: %w", err)
		}
		return nil
	}
	base := []string{"-p", plan.Compose}
	for _, f := range m.ComposeFiles() {
		base = append(base, "-f", f)
	}
	if f := m.Start.EnvFile; f != "" {
		if _, err := os.Stat(filepath.Join(m.Root, f)); err == nil {
			base = append(base, "--env-file", f)
		}
	}
	for _, pr := range append(slices.Clone(m.Start.Profiles), o.Profiles...) {
		base = append(base, "--profile", pr)
	}
	spec, err := plan.overrideSpec()
	if err != nil {
		return err
	}
	if spec.Label != "" || spec.NeedsNetwork() || len(spec.Replace) > 0 || len(spec.PublicNames) > 0 {
		ov, err := e.writeOverride(ctx, plan, base, env, spec)
		if err != nil {
			return err
		}
		base = append(base, "-f", ov)
	}
	args := append(base, "up", "-d", "--remove-orphans")
	if o.noStart {
		args = append(base, "up", "--no-start", "--remove-orphans")
	}
	if o.NoBuild {
		args = append(args, "--no-build")
	} else {
		args = append(args, "--build")
	}
	if o.noStart {
		e.printf("docker compose -p %s up --no-start (%s)\n", plan.Compose, plan.ID)
		return dock.Compose(ctx, m.Root, env, e.out(), e.out(), args...)
	}
	if m.Start.Ready == "wait" {
		args = append(args, "--wait", "--wait-timeout", fmt.Sprint(m.Start.ReadyTimeout))
	}
	if len(o.Only) > 0 {
		args = append(append(args, "--no-deps", "--force-recreate"), o.Only...)
	}
	e.printf("docker compose -p %s up (%s)\n", plan.Compose, plan.ID)
	return dock.Compose(ctx, m.Root, env, e.out(), e.out(), args...)
}

// overrideSpec is what the generated compose file must do for plan.
func (plan *Plan) overrideSpec() (override.Spec, error) {
	m := plan.Manifest
	spec := override.Spec{PreviewID: plan.ID, Network: naming.SharedNetwork, Join: plan.Join, Consumers: plan.Consumers, CAEnv: m.CAEnv}
	if m.Start.Labels == nil || *m.Start.Labels {
		spec.Label = dock.PreviewLabel
	}
	spec.Replace = map[string]override.Replacement{}
	for _, name := range sortedKeys(plan.Shares) {
		sh, s := plan.Shares[name], m.Services[name]
		spec.Replace[s.Container(name)] = override.Replacement{Stub: sh.Stub, Listen: s.ContainerPort, Alias: sh.Alias, Port: sh.Port}
		for _, skip := range s.SkipWith {
			spec.Inert = appendNew(spec.Inert, skip)
		}
		spec.SharedHosts = appendNew(spec.SharedHosts, sh.Host)
	}
	if len(plan.Shares) > 0 {
		for _, name := range m.ServiceNames() {
			if _, shared := plan.Shares[name]; !shared && m.Services[name].PublicNames {
				spec.PublicNames = append(spec.PublicNames, m.Services[name].Container(name))
			}
		}
		if len(spec.PublicNames) > 0 {
			if spec.CAFile = almCA(); spec.CAFile == "" {
				return spec, errNoCA
			}
		}
	}
	return spec, nil
}

// writeOverride writes the compose file preview adds with -f: labels, the
// shared network and stubs for shared services (package override).
func (e *Env) writeOverride(ctx context.Context, plan *Plan, base, env []string, spec override.Spec) (string, error) {
	out, err := dock.ComposeOutput(ctx, plan.Manifest.Root, env, append(slices.Clone(base), "config", "--format", "json")...)
	if err != nil {
		return "", err
	}
	cfg, err := override.ParseConfig([]byte(out))
	if err != nil {
		return "", err
	}
	text, err := override.Generate(cfg, spec)
	if err != nil {
		return "", err
	}
	p := overridePath(e.Home, plan.Compose)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte(text), 0o644)
}

// copyEnvFile copies f (relative to root, inside checkout) from the same
// place in the main checkout when this worktree has none. It returns a line to
// print, or "".
func copyEnvFile(checkout, root, f string) (string, error) {
	dst := filepath.Join(root, f)
	if _, err := os.Stat(dst); err == nil {
		return "", nil
	}
	main := gitx.MainCheckout(checkout)
	if main == "" || sameDir(main, checkout) {
		return "", nil
	}
	rel, err := filepath.Rel(checkout, root)
	if err != nil {
		return "", nil
	}
	src := filepath.Join(main, rel, f)
	in, err := os.Open(src)
	if err != nil {
		return "", nil // nothing to copy; compose will say if it needs it
	}
	defer in.Close()
	info, _ := in.Stat()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	return fmt.Sprintf("copied %s from %s", f, main), out.Close()
}

func sameDir(a, b string) bool {
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra == rb
}

func httpCheck(ctx context.Context, container string, cport int, path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 5 * time.Second}
	last := "no answer"
	for time.Now().Before(deadline) {
		if addr := dock.HostPort(ctx, container, cport); addr != "" {
			resp, err := client.Get("http://" + addr + path)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode < 500 {
					return nil
				}
				last = resp.Status
			} else {
				last = err.Error()
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return fmt.Errorf("%s didn't answer below 500 within %s (last: %s)", path, timeout, last)
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
