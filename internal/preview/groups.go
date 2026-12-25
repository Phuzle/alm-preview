package preview

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
)

// Every preview's links live in one alm proxy group, pv-PROJECT-SLUG, and a
// project's fixed address and route rules in another, pv-PROJECT-current
// (alm 0.11.0). A whole group changes in one `alm proxy apply`, so a failure
// halfway never leaves some links behind, and `pv use` is one step.

// previewEntries are the links of p's group: each service it runs itself
// (a shared service is the provider's link, not p's). A sleeping preview's
// links go to preview's own API on port wake, which wakes it (M4); with no
// API (wake 0) they stay on the stopped containers.
func previewEntries(p *state.Preview, wake int) ([]alm.Entry, error) {
	var out []alm.Entry
	for _, n := range p.ServiceNames() {
		if _, shared := p.Shares[n]; shared {
			continue
		}
		s := p.Services[n]
		if s.Container == "" {
			return nil, fmt.Errorf("%s: no container known for %s", p.ID, n)
		}
		out = append(out, entryFor(p, alm.DockerEntry(s.Host, s.Container, s.ContainerPort), wake))
	}
	return out, nil
}

// Sleeping is the status of a preview stopped by `pv sleep` (or for being
// idle) whose hostnames wake it.
const Sleeping = "sleeping"

// entryFor sends e to the waking API instead when target p sleeps.
func entryFor(p *state.Preview, e alm.Entry, wake int) alm.Entry {
	if p != nil && p.Status == Sleeping && wake > 0 {
		e.Source, e.Target = "port", strconv.Itoa(wake)
	}
	return e
}

// ProjectEntries are the entries of a project's group: the fixed address
// pointing at the current preview, and every route rule whose hostname and
// target are still there. Rules that can't apply now are returned as
// warnings and kept in state.
// Entries to a sleeping preview go to the waking API on port wake.
func ProjectEntries(st *state.State, project string, wake int) ([]alm.Entry, []string) {
	pr := st.Projects[project]
	if pr == nil {
		return nil, nil
	}
	var out []alm.Entry
	var warn []string
	linked := map[string]bool{} // hostnames whose link exists, as far as state knows
	for _, p := range st.Previews {
		if p.Status == "down" {
			continue
		}
		for _, n := range p.ServiceNames() {
			if _, shared := p.Shares[n]; !shared && p.Services[n].Container != "" {
				linked[p.Services[n].Host] = true
			}
		}
	}
	if cur := st.Previews[pr.Current]; cur != nil && cur.Status != "down" {
		if pub := cur.PublicService(); pub != "" && cur.Services[pub].Container != "" {
			s := cur.Services[pub]
			host := pr.CurrentLink
			if host == "" {
				host = naming.CurrentHost(project)
			}
			out = append(out, entryFor(cur, alm.DockerEntry(host, s.Container, s.ContainerPort), wake))
			linked[host] = true
		}
	}
	for _, r := range pr.Rules {
		t := st.Previews[r.Target]
		if t == nil || t.Status == "down" {
			warn = append(warn, fmt.Sprintf("rule %s waits: %s isn't up", r.ID, r.Target))
			continue
		}
		ts, ok := t.Services[r.TargetService]
		if !ok || ts.Container == "" {
			warn = append(warn, fmt.Sprintf("rule %s waits: %s has no %s container", r.ID, r.Target, r.TargetService))
			continue
		}
		if !linked[r.Host] {
			warn = append(warn, fmt.Sprintf("rule %s waits: %s isn't linked", r.ID, r.Host))
			continue
		}
		e := alm.DockerEntry(r.Host, ts.Container, ts.ContainerPort)
		e.Path, e.Header, e.Cookie = r.Path, r.Header, r.Cookie
		out = append(out, entryFor(t, e, wake))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].IsLink() && !out[j].IsLink() })
	return out, warn
}

