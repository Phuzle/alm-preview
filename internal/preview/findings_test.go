package preview

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/state"
)

func findingState() *state.State {
	st := &state.State{Previews: map[string]*state.Preview{}, Projects: map[string]*state.Project{}}
	add := func(p *state.Preview) { st.Previews[p.ID] = p }
	add(&state.Preview{ID: "shop/main", Status: "up", Dir: "/code/shop", HookRuns: []state.HookRun{
		// on_attach for search-v2 failed, then worked: fine.
		{ID: "r1", Hook: "on_attach", For: "shop/search-v2", Service: "keycloak", Exit: 22, Error: "401 Unauthorized"},
		{ID: "r2", Hook: "on_attach", For: "shop/search-v2", Service: "keycloak", Exit: 0},
		// For checkout it failed last.
		{ID: "r3", Hook: "on_attach", For: "shop/checkout", Service: "keycloak", Exit: 0},
		{ID: "r4", Hook: "on_attach", For: "shop/checkout", Service: "keycloak", Exit: 22, Error: "401 Unauthorized\nmore"},
		// A consumer that's gone.
		{ID: "r5", Hook: "on_detach", For: "shop/old", Service: "keycloak", Exit: -1, Error: "timed out"},
	}})
	add(&state.Preview{ID: "shop/checkout", Status: "up", Dir: "/code/checkout",
		Shares: map[string]*state.Share{"auth": {Provider: "shop/main", ProviderService: "keycloak"}}, HookRuns: []state.HookRun{
			{ID: "c1", Hook: "on_create", Exit: 1, Error: "migrate: relation exists"},
		}})
	add(&state.Preview{ID: "shop/search-v2", Status: "up", Dir: "/code/search-v2"})
	add(&state.Preview{ID: "shop/legacy-cart", Status: "failed", Dir: "/code/legacy-cart",
		Error: "compose up: exit status 1\nError response from daemon: Bind for 0.0.0.0:5432 failed: port is already allocated"})
	add(&state.Preview{ID: "docs-site/main", Status: "failed", Dir: "/code/docs", Error: "service web didn't get healthy in 300s"})
	add(&state.Preview{ID: "docs-site/old", Status: "down", Dir: "/code/docs-old",
		HookRuns: []state.HookRun{{ID: "x", Hook: "on_create", Exit: 1}}}) // gone: only that is said
	add(&state.Preview{ID: "mail/main", Status: "down", Dir: "/code/mail",
		HookRuns: []state.HookRun{{ID: "y", Hook: "on_create", Exit: 1}}}) // down: its runs don't count
	return st
}

