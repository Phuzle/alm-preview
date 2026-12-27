package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// LogStream sends three lines, one of them HTML, and records its options.
func (f *fake) LogStream(ctx context.Context, id string, o preview.LogOptions, fn func(preview.LogLine) error) error {
	f.mu.Lock()
	f.logOpts = append(f.logOpts, o)
	f.mu.Unlock()
	for _, l := range []preview.LogLine{
		{Service: "web", Time: "2026-12-27T10:00:00.000000001Z", Text: "listening on :3000"},
		{Service: "api", Time: "2026-12-27T10:00:00.5Z", Text: `<script>alert(1)</script>`},
		{Service: "db", Time: "2026-12-27T10:00:01Z", Text: "ERROR: relation missing"},
	} {
		if err := fn(l); err != nil {
			return err
		}
	}
	return nil
}

var testApp = fstest.MapFS{
	"index.html":           {Data: []byte(`<!doctype html><script src="/theme.js"></script><div id="root"></div>`)},
	"assets/index-abc.js":  {Data: []byte(`console.log(1)`)},
	"assets/index-abc.css": {Data: []byte(`body{}`)},
	"favicon.svg":          {Data: []byte(`<svg/>`)},
}

func setupApp(t *testing.T) (*Server, *fake, *httptest.Server) {
	t.Helper()
	s, f, ts := setup(t)
	s.App = testApp
	return s, f, ts
}

type hreq struct {
	method, path, body string
	h                  map[string]string
}

func send(t *testing.T, ts *httptest.Server, r hreq) (*http.Response, string) {
	t.Helper()
	if r.method == "" {
		r.method = "GET"
	}
	hr, _ := http.NewRequest(r.method, ts.URL+r.path, strings.NewReader(r.body))
	for k, v := range r.h {
		if k == "Host" {
			hr.Host = v
			continue
		}
		hr.Header.Set(k, v)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestAppServing(t *testing.T) {
	_, _, ts := setupApp(t)
	cases := []struct {
		path, want, cache string
		code              int
	}{
		{"/", "id=\"root\"", "no-cache", 200},
		{"/index.html", "id=\"root\"", "no-cache", 200},
		{"/p/shop/checkout/logs", "id=\"root\"", "no-cache", 200},
		{"/settings", "id=\"root\"", "no-cache", 200},
		{"/assets/index-abc.js", "console.log", "public, max-age=31536000, immutable", 200},
		{"/favicon.svg", "<svg/>", "no-cache", 200},
		{"/assets/index-gone.js", "not found", "", 404},
		{"/assets/chunk", "not found", "", 404},
		{"/missing.png", "not found", "", 404},
	}
	for _, c := range cases {
		resp, body := send(t, ts, hreq{path: c.path})
		if resp.StatusCode != c.code || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %q", c.path, resp.StatusCode, body)
		}
		if c.cache != "" && resp.Header.Get("Cache-Control") != c.cache {
			t.Errorf("%s: Cache-Control %q", c.path, resp.Header.Get("Cache-Control"))
		}
		csp := resp.Header.Get("Content-Security-Policy")
		for _, d := range []string{"default-src 'self'", "script-src 'self';", "frame-ancestors 'none'", "style-src 'self' 'unsafe-inline'"} {
			if !strings.Contains(csp, d) {
				t.Errorf("%s: CSP %q lacks %s", c.path, csp, d)
			}
		}
		if strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
			t.Errorf("inline scripts allowed: %s", csp)
		}
	}
	if resp, _ := send(t, ts, hreq{path: "/assets/index-abc.js"}); !strings.Contains(resp.Header.Get("Content-Type"), "javascript") {
		t.Errorf("js type %q", resp.Header.Get("Content-Type"))
	}
	if resp, _ := send(t, ts, hreq{path: "/", h: map[string]string{"Host": "evil.example"}}); resp.StatusCode != 403 {
		t.Errorf("rebinding host: %d", resp.StatusCode)
	}
	if resp, _ := send(t, ts, hreq{method: "POST", path: "/"}); resp.StatusCode != 405 {
		t.Errorf("POST /: %d", resp.StatusCode)
	}
}

