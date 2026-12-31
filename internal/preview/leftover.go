package preview

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

// Leftover is a container in a preview's compose project that nothing
// needs: the latest up didn't start it, it's dead, or it's a one-shot job
// (not a manifest service) that failed. Removing it (docker rm, never -v)
// loses the container and its logs; named volumes stay, its anonymous
// volumes are no longer attached to anything. If its service is still in
// the compose files, the next up makes it again.
type Leftover struct {
	Container string `json:"container"`
	Service   string `json:"service"`
	// Why in a few words: "exited 1", "not started by the latest up".
	Why string `json:"why"`
	// ID is the container's full ID when it was found: removal goes by it,
	// so a container an up makes again under the same name is never hit.
	ID string `json:"-"`
}

// upSlack allows for Docker's clock (a VM's) running behind this Mac's.
const upSlack = time.Minute

// findLeftovers picks p's leftovers from its containers cs, with times
// from docker inspect for those that aren't running. Only a preview that is
// up has any: a stopped or sleeping one's containers are stopped on
// purpose. A leftover is a container that isn't running and is dead,
// finished (or was made) before the latest up began, or is a one-shot job
// the manifest doesn't name that exited with an error (not a stop's
// signal). A manifest service that crashed is failed, not left over: its
// logs and volumes matter, and Start or Restart is what it needs. A
// one-shot job the latest up ran, exited 0, is done.
func findLeftovers(p *state.Preview, cs []dock.Container, times map[string]dock.Times) []Leftover {
	if p == nil || p.Status != "up" {
		return nil
	}
	named := manifestServices(p)
	var out []Leftover
	for _, c := range cs {
		if !stoppedState(c.State) {
			continue
		}
		t, ok := times[c.Name]
		if !ok {
			continue // gone since docker ps
		}
		why := ""
		switch {
		case c.State == "dead":
			why = "dead"
		case !p.UpAt.IsZero() && lastAt(t).Before(p.UpAt.Add(-upSlack)):
			why = "not started by the latest up"
		case c.State == "exited" && t.Exit > 0 && t.Exit < 128 && !named[c.Service]:
			why = fmt.Sprintf("exited %d", t.Exit)
		}
		if why != "" {
			out = append(out, Leftover{Container: c.Name, Service: c.Service, Why: why, ID: t.ID})
		}
	}
	return out
}

// manifestServices are the compose services p's manifest names.
func manifestServices(p *state.Preview) map[string]bool {
	out := map[string]bool{}
	for _, svc := range p.Services {
		out[svc.ComposeService] = true
	}
	return out
}

// failedServices are the manifest services of cs that crashed (exited
// 1..127) and aren't left over: "exited 1" by container name.
func failedServices(p *state.Preview, cs []dock.Container, left []Leftover) map[string]string {
	out := map[string]string{}
	if p == nil || p.Status != "up" {
		return out
	}
	named := manifestServices(p)
	for _, c := range cs {
		code := dock.ExitCode(c.Status)
		if c.State == "exited" && named[c.Service] && code > 0 && code < 128 &&
			!slices.ContainsFunc(left, func(l Leftover) bool { return l.Container == c.Name }) {
			out[c.Name] = fmt.Sprintf("exited %d", code)
		}
	}
	return out
}

// stoppedState is a container state that runs nothing (and docker rm
// without -f accepts).
func stoppedState(s string) bool { return s == "exited" || s == "created" || s == "dead" }

// lastAt is when the container last did anything: finished, started or
// was made.
func lastAt(t dock.Times) time.Time {
	for _, at := range []time.Time{t.Finished, t.Started} {
		if !at.IsZero() {
			return at
		}
	}
	return t.Created
}

// leftoversOf reads the times of p's stopped containers and picks its
// leftovers.
func leftoversOf(ctx context.Context, p *state.Preview, cs []dock.Container) []Leftover {
	if p == nil || p.Status != "up" {
		return nil
	}
	var names []string
	for _, c := range cs {
		if stoppedState(c.State) {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	times, err := dock.Inspect(ctx, names)
	if err != nil {
		return nil
	}
	return findLeftovers(p, cs, times)
}

// doneJobs are the one-shot jobs of cs that the latest up ran to the end
// (exited 0 and not left over): they read Done, not Stopped.
func doneJobs(cs []dock.Container, left []Leftover) map[string]bool {
	out := map[string]bool{}
	for _, c := range cs {
		if c.Finished() && !slices.ContainsFunc(left, func(l Leftover) bool { return l.Container == c.Name }) {
			out[c.Name] = true
		}
	}
	return out
}

// RemoveLeftovers removes the named containers of preview key with docker
// rm by ID (no -v, no -f: named volumes stay, a running one is refused). Right before,
// it checks again that each is still a leftover; if any isn't, nothing is
// removed.
func (e *Env) RemoveLeftovers(ctx context.Context, key string, names []string) (string, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	if len(names) == 0 {
		return "", fmt.Errorf("%w: name the containers to remove", ErrRefused)
	}
	cs, err := dock.Containers(ctx, p.ComposeProject)
	if err != nil {
		return "", err
	}
	left := leftoversOf(ctx, p, cs)
	id := map[string]string{}
	for _, l := range left {
		id[l.Container] = l.ID
	}
	for _, n := range names {
		if id[n] == "" {
			return "", fmt.Errorf("%w: %s isn't a leftover container of %s (any more)", ErrRefused, n, p.ID)
		}
	}
	// By ID, the one just checked: an up that starts now may make a new
	// container with the same name, and that one stays.
	var done []string
	for _, n := range names {
		if err := dock.RemoveContainer(ctx, id[n]); err != nil {
			if len(done) > 0 {
				return "", fmt.Errorf("removed %s, then: %w", strings.Join(done, ", "), err)
			}
			return "", err
		}
		done = append(done, n)
	}
	if e.Cache != nil {
		e.Cache.Invalidate()
	}
	return fmt.Sprintf("removed %s of %s: %s (named volumes kept)", plural(len(done), "leftover container"), p.ID, strings.Join(done, ", ")), nil
}

// LeftoverLine is the CLI's note: "2 leftover containers: a (exited 1),
// b (not started by the latest up)".
func LeftoverLine(left []Leftover) string {
	var parts []string
	for _, l := range left {
		parts = append(parts, l.Container+" ("+l.Why+")")
	}
	return plural(len(left), "leftover container") + ": " + strings.Join(parts, ", ")
}

// leftoverDetail is Doctor's row: services, not containers, since the
// command beside it names the containers: "2 leftover containers:
// migrate (exited 1), seed (not started by the latest up)".
func leftoverDetail(left []Leftover) string {
	var parts []string
	for _, l := range left {
		parts = append(parts, l.Service+" ("+l.Why+")")
	}
	return plural(len(left), "leftover container") + ": " + strings.Join(parts, ", ")
}

// LeftoverCommand is the command that removes them in a terminal.
func LeftoverCommand(left []Leftover) string {
	names := make([]string, len(left))
	for i, l := range left {
		names[i] = l.Container
	}
	return "docker rm " + strings.Join(names, " ")
}
