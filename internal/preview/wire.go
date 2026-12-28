package preview

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
)

// splitTarget reads ID[.SERVICE], with def as the service when none is given.
func splitTarget(s, def string) (id, svc string, err error) {
	id, svc, _ = strings.Cut(s, ".")
	if _, _, ok := naming.SplitID(id); !ok {
		return "", "", fmt.Errorf("%q isn't PROJECT/SLUG[.SERVICE]", s)
	}
	if svc == "" {
		svc = def
	}
	return id, svc, nil
}

// wireAddress is the address a wired upstream gets: the target service on
// the shared network.
func wireAddress(st *state.State, target string) (string, error) {
	id, svc, err := splitTarget(target, "")
	if err != nil {
		return "", err
	}
	t := st.Previews[id]
	if t == nil {
		return "", fmt.Errorf("%s is gone", id)
	}
	s, ok := t.Services[svc]
	if !ok {
		return "", fmt.Errorf("%s has no service %s", id, svc)
	}
	alias := t.Joined[s.ComposeService]
	if alias == "" {
		return "", fmt.Errorf("%s's %s isn't on the shared network; wire it again", id, svc)
	}
	return fmt.Sprintf("http://%s:%d", alias, s.ContainerPort), nil
}

// WireResult is what `pv wire` did.
type WireResult struct {
	ID       string            `json:"id"`
	Service  string            `json:"service"`
	Wires    map[string]string `json:"wires"` // upstream → TARGET.SERVICE, or "" for its own
	Env      map[string]string `json:"env"`   // what the service now gets
	Warnings []string          `json:"warnings,omitempty"`
}