func TestAppNotBuilt(t *testing.T) {
	s, _, ts := setup(t)
	for _, app := range []any{nil, fstest.MapFS{}} {
		if app == nil {
			s.App = nil
		} else {
			s.App = app.(fstest.MapFS)
		}
		resp, body := send(t, ts, hreq{path: "/p/x/y"})
		if resp.StatusCode != 503 || !strings.Contains(body, "bun run build") {
			t.Errorf("not built: %d %s", resp.StatusCode, body)
		}
	}
	// The API works without the app.
	if resp, _ := send(t, ts, hreq{path: "/api/health", h: map[string]string{"Origin": ext}}); resp.StatusCode != 200 {
		t.Errorf("health: %d", resp.StatusCode)
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "/",
		"/":                         "/",
		"/p/shop/checkout/logs":     "/p/shop/checkout/logs",
		"/p/a/b/logs?svc=api&q=x":   "/p/a/b/logs?svc=api&q=x",
		"//evil.example/x":          "/",
		"/\\evil.example":           "/",
		"https://evil.example/":     "/",
		"javascript:alert(1)":       "/",
		"p/shop":                    "/",
		"/a\nSet-Cookie: x=y":       "/",
		"/%2F%2Fevil.example":       "/%2F%2Fevil.example",
		"/a?next=https://evil.test": "/a?next=https://evil.test",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// signIn opens a fresh sign-in link and returns the session cookie.
func signIn(t *testing.T, s *Server, ts *httptest.Server) string {
	t.Helper()
	sec, _, err := s.Pairing.NewLogin()
	if err != nil {
		t.Fatal(err)
	}
	resp, _ := send(t, ts, hreq{path: "/login?t=" + url.QueryEscape(sec)})
	for _, c := range resp.Cookies() {
		if c.Name == SessionCookie && c.Value != "" {
			return c.Value
		}
	}
	t.Fatalf("no session cookie: %d %v", resp.StatusCode, resp.Header)
	return ""
}

func TestLogin(t *testing.T) {
	s, _, ts := setupApp(t)
	sec, _, _ := s.Pairing.NewLogin()
	resp, _ := send(t, ts, hreq{path: "/login?t=" + url.QueryEscape(sec) + "&next=" + url.QueryEscape("/p/shop/checkout/logs?svc=api")})
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/p/shop/checkout/logs?svc=api" {
		t.Fatalf("login: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	raw := resp.Header.Get("Set-Cookie")
	for _, want := range []string{SessionCookie + "=pvs_", "Path=/", "HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(raw, want) {
			t.Errorf("cookie %q lacks %s", raw, want)
		}
	}
	if strings.Contains(strings.ToLower(raw), "domain") {
		t.Errorf("cookie has a Domain: %q", raw)
	}
	// The link works once.
	if resp, body := send(t, ts, hreq{path: "/login?t=" + url.QueryEscape(sec)}); resp.StatusCode != 401 || !strings.Contains(body, "alm pv dashboard") {
		t.Errorf("reused link: %d", resp.StatusCode)
	}
	if resp, _ := send(t, ts, hreq{path: "/login?t=pvl_made_up"}); resp.StatusCode != 401 || resp.Header.Get("Set-Cookie") != "" {
		t.Errorf("made-up link: %d", resp.StatusCode)
	}
	// An old link in a signed-in browser just goes on.
	cookie := strings.TrimPrefix(strings.Split(raw, ";")[0], SessionCookie+"=")
	resp, _ = send(t, ts, hreq{path: "/login?t=" + url.QueryEscape(sec) + "&next=/settings", h: map[string]string{"Cookie": SessionCookie + "=" + cookie}})
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/settings" {
		t.Errorf("old link, signed in: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// next never leaves the site.
	sec2, _, _ := s.Pairing.NewLogin()
	resp, _ = send(t, ts, hreq{path: "/login?t=" + url.QueryEscape(sec2) + "&next=" + url.QueryEscape("//evil.example/")})
	if resp.Header.Get("Location") != "/" {
		t.Errorf("open redirect: %q", resp.Header.Get("Location"))
	}
}

func TestSessionAuth(t *testing.T) {
	s, f, ts := setupApp(t)
	tok := pair(t, s, ts)
	ck := SessionCookie + "=" + signIn(t, s, ts)
	same := map[string]string{"Cookie": ck, "Sec-Fetch-Site": "same-origin"}
	with := func(m map[string]string, kv ...string) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			out[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] == "" {
				delete(out, kv[i])
			} else {
				out[kv[i]] = kv[i+1]
			}
		}
		return out
	}
	cases := []struct {
		name string
		r    hreq
		want int
	}{
		{"app read", hreq{path: "/api/previews", h: same}, 200},
		{"app session", hreq{path: "/api/session", h: same}, 200},
		{"no cookie", hreq{path: "/api/previews", h: map[string]string{"Sec-Fetch-Site": "same-origin"}}, 401},
		{"made-up cookie", hreq{path: "/api/previews", h: with(same, "Cookie", SessionCookie+"=pvs_nope")}, 401},
		{"from a preview (same-site)", hreq{path: "/api/previews", h: with(same, "Sec-Fetch-Site", "same-site")}, 403},
		{"cross-site read", hreq{path: "/api/previews", h: with(same, "Sec-Fetch-Site", "cross-site")}, 403},
		{"preview page's fetch", hreq{path: "/api/previews", h: with(same, "Origin", "https://shop.localhost", "Sec-Fetch-Site", "same-site")}, 403},
		{"change from the app", hreq{method: "POST", path: "/api/previews/hello/a/stop", h: with(same, "Origin", AppOrigin)}, 200},
		{"change, no Origin", hreq{method: "POST", path: "/api/previews/hello/a/stop", h: same}, 403},
		{"change from a preview", hreq{method: "POST", path: "/api/previews/hello/a/stop", h: with(same, "Origin", "https://shop.localhost")}, 403},
		{"cookie from the extension's origin", hreq{method: "POST", path: "/api/previews/hello/a/stop", h: with(same, "Origin", ext)}, 401},
		{"token from the app's origin", hreq{path: "/api/previews", h: map[string]string{"Origin": AppOrigin, "Authorization": "Bearer " + tok}}, 401},
		{"token from the extension", hreq{path: "/api/session", h: map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}}, 200},
		{"bad theme", hreq{method: "PUT", path: "/api/settings", body: `{"theme":"pink"}`, h: with(same, "Origin", AppOrigin)}, 400},
		{"logout from elsewhere", hreq{method: "POST", path: "/api/logout", h: with(same, "Origin", ext)}, 403},
	}
	for _, c := range cases {
		if resp, body := send(t, ts, c.r); resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, resp.StatusCode, c.want, body)
		}
	}
	if n := strings.Count(strings.Join(f.calls, ","), "stop"); n != 1 {
		t.Errorf("stop ran %d times: %v", n, f.calls)
	}
	_, body := send(t, ts, hreq{path: "/api/session", h: same})
	var si SessionInfo
	if json.Unmarshal([]byte(body), &si); !si.SignedIn || si.Via != "cookie" {
		t.Errorf("session %s", body)
	}
	// Signing out ends the session for good.
	resp, _ := send(t, ts, hreq{method: "POST", path: "/api/logout", h: with(same, "Origin", AppOrigin)})
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Set-Cookie"), "Max-Age=0") {
		t.Errorf("logout: %d %q", resp.StatusCode, resp.Header.Get("Set-Cookie"))
	}
	if resp, _ := send(t, ts, hreq{path: "/api/previews", h: same}); resp.StatusCode != 401 {
		t.Errorf("after logout: %d", resp.StatusCode)
	}
}

