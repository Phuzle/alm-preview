package api

//go:generate go run ./tsgen ../../web/src/lib/api-types.ts

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/phuzle/alm-preview/internal/store"
)

// Settings are the web app's and the popup's shared choices, kept in
// ALM_PLUGIN_HOME/settings.json (the popup can't read the app's storage).
type Settings struct {
	Theme string `json:"theme"` // light, dark or system
}

// DefaultSettings are used for anything settings.json doesn't say.
var DefaultSettings = Settings{Theme: "system"}

func (s *Server) settingsPath() string { return filepath.Join(s.Home, "settings.json") }

func (s *Server) settings() Settings {
	out := DefaultSettings
	if s.Home == "" {
		return out
	}
	var f Settings
	if err := store.Read(s.settingsPath(), &f); err == nil && validTheme(f.Theme) {
		out.Theme = f.Theme
	}
	return out
}

func validTheme(t string) bool { return t == "light" || t == "dark" || t == "system" }

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) { reply(w, s.settings()) }

// putSettings is PUT /api/settings: changes the fields it is given.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Theme *string `json:"theme"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Theme != nil && !validTheme(*in.Theme) {
		fail(w, http.StatusBadRequest, errors.New("theme is light, dark or system"))
		return
	}
	var f Settings
	err := store.Update(s.settingsPath(), &f, func() error {
		if !validTheme(f.Theme) {
			f.Theme = DefaultSettings.Theme
		}
		if in.Theme != nil {
			f.Theme = *in.Theme
		}
		return nil
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.events.stale(Stale{Kind: "settings", Paths: []string{"/api/settings"}})
	reply(w, f)
}
