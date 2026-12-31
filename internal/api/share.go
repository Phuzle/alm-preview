package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// ServiceSharer is a Backend that switches a preview's service to another
// preview's shared one and back (T-23): `alm pv up --share` / `--unshare`.
type ServiceSharer interface {
	ShareService(ctx context.Context, id, service, provider, providerService string) (string, error)
	UnshareService(ctx context.Context, id, service string) (string, error)
}

// Activity kinds; Target is the preview (busy while it comes up again),
// Title says what changes, as the Activity page shows it.
const (
	KindShare   = "share"
	KindUnshare = "unshare"
)

// ShareRequest is the body of POST …/services/{service}/share.
type ShareRequest struct {
	Provider string `json:"provider"`          // PROJECT/SLUG
	Service  string `json:"service,omitempty"` // the provider's service; the same name by default
}

func (s *Server) routesShare(m *http.ServeMux) {
	m.HandleFunc("POST /api/previews/{project}/{slug}/services/{service}/share", s.authed(s.share))
	m.HandleFunc("POST /api/previews/{project}/{slug}/services/{service}/unshare", s.authed(s.unshare))
}

func (s *Server) share(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.Backend.(ServiceSharer)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("sharing isn't available"))
		return
	}
	var req ShareRequest
	if err := readJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	req.Provider = strings.TrimSpace(req.Provider)
	if req.Provider == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("provider is required: the preview whose service to use (PROJECT/SLUG)"))
		return
	}
	id, service := pathID(r), r.PathValue("service")
	psvc := req.Service
	if psvc == "" {
		psvc = service
	}
	s.runAction(w, r, KindShare, id, func(ctx context.Context, e *Entry) (string, error) {
		e.SetTitle(fmt.Sprintf("Use %s's %s in %s", req.Provider, psvc, id))
		return sh.ShareService(ctx, id, service, req.Provider, psvc)
	})
}

func (s *Server) unshare(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.Backend.(ServiceSharer)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("sharing isn't available"))
		return
	}
	id, service := pathID(r), r.PathValue("service")
	s.runAction(w, r, KindUnshare, id, func(ctx context.Context, e *Entry) (string, error) {
		e.SetTitle(fmt.Sprintf("Run its own %s in %s", service, id))
		return sh.UnshareService(ctx, id, service)
	})
}
