package preview

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/trust"
)

// DoctorReport is the Doctor page: this Mac's checks, and what needs a
// look across every preview, grouped by cause.
type DoctorReport struct {
	Machine  []Check   `json:"machine"`
	Findings []Finding `json:"findings"`
	Checked  time.Time `json:"checked"`
}

// Finding is one cause of trouble and the previews it touches.
type Finding struct {
	Cause   string `json:"cause"` // hook-failed, port-taken, up-failed, folder-gone, orphan-data, untrusted, leftovers
	Title   string `json:"title"`
	Status  string `json:"status"` // warn or fail
	Why     string `json:"why"`
	Fix     string `json:"fix"`
	Command string `json:"command,omitempty"` // the command that fixes it, run in a terminal
	// Action is what the dashboard can do about it with what the API
	// already has: start (each preview), remove (each preview's remove
	// page), data (the Data page), leftovers (remove each preview's
	// leftover containers), trust (approve each preview's manifest, after
	// its diff), gc (remove them all, after the list; each row also has
	// its remove page).
	Action   string  `json:"action,omitempty"`
	Previews []Touch `json:"previews"`
}

// Touch is a preview a finding touches.
type Touch struct {
	ID      string `json:"id"`
	Detail  string `json:"detail"`            // one line: what's wrong with this one
	Link    string `json:"link,omitempty"`    // a dashboard path to look at
	Command string `json:"command,omitempty"` // its own command, when it differs per preview
	Gone    bool   `json:"gone,omitempty"`    // not a preview any more: nothing to link to
	// Owner and Reruns: on a "hook-failed" row, the preview that keeps the
	// runs and the IDs of those that can run again from the dashboard.
	Owner  string   `json:"owner,omitempty"`
	Reruns []string `json:"reruns,omitempty"`
	// Leftovers are the containers a "leftovers" row removes.
	Leftovers []Leftover `json:"leftovers,omitempty"`
}

// DoctorReport is the Doctor page's report. With a cache it is computed
// in the background (Cache.doctor); fresh waits for a new one.
func (e *Env) DoctorReport(ctx context.Context, fresh bool) (*DoctorReport, error) {
	if e.Cache == nil {
		return e.buildReport(ctx)
	}
	return e.Cache.doctor(ctx, fresh, e.buildReport)
}

func (e *Env) buildReport(ctx context.Context) (*DoctorReport, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	vols, at := e.volumeList(ctx)
	stores := buildStores(st, vols, at, func(*state.Preview) string { return "" })
	trusted := func(p *state.Preview) (ok, known bool) {
		m, err := manifestOf(p)
		if err != nil {
			return false, false
		}
		ok, _ = trust.IsTrusted(e.Home, m.TrustHash())
		return ok, true
	}
	var machine []Check
	for _, c := range MachineChecks(ctx) {
		if c.Name == "alm" && c.Status == "ok" {
			continue // its path says nothing the proxy's line doesn't
		}
		machine = append(machine, c)
	}
	return &DoctorReport{
		Machine:  machine,
		Findings: buildFindings(st, stores.Stores, GCReason, trusted, e.allLeftovers(ctx, st)),
		Checked:  time.Now(),
	}, nil
}

var portTaken = regexp.MustCompile(`(?i)port is already allocated|address already in use`)

// allLeftovers is each up preview's leftover containers, from one docker
// ps (the cache's) and a docker inspect per preview with stopped ones.
func (e *Env) allLeftovers(ctx context.Context, st *state.State) map[string][]Leftover {
	var all map[string][]dock.Container
	var err error
	if e.Cache != nil {
		all, err = e.Cache.containers(ctx, false)
	} else {
		all, err = dock.All(ctx)
	}
	if err != nil {
		return nil
	}
	out := map[string][]Leftover{}
	for _, p := range st.Sorted("") {
		if l := leftoversOf(ctx, p, all[p.ComposeProject]); len(l) > 0 {
			out[p.ID] = l
		}
	}
	return out
}

