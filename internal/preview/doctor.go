package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/trust"
)

// InitOptions are `pv init`'s flags.
type InitOptions struct {
	Name    string
	Compose []string
	Local   bool // write to ALM_PLUGIN_HOME/projects instead of the repo
	Force   bool
}

// Init drafts a manifest from the compose files of dir's checkout.
func (e *Env) Init(dir string, o InitOptions) (path string, warnings []string, err error) {
	abs, _ := filepath.Abs(dir)
	root := gitx.Toplevel(abs)
	if root == "" {
		root = abs
	}
	name := o.Name
	if name == "" {
		base := root
		if main := gitx.MainCheckout(root); main != "" {
			base = main
		}
		if rs := gitx.Remotes(root); len(rs) > 0 {
			base = rs[0]
		}
		name = naming.Slugify(filepath.Base(base))
	}
	if !naming.ValidLabel(name) || len(name) > 30 {
		return "", nil, fmt.Errorf("project name %q: use lower-case letters, digits and dashes, 30 at most (--name)", name)
	}
	d, err := manifest.MakeDraft(root, name, o.Compose)
	if err != nil {
		return "", nil, err
	}
	var match []string
	if o.Local {
		match = gitx.Remotes(root)
		if len(match) == 0 {
			return "", nil, errors.New("--local needs a git remote to match the checkout by; this one has none")
		}
		path = filepath.Join(e.Home, "projects", name+".yml")
	} else {
		path = filepath.Join(root, manifest.RepoPath)
	}
	if _, err := os.Stat(path); err == nil && !o.Force {
		return "", nil, fmt.Errorf("%s exists (--force replaces it)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(path, []byte(d.YAML(match)), 0o644); err != nil {
		return "", nil, err
	}
	// The draft must load; say so now rather than at `up`.
	src := "repo"
	if o.Local {
		src = "local"
	}
	if _, err := manifest.Load(path, root, src); err != nil {
		d.Warnings = append(d.Warnings, "the draft doesn't load yet: "+err.Error())
	}
	return path, d.Warnings, nil
}

// Check is one line of `pv doctor`.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
}

// Doctor checks Docker, alm's proxy and the manifest of dir.
func (e *Env) Doctor(ctx context.Context, dir string) []Check {
	cs := MachineChecks(ctx)
	add := func(name, status, detail string) { cs = append(cs, Check{name, status, detail}) }

	e.doctorManifest(ctx, dir, add)
	e.doctorState(add)
	return cs
}

// MachineChecks are the checks of this Mac: Docker, Compose, alm and its
// proxy and certificate.
func MachineChecks(ctx context.Context) []Check {
	var cs []Check
	add := func(name, status, detail string) { cs = append(cs, Check{name, status, detail}) }

	if v, err := dock.Info(ctx); err != nil {
		add("docker", "fail", err.Error()+" (with Colima: `alm run docker-vm status`)")
	} else {
		add("docker", "ok", "server "+v)
	}
	if v, err := dock.ComposeVersion(ctx); err != nil {
		add("docker compose", "fail", err.Error())
	} else if !AtLeast(v, 2, 24) {
		add("docker compose", "warn", v+": shared services need 2.24 or later (for !reset in the generated override)")
	} else {
		add("docker compose", "ok", v)
	}
	if bin, err := alm.Bin(); err != nil {
		add("alm", "fail", err.Error())
	} else {
		add("alm", "ok", bin)
		if out, err := alm.ProxyStatus(ctx); err != nil {
			add("alm proxy", "fail", err.Error())
		} else {
			running := strings.Contains(out, "running:      yes") || strings.Contains(out, "running: yes")
			cert := strings.Contains(out, "certificate:  yes") || strings.Contains(out, "certificate: yes")
			if running {
				add("alm proxy", "ok", "running")
			} else {
				add("alm proxy", "fail", "not running: `alm proxy setup`")
			}
			if cert {
				add("certificate", "ok", "alm's CA is set up")
			} else {
				add("certificate", "warn", "no CA yet: `alm proxy setup`")
			}
		}
	}

	return cs
}

func (e *Env) doctorManifest(ctx context.Context, dir string, add func(name, status, detail string)) {
	m, err := manifest.Find(dir, e.Home)
	switch {
	case errors.Is(err, manifest.ErrNotFound):
		add("manifest", "warn", err.Error())
	case err != nil:
		add("manifest", "fail", err.Error())
	default:
		add("manifest", "ok", fmt.Sprintf("%s (%s, project %s)", m.Path, m.Source, m.Name))
		if ok, _ := trust.IsTrusted(e.Home, m.TrustHash()); ok {
			add("trust", "ok", "approved")
		} else {
			add("trust", "warn", "not approved yet: `alm pv trust` or the first `alm pv up` asks")
		}
		if plan, err := e.MakePlan(dir, UpOptions{}); err != nil {
			add("templates", "fail", err.Error())
		} else if len(m.Start.Compose) > 0 {
			args := []string{"-p", plan.Compose}
			for _, f := range m.ComposeFiles() {
				args = append(args, "-f", f)
			}
			for _, pr := range m.Start.Profiles { // as up passes them
				args = append(args, "--profile", pr)
			}
			if f := m.Start.EnvFile; f != "" {
				if _, err := os.Stat(filepath.Join(m.Root, f)); err == nil {
					args = append(args, "--env-file", f)
				} else {
					add("env_file", "warn", f+" is missing here; `up` copies it from the main checkout if it's there")
				}
			}
			out, err := dock.ComposeOutput(ctx, m.Root, plan.environ(), append(args, "config", "--services")...)
			if err != nil {
				add("compose config", "fail", err.Error())
			} else {
				have := strings.Fields(out)
				var missing []string
				for _, n := range m.ServiceNames() {
					if !contains(have, m.Services[n].Container(n)) {
						missing = append(missing, n)
					}
				}
				if len(missing) > 0 {
					add("services", "fail", "no compose service for "+strings.Join(missing, ", ")+" (set compose_service, or a profile)")
				} else {
					add("services", "ok", strings.Join(m.ServiceNames(), ", "))
				}
			}
		}
		if m.Public() == "" {
			add("public", "warn", "no service is public: `pv use` needs one")
		}
	}

}

func (e *Env) doctorState(add func(name, status, detail string)) {
	if st, err := e.store().Load(); err != nil {
		add("state", "fail", err.Error())
	} else {
		stale := 0
		for _, p := range st.Previews {
			if GCReason(p) != "" {
				stale++
			}
		}
		if stale > 0 {
			add("state", "warn", fmt.Sprintf("%d preview(s) whose folder or branch is gone: `alm pv gc`", stale))
		} else {
			add("state", "ok", fmt.Sprintf("%d preview(s)", len(st.Previews)))
		}
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// AtLeast reports whether a version like "v2.24.1" or "5.8.1-desktop.1" is
// at least major.minor. A version it can't read counts as new enough.
func AtLeast(v string, major, minor int) bool {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	var a, b int
	if n, _ := fmt.Sscanf(v, "%d.%d", &a, &b); n < 2 {
		return true
	}
	return a > major || a == major && b >= minor
}
