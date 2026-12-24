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

	mu      sync.Mutex
	subs    map[chan []byte]bool
	last    []byte
	running bool
	kick    chan struct{}
	done    chan struct{}
}

func newHub(load func(context.Context, bool) (*Snapshot, error)) *hub {
	return &hub{load: load, subs: map[chan []byte]bool{}, kick: make(chan struct{}, 1), done: make(chan struct{})}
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

// poke asks for a read now, after an action.
func (h *hub) poke() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

func (h *hub) subscribe() chan []byte {
	c := make(chan []byte, 4)
	h.mu.Lock()
	h.subs[c] = true
	if !h.running {
		h.running = true
		go h.loop()
	}
	h.mu.Unlock()
	h.poke()
	return c
}

func (h *hub) unsubscribe(c chan []byte) {
	h.mu.Lock()
	delete(h.subs, c)
	h.mu.Unlock()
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
		if len(h.subs) == 0 {
			h.running, h.last = false, nil
			h.mu.Unlock()
			return
		}
		h.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		snap, err := h.load(ctx, false)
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
		h.mu.Unlock()
	}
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
