package api

//go:generate go run ./tsgen ../../web/src/lib/api-types.ts

import (
	"errors"
	"net/http"
	"path/filepath"
	"time"

	"github.com/phuzle/alm-preview/internal/pairing"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/store"
)

// Settings are the web app's and the popup's shared choices (GET and PUT
// /api/settings). Theme, banner and shortcuts are kept in
// ALM_PLUGIN_HOME/settings.json (the popup can't read the app's storage);
// the autosleep default is config.json's sleep_after, the same value as
// `alm pv autosleep`.
type Settings struct {
	Theme      string `json:"theme"`       // light, dark or system
	Banner     bool   `json:"banner"`      // the extension's thin bar on preview pages
	Shortcuts  bool   `json:"shortcuts"`   // the app's single-key shortcuts: /, N, ?
	SleepAfter string `json:"sleep_after"` // autosleep default: a duration ("2h") or "off"
}

// settingsFile is settings.json: a missing field means its default.
type settingsFile struct {
	Theme     string `json:"theme,omitempty"`
	Banner    *bool  `json:"banner,omitempty"`
	Shortcuts *bool  `json:"shortcuts,omitempty"`
}

// DefaultSettings are used for anything the files don't say.
var DefaultSettings = Settings{Theme: "system", Banner: false, Shortcuts: true, SleepAfter: "off"}

func (s *Server) settingsPath() string { return filepath.Join(s.Home, "settings.json") }

func (f settingsFile) apply(out *Settings) {
	if validTheme(f.Theme) {
		out.Theme = f.Theme
	}
	if f.Banner != nil {
		out.Banner = *f.Banner
	}
	if f.Shortcuts != nil {
		out.Shortcuts = *f.Shortcuts
	}
}

func (s *Server) settings() Settings {
	out := DefaultSettings
	if s.Home == "" {
		return out
	}
	var f settingsFile
	if err := store.Read(s.settingsPath(), &f); err == nil {
		f.apply(&out)
	}
	if c, err := s.env().LoadConfig(); err == nil {
		out.SleepAfter = normalAfter(c.SleepAfter)
	}
	return out
}

func (s *Server) env() *preview.Env { return &preview.Env{Home: s.Home} }

// normalAfter shows an unset or zero sleep_after as "off".
func normalAfter(v string) string {
	if d, err := preview.ParseAfter(v); err != nil || d == 0 {
		return "off"
	}
	return v
}

func validTheme(t string) bool { return t == "light" || t == "dark" || t == "system" }

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) { reply(w, s.settings()) }

// putSettings is PUT /api/settings: changes the fields it is given.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Theme      *string `json:"theme"`
		Banner     *bool   `json:"banner"`
		Shortcuts  *bool   `json:"shortcuts"`
		SleepAfter *string `json:"sleep_after"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.Theme != nil && !validTheme(*in.Theme) {
		fail(w, http.StatusBadRequest, errors.New("theme is light, dark or system"))
		return
	}
	if in.SleepAfter != nil {
		if _, err := preview.ParseAfter(*in.SleepAfter); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	if in.Theme != nil || in.Banner != nil || in.Shortcuts != nil {
		var f settingsFile
		err := store.Update(s.settingsPath(), &f, func() error {
			if in.Theme != nil {
				f.Theme = *in.Theme
			}
			if in.Banner != nil {
				f.Banner = in.Banner
			}
			if in.Shortcuts != nil {
				f.Shortcuts = in.Shortcuts
			}
			return nil
		})
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	if in.SleepAfter != nil {
		v := *in.SleepAfter
		if d, _ := preview.ParseAfter(v); d == 0 {
			v = "off"
		}
		if err := s.env().SetSleepAfter("", v); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	s.events.stale(Stale{Kind: "settings", Paths: []string{"/api/settings", "/api/autosleep"}})
	reply(w, s.settings())
}

// ---- paired browsers ----

// PairedBrowser is one paired extension, without its token's hash.
type PairedBrowser struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Origin   string    `json:"origin"`
	Store    bool      `json:"store"` // the Chrome Web Store build (else unpacked or another build)
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used,omitzero"`
	This     bool      `json:"this,omitempty"` // the browser asking
}

// PairingInfo is GET /api/pairing.
type PairingInfo struct {
	Browsers []PairedBrowser `json:"browsers"`
	Pending  int             `json:"pending"` // codes that can still be used
}

// PairCode is POST /api/pairing/code: a one-time code to type in the popup.
type PairCode struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

// appOnly refuses an extension's token: only the dashboard (session cookie
// and its exact Origin, checked by authed) hands out codes and unpairs
// other browsers. An extension unpairs itself with DELETE /api/pair.
func (s *Server) appOnly(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if who(r) != WhoApp {
			fail(w, http.StatusForbidden, errors.New("only the dashboard can do this: run `alm pv dashboard`"))
			return
		}
		fn(w, r)
	}
}

func (s *Server) pairingList(w http.ResponseWriter, r *http.Request) {
	toks, err := s.Pairing.List()
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	pending, _ := s.Pairing.Pending()
	me, _ := r.Context().Value(ctxKey{}).(*pairing.Token)
	out := PairingInfo{Browsers: []PairedBrowser{}, Pending: pending}
	for _, t := range toks {
		out.Browsers = append(out.Browsers, PairedBrowser{ID: t.ID, Name: t.Name, Origin: t.Origin, Store: t.Origin == StoreExtensionOrigin,
			Created: t.Created, LastUsed: t.LastUsed, This: me != nil && me.ID == t.ID})
	}
	reply(w, out)
}

func (s *Server) pairingCode(w http.ResponseWriter, r *http.Request) {
	code, exp, err := s.Pairing.NewCode("")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.events.stale(Stale{Kind: "pairing", Paths: []string{"/api/pairing"}})
	reply(w, PairCode{Code: code, Expires: exp})
}

func (s *Server) pairingRemove(w http.ResponseWriter, r *http.Request) {
	removed, err := s.Pairing.Remove([]string{r.PathValue("id")}, false)
	if err != nil {
		if len(removed) == 0 {
			fail(w, http.StatusNotFound, err)
		} else {
			fail(w, http.StatusInternalServerError, err)
		}
		return
	}
	s.events.stale(Stale{Kind: "pairing", Paths: []string{"/api/pairing"}})
	reply(w, map[string]any{"removed": r.PathValue("id")})
}
