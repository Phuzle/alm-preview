package api

// The activity log (PLAN.md section 15, W1d): long actions run in the
// service, not in the request that asked for them, so closing the popup or
// the dashboard loses nothing. Each one is an entry here, kept in memory for
// the service's life (the last MaxActivity of them), shown on the app's
// Activity page and announced with a "stale" event of kind "activity".
//
// Other code records an action like this:
//
//	e := s.Activity.Start(KindRemove, "shop/checkout", WhoApp)
//	go func() {
//		e.Progress("removing containers…") // as often as you like
//		msg, err := doIt()
//		e.Finish(msg, err)                  // exactly once
//	}()
//	reply(w, ActionResult{Activity: e.ID()})
//
// or, from an HTTP handler, s.runAction (which also waits for the result
// unless the client asked not to, and refuses a second action on a target
// that is busy).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// MaxActivity is how many entries the log keeps; older finished ones go.
const MaxActivity = 200

// Kinds of activity. Other code may use its own short word.
const (
	KindStart   = "start"
	KindStop    = "stop"
	KindRestart = "restart"
	KindSleep   = "sleep"
	KindWake    = "wake"
	KindUse     = "use"
	KindRemove  = "remove"
	KindShared  = "shared" // a shared service's action; Target names it
	// W1c's shared-service actions; Target is the service's name.
	KindSharedSleep   = "shared-sleep"
	KindSharedWake    = "shared-wake"
	KindSharedRestart = "shared-restart"
)

// Who started an action.
const (
	WhoApp       = "app"       // the dashboard, with its session cookie
	WhoExtension = "extension" // a paired browser's popup, with its token
	WhoCLI       = "cli"       // an alm pv command that went through the service
	WhoService   = "service"   // the service itself: autosleep, a request waking a preview
)

// Outcomes of an entry.
const (
	Running = "running"
	OK      = "ok"
	Failed  = "failed"
)

