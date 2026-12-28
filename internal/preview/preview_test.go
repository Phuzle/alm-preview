package preview

import (
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

func TestDigestIgnoresSizes(t *testing.T) {
	a := []Deletion{{ID: "shop/a", Volumes: true, Items: []Item{{Kind: "volume", Name: "v", Size: "1MB"}}}}
	b := []Deletion{{ID: "shop/a", Volumes: true, Items: []Item{{Kind: "volume", Name: "v", Size: "2MB"}}}}
	c := []Deletion{{ID: "shop/a", Volumes: true, Items: []Item{{Kind: "volume", Name: "w"}}}}
	if Digest(a) != Digest(b) {
		t.Error("size changed the digest")
	}
	if Digest(a) == Digest(c) {
		t.Error("a different volume kept the digest")
	}
	d := Describe(a)
	if !strings.Contains(d, "volume") || !strings.Contains(d, "(1MB)") {
		t.Errorf("Describe:\n%s", d)
	}
}

func TestSummarise(t *testing.T) {
	run := dock.Container{State: "running"}
	off := dock.Container{State: "exited"}
	sick := dock.Container{State: "running", Health: "unhealthy"}
	job := dock.Container{State: "exited", Done: true} // a setup job that finished
	cases := map[string][]dock.Container{
		"no containers":         nil,
		"running":               {run, run},
		"stopped":               {off},
		"partial (1/2 running)": {run, off},
		"unhealthy (1)":         {run, sick},
	}
	// Finished setup jobs don't make a running preview partial, nor a
	// stopped one running.
	for _, c := range []struct {
		want string
		cs   []dock.Container
	}{
		{"running", []dock.Container{run, job, job}},
		{"partial (1/2 running)", []dock.Container{run, off, job}},
		{"stopped", []dock.Container{off, job}},
		{"stopped", []dock.Container{job}},
	} {
		if got := summarise(c.cs); got != c.want {
			t.Errorf("summarise(%v) = %q, want %q", c.cs, got, c.want)
		}
	}
	for want, cs := range cases {
		if got := summarise(cs); got != want {
			t.Errorf("summarise = %q, want %q", got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	st := &state.State{Previews: map[string]*state.Preview{
		"shop/a": {ID: "shop/a", Slug: "a"},
		"shop/b": {ID: "shop/b", Slug: "b"},
		"blog/b": {ID: "blog/b", Slug: "b"},
	}}
	if p, err := Resolve(st, "a"); err != nil || p.ID != "shop/a" {
		t.Errorf("slug: %v %v", p, err)
	}
	if _, err := Resolve(st, "b"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Errorf("ambiguous: %v", err)
	}
	if p, err := Resolve(st, "blog/b"); err != nil || p.ID != "blog/b" {
		t.Errorf("id: %v %v", p, err)
	}
}

func TestMemory(t *testing.T) {
	if got := formatBytes(parseBytes("12.5MiB") + parseBytes("1.5GiB")); got != "1.5GiB" {
		t.Errorf("got %s", got)
	}
}

// The extension's down (MCP and TwoStep, no volumes) must list and hand out
// a token, not delete at once as plain MCP down does.
func TestTwoStepDownWithoutVolumes(t *testing.T) {
	e := &Env{Home: t.TempDir()}
	ds := []Deletion{{ID: "p/a", Items: []Item{{Kind: "container", Name: "pv-p-a-web-1"}}}}
	plain := DownOptions{MCP: true}
	if ok, _, _ := e.confirmDeletion(ds, "down:p/a", plain, plain.asks()); !ok {
		t.Fatal("plain MCP down without volumes should go ahead")
	}
	o := DownOptions{MCP: true, TwoStep: true}
	ok, res, err := e.confirmDeletion(ds, "down:p/a", o, o.asks())
	if ok || err != nil || res == nil || res.Token == "" {
		t.Fatalf("first step: ok=%v res=%+v err=%v", ok, res, err)
	}
	o.Token = res.Token
	if ok, _, err := e.confirmDeletion(ds, "down:p/a", o, o.asks()); !ok || err != nil {
		t.Fatalf("second step: %v %v", ok, err)
	}
	if ok, _, _ := e.confirmDeletion(ds, "down:p/a", o, o.asks()); ok {
		t.Fatal("a token works once")
	}
}
