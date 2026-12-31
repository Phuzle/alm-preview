package preview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/state"
)

// A preview's status says which preview the project's own address shows,
// or that nobody holds it, and why Use can't take it when it can't (T-25).
// "Another preview" while nobody held it was the bug.
func TestStatusNamesTheProjectAddressHolder(t *testing.T) {
	e, fake := setupRemove(t)
	ctx := context.Background()
	// alm's links come from $FAKE/routes (`alm proxy ls --json`).
	os.WriteFile(os.Getenv("ALM_BIN"), []byte(`#!/bin/sh
case "$*" in *"ls --json"*) cat "$FAKE/routes" 2>/dev/null || echo '[]';; esac
exit 0
`), 0o755)
	link := func(group string) {
		t.Helper()
		v := "[]"
		if group != "-" {
			v = `[{"host":"hello.localhost","group":"` + group + `"}]`
		}
		os.WriteFile(filepath.Join(fake, "routes"), []byte(v), 0o644)
	}
	set := func(fn func(st *state.State)) {
		t.Helper()
		if err := e.store().Update(func(st *state.State) error { fn(st); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set(func(st *state.State) {
		p := st.Previews["hello/a"]
		p.Services["web"] = state.Service{ComposeService: "web", ContainerPort: 80, Host: "a.hello.localhost", Public: true}
	})

	s, err := e.Status(ctx, "hello/a")
	if err != nil {
		t.Fatal(err)
	}
	if s.ProjectHost != "hello.localhost" || s.ProjectHolder != "" || s.Current || s.UseWhy != "" {
		t.Errorf("nobody holds it: host %q holder %q current %v why %q", s.ProjectHost, s.ProjectHolder, s.Current, s.UseWhy)
	}

	set(func(st *state.State) {
		st.Proj("hello").Current, st.Proj("hello").CurrentLink = "hello/b", "hello.localhost"
	})
	link("pv-hello-current")
	s, _ = e.Status(ctx, "hello/a")
	if s.ProjectHolder != "hello/b" || s.Current || s.UseWhy != "" {
		t.Errorf("another holds it: holder %q current %v why %q", s.ProjectHolder, s.Current, s.UseWhy)
	}

	set(func(st *state.State) { st.Proj("hello").Current = "hello/a" })
	s, _ = e.Status(ctx, "hello/a")
	if s.ProjectHolder != "hello/a" || !s.Current || s.CurrentURL != "https://hello.localhost" {
		t.Errorf("it holds it: holder %q current %v url %q", s.ProjectHolder, s.Current, s.CurrentURL)
	}

	// State says it holds the address but alm's link is gone, or another
	// group took the host: nobody really holds it, and Use is offered on the
	// preview state names, so the address can be taken back.
	link("-")
	s, _ = e.Status(ctx, "hello/a")
	if s.ProjectHolder != "" || s.Current || s.ProjectStale != "hello/a" || s.UseWhy != "" {
		t.Errorf("link gone: holder %q current %v stale %q why %q", s.ProjectHolder, s.Current, s.ProjectStale, s.UseWhy)
	}
	link("someone-else")
	s, _ = e.Status(ctx, "hello/a")
	if s.ProjectHolder != "" || s.Current || s.ProjectStale != "hello/a" || !strings.Contains(s.UseWhy, "someone-else") {
		t.Errorf("linked elsewhere: holder %q current %v stale %q why %q", s.ProjectHolder, s.Current, s.ProjectStale, s.UseWhy)
	}
	// Another preview's own link on the address: Use says whose it is.
	link("")
	set(func(st *state.State) {
		st.Proj("hello").Current = ""
		st.Previews["hello/b"] = &state.Preview{ID: "hello/b", Project: "hello", Slug: "b", Links: []string{"hello.localhost"}, Services: map[string]state.Service{}}
	})
	s, _ = e.Status(ctx, "hello/a")
	if s.UseWhy != "hello.localhost belongs to hello/b" {
		t.Errorf("another preview's link: why %q", s.UseWhy)
	}
	link("-")
	set(func(st *state.State) {
		st.Proj("hello").Current = ""
		p := st.Previews["hello/a"]
		p.Services["web"] = state.Service{ComposeService: "web", ContainerPort: 80, Host: "a.hello.localhost"}
	})
	s, _ = e.Status(ctx, "hello/a")
	if !strings.Contains(s.UseWhy, "no public service") {
		t.Errorf("no public service: why %q", s.UseWhy)
	}

	set(func(st *state.State) {
		p := st.Previews["hello/a"]
		p.Services["web"] = state.Service{ComposeService: "web", ContainerPort: 80, Host: "a.hello.localhost", Public: true}
		p.Shares = map[string]*state.Share{"web": {Provider: "hello/c", ProviderService: "web"}}
	})
	s, _ = e.Status(ctx, "hello/a")
	if !strings.Contains(s.UseWhy, "hello/c") {
		t.Errorf("shared public service: why %q", s.UseWhy)
	}
}
