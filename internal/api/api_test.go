package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/pairing"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/state"
)

const ext = "chrome-extension://testext"

// fake is a Backend whose down follows the same two steps as the real one:
// a call without a token deletes nothing and hands out a token for the list.
type fake struct {
	mu      sync.Mutex
	calls   []string
	removed bool
	rows    []preview.Row
	issued  string
	logOpts []preview.LogOptions
}

func (f *fake) log(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }

func (f *fake) List(ctx context.Context, memory bool) ([]preview.Row, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]preview.Row{}, f.rows...), nil
}
func (f *fake) Doctor(ctx context.Context, fresh bool) (*preview.DoctorReport, error) {
	f.log(fmt.Sprintf("doctor fresh=%v", fresh))
	return &preview.DoctorReport{Machine: []preview.Check{{Name: "docker", Status: "ok"}}, Findings: []preview.Finding{{Cause: "folder-gone", Status: "warn", Previews: []preview.Touch{{ID: "hello/b"}}}}}, nil
}
func (f *fake) Stores(ctx context.Context) (*preview.StoreList, error) {
	f.log("stores")
	return &preview.StoreList{Stores: []preview.Store{{ID: "volume:pv-hello-a_data", Name: "pv-hello-a_data", Kind: "volume", Owner: "hello/a", Removal: "deleted"}}}, nil
}
func (f *fake) ServiceAction(ctx context.Context, id, service, action string) (string, error) {
	f.log("service " + id + " " + service + " " + action)
	if service == "web" && action == "remove" {
		return "", fmt.Errorf("%w: hello/a's web is running: stop it first", preview.ErrRefused)
	}
	return id + "'s " + service + " " + action + "ed", nil
}

func (f *fake) RemoveLeftovers(ctx context.Context, id string, containers []string) (string, error) {
	f.log("leftovers " + id + " " + strings.Join(containers, ","))
	if slices.Contains(containers, "pv-hello-a-web-1") {
		return "", fmt.Errorf("%w: pv-hello-a-web-1 isn't a leftover container of hello/a (any more)", preview.ErrRefused)
	}
	return "removed 1 leftover container of hello/a: " + strings.Join(containers, ", ") + " (named volumes kept)", nil
}

func (f *fake) DeleteData(ctx context.Context, id string) (string, error) {
	f.log("delete " + id)
	if id != "volume:pv-old-thing_data" {
		return "", fmt.Errorf("%w: %s is running: stop it first", preview.ErrRefused, id)
	}
	return "deleted volume pv-old-thing_data", nil
}

func (f *fake) ShareService(ctx context.Context, id, service, provider, psvc string) (string, error) {
	f.log("share " + id + " " + service + "=" + provider + "." + psvc)
	if provider == id {
		return "", fmt.Errorf("%w: a preview can't use its own service", preview.ErrRefused)
	}
	return id + " now uses " + provider + "'s " + psvc, nil
}
func (f *fake) UnshareService(ctx context.Context, id, service string) (string, error) {
	f.log("unshare " + id + " " + service)
	return id + " runs its own " + service + " again", nil
}
func (f *fake) Hosts() ([]preview.HostInfo, error) {
	return []preview.HostInfo{{Host: "a.hello.localhost", ID: "hello/a", Service: "web"}}, nil
}
func (f *fake) Status(ctx context.Context, id string) (*preview.Status, error) {
	if id != "hello/a" {
		return nil, fmt.Errorf("%w: %s", state.ErrUnknown, id)
	}
	return &preview.Status{ID: id}, nil
}
func (f *fake) Logs(ctx context.Context, id, service string, tail int) (string, error) {
	return fmt.Sprintf("%s %s %d", id, service, tail), nil
}
func (f *fake) Start(ctx context.Context, id string) (string, error) {
	f.log("start " + id)
	return id + " started", nil
}
func (f *fake) Stop(ctx context.Context, id string) (string, error) {
	f.log("stop " + id)
	return id + " stopped", nil
}
func (f *fake) Use(ctx context.Context, id string) (string, error) {
	return "", fmt.Errorf("%w: nope", preview.ErrUntrusted)
}
func (f *fake) Down(ctx context.Context, id string, volumes bool, token string) (*preview.DownResult, error) {
	ds := []preview.Deletion{{ID: id, Volumes: volumes, Items: []preview.Item{{Kind: "container", Name: "pv-hello-a-web-1"}}}}
	if token == "" {
		f.issued = "tok1"
		return &preview.DownResult{Deletions: ds, Token: f.issued, Message: "Nothing was deleted."}, nil
	}
	if token != f.issued {
		return nil, errors.New("unknown or used token")
	}
	f.issued, f.removed = "", true
	return &preview.DownResult{Done: true, Deletions: ds, Message: "removed " + id}, nil
}
func (f *fake) Routes(ctx context.Context) ([]preview.RuleRow, error) {
	return []preview.RuleRow{}, nil
}
func (f *fake) Route(ctx context.Context, o preview.RouteOptions) (*preview.RouteResult, error) {
	f.log("route " + o.On + " " + o.Path + o.Header + o.Cookie + " " + o.To)
	return &preview.RouteResult{}, nil
}
func (f *fake) Unroute(ctx context.Context, rules []string) ([]state.Rule, error) {
	return nil, nil
}

