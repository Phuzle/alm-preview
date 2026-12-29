package preview

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
)

// fakePS counts docker ps calls; each blocks until release is closed
// (when set) and answers with the call's number as the project name.
type fakePS struct {
	calls   atomic.Int32
	release chan struct{}
	err     error
}

func (f *fakePS) ps(ctx context.Context) (map[string][]dock.Container, error) {
	n := f.calls.Add(1)
	if f.release != nil {
		<-f.release
	}
	if f.err != nil {
		return nil, f.err
	}
	return map[string][]dock.Container{"p": {{Name: "c", Number: string(rune('0' + n))}}}, nil
}

func testCache(f *fakePS) *Cache {
	return &Cache{
		TTL: time.Hour,
		ps:  f.ps,
		routes: func(context.Context) (map[string]alm.Route, error) {
			return map[string]alm.Route{}, nil
		},
		group: func(context.Context, string) ([]alm.Route, error) { return nil, nil },
		stats: func(context.Context, []string) map[string]string { return map[string]string{"c": "1MiB"} },
	}
}

func number(t *testing.T, c *Cache, fresh bool) string {
	t.Helper()
	all, err := c.containers(context.Background(), fresh)
	if err != nil {
		t.Fatal(err)
	}
	return all["p"][0].Number
}

func TestCacheSingleFlight(t *testing.T) {
	f := &fakePS{release: make(chan struct{})}
	c := testCache(f)
	var wg sync.WaitGroup
	got := make([]string, 20)
	for i := range got {
		wg.Go(func() { got[i] = number(t, c, false) })
	}
	time.Sleep(20 * time.Millisecond) // all twenty are waiting
	close(f.release)
	wg.Wait()
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("20 cold reads ran docker ps %d times, want 1", n)
	}
	for _, g := range got {
		if g != "1" {
			t.Fatalf("a reader got %q, want the shared load's answer", g)
		}
	}
	// Warm: no more calls.
	for range 5 {
		number(t, c, false)
	}
	if n := f.calls.Load(); n != 1 {
		t.Fatalf("warm reads ran docker ps: %d calls", n)
	}
}

