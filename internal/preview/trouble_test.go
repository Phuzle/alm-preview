package preview

import (
	"testing"

	"github.com/phuzle/alm-preview/internal/dock"
)

func TestCountServices(t *testing.T) {
	cases := []struct {
		name      string
		cs        []dock.Container
		up, total int
	}{
		{"none", nil, 0, 0},
		{"all up", []dock.Container{{State: "running"}, {State: "running"}}, 2, 2},
		{"a done job is left out while others run", []dock.Container{{State: "running"}, {Name: "init", State: "exited", Done: true}}, 1, 1},
		{"an exited-0 leftover counts", []dock.Container{{State: "running"}, {Name: "old", State: "exited", Done: true}}, 1, 2},
		{"one down", []dock.Container{{State: "running"}, {State: "exited"}}, 1, 2},
		{"asleep counts every container", []dock.Container{{Name: "init", State: "exited", Done: true}, {State: "exited"}}, 0, 2},
	}
	done := map[string]bool{"init": true} // doneJobs: "old" is a leftover
	for _, c := range cases {
		if up, total := countServices(c.cs, done); up != c.up || total != c.total {
			t.Errorf("%s: %d/%d, want %d/%d", c.name, up, total, c.up, c.total)
		}
	}
}

func TestTrouble(t *testing.T) {
	cases := []struct {
		cs   []dock.Container
		want string
	}{
		{[]dock.Container{{Service: "web", State: "running"}, {Service: "api", State: "exited", Status: "Exited (1) 3 minutes ago"}}, "api exited 1 · 3 min ago"},
		{[]dock.Container{{Service: "api", State: "exited", Status: "Exited (137) About an hour ago"}}, "api exited 137 · 1 h ago"},
		{[]dock.Container{{Service: "api", State: "exited", Status: "Exited (2) Less than a second ago"}}, "api exited 2 · just now"},
		{[]dock.Container{{Service: "api", State: "exited"}}, "api exited"},
		{[]dock.Container{{Service: "db", State: "exited", Done: true}, {Service: "api", State: "running", Health: "unhealthy"}}, "api unhealthy"},
		{[]dock.Container{{Service: "worker", State: "restarting"}}, "worker restarting"},
		{[]dock.Container{{Service: "db", State: "exited", Done: true}, {Service: "web", State: "running"}}, ""},
	}
	for _, c := range cases {
		if got := trouble(c.cs); got != c.want {
			t.Errorf("trouble(%v) = %q, want %q", c.cs, got, c.want)
		}
	}
}

func TestFailing(t *testing.T) {
	for w, want := range map[string]bool{"failed, partial (1/2 running)": true, "unhealthy (1)": true, "partial (1/2 running)": true, "running": false, "sleeping": false, "stopped": false} {
		if failing(w) != want {
			t.Errorf("failing(%q) != %v", w, want)
		}
	}
}
