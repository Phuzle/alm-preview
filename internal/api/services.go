package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/phuzle/alm-preview/internal/preview"
)

// ServiceActor is a Backend that acts on one service of a preview (T-19).
type ServiceActor interface {
	ServiceAction(ctx context.Context, id, service, action string) (string, error)
}

// Activity kinds of service actions; Target is the preview (so it is busy
// while one runs), Title is the service's name.
const (
	KindServiceStart   = "service-start"
	KindServiceStop    = "service-stop"
	KindServiceRestart = "service-restart"
	KindServiceRemove  = "service-remove"
)

// serviceAction is POST /api/previews/{project}/{slug}/services/{service}/{action}:
// start, stop, restart, or remove (a stopped container only, never its
// volumes). It runs on the activity log like a preview's actions.
func (s *Server) serviceAction(w http.ResponseWriter, r *http.Request) {
	sa, ok := s.Backend.(ServiceActor)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("service actions aren't available"))
		return
	}
	id, service, act := pathID(r), r.PathValue("service"), r.PathValue("action")
	kind := map[string]string{
		preview.ServiceStart:   KindServiceStart,
		preview.ServiceStop:    KindServiceStop,
		preview.ServiceRestart: KindServiceRestart,
		preview.ServiceRemove:  KindServiceRemove,
	}[act]
	if kind == "" {
		fail(w, http.StatusNotFound, fmt.Errorf("unknown service action %q", act))
		return
	}
	s.runAction(w, r, kind, id, func(ctx context.Context, e *Entry) (string, error) {
		e.SetTitle(service)
		return sa.ServiceAction(ctx, id, service, act)
	})
}
