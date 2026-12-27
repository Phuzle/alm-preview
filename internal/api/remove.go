package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/phuzle/alm-preview/internal/preview"
)

// Remover is the web app's remove (W1c): a dry run, then the run of exactly
// that list. Envs implements it with the code `pv down` runs.
type Remover interface {
	PlanRemove(ctx context.Context, id string, data bool) (*preview.RemovePlan, error)
	// CheckRemove fails with preview.ErrPlanChanged when the list isn't
	// the one hash names any more.
	CheckRemove(ctx context.Context, id string, data bool, hash string) error
	RunRemove(ctx context.Context, id string, data bool, hash string) (*preview.DownResult, error)
}

// Sharer is the Shared services page's backend (W1c).
type Sharer interface {
	SharedServices(ctx context.Context) ([]preview.SharedService, error)
	RestartShared(ctx context.Context, provider, service string) (string, error)
}

// LongStarted is the answer of a request that started a long action.
type LongStarted struct {
	Action string `json:"action"` // its id
}

// routesW1c adds the remove and shared services routes. They take the web
// app's session only: the popup doesn't remove (the extension keeps its own
// two-step down) and has no shared services page.
func (s *Server) routesW1c(m *http.ServeMux) {
	m.HandleFunc("GET /api/previews/{project}/{slug}/remove", s.authed(appOnly(s.removePlan)))
	m.HandleFunc("POST /api/previews/{project}/{slug}/remove", s.authed(appOnly(s.removeRun)))
	m.HandleFunc("GET /api/shared", s.authed(appOnly(s.shared)))
	m.HandleFunc("POST /api/shared/{project}/{slug}/{service}/{action}", s.authed(appOnly(s.sharedAction)))
	m.HandleFunc("GET /api/long/{id}", s.authed(appOnly(s.longAction)))
}

// appOnly refuses the extension's token: authed leaves it in the context.
func appOnly(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(ctxKey{}) != nil {
			fail(w, http.StatusForbidden, errors.New("only the web app at "+AppOrigin+" does this"))
			return
		}
		fn(w, r)
	}
}

func w1cStatus(err error) int {
	if errors.Is(err, preview.ErrPlanChanged) {
		return http.StatusConflict
	}
	return statusOf(err)
}

func (s *Server) remover(w http.ResponseWriter) Remover {
	rm, ok := s.Backend.(Remover)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("this service can't remove previews"))
	}
	return rm
}

// removePlan is GET …/remove?data=1: what removing the preview takes,
// deleting nothing.
func (s *Server) removePlan(w http.ResponseWriter, r *http.Request) {
	rm := s.remover(w)
	if rm == nil {
		return
	}
	plan, err := rm.PlanRemove(r.Context(), pathID(r), r.URL.Query().Get("data") == "1")
	if err != nil {
		fail(w, w1cStatus(err), err)
		return
	}
	reply(w, plan)
}

// removeRun is POST …/remove {data, hash}: refused (409) when the list
// changed since the plan, otherwise run as a long action (202).
func (s *Server) removeRun(w http.ResponseWriter, r *http.Request) {
	rm := s.remover(w)
	if rm == nil {
		return
	}
	var in struct {
		Data bool   `json:"data"`
		Hash string `json:"hash"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Hash == "" {
		fail(w, http.StatusBadRequest, errors.New("hash is required: the plan's, from GET …/remove"))
		return
	}
	id := pathID(r)
	if err := rm.CheckRemove(r.Context(), id, in.Data, in.Hash); err != nil {
		fail(w, w1cStatus(err), err)
		return
	}
	title := "Remove " + id + ", keep data"
	if in.Data {
		title = "Remove " + id + " and delete its data"
	}
	act := s.Long.Run("remove", id, title, func(ctx context.Context) (string, error) {
		defer s.events.poke()
		res, err := rm.RunRemove(ctx, id, in.Data, in.Hash)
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

func (s *Server) shared(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.Backend.(Sharer)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("this service has no shared services"))
		return
	}
	rows, err := sh.SharedServices(r.Context())
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, rows)
}

// sharedAction is POST /api/shared/{project}/{slug}/{service}/{action}:
// sleep or wake the provider preview, or restart the one service. Sleep is
// refused at once (409) when M4's rules refuse it.
func (s *Server) sharedAction(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.Backend.(Sharer)
	sl, _ := s.Backend.(Sleeper)
	if !ok {
		fail(w, http.StatusNotFound, errors.New("this service has no shared services"))
		return
	}
	provider, service, action := pathID(r), r.PathValue("service"), r.PathValue("action")
	rows, err := sh.SharedServices(r.Context())
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	var row *preview.SharedService
	for i := range rows {
		if rows[i].Provider == provider && rows[i].Service == service {
			row = &rows[i]
		}
	}
	if row == nil {
		fail(w, http.StatusNotFound, fmt.Errorf("%s has no shared service %q", provider, service))
		return
	}
	var fn func(ctx context.Context) (string, error)
	switch action {
	case "sleep", "wake":
		if sl == nil {
			fail(w, http.StatusNotFound, fmt.Errorf("unknown action %q", action))
			return
		}
		if action == "sleep" && row.SleepRefused != "" {
			fail(w, http.StatusConflict, fmt.Errorf("%s can't sleep: %s", provider, row.SleepRefused))
			return
		}
		fn = func(ctx context.Context) (string, error) {
			if action == "sleep" {
				return sl.Sleep(ctx, provider)
			}
			return sl.Wake(ctx, provider)
		}
	case "restart":
		fn = func(ctx context.Context) (string, error) { return sh.RestartShared(ctx, provider, service) }
	default:
		fail(w, http.StatusNotFound, fmt.Errorf("unknown action %q", action))
		return
	}
	title := map[string]string{"sleep": "Sleep ", "wake": "Wake ", "restart": "Restart "}[action] + provider + "'s " + service
	act := s.Long.Run("shared-"+action, provider+" "+service, title, func(ctx context.Context) (string, error) {
		defer s.events.poke()
		return fn(ctx)
	})
	s.events.poke()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(LongStarted{Action: act})
}