func setup(t *testing.T) (*Server, *fake, *httptest.Server) {
	t.Helper()
	f := &fake{rows: []preview.Row{{ID: "hello/a", State: "running"}}}
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	return s, f, ts
}

// setPort tells s its port: the Host check allows 127.0.0.1 on it only.
func setPort(s *Server, ts *httptest.Server) {
	fmt.Sscanf(ts.URL[strings.LastIndexByte(ts.URL, ':')+1:], "%d", &s.Port)
}

type req struct {
	method, path, body, origin, token, host, site string
}

func do(t *testing.T, ts *httptest.Server, r req) (int, map[string]any) {
	t.Helper()
	if r.method == "" {
		r.method = "GET"
	}
	hr, _ := http.NewRequest(r.method, ts.URL+r.path, strings.NewReader(r.body))
	if r.origin != "" {
		hr.Header.Set("Origin", r.origin)
	}
	if r.site != "" {
		hr.Header.Set("Sec-Fetch-Site", r.site)
	}
	if r.token != "" {
		hr.Header.Set("Authorization", "Bearer "+r.token)
	}
	if r.host != "" {
		hr.Host = r.host
	}
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if m == nil {
		m = map[string]any{"raw": string(b)}
	}
	return resp.StatusCode, m
}

func pair(t *testing.T, s *Server, ts *httptest.Server) string {
	t.Helper()
	code, _, err := s.Pairing.NewCode("test")
	if err != nil {
		t.Fatal(err)
	}
	st, m := do(t, ts, req{method: "POST", path: "/api/pair", origin: ext, body: `{"code":"` + code + `","name":"chrome"}`})
	if st != 200 {
		t.Fatalf("pair: %d %v", st, m)
	}
	return m["token"].(string)
}

func TestOriginAndHost(t *testing.T) {
	s, _, ts := setup(t)
	tok := pair(t, s, ts)
	cases := []struct {
		name string
		r    req
		want int
	}{
		{"no origin", req{path: "/api/previews", token: tok}, 403},
		{"no origin, page fetch", req{path: "/api/previews", token: tok, site: "same-site"}, 403},
		{"no origin, extension GET", req{path: "/api/previews", token: tok, site: "none"}, 200},
		{"no origin, extension GET, no token", req{path: "/api/previews", site: "none"}, 401},
		{"no origin, POST", req{method: "POST", path: "/api/previews/hello/a/stop", token: tok, site: "none"}, 403},
		{"no origin, pairing", req{method: "POST", path: "/api/pair", body: `{"code":"x"}`, site: "none"}, 403},
		{"web page origin", req{path: "/api/previews", token: tok, origin: "https://evil.example"}, 403},
		{"null origin", req{path: "/api/previews", token: tok, origin: "null"}, 403},
		{"rebinding host", req{path: "/api/previews", token: tok, origin: ext, host: "evil.example:80"}, 403},
		{"other loopback port", req{path: "/api/previews", token: tok, origin: ext, host: "127.0.0.1:1"}, 403},
		{"proxy name", req{path: "/api/previews", token: tok, origin: ext, host: Hostname}, 200},
		{"loopback", req{path: "/api/previews", token: tok, origin: ext}, 200},
		{"health needs origin", req{path: "/api/health"}, 403},
		{"health", req{path: "/api/health", origin: ext}, 200},
	}
	for _, c := range cases {
		if got, m := do(t, ts, c.r); got != c.want {
			t.Errorf("%s: %d, want %d (%v)", c.name, got, c.want, m)
		}
	}
}

func TestPreflight(t *testing.T) {
	_, _, ts := setup(t)
	hr, _ := http.NewRequest("OPTIONS", ts.URL+"/api/previews/hello/a/stop", nil)
	hr.Header.Set("Origin", ext)
	hr.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("Access-Control-Allow-Origin") != ext ||
		!strings.Contains(resp.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight: %d %v", resp.StatusCode, resp.Header)
	}
}

