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
	cases := map[string][]dock.Container{
		"no containers":         nil,
		"running":               {run, run},
		"stopped":               {off},
		"partial (1/2 running)": {run, off},
		"unhealthy (1)":         {run, sick},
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
