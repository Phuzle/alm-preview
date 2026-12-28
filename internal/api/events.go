package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// PollEvery is how often the hub reads state and Docker while someone listens.
var PollEvery = 3 * time.Second

// hub polls while at least one client listens, and sends a snapshot whenever
// it changes. Memory is left out: docker stats is too slow to poll.
type hub struct {
	load func(ctx context.Context, memory bool) (*Snapshot, error)
	// The backend's read cache (Refresher), when it has one: refresh reads
	// Docker and alm again before each poll, invalidate drops it after a
	// change (poke).
	refresh    func(ctx context.Context) error
	invalidate func()

	mu      sync.Mutex
	subs    map[chan []byte]bool
	apps    map[chan []byte]bool // the web app's streams: only what is stale
	last    []byte
	prev    *Snapshot // the last snapshot read, for the app's diffs
	failing bool      // the last read failed
	running bool
	kick    chan struct{}
	done    chan struct{}
}

func newHub(load func(context.Context, bool) (*Snapshot, error)) *hub {
	return &hub{load: load, subs: map[chan []byte]bool{}, apps: map[chan []byte]bool{}, kick: make(chan struct{}, 1), done: make(chan struct{})}
}

func (h *hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	select {
	case <-h.done:
	default:
		close(h.done)
	}
}

// poke asks for a read now, after an action: what is cached is out of date.
func (h *hub) poke() {
	if h.invalidate != nil {
		h.invalidate()
	}
	h.kickNow()
}

// kickNow asks for a read now.
func (h *hub) kickNow() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

func (h *hub) subscribe() chan []byte { return h.join(h.subs) }

// subscribeApp is for the web app's stream: it gets Stale events.
func (h *hub) subscribeApp() chan []byte { return h.join(h.apps) }

func (h *hub) join(m map[chan []byte]bool) chan []byte {
	c := make(chan []byte, 8)
	h.mu.Lock()
	m[c] = true
	if !h.running {
		h.running = true
		go h.loop()
	}
	h.mu.Unlock()
	h.kickNow() // a new listener changes nothing: the cache stays
	return c
}

func (h *hub) unsubscribe(c chan []byte) {
	h.mu.Lock()
	delete(h.subs, c)
	delete(h.apps, c)
	h.mu.Unlock()
}

// stale tells the app's streams that something outside the snapshot changed
// (settings, say).
func (h *hub) stale(st Stale) {
	msg := event("stale", st)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.apps {
		select {
		case c <- msg:
		default:
		}
	}
}

func (h *hub) loop() {
	t := time.NewTicker(PollEvery)
	defer t.Stop()
	for {
		select {
		case <-h.done:
			return
		case <-t.C:
		case <-h.kick:
		}
		h.mu.Lock()
		if len(h.subs) == 0 && len(h.apps) == 0 {
			h.running, h.last, h.prev, h.failing = false, nil, nil, false
			h.mu.Unlock()
			return
		}
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var snap *Snapshot
		var err error
		if h.refresh != nil {
			err = h.refresh(ctx) // the handlers then answer from this read too
		}
		if err == nil {
			snap, err = h.load(ctx, false)
		}
		cancel()
		var msg []byte
		if err != nil {
			msg = event("error", map[string]string{"error": err.Error()})
		} else {
			msg = event("snapshot", snap)
		}
		h.mu.Lock()
		if !bytes.Equal(msg, h.last) {
			h.last = msg
			for c := range h.subs {
				select {
				case c <- msg:
				default: // a slow client misses one; the next change catches it up
				}
			}
		}
		// A client that joins later gets h.last from current().
		var st *Stale
		switch {
		case err != nil:
			if !h.failing {
				st = &Stale{Kind: "error", Paths: []string{"/api/previews"}, Error: err.Error()}
			}
		case h.prev == nil || h.failing:
			// The first read, or the first since Docker answered again.
			st = &Stale{Kind: "previews", Paths: append([]string{"/api/previews"}, rowPaths(snap)...)}
		default:
			st = diff(h.prev, snap)
		}
		h.failing = err != nil
		if err == nil {
			h.prev = snap
		}
		if st != nil && len(st.Paths) > 0 {
			am := event("stale", st)
			for c := range h.apps {
				select {
				case c <- am:
				default:
				}
			}
		}
		h.mu.Unlock()
	}
}

// Stale is the web app's event: which API paths to read again. The app
// keeps its data keyed by path (TanStack Query), so it refetches exactly
// these.
type Stale struct {
	Kind  string   `json:"kind"` // previews, routes, settings, error
	Paths []string `json:"paths"`
	Error string   `json:"error,omitempty"` // for kind error: why the read failed
}

func rowPath(id string) string { return "/api/previews/" + id }

func rowPaths(s *Snapshot) []string {
	var out []string
	for _, r := range s.Previews {
		out = append(out, rowPath(r.ID))
	}
	return out
}

// diff says what changed between two snapshots: the list, every preview
// whose row changed, and the routes.
func diff(a, b *Snapshot) *Stale {
	st := &Stale{Kind: "previews"}
	j := func(v any) string { x, _ := json.Marshal(v); return string(x) }
	old := map[string]string{}
	for _, r := range a.Previews {
		old[r.ID] = j(r)
	}
	var changed []string
	for _, r := range b.Previews {
		if old[r.ID] != j(r) {
			changed = append(changed, rowPath(r.ID))
		}
		delete(old, r.ID)
	}
	for id := range old {
		changed = append(changed, rowPath(id))
	}
	hostsChanged := j(a.Hosts) != j(b.Hosts)
	routesChanged := j(a.Routes) != j(b.Routes)
	if len(changed) > 0 || hostsChanged || routesChanged {
		st.Paths = append([]string{"/api/previews"}, changed...)
	}
	if routesChanged {
		st.Paths = append(st.Paths, "/api/routes")
		if len(changed) == 0 {
			st.Kind = "routes"
		}
	}
	return st
}

// current is the last snapshot sent, for a client that just joined.
func (h *hub) current() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.last
}

func event(name string, v any) []byte {
	b, _ := json.Marshal(v)
	return []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", name, b))
}

// appStream is /api/app/events, for the web app's EventSource: events only
// name what is out of date (Stale); the page reads it again. A ping every
// 25 s keeps proxies from closing it.
func (s *Server) appStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, fmt.Errorf("streaming not supported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	c := s.events.subscribeApp()
	defer s.events.unsubscribe(c)
	// A (re)connected page refetches everything it shows anyway.
	fmt.Fprint(w, "retry: 3000\n: connected\n\n")
	fl.Flush()
	ping := time.NewTicker(AppPingEvery)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-c:
			if _, err := w.Write(msg); err != nil {
				return
			}
			fl.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, "event: ping\ndata: {}\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// AppPingEvery is how often the app's stream sends a ping.
var AppPingEvery = 25 * time.Second

// stream is /api/events: server-sent events, read by the extension with
// fetch (EventSource can't send the token).
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, fmt.Errorf("streaming not supported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	c := s.events.subscribe()
	defer s.events.unsubscribe(c)
	if last := s.events.current(); last != nil {
		w.Write(last)
	}
	fmt.Fprint(w, ": connected\n\n")
	fl.Flush()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-c:
			if _, err := w.Write(msg); err != nil {
				return
			}
			fl.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
