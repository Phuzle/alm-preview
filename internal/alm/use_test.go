package alm

import (
	"testing"
	"time"
)

func TestLastUsedOf(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	rs := map[string]Route{
		// never used: counts from when tracking began
		"a.x.localhost": {Host: "a.x.localhost", Use: Use{TrackedSince: at(30)}},
		// used after tracking began
		"b.x.localhost": {Host: "b.x.localhost", Use: Use{TrackedSince: at(30), LastRequest: at(5)}},
		// an open connection is now
		"c.x.localhost": {Host: "c.x.localhost", Use: Use{TrackedSince: at(30), LastRequest: at(20), OpenConnections: 1}},
		// unknown: left out
		"d.x.localhost": {Host: "d.x.localhost", Use: Use{LastRequest: at(1)}},
		// a rule used later than its link
		"e.x.localhost": {Host: "e.x.localhost", Use: Use{TrackedSince: at(60)},
			Rules: []Rule{{Path: "/api", Use: Use{TrackedSince: at(60), LastRequest: at(2)}}}},
	}
	got := LastUsedOf(rs, now)
	want := map[string]time.Time{
		"a.x.localhost": at(30),
		"b.x.localhost": at(5),
		"c.x.localhost": now,
		"e.x.localhost": at(2),
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for h, w := range want {
		if !got[h].Equal(w) {
			t.Errorf("%s: got %v, want %v", h, got[h], w)
		}
	}
}
