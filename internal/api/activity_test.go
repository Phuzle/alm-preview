package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestActivityLog(t *testing.T) {
	var mu sync.Mutex
	var got []Stale
	l := NewActivityLog(func(st Stale) { mu.Lock(); got = append(got, st); mu.Unlock() })
	l.throttle = 10 * time.Millisecond
	a := l.Start(KindWake, "shop/a", WhoApp)
	b := l.Start(KindStop, "shop/b", WhoExtension)
	a.Progress("\x1b[32m Container shop-a-web-1  Starting\x1b[0m\n")
	time.Sleep(40 * time.Millisecond)
	if e, _ := l.Get(a.ID()); e.Progress != "Container shop-a-web-1  Starting" {
		t.Errorf("progress %q", e.Progress)
	}
	b.Finish("shop/b stopped", nil)
	b.Finish("again", errors.New("ignored"))
	list := l.List()
	if list.Running != 1 || list.Entries[0].ID != a.ID() || list.Entries[1].Outcome != OK || list.Entries[1].Message != "shop/b stopped" {
		t.Fatalf("list %+v", list)
	}
	a.Finish("", errors.New("compose failed: port taken\nlots of output"))
	e, _ := l.Get(a.ID())
	if e.Outcome != Failed || e.Error != "compose failed: port taken" || e.Progress != "" || e.Finished.IsZero() {
		t.Errorf("failed entry %+v", e)
	}
	// Finished ones: the latest started first.
	if list := l.List(); list.Entries[0].ID != b.ID() || list.Running != 0 {
		t.Errorf("order %+v", list.Entries)
	}
	mu.Lock()
	kinds := map[string]bool{}
	for _, st := range got {
		kinds[st.Kind] = true
		if st.Paths[0] != "/api/activity" || len(st.Paths) < 2 {
			t.Errorf("stale paths %v", st.Paths)
		}
	}
	mu.Unlock()
	if !kinds["activity"] || len(got) < 5 {
		t.Errorf("notified %d times: %v", len(got), got)
	}
}

func TestActivityTrim(t *testing.T) {
	l := NewActivityLog(nil)
	keep := l.Start(KindWake, "x/keep", WhoService) // running: never trimmed
	for i := 0; i < MaxActivity+50; i++ {
		l.Record(KindSleep, fmt.Sprintf("x/%d", i), WhoService, time.Now(), "ok", nil)
	}
	list := l.List()
	if len(list.Entries) != MaxActivity || list.Entries[0].ID != keep.ID() {
		t.Fatalf("%d entries, first %s", len(list.Entries), list.Entries[0].Target)
	}
	if list.Entries[1].Target != fmt.Sprintf("x/%d", MaxActivity+49) {
		t.Errorf("newest finished: %s", list.Entries[1].Target)
	}
}

func TestOneLineAndWriter(t *testing.T) {
	if s := oneLine(strings.Repeat("é", 300), 10); len([]rune(s)) != 10 || !strings.HasSuffix(s, "…") {
		t.Errorf("cut %q", s)
	}
	var lines []string
	ctx := WithProgress(context.Background(), func(s string) { lines = append(lines, oneLine(s, 200)) })
	w := ProgressWriter(ctx)
	fmt.Fprint(w, "one\ntw")
	fmt.Fprint(w, "o\r")
	if strings.Join(lines, ",") != "one,two" {
		t.Errorf("lines %v", lines)
	}
	if ProgressWriter(context.Background()) != nil {
		t.Error("writer without a progress function")
	}
}

// gated is a Backend whose start waits for its gate, and fails on demand.
type gated struct {
	*fake
	gate chan struct{}
	fail error
}

func (g *gated) Start(ctx context.Context, id string) (string, error) {
	if w := ProgressWriter(ctx); w != nil {
		fmt.Fprintln(w, " Container pv-hello-a-web-1  Starting")
	}
	<-g.gate
	if g.fail != nil {
		return "", g.fail
	}
	return g.fake.Start(ctx, id)
}

