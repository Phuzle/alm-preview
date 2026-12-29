package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/preview"
)

// Resolver says where a request to an address goes (the Routing page).
type Resolver interface {
	Resolve(ctx context.Context, q preview.ResolveQuery) (*preview.Resolved, error)
}

func (b Envs) Resolve(ctx context.Context, q preview.ResolveQuery) (*preview.Resolved, error) {
	return b.readEnv().Resolve(ctx, q)
}

// routesResolve adds GET /api/routes/resolve?url=…&header=NAME:%20VALUE&cookie=NAME=VALUE
// (header and cookie repeat).
func (s *Server) routesResolve(m *http.ServeMux) {
	m.HandleFunc("GET /api/routes/resolve", s.authed(appOnly(s.resolve)))
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	rs, ok := s.Backend.(Resolver)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("this service can't look up addresses"))
		return
	}
	q := preview.ResolveQuery{URL: r.URL.Query().Get("url")}
	for _, h := range r.URL.Query()["header"] {
		name, value, ok := strings.Cut(h, ":")
		if !ok || strings.TrimSpace(name) == "" {
			fail(w, http.StatusBadRequest, fmt.Errorf("header %q: want NAME: VALUE", h))
			return
		}
		q.Headers = append(q.Headers, alm.Match{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
	}
	for _, c := range r.URL.Query()["cookie"] {
		name, value, ok := strings.Cut(c, "=")
		if !ok || strings.TrimSpace(name) == "" {
			fail(w, http.StatusBadRequest, fmt.Errorf("cookie %q: want NAME=VALUE", c))
			return
		}
		q.Cookies = append(q.Cookies, alm.Match{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, err := rs.Resolve(ctx, q)
	if errors.Is(err, preview.ErrBadAddress) {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, res)
}
