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
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/tmpl"
)

// UpOptions are `pv up`'s flags.
type UpOptions struct {
	Name     string   // slug; default from the folder
	NoBuild  bool     // don't build images
	Profiles []string // extra compose profiles
}

// Plan is everything `pv up` works out before starting anything.
type Plan struct {
	Manifest *manifest.Manifest
	Slug     string
	ID       string
	Compose  string            // compose project
	Hosts    map[string]string // service → hostname
	Env      map[string]string // what preview sets on top of the user's env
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
	p := &Plan{Manifest: m, Slug: slug, ID: naming.ID(m.Name, slug), Compose: naming.ComposeProject(m.Name, slug), Hosts: map[string]string{}}
	for _, name := range m.ServiceNames() {
		p.Hosts[name] = naming.Host(m.Name, slug, name, m.Services[name].Public)
	}
	vars := tmpl.New(m.Name, slug, p.Hosts)
	env, err := vars.ExpandAll(m.Env)
	if err != nil {
		return nil, err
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
	if old, ok := st.Previews[plan.ID]; ok && old.Dir != m.Root {
		return nil, fmt.Errorf("%s already runs from %s; give this one another name with --name", plan.ID, old.Dir)
	}
	for _, name := range m.ServiceNames() {
		if err := claimHost(routes, st, plan.Hosts[name], plan.ID); err != nil {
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
		p.ComposeFiles, p.Command = m.Start.Compose, m.Start.Command != ""
		p.Branch, p.Commit = gitx.Branch(m.Root), gitx.Commit(m.Root)
		p.Services = map[string]state.Service{}
		for _, name := range m.ServiceNames() {
			s := m.Services[name]
			p.Services[name] = state.Service{ComposeService: s.Container(name), ContainerPort: s.ContainerPort, Host: plan.Hosts[name], Public: s.Public}
		}
		p.Status, p.Error, p.Updated = "starting", "", now
		return nil
	})
	if err != nil {
		return nil, err
	}

	fail := func(err error, made []string) (*UpResult, error) {
		for _, h := range made {
			_ = alm.Unlink(ctx, h)
		}
		_ = e.store().Update(func(st *state.State) error {
			if p := st.Previews[plan.ID]; p != nil {
				p.Status, p.Error, p.Updated = "failed", err.Error(), time.Now().UTC().Truncate(time.Second)
				p.Links = slices.DeleteFunc(p.Links, func(h string) bool { return slices.Contains(made, h) })
			}
			return nil
		})
		return nil, fmt.Errorf("%w\n(containers are left for `alm pv logs %s`; `alm pv down %s` removes them)", err, plan.ID, plan.ID)
	}

	// Step 4: start.
	if err := e.start(ctx, plan, o); err != nil {
		return fail(err, nil)
	}

	// Step 5: find containers and link them.
	cs, err := dock.Containers(ctx, plan.Compose)
	if err != nil {
		return fail(err, nil)
	}
	if len(cs) == 0 {
		return fail(fmt.Errorf("no containers have the compose project %s; does start.command pass $%s to docker compose?", plan.Compose, m.Isolate.Project), nil)
	}
	by := dock.ByService(cs)
	st, _ = e.store().Load()
	var made []string
	containers := map[string]string{}
	for _, name := range m.ServiceNames() {
		s := m.Services[name]
		c, ok := by[s.Container(name)]
		if !ok {
			return fail(fmt.Errorf("service %s: compose started no %q container (is it behind a profile?)", name, s.Container(name)), made)
		}
		containers[name] = c.Name
		host := plan.Hosts[name]
		_, existed := routes[host]
		if err := alm.LinkContainer(ctx, host, c.Name, s.ContainerPort); err != nil {
			return fail(err, made)
		}
		if !existed {
			made = append(made, host)
		}
		res.URLs[name] = naming.URL(host)
		if dock.HostPort(ctx, c.Name, s.ContainerPort) == "" {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s publishes no host port for %d: set port_env and use ${%s:-PORT}:%d in compose", c.Name, s.ContainerPort, orDefault(s.PortEnv, "VAR"), s.ContainerPort))
		}
	}

	// Optional HTTP checks.
	for _, name := range m.ServiceNames() {
		s := m.Services[name]
		if s.HTTPCheck == "" {
			continue
		}
		e.printf("waiting for %s%s…\n", name, s.HTTPCheck)
		if err := httpCheck(ctx, containers[name], s.ContainerPort, s.HTTPCheck, time.Duration(m.Start.ReadyTimeout)*time.Second); err != nil {
			return fail(fmt.Errorf("service %s: %w", name, err), made)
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
		for _, h := range made {
			p.AddLink(h)
		}
		p.Volumes = union(p.Volumes, vols)
		p.Images = union(p.Images, imgs)
		p.Status, p.Error, p.Updated = "up", "", time.Now().UTC().Truncate(time.Second)
		res.Current = st.Proj(m.Name).Current == plan.ID
		return nil
	})
	if err != nil {
		return nil, err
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
	for _, f := range m.Start.Compose {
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
	if m.Start.Labels == nil || *m.Start.Labels {
		ov, err := e.writeOverride(ctx, plan, base, env)
		if err != nil {
			return err
		}
		base = append(base, "-f", ov)
	}
	args := append(base, "up", "-d", "--remove-orphans")
	if o.NoBuild {
		args = append(args, "--no-build")
	} else {
		args = append(args, "--build")
	}
	if m.Start.Ready == "wait" {
		args = append(args, "--wait", "--wait-timeout", fmt.Sprint(m.Start.ReadyTimeout))
	}
	e.printf("docker compose -p %s up (%s)\n", plan.Compose, plan.ID)
	return dock.Compose(ctx, m.Root, env, e.out(), e.out(), args...)
}

// writeOverride writes a compose file that labels every service with the
// preview's ID, so containers say which preview they belong to.
func (e *Env) writeOverride(ctx context.Context, plan *Plan, base, env []string) (string, error) {
	out, err := dock.ComposeOutput(ctx, plan.Manifest.Root, env, append(slices.Clone(base), "config", "--services")...)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Written by alm-preview: labels this preview's containers.\nservices:\n")
	for _, svc := range strings.Fields(out) {
		fmt.Fprintf(&b, "  %s:\n    labels:\n      %s: %q\n", svc, dock.PreviewLabel, plan.ID)
	}
	p := overridePath(e.Home, plan.Compose)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, []byte(b.String()), 0o644)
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
