package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/phuzle/alm-preview/internal/preview"
)

// Doctor's fixes as buttons (T-22): approving a changed manifest, and gc of
// previews whose folder or branch is gone. Both show what they do first
// (GET), then do exactly that (POST with the hash of what was shown). Web
// app only, like remove: the extension's token is refused.

// Truster approves a preview's changed manifest, as `alm pv trust` does.
type Truster interface {
	PlanTrust(ctx context.Context, id string) (*preview.TrustPlan, error)
	ApproveTrust(ctx context.Context, id, hash string) (string, error)
}

// Collector is `alm pv gc` in two calls.
type Collector interface {
	PlanGC(ctx context.Context) (*preview.GCPlan, error)
	CheckGC(ctx context.Context, hash string) ([]string, error)
	RunGC(ctx context.Context, hash string) (*preview.DownResult, error)
}

// Activity kinds: trust's target is the preview, gc's is "gc".
const (
	KindTrust = "trust"
	KindGC    = "gc"
)

func (s *Server) routesDoctor(m *http.ServeMux) {
	m.HandleFunc("GET /api/previews/{project}/{slug}/trust", s.authed(appOnly(s.trustPlan)))
	m.HandleFunc("POST /api/previews/{project}/{slug}/trust", s.authed(appOnly(s.trustApprove)))
	m.HandleFunc("GET /api/gc", s.authed(appOnly(s.gcPlan)))
	m.HandleFunc("POST /api/gc", s.authed(appOnly(s.gcRun)))
}

// trustPlan is GET …/trust: the manifest's code-running parts as a diff
// against the copy approved before, and the hash to approve.
func (s *Server) trustPlan(w http.ResponseWriter, r *http.Request) {
	t, ok := s.Backend.(Truster)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("approving manifests isn't available"))
		return
	}
	plan, err := t.PlanTrust(r.Context(), pathID(r))
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, plan)
}

// trustApprove is POST …/trust {hash}: approves the manifest if it's still
// the one shown (409 otherwise, approving nothing).
func (s *Server) trustApprove(w http.ResponseWriter, r *http.Request) {
	t, ok := s.Backend.(Truster)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("approving manifests isn't available"))
		return
	}
	var in struct {
		Hash string `json:"hash"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Hash == "" {
		fail(w, http.StatusBadRequest, errors.New("hash is required: the plan's, from GET …/trust"))
		return
	}
	id := pathID(r)
	s.runAction(w, r, KindTrust, id, func(ctx context.Context, e *Entry) (string, error) {
		return t.ApproveTrust(ctx, id, in.Hash)
	})
}

// gcPlan is GET /api/gc: what gc removes, removing nothing.
func (s *Server) gcPlan(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Backend.(Collector)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("gc isn't available"))
		return
	}
	plan, err := c.PlanGC(r.Context())
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, plan)
}

// gcRun is POST /api/gc {hash}: refused (409) when the list changed since
// the plan, otherwise run as a long action (202).
func (s *Server) gcRun(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Backend.(Collector)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("gc isn't available"))
		return
	}
	var in struct {
		Hash string `json:"hash"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Hash == "" {
		fail(w, http.StatusBadRequest, errors.New("hash is required: the plan's, from GET /api/gc"))
		return
	}
	ids, err := c.CheckGC(r.Context(), in.Hash)
	if err != nil {
		fail(w, w1cStatus(err), err)
		return
	}
	// Not while one of them is busy (an up, a wake): gc would race it.
	for _, id := range ids {
		if a, busy := s.Activity.Busy(id); busy {
			fail(w, http.StatusConflict, fmt.Errorf("%s is busy: %s is running; nothing was removed", id, a.Kind))
			return
		}
	}
	act := s.Long.Run(KindGC, "gc", "Remove previews whose folder or branch is gone, data included", func(ctx context.Context) (string, error) {
		defer s.events.poke()
		res, err := c.RunGC(ctx, in.Hash)
		if err != nil {
			return "", err
		}
		return res.Message, nil
	})
	s.events.poke()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(LongStarted{Action: act})
}