func TestToken(t *testing.T) {
	s, f, ts := setup(t)
	if st, _ := do(t, ts, req{path: "/api/previews", origin: ext}); st != 401 {
		t.Fatalf("no token: %d", st)
	}
	if st, _ := do(t, ts, req{path: "/api/previews", origin: ext, token: "pvt_made_up"}); st != 401 {
		t.Fatalf("made-up token: %d", st)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/stop", origin: ext}); st != 401 || len(f.calls) != 0 {
		t.Fatalf("stop without token ran: %d %v", st, f.calls)
	}
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{path: "/api/previews", origin: ext, token: tok})
	if st != 200 || len(m["previews"].([]any)) != 1 || len(m["hosts"].([]any)) != 1 {
		t.Fatalf("previews: %d %v", st, m)
	}
	// A token only works from the origin it paired from.
	s.Origins = append(s.Origins, "chrome-extension://second")
	if st, _ := do(t, ts, req{path: "/api/previews", origin: "chrome-extension://second", token: tok}); st != 401 {
		t.Fatalf("token from another origin: %d", st)
	}
	// Unpairing revokes this token.
	if st, _ := do(t, ts, req{method: "DELETE", path: "/api/pair", origin: ext, token: tok}); st != 200 {
		t.Fatalf("unpair: %d", st)
	}
	if st, _ := do(t, ts, req{path: "/api/previews", origin: ext, token: tok}); st != 401 {
		t.Fatalf("after unpair: %d", st)
	}
}

func TestPairing(t *testing.T) {
	s, _, ts := setup(t)
	if st, _ := do(t, ts, req{method: "POST", path: "/api/pair", origin: ext, body: `{"code":"WRONG-CODE"}`}); st != 401 {
		t.Fatalf("wrong code: %d", st)
	}
	code, _, _ := s.Pairing.NewCode("")
	if st, _ := do(t, ts, req{method: "POST", path: "/api/pair", origin: "https://evil.example", body: `{"code":"` + code + `"}`}); st != 403 {
		t.Fatalf("pairing from a page: %d", st)
	}
	st, m := do(t, ts, req{method: "POST", path: "/api/pair", origin: ext, body: `{"code":"` + code + `"}`})
	if st != 200 || m["token"] == nil {
		t.Fatalf("pair: %d %v", st, m)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/pair", origin: ext, body: `{"code":"` + code + `"}`}); st != 401 {
		t.Fatalf("code reused: %d", st)
	}
	toks, _ := pairing.Store{Home: s.Pairing.Home}.List()
	if len(toks) != 1 || toks[0].Origin != ext {
		t.Fatalf("tokens %+v", toks)
	}
}

func TestDoctor(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{path: "/api/doctor", origin: ext, token: tok})
	fs, _ := m["findings"].([]any)
	if st != 200 || len(fs) != 1 || fs[0].(map[string]any)["cause"] != "folder-gone" {
		t.Fatalf("GET /api/doctor: %d %v", st, m)
	}
	do(t, ts, req{path: "/api/doctor?fresh=1", origin: ext, token: tok})
	if !slices.Contains(f.calls, "doctor fresh=false") || !slices.Contains(f.calls, "doctor fresh=true") {
		t.Errorf("calls %v", f.calls)
	}
}

func TestStores(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{path: "/api/data", origin: ext, token: tok})
	l, _ := m["stores"].([]any)
	if st != 200 || len(l) != 1 || l[0].(map[string]any)["removal"] != "deleted" {
		t.Fatalf("GET /api/data: %d %v", st, m)
	}
	if !slices.Contains(f.calls, "stores") {
		t.Errorf("calls %v", f.calls)
	}
	if st, _ := do(t, ts, req{path: "/api/data", origin: ext}); st != 401 {
		t.Errorf("without a token: %d", st)
	}
}

