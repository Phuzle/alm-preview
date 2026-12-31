package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/preview"
)

// Autosleep is GET /api/autosleep: the default every project follows and
// the projects with their own value, from config.json, the same file as
// `alm pv autosleep [--project P]`. Each value is a duration ("2h") or
// "off". A project's effective value is its own, else the default.
type Autosleep struct {
	Default  string            `json:"default"`
	Projects map[string]string `json:"projects"`
}

func (s *Server) autosleep() (Autosleep, error) {
	out := Autosleep{Default: "off", Projects: map[string]string{}}
	if s.Home == "" {
		return out, nil
	}
	c, err := s.env().LoadConfig()
	if err != nil {
		return out, err
	}
	out.Default = normalAfter(c.SleepAfter)
	for name, pc := range c.Projects {
		if pc != nil && pc.SleepAfter != "" {
			out.Projects[name] = normalAfter(pc.SleepAfter)
		}
	}
	return out, nil
}

func (s *Server) getAutosleep(w http.ResponseWriter, r *http.Request) {
	a, err := s.autosleep()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	reply(w, a)
}

// putAutosleep is PUT /api/autosleep/{project} {"sleep_after": V}: V is a
// duration, "off", or "default" to follow the default again.
func (s *Server) putAutosleep(w http.ResponseWriter, r *http.Request) {
	project := r.PathValue("project")
	if !naming.ValidLabel(project) {
		fail(w, http.StatusBadRequest, fmt.Errorf("%q is not a project name", project))
		return
	}
	var in struct {
		SleepAfter *string `json:"sleep_after"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.SleepAfter == nil {
		fail(w, http.StatusBadRequest, errors.New("sleep_after is a duration like 2h, off, or default"))
		return
	}
	v := strings.TrimSpace(*in.SleepAfter)
	if v != "default" {
		d, err := preview.ParseAfter(v)
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("%w; or default to follow the default", err))
			return
		}
		if d == 0 {
			v = "off" // "0" and the like
		}
	}
	// The value is checked: what fails now is writing config.json.
	if err := s.env().SetSleepAfter(project, v); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.events.stale(Stale{Kind: "settings", Paths: []string{"/api/autosleep"}})
	s.getAutosleep(w, r)
}
