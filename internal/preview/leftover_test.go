package preview

import (
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

func TestFindLeftovers(t *testing.T) {
	up := time.Date(2026, 12, 31, 11, 39, 0, 0, time.UTC)
	p := &state.Preview{ID: "shop/checkout", Status: "up", UpAt: up, Services: map[string]state.Service{
		"api": {ComposeService: "api"}, "db": {ComposeService: "db"},
	}}
	cs := []dock.Container{
		{Name: "api-1", Service: "api", State: "running"},
		// A one-shot job the latest up ran: done.
		{Name: "init-db-1", Service: "init-db", State: "exited", Done: true},
		// Failed after the latest up: left over.
		{Name: "migrate-1", Service: "migrate", State: "exited"},
		// Exited 0 days before the latest up: the up didn't start it.
		{Name: "old-seed-1", Service: "old-seed", State: "exited", Done: true},
		// Stopped with a signal after the up (T-19's Stop): not left over.
		{Name: "worker-1", Service: "worker", State: "exited"},
		// Made, never started, before the up.
		{Name: "tool-1", Service: "tool", State: "created"},
		{Name: "dead-1", Service: "dead", State: "dead"},
		// A manifest service that crashed after the up: failed, not left
		// over (its logs and volumes matter).
		{Name: "db-1", Service: "db", State: "exited", Status: "Exited (1) 2 minutes ago"},
	}
	times := map[string]dock.Times{
		"init-db-1":  {Started: up.Add(10 * time.Second), Finished: up.Add(20 * time.Second), Exit: 0},
		"migrate-1":  {Started: up.Add(10 * time.Second), Finished: up.Add(30 * time.Second), Exit: 1},
		"old-seed-1": {Started: up.Add(-72 * time.Hour), Finished: up.Add(-72 * time.Hour), Exit: 0},
		"worker-1":   {Started: up.Add(10 * time.Second), Finished: up.Add(time.Hour), Exit: 143},
		"tool-1":     {Created: up.Add(-time.Hour)},
		"dead-1":     {Exit: 0, ID: "d34d"},
		"db-1":       {Started: up.Add(5 * time.Second), Finished: up.Add(time.Minute), Exit: 1},
	}
	got := findLeftovers(p, cs, times)
	var lines []string
	for _, l := range got {
		lines = append(lines, l.Container+" "+l.Why)
	}
	want := "migrate-1 exited 1|old-seed-1 not started by the latest up|tool-1 not started by the latest up|dead-1 dead"
	if strings.Join(lines, "|") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(lines, "|"), want)
	}
	if got[3].ID != "d34d" {
		t.Errorf("ID not kept: %+v", got[3])
	}
	if f := failedServices(p, cs, got); len(f) != 1 || f["db-1"] != "exited 1" {
		t.Errorf("failed: %v", f)
	}
	done := doneJobs(cs, got)
	if !done["init-db-1"] || done["old-seed-1"] || done["migrate-1"] {
		t.Fatalf("done: %v", done)
	}
	if l := LeftoverLine(got[:2]); l != "2 leftover containers: migrate-1 (exited 1), old-seed-1 (not started by the latest up)" {
		t.Fatalf("line: %s", l)
	}
	if c := LeftoverCommand(got[:2]); c != "docker rm migrate-1 old-seed-1" {
		t.Fatalf("command: %s", c)
	}

	// Within a minute of the up (Docker's clock behind): not left over.
	times["old-seed-1"] = dock.Times{Finished: up.Add(-30 * time.Second)}
	if l := findLeftovers(p, cs, times); len(l) != 3 {
		t.Fatalf("slack: %v", l)
	}
	// No up time recorded (an older preview): only failures count.
	p.UpAt = time.Time{}
	if l := findLeftovers(p, cs, times); len(l) != 2 || l[0].Container != "migrate-1" || l[1].Container != "dead-1" {
		t.Fatalf("no up time: %v", l)
	}
	// A stopped, sleeping or failed preview has none: its containers are
	// stopped on purpose or its up's trouble says it.
	for _, s := range []string{"stopped", Sleeping, "failed", "down"} {
		p.Status = s
		if l := findLeftovers(p, cs, times); l != nil {
			t.Fatalf("%s: %v", s, l)
		}
	}
}

func TestLeftoverFinding(t *testing.T) {
	st := &state.State{Previews: map[string]*state.Preview{"shop/checkout": {ID: "shop/checkout", Status: "up", Dir: "/code/checkout"}}, Projects: map[string]*state.Project{}}
	left := map[string][]Leftover{"shop/checkout": {{Container: "pv-shop-checkout-migrate-1", Service: "migrate", Why: "exited 1"}}}
	fs := buildFindings(st, nil, func(*state.Preview) string { return "" }, func(*state.Preview) (bool, bool) { return true, true }, left)
	if len(fs) != 1 || fs[0].Cause != "leftovers" || fs[0].Action != "leftovers" || fs[0].Title != "Leftover containers" {
		t.Fatalf("finding: %+v", fs)
	}
	tc := fs[0].Previews[0]
	if tc.Detail != "1 leftover container: migrate (exited 1)" || tc.Command != "docker rm pv-shop-checkout-migrate-1" ||
		len(tc.Leftovers) != 1 || tc.Link != "/p/shop/checkout" {
		t.Fatalf("touch: %+v", tc)
	}
}