// takeover lists the hostnames among entries that alm has outside any group
// and that state says preview created (links made by M1, before groups).
// Only those may be passed to --take; anything else in another group or
// made by hand is refused by alm, as it should be.
func takeover(routes map[string]alm.Route, st *state.State, entries []alm.Entry, owner string) []string {
	var take []string
	for _, e := range entries {
		if !e.IsLink() {
			continue
		}
		r, ok := routes[e.Host]
		if ok && r.Group == "" && st.HostOwner(e.Host) == owner && !slices.Contains(take, e.Host) {
			take = append(take, e.Host)
		}
	}
	return take
}

// applyPreview makes p's group its links, taking over its own pre-group links
// once, and records the group and links in state.
func (e *Env) applyPreview(ctx context.Context, id string) error {
	st, err := e.store().Load()
	if err != nil {
		return err
	}
	p, err := st.Get(id)
	if err != nil {
		return err
	}
	entries, err := previewEntries(p, e.wakePort())
	if err != nil {
		return err
	}
	routes, err := alm.Routes(ctx)
	if err != nil {
		return err
	}
	group := naming.Group(p.Project, p.Slug)
	var take []string
	if p.Group == "" {
		take = takeover(routes, st, entries, p.ID)
	}
	if err := alm.Apply(ctx, group, entries, take); err != nil {
		return err
	}
	return e.store().Update(func(st *state.State) error {
		q := st.Previews[id]
		if q == nil {
			return nil
		}
		q.Group = group
		q.Links = nil
		for _, en := range entries {
			q.AddLink(en.Host)
		}
		return nil
	})
}

// applyProject makes the project's group its fixed address and rules. With
// nothing left it removes the group. It returns warnings about rules that
// wait for a preview.
func (e *Env) applyProject(ctx context.Context, project string) ([]string, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	pr := st.Projects[project]
	if pr == nil {
		return nil, nil
	}
	entries, warn := ProjectEntries(st, project, e.wakePort())
	group := naming.ProjectGroup(project)
	if len(entries) == 0 {
		if pr.Group != "" {
			if err := alm.RemoveGroup(ctx, group); err != nil {
				return warn, err
			}
		}
	} else {
		var take []string
		if pr.Group == "" {
			routes, err := alm.Routes(ctx)
			if err != nil {
				return warn, err
			}
			take = takeover(routes, st, entries, project+" (current)")
		}
		if err := alm.Apply(ctx, group, entries, take); err != nil {
			return warn, err
		}
	}
	return warn, e.store().Update(func(st *state.State) error {
		pr := st.Projects[project]
		if pr == nil {
			return nil
		}
		if len(entries) == 0 {
			pr.Group = ""
		} else {
			pr.Group = group
		}
		if pr.Current != "" && pr.CurrentLink == "" {
			pr.CurrentLink = naming.CurrentHost(project)
		}
		if pr.Current == "" && len(pr.Rules) == 0 {
			delete(st.Projects, project)
		}
		return nil
	})
}

// GroupCheck compares what state expects in a group with what alm has.
type GroupCheck struct {
	Group   string   `json:"group"`
	Missing []string `json:"missing,omitempty"` // expected entries alm doesn't have
	Extra   []string `json:"extra,omitempty"`   // entries alm has that state doesn't expect
}

// CompareEntries says which of want are missing from have, and which of have
// are unexpected, by where they match and where they go.
func CompareEntries(group string, want, have []alm.Entry) GroupCheck {
	c := GroupCheck{Group: group}
	key := func(e alm.Entry) string { return e.Key() + " → " + e.Source + ":" + e.Target }
	hv := map[string]bool{}
	for _, e := range have {
		hv[key(e)] = true
	}
	wv := map[string]bool{}
	for _, e := range want {
		wv[key(e)] = true
		if !hv[key(e)] {
			c.Missing = append(c.Missing, key(e))
		}
	}
	for _, e := range have {
		if !wv[key(e)] {
			c.Extra = append(c.Extra, key(e))
		}
	}
	return c
}
