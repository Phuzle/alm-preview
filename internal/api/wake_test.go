package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// sleepy is a fake whose hello/b sleeps until woken.
type sleepy struct {
	fake
	mu     sync.Mutex
	status string
	wakes  int
	gate   chan struct{} // Wake waits on it
	err    error
}

func (f *sleepy) Sleep(ctx context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = preview.Sleeping
	return id + " is asleep", nil
}
func (f *sleepy) Wake(ctx context.Context, id string) (string, error) {
	f.mu.Lock()
	f.wakes++
	f.mu.Unlock()
	<-f.gate
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.status = "up"
	return id + " is awake", nil
}
func (f *sleepy) WakeTarget(host, path string, header, cookie func(string) string) (string, string) {
	if host != "b.hello.localhost" {
		return "", ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return "hello/b", f.status
}
func (f *sleepy) SleepIdle(ctx context.Context, now time.Time) ([]preview.IdleRow, error) {
	return nil, nil
}
func (f *sleepy) Rewake(ctx context.Context) []string { return nil }

func get(t *testing.T, ts *httptest.Server, host, accept string) (int, string, http.Header) {
	t.Helper()
	r, _ := http.NewRequest("GET", ts.URL+"/some/page", nil)
	r.Host = host
	if accept != "" {
		r.Header.Set("Accept", accept)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestWakePage(t *testing.T) {
	f := &sleepy{status: preview.Sleeping, gate: make(chan struct{})}
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })

	// Another hostname that leads nowhere is refused as before.
	if code, _, _ := get(t, ts, "evil.example", "text/html"); code != http.StatusForbidden {
		t.Errorf("unknown host: %d", code)
	}
	code, body, h := get(t, ts, "b.hello.localhost", "text/html,application/xhtml+xml")
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "Starting hello/b") || !strings.Contains(body, `http-equiv="refresh"`) {
		t.Errorf("starting page: %d %s", code, body)
	}
	if h.Get("Cache-Control") != "no-store" || h.Get("Retry-After") == "" {
		t.Errorf("headers: %v", h)
	}
	// A second request while starting doesn't start it again; a non-HTML
	// one gets plain text.
	code, body, _ = get(t, ts, "b.hello.localhost", "application/json")
	if code != http.StatusServiceUnavailable || !strings.Contains(body, "starting") {
		t.Errorf("plain: %d %s", code, body)
	}
	f.mu.Lock()
	if f.wakes != 1 {
		t.Errorf("wakes: %d", f.wakes)
	}
	f.mu.Unlock()
	close(f.gate)
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		st := f.status
		f.mu.Unlock()
		if st == "up" || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	// Just woken: a request that still reaches the API (the link is moving
	// back) gets the page again, without another wake.
	if code, _, _ := get(t, ts, "b.hello.localhost", "text/html"); code != http.StatusServiceUnavailable {
		t.Errorf("just woken: %d", code)
	}
	if f.wakes != 1 {
		t.Errorf("woken again: %d", f.wakes)
	}
	// The API's own hostname serves the dashboard (here: not built), never
	// the wake page.
	if code, body, _ := get(t, ts, Hostname, "text/html"); code != http.StatusServiceUnavailable || !strings.Contains(body, "bun run build") {
		t.Errorf("API host: %d", code)
	}
}

func TestWakeFailure(t *testing.T) {
	old := WakeRetry
	WakeRetry = 50 * time.Millisecond
	t.Cleanup(func() { WakeRetry = old })
	f := &sleepy{status: preview.Sleeping, gate: make(chan struct{}), err: errors.New("manifest not trusted")}
	close(f.gate)
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	get(t, ts, "b.hello.localhost", "text/html")
	time.Sleep(30 * time.Millisecond)
	_, body, _ := get(t, ts, "b.hello.localhost", "text/html")
	if !strings.Contains(body, "didn&#39;t start") || !strings.Contains(body, "manifest not trusted") {
		t.Errorf("failure page: %s", body)
	}
	time.Sleep(60 * time.Millisecond)
	get(t, ts, "b.hello.localhost", "text/html")
	time.Sleep(20 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.wakes != 2 {
		t.Errorf("after WakeRetry it should try again: %d wakes", f.wakes)
	}
}

func TestSleepWakeActions(t *testing.T) {
	f := &sleepy{status: "up", gate: make(chan struct{})}
	close(f.gate)
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	tok := pair(t, s, ts)
	code, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/b/sleep", origin: ext, token: tok})
	if code != 200 || !strings.Contains(m["message"].(string), "asleep") {
		t.Errorf("sleep: %d %v", code, m)
	}
	code, m = do(t, ts, req{method: "POST", path: "/api/previews/hello/b/wake", origin: ext, token: tok})
	if code != 200 || !strings.Contains(m["message"].(string), "awake") {
		t.Errorf("wake: %d %v", code, m)
	}
	// Without a Sleeper the actions don't exist.
	s2, _, ts2 := setup(t)
	tok2 := pair(t, s2, ts2)
	if code, _ := do(t, ts2, req{method: "POST", path: "/api/previews/hello/a/sleep", origin: ext, token: tok2}); code != 404 {
		t.Errorf("sleep without a Sleeper: %d", code)
	}
}
