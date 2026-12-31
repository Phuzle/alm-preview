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
// needs: it failed, or the latest up didn't start it. Removing it (docker
// rm, never its volumes) loses nothing; if its service is still in the
// compose files, the next up makes it again.
type Leftover struct {
	Container string `json:"container"`
	Service   string `json:"service"`
	// Why in a few words: "exited 1", "not started by the latest up".
	Why string `json:"why"`
}

// upSlack allows for Docker's clock (a VM's) running behind this Mac's.
const upSlack = time.Minute

// findLeftovers picks p's leftovers from its containers cs, with times
// from docker inspect for those that aren't running. Only a preview that is
// up has any: a stopped or sleeping one's containers are stopped on
// purpose. A leftover is a container that isn't running and either exited
// with an error (not a stop's signal), or finished (or was made) before the
// latest up began. A one-shot job the latest up ran, exited 0, is done, not
// left over.
func findLeftovers(p *state.Preview, cs []dock.Container, times map[string]dock.Times) []Leftover {
	if p == nil || p.Status != "up" {
		return nil
	}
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
		case c.State == "exited" && t.Exit > 0 && t.Exit < 128:
			why = fmt.Sprintf("exited %d", t.Exit)
		case !p.UpAt.IsZero() && lastAt(t).Before(p.UpAt.Add(-upSlack)):
			why = "not started by the latest up"
		}
		if why != "" {
			out = append(out, Leftover{Container: c.Name, Service: c.Service, Why: why})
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
// rm (no -v, no -f: volumes stay, a running one is refused). Right before,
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
	is := map[string]bool{}
	for _, l := range left {
		is[l.Container] = true
	}
	for _, n := range names {
		if !is[n] {
			return "", fmt.Errorf("%w: %s isn't a leftover container of %s (any more)", ErrRefused, n, p.ID)
		}
	}
	var done []string
	for _, n := range names {
		if err := dock.RemoveContainer(ctx, n); err != nil {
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
	return fmt.Sprintf("removed %s of %s: %s (volumes kept)", plural(len(done), "leftover container"), p.ID, strings.Join(done, ", ")), nil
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