func TestCacheServesOldDataWhileItRefreshes(t *testing.T) {
	f := &fakePS{}
	c := testCache(f)
	c.TTL = time.Millisecond
	if got := number(t, c, false); got != "1" {
		t.Fatal(got)
	}
	time.Sleep(5 * time.Millisecond)
	f.release = make(chan struct{}) // the refresh hangs until released
	start := time.Now()
	if got := number(t, c, false); got != "1" {
		t.Fatalf("an old entry: got %q, want the old answer at once", got)
	}
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Fatalf("a read of old data waited %s for the refresh", took)
	}
	// While the refresh hangs, more reads get the old answer and start no
	// other refresh. (Counted now: once it lands, the new entry is past the
	// 1 ms TTL too, and the next read rightly refreshes again.)
	deadline := time.Now().Add(time.Second)
	for f.calls.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the background refresh never started")
		}
		time.Sleep(time.Millisecond)
	}
	for range 5 {
		if got := number(t, c, false); got != "1" {
			t.Fatalf("during the refresh: got %q, want the old answer", got)
		}
	}
	if n := f.calls.Load(); n != 2 {
		t.Fatalf("docker ps ran %d times, want 2 (one refresh, however many reads)", n)
	}
	close(f.release)
	deadline = time.Now().Add(time.Second)
	for number(t, c, false) != "2" {
		if time.Now().After(deadline) {
			t.Fatal("the background refresh never landed")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCacheWaitsWhenOlderThanMaxAge(t *testing.T) {
	f := &fakePS{}
	c := testCache(f)
	c.TTL = time.Millisecond
	c.MaxAge = 20 * time.Millisecond
	if got := number(t, c, false); got != "1" {
		t.Fatal(got)
	}
	time.Sleep(30 * time.Millisecond) // idle: nobody polled
	f.release = make(chan struct{})
	got := make(chan string, 1)
	go func() { got <- number(t, c, false) }()
	select {
	case v := <-got:
		t.Fatalf("a read of data older than MaxAge answered %q without waiting", v)
	case <-time.After(30 * time.Millisecond):
	}
	close(f.release)
	select {
	case v := <-got:
		if v != "2" {
			t.Fatalf("after the load: got %q, want the new answer", v)
		}
	case <-time.After(time.Second):
		t.Fatal("the read never got the new load")
	}
}

func TestCacheFreshWaitsForANewLoad(t *testing.T) {
	f := &fakePS{}
	c := testCache(f)
	number(t, c, false)
	if got := number(t, c, true); got != "2" {
		t.Fatalf("a fresh read got %q, want a new load", got)
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := number(t, c, false); got != "3" {
		t.Fatalf("after Refresh got %q", got)
	}
}

func TestCacheInvalidate(t *testing.T) {
	f := &fakePS{}
	c := testCache(f)
	number(t, c, false)
	c.Invalidate()
	if got := number(t, c, false); got != "2" {
		t.Fatalf("after Invalidate got %q, want a new load", got)
	}

	// Invalidated while a load runs: the reader gets a load started after.
	f.release = make(chan struct{})
	c.Invalidate()
	done := make(chan string)
	go func() { done <- number(t, c, false) }()
	time.Sleep(20 * time.Millisecond)
	c.Invalidate()
	close(f.release)
	if got := <-done; got != "4" {
		t.Fatalf("a read across Invalidate got %q, want the load after it", got)
	}
}

func TestCacheDoesNotKeepErrors(t *testing.T) {
	f := &fakePS{err: errors.New("docker: no")}
	c := testCache(f)
	if _, err := c.containers(context.Background(), false); err == nil {
		t.Fatal("want the error")
	}
	f.err = nil
	if got := number(t, c, false); got != "2" {
		t.Fatalf("after an error got %q, want a new load", got)
	}
}

func TestCacheReaderGivesUpWithItsContext(t *testing.T) {
	f := &fakePS{release: make(chan struct{})}
	defer close(f.release)
	c := testCache(f)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.containers(ctx, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestCacheMemoryNeverWaits(t *testing.T) {
	c := testCache(&fakePS{})
	release := make(chan struct{})
	var calls atomic.Int32
	c.stats = func(context.Context, []string) map[string]string {
		calls.Add(1)
		<-release
		return map[string]string{"c": "5MiB"}
	}
	start := time.Now()
	if m := c.memory([]string{"c"}); m != nil {
		t.Fatalf("first read: %v, want nothing yet", m)
	}
	c.memory([]string{"c"}) // a second read while stats runs starts no other
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Fatalf("memory waited %s", took)
	}
	close(release)
	deadline := time.Now().Add(time.Second)
	for c.memory([]string{"c"})["c"] != "5MiB" {
		if time.Now().After(deadline) {
			t.Fatal("memory never arrived")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("docker stats ran %d times within MemoryEvery, want 1", n)
	}
}

func TestCacheVolumesNeverWait(t *testing.T) {
	c := testCache(&fakePS{})
	release := make(chan struct{})
	var calls atomic.Int32
	c.vols = func(context.Context) ([]dock.VolumeInfo, error) {
		calls.Add(1)
		<-release
		return []dock.VolumeInfo{{Name: "pv-shop-a_db", Size: "1GB"}}, nil
	}
	start := time.Now()
	if l, at := c.volumes(); l != nil || !at.IsZero() {
		t.Fatalf("first read: %v %v, want nothing yet", l, at)
	}
	c.volumes() // a second read while docker runs starts no other
	if took := time.Since(start); took > 50*time.Millisecond {
		t.Fatalf("volumes waited %s", took)
	}
	close(release)
	wait := func(n int32) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			c.mu.Lock()
			done := !c.volBusy && !c.volAt.IsZero() && calls.Load() == n
			c.mu.Unlock()
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("docker ran %d times, want %d", calls.Load(), n)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait(1)
	if l, _ := c.volumes(); len(l) != 1 || calls.Load() != 1 {
		t.Fatalf("got %v after %d calls; within VolumesEvery nothing runs again", l, calls.Load())
	}
	// After an action the list is read again, and served meanwhile.
	c.Invalidate()
	if l, _ := c.volumes(); len(l) != 1 {
		t.Fatalf("an action dropped the list: %v", l)
	}
	wait(2)
}

func TestCachedHostPort(t *testing.T) {
	e := &Env{}
	c := dock.Container{Name: "x", Ports: map[int]string{8080: "127.0.0.1:41022"}}
	if got := e.hostPort(context.Background(), c, 8080); got != "127.0.0.1:41022" {
		t.Fatalf("hostPort = %q", got)
	}
	if got := e.hostPort(context.Background(), c, 9999); got != "" {
		t.Fatalf("an unpublished port = %q", got)
	}
}

func TestCacheWarmLoadsAtOnce(t *testing.T) {
	c := testCache(&fakePS{})
	slow := func(d time.Duration) { time.Sleep(d) }
	c.ps = func(context.Context) (map[string][]dock.Container, error) {
		slow(150 * time.Millisecond)
		return nil, nil
	}
	c.routes = func(context.Context) (map[string]alm.Route, error) { slow(150 * time.Millisecond); return nil, nil }
	c.group = func(context.Context, string) ([]alm.Route, error) { slow(150 * time.Millisecond); return nil, nil }
	start := time.Now()
	c.Warm("a", "b", "")
	ctx := context.Background()
	c.containers(ctx, false)
	c.almRoutes(ctx, false)
	c.almGroup(ctx, "a", false)
	c.almGroup(ctx, "b", false)
	if took := time.Since(start); took > 400*time.Millisecond {
		t.Fatalf("four 150 ms reads after Warm took %s, want about one", took)
	}
}