func buildFindings(st *state.State, stores []Store, gone func(*state.Preview) string, trusted func(*state.Preview) (bool, bool), leftovers map[string][]Leftover) []Finding {
	f := map[string]*Finding{}
	touch := func(cause string, t Touch) {
		x := f[cause]
		if x == nil {
			x = newFinding(cause)
			f[cause] = x
		}
		for _, have := range x.Previews {
			if have.ID == t.ID && have.Detail == t.Detail {
				return
			}
		}
		x.Previews = append(x.Previews, t)
	}
	for _, p := range st.Sorted("") {
		down := p.Status == "down"
		if why := gone(p); why != "" {
			touch("folder-gone", Touch{ID: p.ID, Detail: why})
			continue // nothing else about it matters until it's cleaned up
		}
		if down {
			continue
		}
		// One row per consumer and hook: a consumer whose attach failed for
		// six services is named once, with the six.
		type fails struct {
			who  string
			runs []state.HookRun
		}
		var groups []*fails
		byKey := map[string]*fails{}
		for _, r := range lastRuns(p.HookRuns) {
			if r.Exit == 0 {
				continue
			}
			who := p.ID
			if r.For != "" {
				who = r.For
			}
			k := who + "\x00" + r.Hook
			if byKey[k] == nil {
				byKey[k] = &fails{who: who}
				groups = append(groups, byKey[k])
			}
			byKey[k].runs = append(byKey[k].runs, r)
		}
		for _, g := range groups {
			var again []string
			for _, r := range g.runs {
				if rerunnable(st, p, r) == "" {
					again = append(again, r.ID)
				}
			}
			touch("hook-failed", Touch{ID: g.who, Detail: runsLine(p.ID, g.runs), Link: runLink(p.ID, g.runs[0].ID), Gone: st.Previews[g.who] == nil, Owner: p.ID, Reruns: again})
		}
		if p.Status == "failed" {
			line := firstLine(p.Error)
			if m := portTaken.FindString(p.Error); m != "" {
				touch("port-taken", Touch{ID: p.ID, Detail: lineWith(p.Error, m), Link: "/p/" + p.ID + "/logs"})
			} else {
				if line == "" {
					line = "its last up failed"
				}
				touch("up-failed", Touch{ID: p.ID, Detail: line, Link: "/p/" + p.ID + "/logs"})
			}
		}
		if l := leftovers[p.ID]; len(l) > 0 {
			touch("leftovers", Touch{ID: p.ID, Detail: leftoverDetail(l), Link: "/p/" + p.ID, Command: LeftoverCommand(l), Leftovers: l})
		}
		if ok, known := trusted(p); known && !ok {
			touch("untrusted", Touch{ID: p.ID, Detail: "its manifest changed since it was approved", Command: "alm pv trust " + p.Dir})
		}
	}
	type left struct {
		vols int
		size int64
	}
	orphans := map[string]*left{}
	for _, s := range stores {
		if s.Owner != "" {
			continue
		}
		l := orphans[s.OwnerGone]
		if l == nil {
			l = &left{}
			orphans[s.OwnerGone] = l
		}
		l.vols++
		if s.Size != nil {
			l.size += *s.Size
		}
	}
	for _, from := range sortedKeys(orphans) {
		l := orphans[from]
		d := plural(l.vols, "volume")
		if l.size > 0 {
			d += " · " + humanSize(l.size)
		}
		id := from
		if id == "" {
			id = "an unknown preview"
		}
		touch("orphan-data", Touch{ID: id, Detail: d, Link: "/data?q=" + url.QueryEscape(from), Gone: true})
	}
	out := make([]Finding, 0, len(f))
	for _, x := range f {
		out = append(out, *x)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Status != out[j].Status {
			return out[i].Status == "fail"
		}
		return out[i].Cause < out[j].Cause
	})
	return out
}

