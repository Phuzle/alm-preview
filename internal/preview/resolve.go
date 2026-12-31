package preview

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

// ErrBadAddress: what Resolve was given isn't an address.
var ErrBadAddress = errors.New("not an address")

// ResolveQuery is an address to look up, with the headers and cookies the
// request would carry.
type ResolveQuery struct {
	URL     string
	Headers []alm.Match // "X-Preview: b"
	Cookies []alm.Match // "preview=b"
}

// Resolved says where a request goes, step by step: the address, the rule
// that applies (or why none does), the preview, its service and the
// container and host port behind it.
type Resolved struct {
	Host string `json:"host"`
	Path string `json:"path"`
	// Link: alm's proxy has a link for Host. With none, the request goes
	// nowhere, and Why says so.
	Link bool `json:"link"`
	// Rule is the rule that applies: its id when it is one of preview's
	// rules, and what it matches on.
	Rule *ResolvedRule `json:"rule,omitempty"`
	// Skipped are the host's other rules, each with why it doesn't apply.
	Skipped   []ResolvedRule `json:"skipped"`
	Preview   string         `json:"preview,omitempty"`
	State     string         `json:"state,omitempty"`
	Wakes     bool           `json:"wakes,omitempty"` // asleep: a visit wakes it
	Service   string         `json:"service,omitempty"`
	Container string         `json:"container,omitempty"`
	HostPort  string         `json:"host_port,omitempty"` // 127.0.0.1:PORT
	// Source and Target are alm's: docker and container:port, serve, port.
	Source string `json:"source,omitempty"`
	Target string `json:"target,omitempty"`
	// Redirect: an http:// address alm's proxy first sends to https, this
	// address; the rest describes the request after it.
	Redirect string `json:"redirect,omitempty"`
	// Why: when it can't name a preview, the reason in words.
	Why string `json:"why,omitempty"`
}

// ResolvedRule is one rule on the host.
type ResolvedRule struct {
	ID     string     `json:"id,omitempty"` // preview's rule id, or "" for one made outside it
	Path   string     `json:"path,omitempty"`
	Header *alm.Match `json:"header,omitempty"`
	Cookie *alm.Match `json:"cookie,omitempty"`
	Target string     `json:"target"`         // preview ID, or alm's target
	Note   string     `json:"note,omitempty"` // why it was skipped
}

// pickRule is alm's proxyRoute.pick (alm proxy_rules.go, v0.15.1): among
// the rules that match, the longest path wins, then one with a header, then
// one with a cookie, then the lowest condition text. It is only used with alm
// older than 0.16.0; newer alm is asked (`alm proxy match`, see Resolve).
func pickRule(rules []alm.Rule, req *http.Request) int {
	best := -1
	for i, r := range rules {
		if ruleMatches(r, req) && (best == -1 || ruleBefore(r, rules[best]) < 0) {
			best = i
		}
	}
	return best
}

// ruleMatches is alm's proxyCond.matches: a path matches itself and what is
// under it, a header or cookie one of the request's values.
func ruleMatches(r alm.Rule, req *http.Request) bool {
	if r.Path != "" && req.URL.Path != r.Path && !strings.HasPrefix(req.URL.Path, r.Path+"/") {
		return false
	}
	if r.Header != nil && !slices.Contains(req.Header.Values(r.Header.Name), r.Header.Value) {
		return false
	}
	return r.Cookie == nil || slices.ContainsFunc(req.CookiesNamed(r.Cookie.Name), func(k *http.Cookie) bool { return k.Value == r.Cookie.Value })
}

// ruleBefore is alm's proxyCond.before.
func ruleBefore(c, o alm.Rule) int {
	has := func(m *alm.Match) int {
		if m != nil {
			return 1
		}
		return 0
	}
	if d := len(o.Path) - len(c.Path); d != 0 {
		return d
	}
	if d := has(o.Header) - has(c.Header); d != 0 {
		return d
	}
	if d := has(o.Cookie) - has(c.Cookie); d != 0 {
		return d
	}
	return strings.Compare(condText(c), condText(o))
}

