package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// LongRunner runs an action in the service, after the request that started
// it has been answered, and returns its id. The remove and the shared
// services' actions go through it (W1c).
//
// W1d adds the activity log (the Activity page): at the merge it implements
// this interface and Server.Long points at it; memRunner and GET
// /api/long/{id} go then. This is the one place to wire it.
type LongRunner interface {
	Run(kind, target, title string, fn func(ctx context.Context) (string, error)) string
}

// LongAction is one action memRunner ran or runs.
type LongAction struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`   // remove, shared-sleep, shared-wake, shared-restart
	Target  string    `json:"target"` // a preview, or PROVIDER SERVICE
	Title   string    `json:"title"`
	State   string    `json:"state"` // running, done, failed
	Message string    `json:"message"`
	Error   string    `json:"error"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitzero"`
}

// memRunner keeps the last few actions in memory, until W1d's log replaces
// it.
type memRunner struct {
	mu   sync.Mutex
	n    int
	acts []*LongAction
	poke func()
}

func newMemRunner(poke func()) *memRunner { return &memRunner{poke: poke} }

func (m *memRunner) Run(kind, target, title string, fn func(ctx context.Context) (string, error)) string {
	m.mu.Lock()
	m.n++
	a := &LongAction{ID: fmt.Sprintf("a%d-%d", time.Now().Unix(), m.n), Kind: kind, Target: target, Title: title, State: "running", Started: time.Now().UTC()}
	m.acts = append(m.acts, a)
	if len(m.acts) > 50 {
		m.acts = m.acts[len(m.acts)-50:]
	}
	m.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ActionTimeout)
		defer cancel()
		msg, err := fn(ctx)
		m.mu.Lock()
		a.Ended, a.Message = time.Now().UTC(), msg
		if err != nil {
			a.State, a.Error = "failed", err.Error()
		} else {
			a.State = "done"
		}
		m.mu.Unlock()
		if m.poke != nil {
			m.poke()
		}
	}()
	return a.ID
}

func (m *memRunner) get(id string) (LongAction, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.acts {
		if a.ID == id {
			return *a, true
		}
	}
	return LongAction{}, false
}

func (s *Server) longAction(w http.ResponseWriter, r *http.Request) {
	m, ok := s.Long.(*memRunner)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("see the activity log"))
		return
	}
	a, ok := m.get(r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no action %q (the service may have restarted)", r.PathValue("id")))
		return
	}
	reply(w, a)
}