// newFinding is a cause's words and fix.
func newFinding(cause string) *Finding {
	switch cause {
	case "hook-failed":
		return &Finding{Cause: cause, Title: "A hook failed", Status: "fail",
			Why: "A manifest hook failed on its last run, so what it sets up (a database, a redirect URI) may be missing.",
			Fix: "Fix the hook's cause, then run it again", Command: "alm pv up", Action: "rerun"}
	case "port-taken":
		return &Finding{Cause: cause, Title: "Port already in use", Status: "fail",
			Why: "Its last up couldn't bind a host port that something else holds.",
			Fix: "Free the port, or give the service a port_env so Docker picks one", Action: "start"}
	case "up-failed":
		return &Finding{Cause: cause, Title: "Up failed", Status: "fail",
			Why: "Its last up or start ended with an error.",
			Fix: "See its logs, fix the cause, and start it again", Action: "start"}
	case "folder-gone":
		return &Finding{Cause: cause, Title: "Folder or branch gone", Status: "warn",
			Why: "The checkout it came from was deleted or its branch removed; it can't come up again.",
			Fix: "Remove it (gc removes them all, data included)", Command: "alm pv gc", Action: "gc"}
	case "leftovers":
		return &Finding{Cause: cause, Title: "Leftover containers", Status: "warn",
			Why: "Containers that failed, or that the latest up didn't start: nothing uses them. Removing one keeps its volumes; if its service is still in the compose files, the next up makes it again.",
			Fix: "Remove them: their logs go, named volumes stay", Action: "leftovers"}
	case "orphan-data":
		return &Finding{Cause: cause, Title: "Data nobody owns", Status: "warn",
			Why: "Volumes left by previews that are gone take disk space, and no remove will delete them.",
			Fix: "Delete what you don't need, here or on the Data page", Action: "data"}
	default:
		return &Finding{Cause: "untrusted", Title: "Manifest changed since it was approved", Status: "warn",
			Why: "Its manifest's start, env, hooks or overrides changed; until it's approved again, up refuses and hooks don't run.",
			Fix: "Look at the change and approve it", Command: "alm pv trust FOLDER", Action: "trust"}
	}
}

// lastRuns is the newest run of each hook (for each consumer and service).
func lastRuns(runs []state.HookRun) []state.HookRun {
	at := map[string]int{}
	var out []state.HookRun
	for _, r := range runs {
		k := r.Hook + "\x00" + r.For + "\x00" + r.Service
		if i, ok := at[k]; ok {
			out[i] = r
			continue
		}
		at[k] = len(out)
		out = append(out, r)
	}
	return out
}

func runLine(owner string, r state.HookRun) string {
	what := r.Hook
	if r.For != "" {
		what = fmt.Sprintf("%s of %s on %s", r.Hook, r.Service, owner)
	}
	return what + ": " + runWhy(r)
}

// runWhy is "exit 22 (401 Unauthorized)" or "didn't finish".
func runWhy(r state.HookRun) string {
	why := fmt.Sprintf("exit %d", r.Exit)
	if r.Exit < 0 {
		why = "didn't finish"
	}
	if e := firstLine(r.Error); e != "" {
		why += " (" + e + ")"
	}
	return why
}

// runsLine is runLine for one hook's failed runs, each for another
// service of the same consumer: "on_attach of keycloak and vault on
// sso/main: exit 22 (401 Unauthorized)".
func runsLine(owner string, runs []state.HookRun) string {
	if len(runs) == 1 || runs[0].For == "" {
		return runLine(owner, runs[0])
	}
	var svcs, whys []string
	for _, r := range runs {
		svcs = append(svcs, r.Service)
		whys = append(whys, runWhy(r))
	}
	if len(uniq(whys)) == 1 {
		return fmt.Sprintf("%s of %s on %s: %s", runs[0].Hook, andList(svcs), owner, whys[0])
	}
	var parts []string
	for _, why := range uniq(whys) {
		var these []string
		for i := range runs {
			if whys[i] == why {
				these = append(these, svcs[i])
			}
		}
		parts = append(parts, why+" for "+andList(these))
	}
	return fmt.Sprintf("%s on %s: %s", runs[0].Hook, owner, strings.Join(parts, "; "))
}

func runLink(owner, run string) string { return "/p/" + owner + "/hooks?run=" + url.QueryEscape(run) }

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return clip(strings.TrimSpace(s), 160)
}

// lineWith is the line of s that holds m, trimmed.
func lineWith(s, m string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, m) {
			return clip(strings.TrimSpace(l), 160)
		}
	}
	return firstLine(s)
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// humanSize is bytes as the dashboard writes them: 1.4 GB, 340 MB.
func humanSize(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v, i := float64(n), 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1000
		i++
	}
	if v >= 10 || i == 0 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