func TestBuildFindings(t *testing.T) {
	gb, mb := int64(1_400_000_000), int64(210_000_000)
	stores := []Store{
		{ID: "volume:pv-shop-old-cart_db", Kind: "volume", OwnerGone: "pv-shop-old-cart", Size: &gb},
		{ID: "volume:pv-shop-old-cart_cache", Kind: "volume", OwnerGone: "pv-shop-old-cart", Size: &mb},
		{ID: "volume:pv-x_data", Kind: "volume", OwnerGone: "pv-x"},
		{ID: "volume:pv-shop-main_pg", Kind: "volume", Owner: "shop/main"},
	}
	gone := func(p *state.Preview) string {
		if p.ID == "docs-site/old" {
			return "folder is gone"
		}
		return ""
	}
	trusted := func(p *state.Preview) (bool, bool) { return p.ID != "shop/search-v2", true }
	fs := buildFindings(findingState(), stores, gone, trusted, nil)

	var lines []string
	for _, f := range fs {
		lines = append(lines, f.Status+" "+f.Cause+" action="+f.Action)
		for _, p := range f.Previews {
			l := "  " + p.ID + ": " + p.Detail
			if p.Link != "" {
				l += " → " + p.Link
			}
			if p.Command != "" {
				l += " $ " + p.Command
			}
			if p.Gone {
				l += " (gone)"
			}
			lines = append(lines, l)
		}
	}
	want := `fail hook-failed action=rerun
  shop/checkout: on_create: exit 1 (migrate: relation exists) → /p/shop/checkout/hooks?run=c1
  shop/checkout: on_attach of keycloak on shop/main: exit 22 (401 Unauthorized) → /p/shop/main/hooks?run=r4
  shop/old: on_detach of keycloak on shop/main: didn't finish (timed out) → /p/shop/main/hooks?run=r5 (gone)
fail port-taken action=start
  shop/legacy-cart: Error response from daemon: Bind for 0.0.0.0:5432 failed: port is already allocated → /p/shop/legacy-cart/logs
fail up-failed action=start
  docs-site/main: service web didn't get healthy in 300s → /p/docs-site/main/logs
warn folder-gone action=gc
  docs-site/old: folder is gone
warn orphan-data action=data
  pv-shop-old-cart: 2 volumes · 1.6 GB → /data?q=pv-shop-old-cart (gone)
  pv-x: 1 volume → /data?q=pv-x (gone)
warn untrusted action=trust
  shop/search-v2: its manifest changed since it was approved $ alm pv trust /code/search-v2`
	if got := strings.Join(lines, "\n"); got != want {
		t.Errorf("findings:\n%s\nwant:\n%s", got, want)
	}
	// on_create and on_attach of a consumer still using it can run again
	// (T-28); an on_detach can't.
	for _, f := range fs {
		if f.Cause != "hook-failed" {
			continue
		}
		var again []string
		for _, t := range f.Previews {
			again = append(again, t.Owner+":"+strings.Join(t.Reruns, ","))
		}
		if got := strings.Join(again, " "); got != "shop/checkout:c1 shop/main:r4 shop/main:" {
			t.Errorf("reruns: %s", got)
		}
	}
	for _, f := range fs {
		if f.Title == "" || f.Why == "" || f.Fix == "" {
			t.Errorf("%s has no words: %+v", f.Cause, f)
		}
	}
}

func TestBuildFindingsAllFine(t *testing.T) {
	st := &state.State{Previews: map[string]*state.Preview{"a/b": {ID: "a/b", Status: "up"}}}
	fs := buildFindings(st, nil, func(*state.Preview) string { return "" }, func(*state.Preview) (bool, bool) { return false, false }, nil)
	if fs == nil || len(fs) != 0 {
		t.Errorf("findings %#v, want an empty list (a manifest that can't be read isn't 'untrusted')", fs)
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 512: "512 B", 12_300: "12 KB", 1_400_000_000: "1.4 GB", 340_000_000: "340 MB"} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestCacheDoctor(t *testing.T) {
	c := testCache(&fakePS{})
	var calls atomic.Int32
	release := make(chan struct{}, 4)
	load := func(context.Context) (*DoctorReport, error) {
		n := calls.Add(1)
		<-release
		return &DoctorReport{Checked: time.Unix(int64(n), 0)}, nil
	}
	ctx := context.Background()
	release <- struct{}{}
	if r, err := c.doctor(ctx, false, load); err != nil || r.Checked.Unix() != 1 {
		t.Fatalf("first read (waits): %+v %v", r, err)
	}
	if r, _ := c.doctor(ctx, false, load); r.Checked.Unix() != 1 || calls.Load() != 1 {
		t.Fatalf("within DoctorEvery: %+v after %d loads", r, calls.Load())
	}
	// After an action the old report answers at once; a new one starts.
	c.Invalidate()
	start := time.Now()
	if r, _ := c.doctor(ctx, false, load); r.Checked.Unix() != 1 || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("after an action: %+v in %s", r, time.Since(start))
	}
	// Check again waits for a newer report: the one already running, or,
	// if that ended first, one more. Closing release lets either end, so
	// the test can't hang on that timing.
	close(release)
	if r, _ := c.doctor(ctx, true, load); r.Checked.Unix() < 2 || calls.Load() > 3 {
		t.Fatalf("fresh: %+v after %d loads", r, calls.Load())
	}
}
