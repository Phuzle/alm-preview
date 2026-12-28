package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// cachedFake is the fake backend with a read cache (Refresher).
type cachedFake struct {
	*fake
	refreshes   atomic.Int32
	invalidates atomic.Int32
}

func (c *cachedFake) Refresh(context.Context) error { c.refreshes.Add(1); return nil }
func (c *cachedFake) Invalidate()                   { c.invalidates.Add(1) }
func (c *cachedFake) DataAge() time.Duration        { return 1500 * time.Millisecond }

func TestHubUsesTheBackendsCache(t *testing.T) {
	old := PollEvery
	PollEvery = 20 * time.Millisecond
	defer func() { PollEvery = old }()
	b := &cachedFake{fake: &fake{rows: []preview.Row{{ID: "hello/a", State: "running"}}}}
	s := New(b, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	defer func() { ts.Close(); s.Close() }()
	setPort(s, ts)
	tok := pair(t, s, ts)

	// A listener joining polls (refresh, then load) but drops nothing.
	c := s.events.subscribe()
	defer s.events.unsubscribe(c)
	select {
	case <-c:
	case <-time.After(2 * time.Second):
		t.Fatal("no snapshot")
	}
	if b.refreshes.Load() == 0 {
		t.Fatal("the hub polled without refreshing the cache")
	}
	if n := b.invalidates.Load(); n != 0 {
		t.Fatalf("joining invalidated the cache %d times", n)
	}

	// An action drops it.
	if st, m := do(t, ts, req{method: "POST", path: "/api/previews/hello/a/stop?wait=1", origin: ext, token: tok}); st != 200 {
		t.Fatalf("stop: %d %v", st, m)
	}
	deadline := time.Now().Add(2 * time.Second)
	for b.invalidates.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("an action didn't invalidate the cache")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Reads say how old their data is.
	for _, path := range []string{"/api/previews", "/api/previews/hello/a"} {
		hr, _ := http.NewRequest("GET", ts.URL+path, nil)
		hr.Header.Set("Origin", ext)
		hr.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(hr)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get(AgeHeader); got != "1.5" {
			t.Errorf("%s: %s = %q, want 1.5", path, AgeHeader, got)
		}
	}
}
