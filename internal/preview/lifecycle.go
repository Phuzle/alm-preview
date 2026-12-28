package preview

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
)

// hostsFree refuses hostnames another preview or a project's fixed address
// holds: a service with host: runs in one preview at a time.
func hostsFree(st *state.State, id string, hosts map[string]string) error {
	var errs []string
	names := sortedKeys(hosts)
	for _, svc := range names {
		h := hosts[svc]
		for _, other := range st.Previews {
			if other.ID == id || other.Status == "down" {
				continue
			}
			for _, osvc := range other.ServiceNames() {
				if _, shared := other.Shares[osvc]; shared {
					continue // its provider's address, not its own
				}
				if other.Services[osvc].Host == h {
					errs = append(errs, fmt.Sprintf("%s: https://%s is %s's (its service %s); `alm pv down %s` first, or give this preview another --name", svc, h, other.ID, osvc, other.ID))
				}
			}
		}
		if owner := st.HostOwner(h); strings.HasSuffix(owner, " (current)") {
			errs = append(errs, fmt.Sprintf("%s: https://%s is the project's current address", svc, h))
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("an address is taken:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}

// ownHookEnv is what on_create and on_purge get on top of the user's env.
func ownHookEnv(hook string, p *state.Preview) []string {
	env := []string{
		"PV_HOOK=" + hook,
		"PV_ID=" + p.ID,
		"PV_PROJECT=" + p.Project,
		"PV_SLUG=" + p.Slug,
		"PV_COMPOSE_PROJECT=" + p.ComposeProject,
		// For names in shared servers: letters, digits and _ only.
		"PV_KEY=" + strings.ReplaceAll(p.Slug, "-", "_"),
	}
	var urls []string
	for _, n := range p.ServiceNames() {
		u := naming.URL(p.Services[n].Host)
		urls = append(urls, u)
		key := strings.ToUpper(strings.ReplaceAll(n, "-", "_"))
		env = append(env, "PV_URL_"+key+"="+u)
		if p.Services[n].Public {
			env = append(env, "PV_URL="+u)
		}
	}
	env = append(env, "PV_URLS="+strings.Join(urls, " "))
	sort.Strings(env)
	return env
}

// runOwnHook runs one of p's own hooks in its checkout. No hook is not an
// error.
func (e *Env) runOwnHook(ctx context.Context, hook string, p *state.Preview, m *manifest.Manifest) error {
	cmdline := m.Hook(hook)
	if cmdline == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, HookTimeout)
	defer cancel()
	e.printf("%s: %s\n", hook, p.ID)
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdline)
	cmd.Dir = p.Dir
	cmd.Env = append(os.Environ(), ownHookEnv(hook, p)...)
	var tail strings.Builder
	cmd.Stdout = e.out()
	cmd.Stderr = &teeTail{w: e.out(), b: &tail}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(tail.String())
		if len(msg) > 400 {
			msg = "…" + msg[len(msg)-400:]
		}
		if msg != "" {
			return fmt.Errorf("%s of %s failed: %v: %s", hook, p.ID, err, msg)
		}
		return fmt.Errorf("%s of %s failed: %v", hook, p.ID, err)
	}
	return nil
}

// created runs on_create after an up, unless it already ran to the end for
// this preview. A failure is a warning, and the next up tries again.
func (e *Env) created(ctx context.Context, id string, m *manifest.Manifest) []string {
	if m.Hook("on_create") == "" {
		return nil
	}
	st, err := e.store().Load()
	if err != nil {
		return []string{err.Error()}
	}
	p := st.Previews[id]
	if p == nil || !p.Initialized.IsZero() {
		return nil
	}
	if err := e.runOwnHook(ctx, "on_create", p, m); err != nil {
		return []string{err.Error() + " (the next `alm pv up` runs it again)"}
	}
	_ = e.store().Update(func(st *state.State) error {
		if q := st.Previews[id]; q != nil {
			q.Initialized = time.Now().UTC().Truncate(time.Second)
		}
		return nil
	})
	return nil
}

// purgeManifest is p's manifest when it has an on_purge hook, nil without
// one or when the manifest is gone; an untrusted one is an error.
func (e *Env) purgeManifest(p *state.Preview) (*manifest.Manifest, error) {
	if _, err := os.Stat(p.Manifest); p.Manifest == "" || err != nil {
		return nil, nil // gone with its checkout: nothing to run
	}
	m, err := e.providerManifest(p)
	if err != nil {
		return nil, err
	}
	if m.Hook("on_purge") == "" {
		return nil, nil
	}
	return m, nil
}