func TestActions(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	if st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/stop", origin: ext, token: tok}); st != 200 || m["message"] != "hello/a stopped" {
		t.Fatalf("stop: %d %v", st, m)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/use", origin: ext, token: tok}); st != 409 {
		t.Fatalf("untrusted use: %d", st)
	}
	if st, _ := do(t, ts, req{path: "/api/previews/hello/zz", origin: ext, token: tok}); st != 404 {
		t.Fatalf("unknown preview: %d", st)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/explode", origin: ext, token: tok}); st != 404 {
		t.Fatalf("unknown action: %d", st)
	}
	if st, m := do(t, ts, req{path: "/api/previews/hello/a/logs?service=web&tail=9999", origin: ext, token: tok}); st != 200 || m["text"] != "hello/a web 40" {
		t.Fatalf("logs: %d %v", st, m)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/routes", origin: ext, token: tok, body: `{"id":"hello/a"}`}); st != 400 {
		t.Fatalf("route without header: %d", st)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/routes", origin: ext, token: tok, body: `{"id":"hello/a","to":"hello/b","header":"X-Preview: b"}`}); st != 200 {
		t.Fatalf("route: %d", st)
	}
	if f.calls[len(f.calls)-1] != "route hello/a X-Preview: b hello/b" {
		t.Fatalf("calls %v", f.calls)
	}
	// A path or a cookie is a rule too (T-26).
	if st, _ := do(t, ts, req{method: "POST", path: "/api/routes", origin: ext, token: tok, body: `{"id":"hello/a","to":"hello/b","path":"/api"}`}); st != 200 || !slices.Contains(f.calls, "route hello/a /api hello/b") {
		t.Fatalf("path rule: %d %v", st, f.calls)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/routes", origin: ext, token: tok, body: `{"id":"hello/a","to":"hello/b","cookie":"p=b"}`}); st != 200 || !slices.Contains(f.calls, "route hello/a p=b hello/b") {
		t.Fatalf("cookie rule: %d %v", st, f.calls)
	}
}

func TestServiceActions(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/db/restart", origin: ext, token: tok})
	if st != 200 || m["message"] != "hello/a's db restarted" || !slices.Contains(f.calls, "service hello/a db restart") {
		t.Fatalf("restart: %d %v %v", st, m, f.calls)
	}
	act, _ := m["activity"].(string)
	if _, a := do(t, ts, req{path: "/api/activity/" + act, origin: ext, token: tok}); a["kind"] != KindServiceRestart || a["target"] != "hello/a" || a["title"] != "db" {
		t.Fatalf("activity: %v", a)
	}
	if st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/web/remove", origin: ext, token: tok}); st != 409 || !strings.Contains(fmt.Sprint(m["error"]), "stop it first") {
		t.Fatalf("remove a running one: %d %v", st, m)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/db/explode", origin: ext, token: tok}); st != 404 {
		t.Fatalf("unknown action: %d", st)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/db/stop", origin: ext}); st != 401 {
		t.Fatalf("without a token: %d", st)
	}
}

func TestRemoveLeftovers(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	ck := SessionCookie + "=" + signIn(t, s, ts)
	app := map[string]string{"Cookie": ck, "Origin": AppOrigin, "Content-Type": "application/json"}
	post := func(body string, h map[string]string) (int, map[string]any) {
		resp, b := send(t, ts, hreq{method: "POST", path: "/api/previews/hello/a/leftovers", body: body, h: h})
		var m map[string]any
		_ = json.Unmarshal([]byte(b), &m)
		return resp.StatusCode, m
	}
	// Web app only, like remove: the extension's token is refused.
	if st, _ := post(`{"containers":["pv-hello-a-migrate-1"]}`, map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}); st != 403 || len(f.calls) != 0 {
		t.Fatalf("extension token: %d %v", st, f.calls)
	}
	st, m := post(`{"containers":["pv-hello-a-migrate-1"]}`, app)
	if st != 200 || !strings.Contains(fmt.Sprint(m["message"]), "removed 1 leftover container") || !slices.Contains(f.calls, "leftovers hello/a pv-hello-a-migrate-1") {
		t.Fatalf("remove: %d %v %v", st, m, f.calls)
	}
	act, _ := m["activity"].(string)
	if a := waitAction(t, ts, ck, act); a.Kind != KindLeftovers || a.Target != "hello/a" {
		t.Fatalf("activity: %+v", a)
	}
	if st, m := post(`{"containers":["pv-hello-a-web-1"]}`, app); st != 409 || !strings.Contains(fmt.Sprint(m["error"]), "isn't a leftover") {
		t.Fatalf("not a leftover: %d %v", st, m)
	}
	if st, _ := post(`{}`, app); st != 400 {
		t.Fatalf("no containers: %d", st)
	}
	if st, _ := post(`{"containers":["x"]}`, map[string]string{"Origin": AppOrigin, "Content-Type": "application/json"}); st != 401 && st != 403 {
		t.Fatalf("without a session: %d", st)
	}
}

