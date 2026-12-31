package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// LeftoverRemover is a Backend that removes a preview's leftover
// containers (T-20).
type LeftoverRemover interface {
	RemoveLeftovers(ctx context.Context, id string, containers []string) (string, error)
}

// KindLeftovers is the activity kind of removing leftover containers;
// Target is the preview.
const KindLeftovers = "leftovers-remove"

// removeLeftovers is POST /api/previews/{project}/{slug}/leftovers with
// {"containers": [...]}: docker rm of those containers, never their
// volumes. Each must still be a leftover when it runs (failed, or not
// started by the latest up); otherwise it's 409 and nothing is removed.
func (s *Server) removeLeftovers(w http.ResponseWriter, r *http.Request) {
	lr, ok := s.Backend.(LeftoverRemover)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("removing leftovers isn't available"))
		return
	}
	var in struct {
		Containers []string `json:"containers"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Containers) == 0 {
		fail(w, http.StatusBadRequest, errors.New("containers is required"))
		return
	}
	id := pathID(r)
	s.runAction(w, r, KindLeftovers, id, func(ctx context.Context, e *Entry) (string, error) {
		return lr.RemoveLeftovers(ctx, id, in.Containers)
	})
}