func TestActionActivity(t *testing.T) {
	f := &fake{}
	g := &gated{fake: f, gate: make(chan struct{})}
	s := New(g, t.TempDir(), []string{ext}, "test")
	s.App = testApp
	ts := newTS(t, s)
	tok := pair(t, s, ts)
	ck := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin", "Origin": AppOrigin}

	// wait=0 answers at once; the action goes on in the service.
	resp, body := send(t, ts, hreq{method: "POST", path: "/api/previews/hello/a/start?wait=0", h: ck})
	var ar ActionResult
	json.Unmarshal([]byte(body), &ar)
	if resp.StatusCode != 202 || ar.Activity == "" || !ar.Running {
		t.Fatalf("wait=0: %d %s", resp.StatusCode, body)
	}
	// A second action on the same preview is refused while it runs.
	code, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/stop", origin: ext, token: tok})
	if code != 409 || m["activity"] != ar.Activity {
		t.Errorf("busy: %d %v", code, m)
	}
	resp, body = send(t, ts, hreq{path: "/api/activity/" + ar.Activity, h: ck})
	var a Activity
	json.Unmarshal([]byte(body), &a)
	if a.Outcome != Running || a.Who != WhoApp || a.Kind != KindStart || a.Target != "hello/a" {
		t.Errorf("running entry: %d %s", resp.StatusCode, body)
	}
	waitFor(t, func() bool { a, _ := s.Activity.Get(ar.Activity); return strings.Contains(a.Progress, "Starting") })
	close(g.gate)
	waitFor(t, func() bool { a, _ := s.Activity.Get(ar.Activity); return a.Outcome == OK })

	// By default the answer waits, and carries the ID; the extension is "extension".
	code, m = do(t, ts, req{method: "POST", path: "/api/previews/hello/a/start", origin: ext, token: tok})
	if code != 200 || m["message"] != "hello/a started" || m["activity"] == "" {
		t.Fatalf("start: %d %v", code, m)
	}
	if a, _ := s.Activity.Get(m["activity"].(string)); a.Who != WhoExtension || a.Outcome != OK {
		t.Errorf("extension's entry %+v", a)
	}
	// A failure answers the error with the ID, and the log keeps it short.
	g.fail = errors.New("docker compose start: exit 1\nverbose output")
	code, m = do(t, ts, req{method: "POST", path: "/api/previews/hello/a/start", origin: ext, token: tok})
	if code != 500 || m["activity"] == nil {
		t.Fatalf("failure: %d %v", code, m)
	}
	if a, _ := s.Activity.Get(m["activity"].(string)); a.Outcome != Failed || a.Error != "docker compose start: exit 1" {
		t.Errorf("failed entry %+v", a)
	}
	g.fail = nil
	// Restart is stop then start.
	code, m = do(t, ts, req{method: "POST", path: "/api/previews/hello/a/restart", origin: ext, token: tok})
	if code != 200 || m["message"] != "hello/a restarted" {
		t.Errorf("restart: %d %v", code, m)
	}
	// The list: newest first, nothing running.
	_, body = send(t, ts, hreq{path: "/api/activity", h: ck})
	var list ActivityList
	json.Unmarshal([]byte(body), &list)
	if list.Running != 0 || len(list.Entries) != 4 || list.Entries[0].Kind != KindRestart {
		t.Errorf("list %s", body)
	}
	if resp, _ := send(t, ts, hreq{path: "/api/activity/nope", h: ck}); resp.StatusCode != 404 {
		t.Errorf("unknown activity: %d", resp.StatusCode)
	}
	// Reads need the session or a token too.
	if resp, _ := send(t, ts, hreq{path: "/api/activity", h: map[string]string{"Sec-Fetch-Site": "same-origin"}}); resp.StatusCode != 401 {
		t.Errorf("activity without a session: %d", resp.StatusCode)
	}
}

