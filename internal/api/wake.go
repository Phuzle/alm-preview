package api

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// Sleeper is the part of a Backend that sleeps and wakes previews (M4). A
// sleeping preview's hostnames are linked to this service; a request on one
// gets a "starting…" page while the preview starts, and the preview's links
// are pointed back once it takes connections, so the page's next reload
// reaches it.
type Sleeper interface {
	Sleep(ctx context.Context, id string) (string, error)
	Wake(ctx context.Context, id string) (string, error)
	// WakeTarget is the preview a request on host would reach, and its
	// status ("" when the hostname leads to no preview).
	WakeTarget(host, path string, header, cookie func(string) string) (id, status string)
	// SleepIdle puts idle previews to sleep.
	SleepIdle(ctx context.Context, now time.Time) ([]preview.IdleRow, error)
	// Rewake points sleeping previews at this service's current port.
	Rewake(ctx context.Context) []string
}

// WakeRetry is how long a failed wake is shown before a request tries again.
var WakeRetry = 30 * time.Second

// waker runs at most one wake per preview and remembers the last failure.
type waker struct {
	mu    sync.Mutex
	jobs  map[string]*wakeJob
	start func(id string) (string, error)
	poke  func()
}

type wakeJob struct {
	started time.Time
	done    bool
	err     error
	ended   time.Time
}

func newWaker(start func(string) (string, error), poke func()) *waker {
	return &waker{jobs: map[string]*wakeJob{}, start: start, poke: poke}
}

// ensure starts waking id unless it's already waking or failed a moment ago,
// and returns the job.
func (w *waker) ensure(id string) wakeJob {
	w.mu.Lock()
	defer w.mu.Unlock()
	j := w.jobs[id]
	if j != nil && (!j.done || j.err != nil && time.Since(j.ended) < WakeRetry) {
		return *j
	}
	j = &wakeJob{started: time.Now()}
	w.jobs[id] = j
	go func() {
		_, err := w.start(id)
		w.mu.Lock()
		j.done, j.err, j.ended = true, err, time.Now()
		w.mu.Unlock()
		if w.poke != nil {
			w.poke()
		}
	}()
	return *j
}

// recent says whether id woke in the last minute: its link may still be
// moving back, so a request that reaches this service gets the page again.
func (w *waker) recent(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	j := w.jobs[id]
	return j != nil && j.done && j.err == nil && time.Since(j.ended) < time.Minute
}

// serveWake answers a request that reached the API on another hostname. It
// reports false when the hostname leads to no sleeping preview, and the
// caller refuses the request as before. Anyone who can reach a sleeping
// preview's address can wake it, as they could reach it awake: waking
// starts a trusted preview and nothing else.
func (s *Server) serveWake(w http.ResponseWriter, r *http.Request) bool {
	sl, ok := s.Backend.(Sleeper)
	if !ok || s.waker == nil {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "" || host == Hostname {
		return false
	}
	cookie := func(name string) string {
		if c, err := r.Cookie(name); err == nil {
			return c.Value
		}
		return ""
	}
	id, status := sl.WakeTarget(host, r.URL.Path, r.Header.Get, cookie)
	if id == "" {
		return false
	}
	var job wakeJob
	switch {
	case status == preview.Sleeping:
		job = s.waker.ensure(id)
	case s.waker.recent(id):
		job = wakeJob{done: true}
	default:
		return false
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Retry-After", "2")
	h.Set("X-Content-Type-Options", "nosniff")
	failed := job.done && job.err != nil
	if !strings.Contains(r.Header.Get("Accept"), "text/html") || r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		if failed {
			fmt.Fprintf(w, "%s couldn't start: %v\n", id, job.err)
		} else {
			fmt.Fprintf(w, "%s is starting; retry shortly\n", id)
		}
		return true
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprint(w, wakePage(id, job, failed))
	return true
}

func wakePage(id string, job wakeJob, failed bool) string {
	title, line, refresh := "Starting "+id+"…", "This preview was asleep. It's starting, and this page reloads until it's up.", 2
	if failed {
		title = id + " didn't start"
		line = "It failed: " + job.err.Error() + ". Reloading tries again in a moment; `alm pv logs " + id + "` shows why."
		refresh = int(WakeRetry.Seconds())
	}
	var since string
	if !job.started.IsZero() && !failed {
		since = fmt.Sprintf(" (%ds)", int(time.Since(job.started).Seconds()))
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta http-equiv="refresh" content="%d">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
body{font:15px/1.5 system-ui,sans-serif;margin:0;display:grid;place-items:center;min-height:100vh;background:#f6f6f8;color:#222}
main{max-width:34em;padding:2em}
h1{font-size:1.25em;margin:0 0 .5em}
p{margin:.25em 0;color:#555}
code{background:#eee;padding:0 .25em;border-radius:3px}
@media (prefers-color-scheme:dark){body{background:#17171a;color:#eee}p{color:#aaa}code{background:#333}}
</style></head>
<body><main><h1>%s</h1><p>%s</p><p><small>alm-preview%s</small></p></main></body></html>
`, refresh, html.EscapeString(title), html.EscapeString(title), html.EscapeString(line), html.EscapeString(since))
}

// SleepEvery is how often the service looks for idle previews.
var SleepEvery = time.Minute

// sleepLoop puts idle previews to sleep until ctx ends.
func (s *Server) sleepLoop(ctx context.Context, logf func(string, ...any)) {
	sl, ok := s.Backend.(Sleeper)
	if !ok {
		return
	}
	t := time.NewTicker(SleepEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rows, err := sl.SleepIdle(ctx, time.Now())
		if err != nil {
			logf("idle check: %v", err)
			continue
		}
		for _, r := range rows {
			if r.Verdict == "slept" || r.Verdict == "failed" {
				logf("autosleep %s: %s: %s", r.ID, r.Verdict, r.Detail)
				var err error
				msg := "autosleep: " + r.Detail
				if r.Verdict == "failed" {
					err, msg = errors.New("autosleep: "+r.Detail), ""
				}
				s.Activity.Record(KindSleep, r.ID, WhoService, time.Now(), msg, err)
				s.events.poke()
			}
		}
	}
}
