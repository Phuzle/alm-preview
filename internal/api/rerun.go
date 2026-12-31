package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/phuzle/alm-preview/internal/preview"
)

// Running a failed hook again (T-28): POST
// /api/previews/{project}/{slug}/hook-runs/{run}/rerun runs hook run {run}
// of the preview that keeps it again, the same hook for the same consumer
// and service, as a long action (202). Web app only.

// Rerunner runs a kept hook run again.
type Rerunner interface {
	CheckRerun(ctx context.Context, id, run string) (preview.Rerun, error)
	RerunHook(ctx context.Context, id, run string) (string, error)
}

// KindRerun is its activity kind; the target is the preview keeping the run.
const KindRerun = "hook-rerun"

func (s *Server) routesRerun(m *http.ServeMux) {
	m.HandleFunc("POST /api/previews/{project}/{slug}/hook-runs/{run}/rerun", s.authed(appOnly(s.rerunHook)))
}

// rerunHook refuses (409) a run that can't run again before it starts: an
// on_detach or on_purge, a consumer that's gone, a manifest changed since
// it was approved or since the preview came up, or a preview (or its
// consumer) with an action running.
func (s *Server) rerunHook(w http.ResponseWriter, r *http.Request) {
	rr, ok := s.Backend.(Rerunner)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("running a hook again isn't available"))
		return
	}
	id, run := pathID(r), r.PathValue("run")
	plan, err := rr.CheckRerun(r.Context(), id, run)
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	// Not over an up, a wake or another rerun of the preview or (on_attach)
	// its consumer.
	for _, t := range plan.Touches {
		if a, busy := s.Activity.Busy(t); busy {
			fail(w, http.StatusConflict, fmt.Errorf("%s is busy: %s is running; try again when it ends", t, a.Kind))
			return
		}
	}
	act := s.Long.Run(KindRerun, id, "Run "+plan.Title+" again", func(ctx context.Context) (string, error) {
		defer s.events.poke()
		return rr.RerunHook(ctx, id, run)
	})
	s.events.poke()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(LongStarted{Action: act})
}