// Activity is one entry of the log, as GET /api/activity sends it.
type Activity struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`            // start, stop, restart, sleep, wake, use, remove, shared…
	Target   string    `json:"target"`          // a preview's ID ("shop/checkout") or a shared service's name
	Who      string    `json:"who"`             // app, extension, cli or service
	Title    string    `json:"title,omitempty"` // the caller's own words for it, if any
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
	Outcome  string    `json:"outcome"`            // running, ok or failed
	Progress string    `json:"progress,omitempty"` // the latest line of progress while it runs
	Message  string    `json:"message,omitempty"`  // what it said when it finished well
	Error    string    `json:"error,omitempty"`    // why it failed, kept short
}

// ActivityList is GET /api/activity: running entries first (oldest first),
// then the finished ones, the latest started first.
type ActivityList struct {
	Entries []Activity `json:"entries"`
	Running int        `json:"running"`
}

// ActionResult is what an action endpoint answers: the activity's ID, and
// once it has finished (the default), its message.
type ActionResult struct {
	Activity string `json:"activity"`
	Message  string `json:"message,omitempty"`
	Running  bool   `json:"running,omitempty"` // true with ?wait=0: it goes on in the service
}

// ActivityLog is the in-memory log. The zero value isn't usable: NewActivityLog.
type ActivityLog struct {
	mu      sync.Mutex
	entries []*Activity // oldest first
	notify  func(st Stale)

	// Progress lines are announced at most this often.
	throttle time.Duration
	pending  map[string]bool // IDs with unannounced progress
	timer    *time.Timer
}

// NewActivityLog makes a log that calls notify (if not nil) whenever an
// entry starts, moves on or finishes.
func NewActivityLog(notify func(Stale)) *ActivityLog {
	return &ActivityLog{notify: notify, throttle: 500 * time.Millisecond, pending: map[string]bool{}}
}

// Entry is a handle on one running activity.
type Entry struct {
	log *ActivityLog
	a   *Activity
}

// ID is the entry's ID, for GET /api/activity/{id} and the app's links.
func (e *Entry) ID() string { return e.a.ID }

func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Start records a new running activity.
func (l *ActivityLog) Start(kind, target, who string) *Entry {
	a := &Activity{ID: newID(), Kind: kind, Target: target, Who: who, Started: time.Now().UTC(), Outcome: Running}
	l.mu.Lock()
	l.entries = append(l.entries, a)
	l.trim()
	l.mu.Unlock()
	l.announce(a.ID)
	return &Entry{log: l, a: a}
}

// Record adds an activity that already happened (autosleep, say).
func (l *ActivityLog) Record(kind, target, who string, started time.Time, msg string, err error) string {
	e := l.Start(kind, target, who)
	l.mu.Lock()
	e.a.Started = started.UTC()
	l.mu.Unlock()
	e.Finish(msg, err)
	return e.ID()
}

// trim drops the oldest finished entries beyond MaxActivity. Running ones
// stay, however many.
func (l *ActivityLog) trim() {
	over := len(l.entries) - MaxActivity
	if over <= 0 {
		return
	}
	kept := l.entries[:0]
	for _, a := range l.entries {
		if over > 0 && a.Outcome != Running {
			over--
			continue
		}
		kept = append(kept, a)
	}
	clear(l.entries[len(kept):])
	l.entries = kept
}

// SetTitle sets the entry's own words for what it does (one line, at most
// 200 characters): a service action names its service.
func (e *Entry) SetTitle(title string) {
	l := e.log
	l.mu.Lock()
	e.a.Title = oneLine(title, 200)
	l.mu.Unlock()
	l.announce(e.a.ID)
}

// Progress sets the entry's progress text (one line, at most 200
// characters). Calls after Finish are ignored.
func (e *Entry) Progress(text string) {
	text = oneLine(text, 200)
	if text == "" {
		return
	}
	l := e.log
	l.mu.Lock()
	if e.a.Outcome != Running || e.a.Progress == text {
		l.mu.Unlock()
		return
	}
	e.a.Progress = text
	l.pending[e.a.ID] = true
	if l.timer == nil {
		l.timer = time.AfterFunc(l.throttle, l.flush)
	}
	l.mu.Unlock()
}

func (l *ActivityLog) flush() {
	l.mu.Lock()
	ids := make([]string, 0, len(l.pending))
	for id := range l.pending {
		ids = append(ids, id)
	}
	clear(l.pending)
	l.timer = nil
	l.mu.Unlock()
	l.announce(ids...)
}

// Finish ends the entry: ok with msg, or failed with err's text (shortened).
// Only the first call counts.
func (e *Entry) Finish(msg string, err error) {
	l := e.log
	l.mu.Lock()
	if e.a.Outcome != Running {
		l.mu.Unlock()
		return
	}
	e.a.Finished = time.Now().UTC()
	e.a.Progress = ""
	if err != nil {
		e.a.Outcome, e.a.Error = Failed, shortError(err)
	} else {
		e.a.Outcome, e.a.Message = OK, oneLine(msg, 300)
	}
	delete(l.pending, e.a.ID)
	l.trim()
	l.mu.Unlock()
	l.announce(e.a.ID)
}

func (l *ActivityLog) announce(ids ...string) {
	if l.notify == nil || len(ids) == 0 {
		return
	}
	paths := []string{"/api/activity"}
	for _, id := range ids {
		paths = append(paths, "/api/activity/"+id)
	}
	l.notify(Stale{Kind: "activity", Paths: paths})
}

// List returns the entries: running first (oldest first), then finished,
// newest first.
func (l *ActivityLog) List() ActivityList {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := ActivityList{Entries: make([]Activity, 0, len(l.entries))}
	for _, a := range l.entries {
		if a.Outcome == Running {
			out.Entries = append(out.Entries, *a)
			out.Running++
		}
	}
	for i := len(l.entries) - 1; i >= 0; i-- {
		if a := l.entries[i]; a.Outcome != Running {
			out.Entries = append(out.Entries, *a)
		}
	}
	return out
}

// Get returns one entry.
func (l *ActivityLog) Get(id string) (Activity, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, a := range l.entries {
		if a.ID == id {
			return *a, true
		}
	}
	return Activity{}, false
}

// Busy returns the running entry on target, if any.
func (l *ActivityLog) Busy(target string) (Activity, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, a := range l.entries {
		if a.Target == target && a.Outcome == Running {
			return *a, true
		}
	}
	return Activity{}, false
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// oneLine keeps the last non-empty line of s, without terminal colours,
// cut to max characters.
func oneLine(s string, max int) string {
	s = ansi.ReplaceAllString(s, "")
	lines := strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
	for i := len(lines) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i]); t != "" {
			s = t
			break
		}
	}
	if len(lines) == 0 {
		s = strings.TrimSpace(s)
	}
	if r := []rune(s); len(r) > max {
		s = string(r[:max-1]) + "…"
	}
	return s
}

// shortError is an error's first line, cut to 300 characters: compose's
// whole output belongs in the logs, not in the list.
func shortError(err error) string {
	s := ansi.ReplaceAllString(err.Error(), "")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 300 {
		s = string(r[:299]) + "…"
	}
	return s
}

// Run starts fn in the service as an activity and returns its ID at once:
// the shape of W1c's LongRunner, so `s.Long = s.Activity` wires it. fn gets
// ActionTimeout and a progress writer (ProgressWriter). Who is the
// dashboard: remove and shared-service actions are only offered there. The
// caller pokes the snapshot poller itself, as before.
func (l *ActivityLog) Run(kind, target, title string, fn func(ctx context.Context) (string, error)) string {
	e := l.Start(kind, target, WhoApp)
	if title != "" {
		l.mu.Lock()
		e.a.Title = oneLine(title, 200)
		l.mu.Unlock()
		l.announce(e.ID())
	}
	go func() {
		ctx, cancel := context.WithTimeout(WithProgress(context.Background(), e.Progress), ActionTimeout)
		defer cancel()
		e.Finish(fn(ctx))
	}()
	return e.ID()
}

// ---- progress through a context ----

type progressKey struct{}

// WithProgress gives ctx a progress function: the backend passes a writer
// made by ProgressWriter to the commands it runs, so their output becomes
// the entry's progress line.
func WithProgress(ctx context.Context, fn func(string)) context.Context {
	return context.WithValue(ctx, progressKey{}, fn)
}

// ProgressWriter is a writer whose lines go to ctx's progress function, or
// nil when ctx has none.
func ProgressWriter(ctx context.Context) io.Writer {
	fn, _ := ctx.Value(progressKey{}).(func(string))
	if fn == nil {
		return nil
	}
	return &lineWriter{fn: fn}
}

type lineWriter struct {
	mu  sync.Mutex
	buf []byte
	fn  func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	if i := strings.LastIndexAny(string(w.buf), "\r\n"); i >= 0 {
		w.fn(string(w.buf[:i]))
		w.buf = append(w.buf[:0], w.buf[i+1:]...)
	}
	if len(w.buf) > 4096 {
		w.buf = w.buf[len(w.buf)-4096:]
	}
	return len(p), nil
}

// ---- the HTTP side ----

// who says who sent r: a request with an extension's token, or the app's
// cookie.
func who(r *http.Request) string {
	if r.Context().Value(ctxKey{}) != nil {
		return WhoExtension
	}
	return WhoApp
}

// ErrBusy is an action on a target that already has one running.
var ErrBusy = errors.New("busy")

// runAction runs fn in the service as an activity and answers the request.
// By default it waits for the end and answers like before, plus the
// activity's ID (a closed connection doesn't stop fn). With ?wait=0 it
// answers 202 at once. A target with an action running gets 409 and that
// action's ID.
func (s *Server) runAction(w http.ResponseWriter, r *http.Request, kind, target string, fn func(ctx context.Context, e *Entry) (string, error)) {
	if a, busy := s.Activity.Busy(target); busy {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, map[string]string{"error": target + " is busy: " + a.Kind + " is running", "activity": a.ID})
		return
	}
	e := s.Activity.Start(kind, target, who(r))
	s.events.poke()
	type result struct {
		msg string
		err error
	}
	done := make(chan result, 1)
	go func() {
		ctx, cancel := context.WithTimeout(WithProgress(context.Background(), e.Progress), ActionTimeout)
		defer cancel()
		msg, err := fn(ctx, e)
		e.Finish(msg, err)
		s.events.poke()
		done <- result{msg, err}
	}()
	if r.URL.Query().Get("wait") == "0" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		writeJSON(w, ActionResult{Activity: e.ID(), Running: true})
		return
	}
	select {
	case res := <-done:
		if res.err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(statusOf(res.err))
			writeJSON(w, map[string]string{"error": res.err.Error(), "activity": e.ID()})
			return
		}
		reply(w, ActionResult{Activity: e.ID(), Message: res.msg})
	case <-r.Context().Done():
		// The client went away; the action goes on and the log has it.
	}
}

func (s *Server) activityList(w http.ResponseWriter, r *http.Request) { reply(w, s.Activity.List()) }

func (s *Server) activityOne(w http.ResponseWriter, r *http.Request) {
	a, ok := s.Activity.Get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, errors.New("no such activity (the log is kept while the service runs)"))
		return
	}
	reply(w, a)
}

func writeJSON(w io.Writer, v any) { _ = json.NewEncoder(w).Encode(v) }