func TestThemeAndSettings(t *testing.T) {
	s, _, ts := setupApp(t)
	_, js := send(t, ts, hreq{path: "/theme.js"})
	if !strings.Contains(js, `var t="system"`) {
		t.Fatalf("default theme.js: %s", js)
	}
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin", "Origin": AppOrigin}
	if resp, body := send(t, ts, hreq{method: "PUT", path: "/api/settings", body: `{"theme":"dark"}`, h: h}); resp.StatusCode != 200 || !strings.Contains(body, `"dark"`) {
		t.Fatalf("put: %d %s", resp.StatusCode, body)
	}
	resp, js := send(t, ts, hreq{path: "/theme.js"})
	if !strings.Contains(js, `var t="dark"`) || resp.Header.Get("Cache-Control") != "no-cache" || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") {
		t.Fatalf("theme.js after dark: %v %s", resp.Header, js)
	}
	if _, body := send(t, ts, hreq{path: "/api/settings", h: h}); !strings.Contains(body, `"theme":"dark"`) {
		t.Fatalf("get: %s", body)
	}
}

// events reads an event stream's "event:" and "data:" pairs.
func events(t *testing.T, ts *httptest.Server, path string, h map[string]string) (func() (string, string), func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	hr, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+path, nil)
	for k, v := range h {
		hr.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("%s: %d", path, resp.StatusCode)
	}
	sc := bufio.NewScanner(resp.Body)
	next := func() (string, string) {
		name := ""
		for sc.Scan() {
			l := sc.Text()
			if v, ok := strings.CutPrefix(l, "event: "); ok {
				name = v
			}
			if v, ok := strings.CutPrefix(l, "data: "); ok {
				return name, v
			}
		}
		t.Fatalf("stream ended: %v", sc.Err())
		return "", ""
	}
	return next, func() { cancel(); resp.Body.Close() }
}