// condText is alm's proxyCond.String: path, then header, then cookie.
func condText(r alm.Rule) string {
	parts := []string{}
	if r.Path != "" {
		parts = append(parts, r.Path)
	}
	if r.Header != nil {
		parts = append(parts, "header "+r.Header.Name+": "+r.Header.Value)
	}
	if r.Cookie != nil {
		parts = append(parts, "cookie "+r.Cookie.Name+"="+r.Cookie.Value)
	}
	return strings.Join(parts, " ")
}

// skipNote is whyNot's words for a rule alm skipped, from its reason.
func skipNote(sk alm.SkippedRule) string {
	switch sk.Reason {
	case "path":
		return "only under " + sk.Path
	case "header":
		if sk.Header != nil {
			return "needs the header " + sk.Header.Name + ": " + sk.Header.Value
		}
	case "cookie":
		if sk.Cookie != nil {
			return "needs the cookie " + sk.Cookie.Name + "=" + sk.Cookie.Value
		}
	case "outranked":
		return "another rule comes first (longest path, then header, then cookie)"
	}
	return sk.Why
}

// whyNot says why a rule doesn't take req: what it needs, or what won.
func whyNot(r alm.Rule, req *http.Request, won bool) string {
	switch {
	case r.Path != "" && req.URL.Path != r.Path && !strings.HasPrefix(req.URL.Path, r.Path+"/"):
		return "only under " + r.Path
	case r.Header != nil && !slices.Contains(req.Header.Values(r.Header.Name), r.Header.Value):
		return "needs the header " + r.Header.Name + ": " + r.Header.Value
	case r.Cookie != nil && !slices.ContainsFunc(req.CookiesNamed(r.Cookie.Name), func(k *http.Cookie) bool { return k.Value == r.Cookie.Value }):
		return "needs the cookie " + r.Cookie.Name + "=" + r.Cookie.Value
	case won:
		return "another rule comes first (longest path, then header, then cookie)"
	}
	return ""
}

