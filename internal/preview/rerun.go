package preview

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
)

// RerunTitle names what running run again does: "on_create of
// shop/checkout", "on_attach of keycloak for shop/checkout".
func RerunTitle(owner string, run state.HookRun) string {
	if run.For != "" {
		return fmt.Sprintf("%s of %s for %s", run.Hook, run.Service, run.For)
	}
	return run.Hook + " of " + owner
}

// rerunnable says why run can't run again from the dashboard, or "".
// on_create and on_attach can: they set something up for a preview that
// is still there. on_detach and on_purge ran because a share ended or data
// was deleted; running them again isn't asked from a button.
func rerunnable(st *state.State, owner *state.Preview, run state.HookRun) string {
	switch run.Hook {
	case "on_create":
		switch owner.Status {
		case "down":
			return owner.ID + " has no containers: bring it up first"
		case Sleeping:
			return owner.ID + " is asleep: wake it first"
		}
		return ""
	case "on_attach":
		c := st.Previews[run.For]
		if c == nil {
			return run.For + " is gone"
		}
		if c.Status == "down" {
			return run.For + " is down"
		}
		if _, sh := shareOf(c, owner.ID, run.Service); sh == nil {
			return run.For + " doesn't use " + owner.ID + "'s " + run.Service + " any more"
		}
		return ""
	default:
		return run.Hook + " runs when a share ends or data is deleted, not again from here"
	}
}

// shareOf is consumer c's share of provider's service psvc.
func shareOf(c *state.Preview, provider, psvc string) (string, *state.Share) {
	for _, svc := range sortedKeys(c.Shares) {
		sh := c.Shares[svc]
		ps := sh.ProviderService
		if ps == "" {
			ps = svc
		}
		if sh.Provider == provider && ps == psvc {
			return svc, sh
		}
	}
	return "", nil
}

// rerunCheck finds hook run runID of preview key and says whether it can
// run again now: the manifest must still have the hook and be approved.
func (e *Env) rerunCheck(key, runID string) (*state.Preview, *state.State, state.HookRun, *manifest.Manifest, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return nil, nil, state.HookRun{}, nil, err
	}
	var run *state.HookRun
	for i := range p.HookRuns {
		if p.HookRuns[i].ID == runID {
			run = &p.HookRuns[i]
		}
	}
	if run == nil {
		return nil, nil, state.HookRun{}, nil, fmt.Errorf("%w: %s has no hook run %q (it keeps the last %d)", ErrRefused, p.ID, runID, state.MaxHookRuns)
	}
	if why := rerunnable(st, p, *run); why != "" {
		return nil, nil, *run, nil, fmt.Errorf("%w: %s can't run again: %s", ErrRefused, RerunTitle(p.ID, *run), why)
	}
	m, err := e.providerManifest(p) // refuses a manifest changed since it was approved
	if err != nil {
		return nil, nil, *run, nil, err
	}
	if m.Hook(run.Hook) == "" {
		return nil, nil, *run, nil, fmt.Errorf("%w: %s's manifest has no %s any more", ErrRefused, p.ID, run.Hook)
	}
	return p, st, *run, m, nil
}

// CheckRerun says what running hook run runID of preview key again does
// ("on_create of shop/checkout"), or why it can't.
func (e *Env) CheckRerun(ctx context.Context, key, runID string) (string, error) {
	p, _, run, _, err := e.rerunCheck(key, runID)
	if err != nil {
		return "", err
	}
	return RerunTitle(p.ID, run), nil
}

// RerunHook runs hook run runID of preview key again: the same hook, for
// the same consumer and service. It's recorded as a new run; the error is
// the hook's when it fails again.
func (e *Env) RerunHook(ctx context.Context, key, runID string) (string, error) {
	p, st, run, m, err := e.rerunCheck(key, runID)
	if err != nil {
		return "", err
	}
	title := RerunTitle(p.ID, run)
	switch run.Hook {
	case "on_create":
		if err := e.runOwnHook(ctx, "on_create", p, m); err != nil {
			return "", err
		}
		_ = e.store().Update(func(st *state.State) error {
			if q := st.Previews[p.ID]; q != nil {
				q.Initialized = time.Now().UTC().Truncate(time.Second)
			}
			return nil
		})
	case "on_attach":
		svc, _ := shareOf(st.Previews[run.For], p.ID, run.Service)
		warn := e.attach(ctx, run.For, func(s string, _ *state.Share) bool { return s == svc })
		if len(warn) > 0 {
			return "", errors.New(strings.Join(warn, "\n"))
		}
	}
	if e.Cache != nil {
		e.Cache.Invalidate()
	}
	return title + " ran again and worked", nil
}