func TestDeleteData(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{method: "DELETE", path: "/api/data/volume:pv-old-thing_data", origin: ext, token: tok})
	if st != 200 || m["message"] != "deleted volume pv-old-thing_data" || !slices.Contains(f.calls, "delete volume:pv-old-thing_data") {
		t.Fatalf("delete: %d %v %v", st, m, f.calls)
	}
	act, _ := m["activity"].(string)
	if _, a := do(t, ts, req{path: "/api/activity/" + act, origin: ext, token: tok}); a["kind"] != KindDataDelete || a["target"] != "pv-old-thing_data" {
		t.Fatalf("activity: %v", a)
	}
	if st, m := do(t, ts, req{method: "DELETE", path: "/api/data/volume:pv-shop-main_pg", origin: ext, token: tok}); st != 409 || !strings.Contains(fmt.Sprint(m["error"]), "stop it first") {
		t.Fatalf("a running owner's: %d %v", st, m)
	}
	// An area's ID holds the provider's slash: it reaches the handler (and is refused there).
	if st, _ := do(t, ts, req{method: "DELETE", path: "/api/data/postgres:shop/main:pg:shop_checkout", origin: ext, token: tok}); st != 409 {
		t.Fatalf("area: %d", st)
	}
	if st, _ := do(t, ts, req{method: "DELETE", path: "/api/data/volume:pv-old-thing_data", origin: ext}); st != 401 {
		t.Fatalf("without a token: %d", st)
	}
}

func TestShareRoutes(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/auth/share", origin: ext, token: tok, body: `{"provider":"sso/main","service":"keycloak"}`})
	if st != 200 || m["message"] != "hello/a now uses sso/main's keycloak" || !slices.Contains(f.calls, "share hello/a auth=sso/main.keycloak") {
		t.Fatalf("share: %d %v %v", st, m, f.calls)
	}
	act, _ := m["activity"].(string)
	if _, a := do(t, ts, req{path: "/api/activity/" + act, origin: ext, token: tok}); a["kind"] != KindShare || a["target"] != "hello/a" || a["title"] != "Use sso/main's keycloak in hello/a" {
		t.Fatalf("activity: %v", a)
	}
	// The provider's service defaults to the same name.
	do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/keycloak/share", origin: ext, token: tok, body: `{"provider":"sso/main"}`})
	if f.calls[len(f.calls)-1] != "share hello/a keycloak=sso/main.keycloak" {
		t.Fatalf("calls %v", f.calls)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/keycloak/share", origin: ext, token: tok, body: `{}`}); st != 400 {
		t.Fatalf("no provider: %d", st)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/keycloak/share", origin: ext, token: tok, body: `{"provider":"hello/a"}`}); st != 409 {
		t.Fatalf("its own: %d", st)
	}
	if st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/keycloak/unshare", origin: ext, token: tok}); st != 200 || m["message"] != "hello/a runs its own keycloak again" {
		t.Fatalf("unshare: %d %v", st, m)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/services/keycloak/unshare", origin: ext}); st != 401 {
		t.Fatalf("without a token: %d", st)
	}
}

func TestDownTakesTwoSteps(t *testing.T) {
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/down", origin: ext, token: tok, body: `{"volumes":false}`})
	if st != 200 || m["done"] == true || m["token"] != "tok1" || f.removed {
		t.Fatalf("first call: %d %v removed=%v", st, m, f.removed)
	}
	items := m["deletions"].([]any)[0].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("list %v", items)
	}
	if st, _ := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/down", origin: ext, token: tok, body: `{"token":"forged"}`}); st == 200 || f.removed {
		t.Fatalf("forged token: %d removed=%v", st, f.removed)
	}
	st, m = do(t, ts, req{method: "POST", path: "/api/previews/hello/a/down", origin: ext, token: tok, body: `{"token":"tok1"}`})
	if st != 200 || m["done"] != true || !f.removed {
		t.Fatalf("second call: %d %v", st, m)
	}
}

func TestEvents(t *testing.T) {
	old := PollEvery
	PollEvery = 50 * time.Millisecond
	defer func() { PollEvery = old }()
	s, f, ts := setup(t)
	tok := pair(t, s, ts)
	hr, _ := http.NewRequest("GET", ts.URL+"/api/events", nil)
	hr.Header.Set("Origin", ext)
	hr.Header.Set("Authorization", "Bearer "+tok)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := http.DefaultClient.Do(hr.WithContext(ctx))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	next := func() string {
		for sc.Scan() {
			if l, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				return l
			}
		}
		t.Fatalf("stream ended: %v", sc.Err())
		return ""
	}
	if first := next(); !strings.Contains(first, `"running"`) {
		t.Fatalf("first snapshot %s", first)
	}
	f.mu.Lock()
	f.rows[0].State = "stopped"
	f.mu.Unlock()
	if second := next(); !strings.Contains(second, `"stopped"`) {
		t.Fatalf("change not sent: %s", second)
	}
}