// Wire points a service's upstreams at other previews' services and
// recreates only that service. An empty target goes back to its own.
func (e *Env) Wire(ctx context.Context, key, service string, to map[string]string) (*WireResult, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return nil, err
	}
	if p.Status == "down" {
		return nil, fmt.Errorf("%s is down: `alm pv up` it first", p.ID)
	}
	m, err := manifest.Find(p.Dir, e.Home)
	if err != nil {
		return nil, err
	}
	ms := m.Services[service]
	if ms == nil {
		return nil, fmt.Errorf("%s has no service %s (it has %s)", p.ID, service, strings.Join(m.ServiceNames(), ", "))
	}
	if len(ms.Upstreams) == 0 {
		return nil, fmt.Errorf("services.%s has no upstreams in the manifest (e.g. upstreams: {api: API_UPSTREAM})", service)
	}
	if len(to) == 0 {
		return nil, fmt.Errorf("say which upstream goes where, e.g. --%s PROJECT/SLUG", firstKey(ms.Upstreams))
	}
	type join struct{ container, alias, preview, composeSvc string }
	var joins []join
	wires := map[string]string{}
	for _, up := range sortedKeys(to) {
		if _, ok := ms.Upstreams[up]; !ok {
			return nil, fmt.Errorf("services.%s has no upstream %s (it has %s)", service, up, strings.Join(sortedKeys(ms.Upstreams), ", "))
		}
		if to[up] == "" || to[up] == "-" {
			wires[up] = ""
			continue
		}
		id, svc, err := splitTarget(to[up], up)
		if err != nil {
			return nil, err
		}
		t := st.Previews[id]
		if t == nil {
			return nil, fmt.Errorf("no preview %s (see `alm pv ls`)", id)
		}
		if id == p.ID {
			return nil, fmt.Errorf("%s is the preview being wired: give another, or - for its own", id)
		}
		ts, ok := t.Services[svc]
		if !ok {
			return nil, fmt.Errorf("%s has no service %s (it has %s); give TARGET.SERVICE", id, svc, strings.Join(t.ServiceNames(), ", "))
		}
		if _, shared := t.Shares[svc]; shared {
			return nil, fmt.Errorf("%s's %s is itself shared from %s: wire to that one", id, svc, t.Shares[svc].Provider)
		}
		if ts.Container == "" || t.Status == "down" {
			return nil, fmt.Errorf("%s isn't up", id)
		}
		alias := t.Joined[ts.ComposeService]
		if alias == "" {
			alias = naming.Alias(t.Project, t.Slug, svc)
		}
		joins = append(joins, join{ts.Container, alias, id, ts.ComposeService})
		wires[up] = id + "." + svc
	}
	if len(joins) > 0 {
		if err := e.ensureNetwork(ctx); err != nil {
			return nil, err
		}
	}
	// The target joins the network now, without a restart; its next `up`
	// keeps it there through the override.
	for _, j := range joins {
		if err := dock.ConnectNetwork(ctx, naming.SharedNetwork, j.container, j.alias); err != nil {
			return nil, err
		}
	}
	err = e.store().Update(func(st *state.State) error {
		for _, j := range joins {
			if t := st.Previews[j.preview]; t != nil {
				if t.Joined == nil {
					t.Joined = map[string]string{}
				}
				t.Joined[j.composeSvc] = j.alias
			}
		}
		q := st.Previews[p.ID]
		if q == nil {
			return state.ErrUnknown
		}
		if q.Wires == nil {
			q.Wires = map[string]map[string]string{}
		}
		if q.Wires[service] == nil {
			q.Wires[service] = map[string]string{}
		}
		for up, t := range wires {
			if t == "" {
				delete(q.Wires[service], up)
			} else {
				q.Wires[service][up] = t
			}
		}
		if len(q.Wires[service]) == 0 {
			delete(q.Wires, service)
		}
		if len(q.Wires) == 0 {
			q.Wires = nil
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	up, err := e.Up(ctx, p.Dir, UpOptions{Name: p.Slug, NoBuild: true, Only: []string{ms.Container(service)}})
	if err != nil {
		return nil, err
	}
	res := &WireResult{ID: p.ID, Service: service, Wires: wires, Env: map[string]string{}, Warnings: up.Warnings}
	st, _ = e.store().Load()
	plan, err := e.MakePlan(p.Dir, UpOptions{Name: p.Slug})
	if err == nil {
		for _, v := range ms.Upstreams {
			if val, ok := plan.Env[v]; ok {
				res.Env[v] = val
			}
		}
	}
	e.dropNetwork(ctx)
	return res, nil
}

func firstKey(m map[string]string) string {
	k := sortedKeys(m)
	if len(k) == 0 {
		return "api"
	}
	return k[0]
}

// RouteOptions are `pv route`'s flags.
type RouteOptions struct {
	On      string // preview whose hostname gets the rule
	Service string // that preview's service (default its public one)
	Current bool   // the project's fixed address instead
	Path    string
	Header  string // "NAME: VALUE"
	Cookie  string // "NAME=VALUE"
	To      string // TARGET-ID[.SERVICE]
}

// RouteResult is what `pv route` did.
type RouteResult struct {
	Rule     state.Rule `json:"rule"`
	Replaced bool       `json:"replaced,omitempty"`
	Warnings []string   `json:"warnings,omitempty"`
}

// Route adds (or replaces) a header, cookie or path rule in the project's
// group: live, through alm's proxy, with no restart.
func (e *Env) Route(ctx context.Context, o RouteOptions) (*RouteResult, error) {
	p, st, err := e.Lookup(o.On)
	if err != nil {
		return nil, err
	}
	r := state.Rule{Path: o.Path, Added: time.Now().UTC().Truncate(time.Second)}
	if o.Path != "" && !strings.HasPrefix(o.Path, "/") {
		return nil, fmt.Errorf("--path %q must start with /", o.Path)
	}
	if o.Header != "" {
		n, v, ok := strings.Cut(o.Header, ":")
		if !ok || strings.TrimSpace(n) == "" || strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("--header %q: give 'NAME: VALUE'", o.Header)
		}
		r.Header = &alm.Match{Name: strings.TrimSpace(n), Value: strings.TrimSpace(v)}
	}
	if o.Cookie != "" {
		n, v, ok := strings.Cut(o.Cookie, "=")
		if !ok || n == "" || v == "" {
			return nil, fmt.Errorf("--cookie %q: give NAME=VALUE", o.Cookie)
		}
		r.Cookie = &alm.Match{Name: n, Value: v}
	}
	if r.Path == "" && r.Header == nil && r.Cookie == nil {
		return nil, errors.New("a rule needs --path, --header or --cookie (or several)")
	}
	if o.Current {
		pr := st.Projects[p.Project]
		if pr == nil || pr.Current == "" {
			return nil, fmt.Errorf("%s has no current preview: `alm pv use ID` first", p.Project)
		}
		r.Host, r.HostOf = naming.CurrentHost(p.Project), "current"
	} else {
		svc := o.Service
		if svc == "" {
			if svc = p.PublicService(); svc == "" {
				return nil, fmt.Errorf("%s has no public service: give --service", p.ID)
			}
		}
		s, ok := p.Services[svc]
		if !ok {
			return nil, fmt.Errorf("%s has no service %s", p.ID, svc)
		}
		if _, shared := p.Shares[svc]; shared {
			return nil, fmt.Errorf("%s's %s is shared from another preview; route on that one", p.ID, svc)
		}
		r.Host, r.HostOf = s.Host, p.ID
		o.Service = svc
	}
	if o.To == "" {
		return nil, errors.New("--to PROJECT/SLUG[.SERVICE] is required")
	}
	def := o.Service
	if o.Current {
		def = ""
	}
	tid, tsvc, err := splitTarget(o.To, def)
	if err != nil {
		return nil, err
	}
	t := st.Previews[tid]
	if t == nil {
		return nil, fmt.Errorf("no preview %s (see `alm pv ls`)", tid)
	}
	if tsvc == "" {
		tsvc = t.PublicService()
	}
	ts, ok := t.Services[tsvc]
	if !ok {
		return nil, fmt.Errorf("%s has no service %q (it has %s)", tid, tsvc, strings.Join(t.ServiceNames(), ", "))
	}
	if _, shared := t.Shares[tsvc]; shared {
		return nil, fmt.Errorf("%s's %s is shared from %s: route to that one", tid, tsvc, t.Shares[tsvc].Provider)
	}
	if ts.Container == "" || t.Status == "down" {
		return nil, fmt.Errorf("%s isn't up", tid)
	}
	r.Target, r.TargetService = tid, tsvc
	r.ID = newRuleID()

	key := ruleKey(r)
	res := &RouteResult{}
	var prev []state.Rule
	err = e.store().Update(func(st *state.State) error {
		pr := st.Proj(p.Project)
		prev = append([]state.Rule(nil), pr.Rules...)
		kept := pr.Rules[:0]
		for _, x := range pr.Rules {
			if ruleKey(x) == key {
				res.Replaced = true
				r.ID = x.ID
				continue
			}
			kept = append(kept, x)
		}
		pr.Rules = append(kept, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	warn, err := e.applyProject(ctx, p.Project)
	if err != nil {
		_ = e.store().Update(func(st *state.State) error {
			st.Proj(p.Project).Rules = prev
			return nil
		})
		return nil, err
	}
	res.Rule, res.Warnings = r, warn
	return res, nil
}

// RouteRemove removes rules by ID, or every rule on a preview's hostnames
// or pointing at it when key is a preview.
func (e *Env) RouteRemove(ctx context.Context, project string, ids []string) ([]state.Rule, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	var removed []state.Rule
	touched := map[string]bool{}
	for name, pr := range st.Projects {
		if project != "" && name != project {
			continue
		}
		for _, r := range pr.Rules {
			for _, id := range ids {
				if r.ID == id || r.HostOf == id || r.Target == id {
					removed = append(removed, r)
					touched[name] = true
					break
				}
			}
		}
	}
	if len(removed) == 0 {
		return nil, fmt.Errorf("no rule matches %s (see `alm pv route ls`)", strings.Join(ids, ", "))
	}
	gone := map[string]bool{}
	for _, r := range removed {
		gone[r.ID] = true
	}
	err = e.store().Update(func(st *state.State) error {
		for name := range touched {
			if pr := st.Projects[name]; pr != nil {
				kept := pr.Rules[:0]
				for _, r := range pr.Rules {
					if !gone[r.ID] {
						kept = append(kept, r)
					}
				}
				pr.Rules = kept
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for name := range touched {
		if _, err := e.applyProject(ctx, name); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// RuleRow is one rule in `pv route ls`.
type RuleRow struct {
	state.Rule
	Project string `json:"project"`
	Live    bool   `json:"live"`              // alm has it right now
	Waiting string `json:"waiting,omitempty"` // why it isn't applied
}

// RouteList lists rules, and whether alm has each.
func (e *Env) RouteList(ctx context.Context, project string) ([]RuleRow, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	rows := []RuleRow{}
	names := sortedKeys(st.Projects)
	for _, name := range names {
		if project != "" && name != project {
			continue
		}
		pr := st.Projects[name]
		if len(pr.Rules) == 0 {
			continue
		}
		have := map[string]bool{}
		if pr.Group != "" {
			if rs, err := e.almGroup(ctx, pr.Group); err == nil {
				for _, en := range alm.Entries(pr.Group, rs) {
					have[en.Key()+" → "+en.Target] = true
				}
			}
		}
		_, warn := ProjectEntries(st, name, 0)
		for _, r := range pr.Rules {
			row := RuleRow{Rule: r, Project: name}
			if t := st.Previews[r.Target]; t != nil {
				row.Live = have[ruleKey(r)+" → "+fmt.Sprintf("%s:%d", t.Services[r.TargetService].Container, t.Services[r.TargetService].ContainerPort)]
			}
			if t := st.Previews[r.Target]; t != nil && t.Status == Sleeping {
				row.Waiting = r.Target + " is asleep; a matching request wakes it"
			}
			for _, w := range warn {
				if strings.HasPrefix(w, "rule "+r.ID+" ") {
					row.Waiting = strings.TrimPrefix(w, "rule "+r.ID+" waits: ")
				}
			}
			rows = append(rows, row)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Project < rows[j].Project })
	return rows, nil
}

// ruleKey identifies a rule by where it matches, like alm does.
func ruleKey(r state.Rule) string {
	return alm.Entry{Host: r.Host, Path: r.Path, Header: r.Header, Cookie: r.Cookie}.Key()
}

func newRuleID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "r" + hex.EncodeToString(b)
}