func TestAppEvents(t *testing.T) {
	old, oldPing := PollEvery, AppPingEvery
	PollEvery, AppPingEvery = 30*time.Millisecond, 200*time.Millisecond
	// Restored after the server closes (cleanups run last-in first-out).
	t.Cleanup(func() { PollEvery, AppPingEvery = old, oldPing })
	s, f, ts := setupApp(t)
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin"}
	next, stop := events(t, ts, "/api/app/events", h)
	defer stop()
	want := func(kind, path string) {
		t.Helper()
		for i := 0; i < 20; i++ {
			name, data := next()
			if name != "stale" {
				continue
			}
			var st Stale
			if err := json.Unmarshal([]byte(data), &st); err != nil {
				t.Fatal(err)
			}
			if st.Kind == kind && strings.Contains(strings.Join(st.Paths, " "), path) {
				return
			}
		}
		t.Fatalf("no stale %s %s", kind, path)
	}
	want("previews", "/api/previews")
	f.mu.Lock()
	f.rows[0].State = "failed"
	f.mu.Unlock()
	want("previews", "/api/previews/hello/a")
	hp := map[string]string{"Cookie": h["Cookie"], "Origin": AppOrigin}
	send(t, ts, hreq{method: "PUT", path: "/api/settings", body: `{"theme":"light"}`, h: hp})
	want("settings", "/api/settings")
	for i := 0; ; i++ {
		if name, _ := next(); name == "ping" {
			break
		}
		if i > 20 {
			t.Fatal("no ping")
		}
	}
	// alm's proxy buffers an answer with a Content-Length: streams never have one.
	hr, _ := http.NewRequest("GET", ts.URL+"/api/app/events", nil)
	for k, v := range h {
		hr.Header.Set(k, v)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if resp, err := http.DefaultClient.Do(hr.WithContext(ctx)); err == nil {
		if resp.ContentLength != -1 || resp.Header.Get("Content-Length") != "" {
			t.Errorf("event stream has a length: %d", resp.ContentLength)
		}
		resp.Body.Close()
	}
	cancel()
}

func TestDiff(t *testing.T) {
	a := &Snapshot{Previews: []preview.Row{{ID: "p/a", State: "running"}, {ID: "p/b", State: "running"}}}
	b := &Snapshot{Previews: []preview.Row{{ID: "p/a", State: "running"}, {ID: "p/c", State: "starting"}}}
	st := diff(a, b)
	got := strings.Join(st.Paths, " ")
	for _, want := range []string{"/api/previews", "/api/previews/p/c", "/api/previews/p/b"} {
		if !strings.Contains(got, want) {
			t.Errorf("diff %q lacks %s", got, want)
		}
	}
	if strings.Contains(got, "p/a") {
		t.Errorf("unchanged row listed: %q", got)
	}
	if st := diff(a, a); len(st.Paths) != 0 {
		t.Errorf("no change: %v", st.Paths)
	}
	c := &Snapshot{Previews: a.Previews, Routes: []preview.RuleRow{{Project: "p"}}}
	if st := diff(a, c); st.Kind != "routes" || !strings.Contains(strings.Join(st.Paths, " "), "/api/routes") {
		t.Errorf("routes: %+v", st)
	}
}

func TestLogStream(t *testing.T) {
	s, f, ts := setupApp(t)
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin"}
	resp, body := send(t, ts, hreq{path: "/api/previews/hello/a/logs/stream?tail=99999&since=2026-12-27T10:00:00.5Z", h: h})
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("stream: %d %v", resp.StatusCode, resp.Header)
	}
	// alm's proxy buffers an answer with a Content-Length: streams never have one.
	if resp.Header.Get("Content-Length") != "" || resp.ContentLength != -1 {
		t.Errorf("log stream has a length: %q", resp.Header.Get("Content-Length"))
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines %q", lines)
	}
	var l LogEvent
	json.Unmarshal([]byte(lines[1]), &l)
	if l.Service != "api" || l.Text != `<script>alert(1)</script>` || l.Time == "" {
		t.Errorf("line %+v", l)
	}
	json.Unmarshal([]byte(lines[3]), &l)
	if l.Kind != "end" {
		t.Errorf("last %+v", l)
	}
	o := f.logOpts[0]
	if o.Tail != LogTailMax || !o.Follow || o.Since.Format(time.RFC3339Nano) != "2026-12-27T10:00:00.5Z" {
		t.Errorf("options %+v", o)
	}
	send(t, ts, hreq{path: "/api/previews/hello/a/logs/stream?follow=0", h: h})
	if o := f.logOpts[1]; o.Tail != 500 || o.Follow || !o.Since.IsZero() {
		t.Errorf("default options %+v", o)
	}
	if resp, _ := send(t, ts, hreq{path: "/api/previews/hello/a/logs/stream?since=yesterday", h: h}); resp.StatusCode != 400 {
		t.Errorf("bad since: %d", resp.StatusCode)
	}
	if resp, _ := send(t, ts, hreq{path: "/api/previews/hello/zz/logs/stream", h: h}); resp.StatusCode != 404 {
		t.Errorf("unknown preview: %d", resp.StatusCode)
	}
	if resp, _ := send(t, ts, hreq{path: "/api/previews/hello/a/logs/stream", h: map[string]string{"Sec-Fetch-Site": "same-origin"}}); resp.StatusCode != 401 {
		t.Errorf("signed out: %d", resp.StatusCode)
	}
}