// request builds the request alm would see for q.
func (q ResolveQuery) request() (*http.Request, error) {
	raw := strings.TrimSpace(q.URL)
	if raw == "" {
		return nil, fmt.Errorf("an address is required: %w", ErrBadAddress)
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("%q: %w", q.URL, ErrBadAddress)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	req := &http.Request{Method: http.MethodGet, URL: u, Host: u.Host, Header: http.Header{}}
	for _, h := range q.Headers {
		req.Header.Add(h.Name, h.Value)
	}
	for _, c := range q.Cookies {
		req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
	}
	return req, nil
}

// sameRule tells whether preview's rule r is alm's rule a.
func sameRule(r state.Rule, host string, a alm.Rule) bool {
	eq := func(x, y *alm.Match) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return r.Host == host && r.Path == a.Path && eq(r.Header, a.Header) && eq(r.Cookie, a.Cookie)
}

// Resolve says where a request to q goes, from alm's links and rules as
// they are now and preview's state.
func (e *Env) Resolve(ctx context.Context, q ResolveQuery) (*Resolved, error) {
	req, err := q.request()
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(req.URL.Hostname())
	out := &Resolved{Host: host, Path: req.URL.Path, Skipped: []ResolvedRule{}}
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	var (
		route alm.Route
		ok    bool
		best  = -1
		notes []string // per rule: why it doesn't apply
	)
	if alm.CanMatch(ctx) {
		// alm 0.16.0+: the proxy's own matching says which rule wins.
		m, merr := alm.ProxyMatch(ctx, req.URL.String(), q.Headers, q.Cookies)
		if merr != nil {
			return nil, fmt.Errorf("asking alm's proxy: %w", merr)
		}
		out.Redirect = m.Redirect
		if m.Link != nil {
			ok = true
			route = *m.Link
			route.Rules = nil
			if m.Rule != nil {
				best = 0
				route.Rules = append(route.Rules, *m.Rule)
				notes = append(notes, "")
			}
			for _, sk := range m.Skipped {
				route.Rules = append(route.Rules, sk.Rule)
				notes = append(notes, skipNote(sk))
			}
		}
	} else {
		routes, rerr := e.almRoutes(ctx)
		if rerr != nil {
			return nil, fmt.Errorf("asking alm's proxy: %w", rerr)
		}
		route, ok = routes[host]
		if ok {
			best = pickRule(route.Rules, req)
			for i, a := range route.Rules {
				n := ""
				if i != best {
					n = whyNot(a, req, best >= 0)
				}
				notes = append(notes, n)
			}
		}
	}
	ours := map[int]state.Rule{} // rule index → preview's rule
	if !ok {
		out.Why = "alm's proxy has no link for " + host
		if p, _ := hostOwner(st, host); p != nil {
			out.Why += fmt.Sprintf(" (%s is %s's address; it isn't linked while %s)", host, p.ID, orWord(p.Status, "down"))
		}
		return out, nil
	}
	out.Link = true
	out.Source, out.Target = route.Source, route.Target
	for i, a := range route.Rules {
		for _, pr := range st.Projects {
			for _, r := range pr.Rules {
				if sameRule(r, host, a) {
					ours[i] = r
				}
			}
		}
	}
	view := func(i int, note string) ResolvedRule {
		a := route.Rules[i]
		rr := ResolvedRule{Path: a.Path, Header: a.Header, Cookie: a.Cookie, Target: a.Target, Note: note}
		if r, ok := ours[i]; ok {
			rr.ID, rr.Target = r.ID, r.Target
		}
		return rr
	}
	for i := range route.Rules {
		if i != best {
			out.Skipped = append(out.Skipped, view(i, notes[i]))
		}
	}

	var p *state.Preview
	service := ""
	if best >= 0 {
		rr := view(best, "")
		out.Rule = &rr
		out.Source, out.Target = route.Rules[best].Source, route.Rules[best].Target
		r, ok := ours[best]
		if !ok {
			out.Why = "a rule made outside alm-preview: it goes to " + out.Source + " " + out.Target
			return out, nil
		}
		p, service = st.Previews[r.Target], r.TargetService
		if p == nil {
			out.Why = "its rule leads to " + r.Target + ", which no longer exists"
			return out, nil
		}
	} else {
		p, service = hostOwner(st, host)
		if p == nil {
			out.Why = "a link made outside alm-preview: it goes to " + out.Source + " " + out.Target
			return out, nil
		}
	}
	out.Preview, out.Service = p.ID, service
	out.Wakes = p.Status == Sleeping
	cs, derr := e.containersOf(ctx, p.ComposeProject)
	if derr != nil {
		out.State = NotKnown
		return out, nil
	}
	out.State = stateWord(p, cs)
	if s, ok := p.Services[service]; ok {
		if c, ok := dock.ByService(cs)[s.ComposeService]; ok {
			out.Container = c.Name
			if c.State == "running" && s.ContainerPort > 0 {
				out.HostPort = e.hostPort(ctx, c, s.ContainerPort)
			}
		}
	}
	return out, nil
}

// hostOwner finds the preview and service whose address host is: its own
// services first, then a project's fixed address (the current preview's
// public service).
func hostOwner(st *state.State, host string) (*state.Preview, string) {
	for _, p := range st.Sorted("") {
		for _, n := range p.ServiceNames() {
			if _, shared := p.Shares[n]; !shared && strings.EqualFold(p.Services[n].Host, host) {
				return p, n
			}
		}
	}
	for _, pr := range st.Projects {
		if pr.Current != "" && strings.EqualFold(pr.CurrentLink, host) {
			if p := st.Previews[pr.Current]; p != nil {
				return p, p.PublicService()
			}
		}
	}
	return nil, ""
}

func orWord(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