func TestActivityEvents(t *testing.T) {
	s, _, ts := setupApp(t)
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin"}
	next, stop := events(t, ts, "/api/app/events", h)
	defer stop()
	hr, _ := http.NewRequest("POST", ts.URL+"/api/previews/hello/a/stop", nil)
	hr.Header.Set("Cookie", h["Cookie"])
	hr.Header.Set("Origin", AppOrigin)
	go func() {
		if resp, err := http.DefaultClient.Do(hr); err == nil {
			resp.Body.Close()
		}
	}()
	for i := 0; i < 20; i++ {
		name, data := next()
		var st Stale
		json.Unmarshal([]byte(data), &st)
		if name == "stale" && st.Kind == "activity" && st.Paths[0] == "/api/activity" {
			return
		}
	}
	t.Fatal("no activity event")
}

func TestSettingsFields(t *testing.T) {
	s, _, ts := setupApp(t)
	tok := pair(t, s, ts)
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin", "Origin": AppOrigin}
	var st Settings
	_, body := send(t, ts, hreq{path: "/api/settings", h: h})
	json.Unmarshal([]byte(body), &st)
	if st != DefaultSettings {
		t.Fatalf("defaults %s", body)
	}
	resp, body := send(t, ts, hreq{method: "PUT", path: "/api/settings", body: `{"banner":true,"shortcuts":false,"sleep_after":"2h"}`, h: h})
	json.Unmarshal([]byte(body), &st)
	if resp.StatusCode != 200 || !st.Banner || st.Shortcuts || st.SleepAfter != "2h" || st.Theme != "system" {
		t.Fatalf("put: %d %s", resp.StatusCode, body)
	}
	// The autosleep default is config.json's, the same as `alm pv autosleep`.
	b, _ := os.ReadFile(filepath.Join(s.Home, "config.json"))
	if !strings.Contains(string(b), `"sleep_after": "2h"`) && !strings.Contains(string(b), `"sleep_after":"2h"`) {
		t.Errorf("config.json: %s", b)
	}
	// A field left out keeps its value; "off" turns autosleep off.
	send(t, ts, hreq{method: "PUT", path: "/api/settings", body: `{"theme":"dark","sleep_after":"off"}`, h: h})
	_, body = send(t, ts, hreq{path: "/api/settings", h: h})
	json.Unmarshal([]byte(body), &st)
	if !st.Banner || st.Shortcuts || st.SleepAfter != "off" || st.Theme != "dark" {
		t.Errorf("after second put: %s", body)
	}
	for _, bad := range []string{`{"sleep_after":"soon"}`, `{"sleep_after":"10s"}`, `{"theme":"pink"}`, `{"banner":"yes"}`} {
		if resp, body := send(t, ts, hreq{method: "PUT", path: "/api/settings", body: bad, h: h}); resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", bad, resp.StatusCode, body)
		}
	}
	// The extension reads the banner with its token.
	code, m := do(t, ts, req{path: "/api/settings", origin: ext, token: tok})
	if code != 200 || m["banner"] != true {
		t.Errorf("extension read: %d %v", code, m)
	}
	// Changes from a preview's page or without the exact Origin are refused.
	for _, o := range []string{"", "https://shop.localhost", "https://preview.localhost.evil.example"} {
		hh := map[string]string{"Cookie": h["Cookie"], "Sec-Fetch-Site": "same-origin"}
		if o != "" {
			hh["Origin"] = o
		}
		if resp, _ := send(t, ts, hreq{method: "PUT", path: "/api/settings", body: `{"banner":false}`, h: hh}); resp.StatusCode == 200 {
			t.Errorf("origin %q changed settings", o)
		}
	}
}

