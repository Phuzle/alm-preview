package api

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Refresher is a Backend whose reads come from a cache (Envs with a
// preview.Cache): the events hub refreshes it before each poll and drops
// it after a change, so the hub and the HTTP handlers share one read of
// Docker and alm.
type Refresher interface {
	Refresh(ctx context.Context) error
	Invalidate()
	DataAge() time.Duration
}

// AgeHeader says how old the Docker data in an answer is, in seconds.
const AgeHeader = "X-Snapshot-Age"

func (s *Server) ageHeader(w http.ResponseWriter) {
	if rf, ok := s.Backend.(Refresher); ok {
		w.Header().Set(AgeHeader, fmt.Sprintf("%.1f", rf.DataAge().Seconds()))
	}
}
