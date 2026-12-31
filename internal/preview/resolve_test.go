package preview

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/state"
)

// fakeAlmRoutes answers `alm proxy ls --json` with $FAKE/routes.json.
const fakeAlmRoutes = `#!/bin/sh
case "$*" in *"ls --json"*) cat "$FAKE/routes.json";; esac
exit 0
`

const routesJSON = `[
 {"host": "hello.localhost", "source": "docker", "target": "pv-hello-a-web-1:80", "group": "pv-hello-current",
  "rules": [
   {"header": {"name": "X-Preview", "value": "b"}, "source": "docker", "target": "pv-hello-b-web-1:80", "group": "pv-hello-current"},
   {"path": "/api", "source": "docker", "target": "pv-hello-b-api-1:8080", "group": "pv-hello-current"},
   {"path": "/docs", "source": "port", "target": "4000"}
  ]},
 {"host": "a.hello.localhost", "source": "docker", "target": "pv-hello-a-web-1:80", "group": "pv-hello-a"}
]`

func setupResolve(t *testing.T) *Env {
	t.Helper()
	e, fake := setupRemove(t)
	os.WriteFile(filepath.Join(fake, "bin", "alm"), []byte(fakeAlmRoutes), 0o755)
	os.WriteFile(filepath.Join(fake, "routes.json"), []byte(routesJSON), 0o644)
	err := e.store().Update(func(st *state.State) error {
		a := st.Previews["hello/a"]
		web := a.Services["web"]
		web.Public = true
		a.Services["web"] = web
		st.Previews["hello/b"] = &state.Preview{ID: "hello/b", Project: "hello", Slug: "b", ComposeProject: "pv-hello-b", Status: Sleeping,
			Services: map[string]state.Service{
				"web": {ComposeService: "web", ContainerPort: 80, Host: "web.b.hello.localhost"},
				"api": {ComposeService: "api", ContainerPort: 8080, Host: "api.b.hello.localhost"},
			}}
		st.Projects["hello"] = &state.Project{Current: "hello/a", CurrentLink: "hello.localhost", Group: "pv-hello-current", Rules: []state.Rule{
			{ID: "r1", Host: "hello.localhost", HostOf: "current", Header: &alm.Match{Name: "X-Preview", Value: "b"}, Target: "hello/b", TargetService: "web"},
			{ID: "r2", Host: "hello.localhost", HostOf: "current", Path: "/api", Target: "hello/b", TargetService: "api"},
		}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestResolveHeaderRule(t *testing.T) {
	e := setupResolve(t)
	r, err := e.Resolve(context.Background(), ResolveQuery{URL: "hello.localhost/", Headers: []alm.Match{{Name: "x-preview", Value: "b"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rule == nil || r.Rule.ID != "r1" || r.Preview != "hello/b" || r.Service != "web" || !r.Wakes || r.Why != "" {
		t.Fatalf("%+v rule %+v", r, r.Rule)
	}
	if len(r.Skipped) != 2 || r.Skipped[0].Note != "only under /api" || r.Skipped[1].ID != "" {
		t.Errorf("skipped %+v", r.Skipped)
	}
}

func TestResolvePathRule(t *testing.T) {
	e := setupResolve(t)
	ctx := context.Background()
	r, err := e.Resolve(ctx, ResolveQuery{URL: "https://hello.localhost/api/login?x=1"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rule == nil || r.Rule.ID != "r2" || r.Preview != "hello/b" || r.Service != "api" || r.Path != "/api/login" {
		t.Fatalf("%+v rule %+v", r, r.Rule)
	}
	// alm's order: the longest path beats a header.
	r, _ = e.Resolve(ctx, ResolveQuery{URL: "hello.localhost/api", Headers: []alm.Match{{Name: "X-Preview", Value: "b"}}})
	if r.Rule == nil || r.Rule.ID != "r2" {
		t.Fatalf("path should win: %+v", r.Rule)
	}
	if !strings.Contains(r.Skipped[0].Note, "another rule comes first") {
		t.Errorf("skipped %+v", r.Skipped)
	}
	// /apix isn't under /api.
	r, _ = e.Resolve(ctx, ResolveQuery{URL: "hello.localhost/apix"})
	if r.Rule != nil {
		t.Fatalf("/apix matched %+v", r.Rule)
	}
	// A rule made outside alm-preview: said, not followed.
	r, _ = e.Resolve(ctx, ResolveQuery{URL: "hello.localhost/docs/a"})
	if r.Rule == nil || r.Rule.ID != "" || r.Preview != "" || !strings.Contains(r.Why, "outside alm-preview") {
		t.Fatalf("%+v", r)
	}
}

func TestResolveNoRuleGoesToTheLink(t *testing.T) {
	e := setupResolve(t)
	r, err := e.Resolve(context.Background(), ResolveQuery{URL: "hello.localhost/cart"})
	if err != nil {
		t.Fatal(err)
	}
	// The fixed address shows the current preview, which is running.
	if r.Rule != nil || r.Preview != "hello/a" || r.Service != "web" || r.Wakes || r.State == "" || r.Container != "pv-hello-a-web-1" {
		t.Fatalf("%+v", r)
	}
}

func TestResolveNoMatch(t *testing.T) {
	e := setupResolve(t)
	ctx := context.Background()
	r, err := e.Resolve(ctx, ResolveQuery{URL: "nothing.localhost"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Link || r.Preview != "" || !strings.Contains(r.Why, "no link for nothing.localhost") {
		t.Fatalf("%+v", r)
	}
	// A preview's address alm doesn't have: said whose it is.
	r, _ = e.Resolve(ctx, ResolveQuery{URL: "api.b.hello.localhost"})
	if r.Link || !strings.Contains(r.Why, "hello/b's address") {
		t.Fatalf("%+v", r)
	}
	if _, err := e.Resolve(ctx, ResolveQuery{URL: " "}); !errors.Is(err, ErrBadAddress) {
		t.Errorf("empty: %v", err)
	}
}

func TestPickRuleOrder(t *testing.T) {
	h := &alm.Match{Name: "X-P", Value: "1"}
	c := &alm.Match{Name: "p", Value: "1"}
	rules := []alm.Rule{{Cookie: c}, {Header: h}, {Path: "/a"}, {Path: "/a/b"}}
	req := func(path string) *http.Request {
		r, _ := http.NewRequest("GET", "https://x.localhost"+path, nil)
		r.Header.Set("X-P", "1")
		r.AddCookie(&http.Cookie{Name: "p", Value: "1"})
		return r
	}
	for path, want := range map[string]int{"/a/b/c": 3, "/a": 2, "/": 1, "/ab": 1} {
		if got := pickRule(rules, req(path)); got != want {
			t.Errorf("%s: rule %d, want %d", path, got, want)
		}
	}
	r := req("/")
	r.Header.Del("X-P")
	if got := pickRule(rules, r); got != 0 {
		t.Errorf("cookie only: %d", got)
	}
}

func TestHostsFixed(t *testing.T) {
	e := setupResolve(t)
	err := e.store().Update(func(st *state.State) error {
		b := st.Previews["hello/b"]
		b.Status = "up"
		api := b.Services["api"]
		api.Host = "api.hello.localhost" // host: api in its manifest
		b.Services["api"] = api
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	hs, err := e.Hosts()
	if err != nil {
		t.Fatal(err)
	}
	fixed := map[string]bool{}
	for _, h := range hs {
		fixed[h.Host] = h.Fixed
	}
	want := map[string]bool{"a.hello.localhost": false, "web.b.hello.localhost": false, "api.hello.localhost": true, "hello.localhost": true}
	for h, f := range want {
		if got, ok := fixed[h]; !ok || got != f {
			t.Errorf("%s: fixed %v (listed %v), want %v", h, got, ok, f)
		}
	}
}

// fakeAlmMatch is alm 0.16.0: `alm proxy match` answers with $FAKE/match.json
// and exits $FAKE/match.exit (0 when absent); `alm proxy ls` must not be
// needed. It records the match arguments in $FAKE/match.args.
const fakeAlmMatch = `#!/bin/sh
case "$1 $2" in
"version "*) echo "alm 0.16.0";;
"proxy match") shift 2; printf '%s\n' "$@" > "$FAKE/match.args"; cat "$FAKE/match.json"; [ -f "$FAKE/match.exit" ] && exit "$(cat "$FAKE/match.exit")";;
"proxy ls") echo "ls must not be used with alm 0.16.0" >&2; exit 2;;
esac
exit 0
`

func setupMatch(t *testing.T, answer string, exit string) (*Env, string) {
	t.Helper()
	e := setupResolve(t)
	fake := os.Getenv("FAKE")
	os.WriteFile(filepath.Join(fake, "bin", "alm"), []byte(fakeAlmMatch), 0o755)
	os.WriteFile(filepath.Join(fake, "match.json"), []byte(answer), 0o644)
	if exit != "" {
		os.WriteFile(filepath.Join(fake, "match.exit"), []byte(exit), 0o644)
	}
	return e, fake
}

func TestResolveAsksAlmProxyMatch(t *testing.T) {
	// alm says the header rule wins and why the others don't.
	e, fake := setupMatch(t, `{"url": "http://hello.localhost/", "host": "hello.localhost",
	 "link": {"host": "hello.localhost", "source": "docker", "target": "pv-hello-a-web-1:80", "group": "pv-hello-current", "url": "https://hello.localhost"},
	 "rule": {"header": {"name": "X-Preview", "value": "b"}, "source": "docker", "target": "pv-hello-b-web-1:80", "group": "pv-hello-current"},
	 "skipped": [
	  {"path": "/api", "source": "docker", "target": "pv-hello-b-api-1:8080", "reason": "path", "why": "the path isn't under /api"},
	  {"path": "/docs", "source": "port", "target": "4000", "reason": "path", "why": "the path isn't under /docs"}],
	 "upstream": {"source": "docker", "target": "pv-hello-b-web-1:80", "container": "pv-hello-b-web-1"},
	 "redirect": "https://hello.localhost/"}`, "")
	r, err := e.Resolve(context.Background(), ResolveQuery{URL: "http://hello.localhost/",
		Headers: []alm.Match{{Name: "X-Preview", Value: "b"}}, Cookies: []alm.Match{{Name: "p", Value: "1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rule == nil || r.Rule.ID != "r1" || r.Preview != "hello/b" || r.Service != "web" || r.Redirect != "https://hello.localhost/" {
		t.Fatalf("%+v rule %+v", r, r.Rule)
	}
	if len(r.Skipped) != 2 || r.Skipped[0].ID != "r2" || r.Skipped[0].Note != "only under /api" || r.Skipped[1].ID != "" {
		t.Errorf("skipped %+v", r.Skipped)
	}
	args, _ := os.ReadFile(filepath.Join(fake, "match.args"))
	if want := "http://hello.localhost/\n-H\nX-Preview: b\n--cookie\np=1\n--json\n"; string(args) != want {
		t.Errorf("args %q, want %q", args, want)
	}
}

func TestResolveAlmMatchOutranked(t *testing.T) {
	e, _ := setupMatch(t, `{"url": "https://hello.localhost/api", "host": "hello.localhost",
	 "link": {"host": "hello.localhost", "source": "docker", "target": "pv-hello-a-web-1:80"},
	 "rule": {"path": "/api", "source": "docker", "target": "pv-hello-b-api-1:8080"},
	 "skipped": [{"header": {"name": "X-Preview", "value": "b"}, "source": "docker", "target": "pv-hello-b-web-1:80", "reason": "outranked", "why": "a more specific rule won"}],
	 "upstream": {"source": "docker", "target": "pv-hello-b-api-1:8080"}}`, "")
	r, err := e.Resolve(context.Background(), ResolveQuery{URL: "hello.localhost/api"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rule == nil || r.Rule.ID != "r2" || r.Service != "api" || !strings.Contains(r.Skipped[0].Note, "another rule comes first") {
		t.Fatalf("%+v rule %+v skipped %+v", r, r.Rule, r.Skipped)
	}
}

func TestResolveAlmMatchNoLink(t *testing.T) {
	// Exit 1 with the answer on stdout is an answer, not an error.
	e, _ := setupMatch(t, `{"url": "https://api.b.hello.localhost/", "host": "api.b.hello.localhost", "link": null, "rule": null,
	 "skipped": [], "upstream": null, "reason": "no-link", "error": "no link for api.b.hello.localhost"}`, "1")
	r, err := e.Resolve(context.Background(), ResolveQuery{URL: "api.b.hello.localhost"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Link || !strings.Contains(r.Why, "hello/b's address") {
		t.Fatalf("%+v", r)
	}
}

func TestResolveAlmMatchFails(t *testing.T) {
	// Exit 1 without an answer is an error.
	e, _ := setupMatch(t, `not json`, "1")
	if _, err := e.Resolve(context.Background(), ResolveQuery{URL: "hello.localhost"}); err == nil {
		t.Fatal("want an error")
	}
}