func TestPairingFromDashboard(t *testing.T) {
	s, _, ts := setupApp(t)
	tok := pair(t, s, ts)
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin", "Origin": AppOrigin}
	// The list has no hashes.
	_, body := send(t, ts, hreq{path: "/api/pairing", h: h})
	var pi PairingInfo
	json.Unmarshal([]byte(body), &pi)
	if len(pi.Browsers) != 1 || pi.Browsers[0].Name != "chrome" || strings.Contains(body, "hash") || pi.Browsers[0].This {
		t.Fatalf("list %s", body)
	}
	// The extension sees which one it is.
	code, m := do(t, ts, req{path: "/api/pairing", origin: ext, token: tok})
	if code != 200 || !strings.Contains(fmt.Sprint(m["browsers"]), "this:true") {
		t.Errorf("extension's list: %d %v", code, m)
	}
	// Only the dashboard hands out codes.
	if code, _ := do(t, ts, req{method: "POST", path: "/api/pairing/code", origin: ext, token: tok}); code != 403 {
		t.Errorf("code from the extension: %d", code)
	}
	if resp, _ := send(t, ts, hreq{method: "POST", path: "/api/pairing/code", h: map[string]string{"Cookie": h["Cookie"], "Origin": "https://shop.localhost"}}); resp.StatusCode == 200 {
		t.Errorf("code from a preview's page: %d", resp.StatusCode)
	}
	resp, body := send(t, ts, hreq{method: "POST", path: "/api/pairing/code", h: h})
	var pc PairCode
	json.Unmarshal([]byte(body), &pc)
	if resp.StatusCode != 200 || len(pc.Code) != 9 || pc.Code[4] != '-' || time.Until(pc.Expires) < 4*time.Minute {
		t.Fatalf("code: %d %s", resp.StatusCode, body)
	}
	// The popup types it.
	code, m = do(t, ts, req{method: "POST", path: "/api/pair", origin: ext, body: `{"code":"` + strings.ToLower(pc.Code) + `","name":"laptop"}`})
	if code != 200 {
		t.Fatalf("redeem: %d %v", code, m)
	}
	_, body = send(t, ts, hreq{path: "/api/pairing", h: h})
	json.Unmarshal([]byte(body), &pi)
	if len(pi.Browsers) != 2 || pi.Pending != 0 {
		t.Fatalf("after pairing: %s", body)
	}
	// Remove one: its token stops working.
	if code, _ := do(t, ts, req{method: "DELETE", path: "/api/pairing/" + pi.Browsers[0].ID, origin: ext, token: tok}); code != 403 {
		t.Errorf("unpair another from the extension: %d", code)
	}
	if resp, body := send(t, ts, hreq{method: "DELETE", path: "/api/pairing/" + pi.Browsers[0].ID, h: h}); resp.StatusCode != 200 {
		t.Fatalf("remove: %d %s", resp.StatusCode, body)
	}
	if code, _ := do(t, ts, req{path: "/api/previews", origin: ext, token: tok}); code != 401 {
		t.Errorf("removed token still works: %d", code)
	}
	if resp, _ := send(t, ts, hreq{method: "DELETE", path: "/api/pairing/nope", h: h}); resp.StatusCode != 404 {
		t.Errorf("remove unknown: %d", resp.StatusCode)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func newTS(t *testing.T, s *Server) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	return ts
}

func TestActivityRun(t *testing.T) {
	l := NewActivityLog(nil)
	gate := make(chan struct{})
	id := l.Run(KindRemove, "shop/a", "Remove shop/a and its data", func(ctx context.Context) (string, error) {
		fmt.Fprintln(ProgressWriter(ctx), "Container pv-shop-a-web-1  Removing")
		<-gate
		return "removed shop/a", nil
	})
	waitFor(t, func() bool { a, _ := l.Get(id); return a.Progress != "" })
	if a, _ := l.Get(id); a.Outcome != Running || a.Title != "Remove shop/a and its data" || a.Who != WhoApp || a.Kind != KindRemove {
		t.Fatalf("running %+v", a)
	}
	close(gate)
	waitFor(t, func() bool { a, _ := l.Get(id); return a.Outcome == OK && a.Message == "removed shop/a" })
	id = l.Run(KindSharedRestart, "keycloak", "", func(ctx context.Context) (string, error) { return "", errors.New("no such service") })
	waitFor(t, func() bool { a, _ := l.Get(id); return a.Outcome == Failed && a.Error == "no such service" })
}
