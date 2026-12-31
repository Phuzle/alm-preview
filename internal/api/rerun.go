package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// Running a failed hook again (T-28): POST
// /api/previews/{project}/{slug}/hook-runs/{run}/rerun runs hook run {run}
// of the preview that keeps it again, the same hook for the same consumer
// and service, as a long action (202). Web app only.

// Rerunner runs a kept hook run again.
type Rerunner interface {
	CheckRerun(ctx context.Context, id, run string) (string, error)
	RerunHook(ctx context.Context, id, run string) (string, error)
}

// KindRerun is its activity kind; the target is the preview keeping the run.
const KindRerun = "hook-rerun"

func (s *Server) routesRerun(m *http.ServeMux) {
	m.HandleFunc("POST /api/previews/{project}/{slug}/hook-runs/{run}/rerun", s.authed(appOnly(s.rerunHook)))
}

// rerunHook refuses (409) a run that can't run again before it starts: an
// on_detach or on_purge, a consumer that's gone, a manifest changed since
// it was approved.
func (s *Server) rerunHook(w http.ResponseWriter, r *http.Request) {
	rr, ok := s.Backend.(Rerunner)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("running a hook again isn't available"))
		return
	}
	id, run := pathID(r), r.PathValue("run")
	title, err := rr.CheckRerun(r.Context(), id, run)
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	act := s.Long.Run(KindRerun, id, "Run "+title+" again", func(ctx context.Context) (string, error) {
		defer s.events.poke()
		return rr.RerunHook(ctx, id, run)
	})
	s.events.poke()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(LongStarted{Action: act})
}
