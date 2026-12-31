// Package api is the local HTTP API the browser extension talks to
// (PLAN.md section 8). It runs as the plugin's service on 127.0.0.1, behind
// https://preview.localhost, and calls the same code as the CLI.
//
// Every request needs an Origin from the allowed list (the extension), or,
// for a GET, no Origin and Sec-Fetch-Site: none (Chrome sends no Origin on an
// extension's GETs to hosts it has permission for), and a Host of the API
// itself; everything but pairing also needs a token from
// `alm pv pair`. Removing a preview always takes two calls: the first only
// returns the list and a token.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/phuzle/alm-preview/internal/extension"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/pairing"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/state"
)

// Hostname is the API's address through alm's proxy.
const Hostname = "preview.localhost"

// Group is the alm proxy group of the API's link.
const Group = "preview-api"

// ExtensionOrigin is the origin of the unpacked extension in extension/: its
// manifest's key fixes the ID.
const ExtensionOrigin = "chrome-extension://" + extension.UnpackedID

// StoreExtensionOrigin is the origin of the Chrome Web Store build.
const StoreExtensionOrigin = "chrome-extension://" + extension.StoreID

// ActionTimeout bounds start, stop, use and down. They don't follow the
// request: closing the popup mustn't stop a compose command halfway.
const ActionTimeout = 10 * time.Minute

// Backend is what the API calls; Envs implements it with the CLI's code.
type Backend interface {
	List(ctx context.Context, memory bool) ([]preview.Row, error)
	Hosts() ([]preview.HostInfo, error)
	Status(ctx context.Context, id string) (*preview.Status, error)
	Logs(ctx context.Context, id, service string, tail int) (string, error)
	Start(ctx context.Context, id string) (string, error)
	Stop(ctx context.Context, id string) (string, error)
	Use(ctx context.Context, id string) (string, error)
	Down(ctx context.Context, id string, volumes bool, token string) (*preview.DownResult, error)
	Routes(ctx context.Context) ([]preview.RuleRow, error)
	Route(ctx context.Context, o preview.RouteOptions) (*preview.RouteResult, error)
	Unroute(ctx context.Context, rules []string) ([]state.Rule, error)
	Stores(ctx context.Context) (*preview.StoreList, error)
	Doctor(ctx context.Context, fresh bool) (*preview.DoctorReport, error)
}

// Server is the API.
type Server struct {
	Backend Backend
	Pairing pairing.Store
	Origins []string // allowed Origin values
	Version string
	Port    int    // the port it listens on, for the Host check
	Home    string // ALM_PLUGIN_HOME, for the unpacked extension's version
	App     fs.FS  // the web app's build (web.App()); nil or empty shows how to build it

	Long LongRunner // long actions (remove, shared services): the activity log
	// Activity is the log of long actions (activity.go); New makes it.
	Activity *ActivityLog

	events *hub
	waker  *waker
}

// New makes a server.
func New(b Backend, home string, origins []string, version string) *Server {
	s := &Server{Backend: b, Pairing: pairing.Store{Home: home}, Origins: origins, Version: version, Home: home}
	s.events = newHub(s.snapshot)
	if rf, ok := b.(Refresher); ok {
		s.events.refresh, s.events.invalidate = rf.Refresh, rf.Invalidate
	}
	s.Activity = NewActivityLog(s.events.stale)
	s.Long = s.Activity
	if sl, ok := b.(Sleeper); ok {
		// A request on a sleeping preview's address wakes it: the service
		// itself started that.
		s.waker = newWaker(func(id string) (string, error) {
			e := s.Activity.Start(KindWake, id, WhoService)
			ctx, cancel := context.WithTimeout(WithProgress(context.Background(), e.Progress), ActionTimeout)
			defer cancel()
			msg, err := sl.Wake(ctx, id)
			e.Finish(msg, err)
			return msg, err
		}, s.events.poke)
	}
	return s
}

// Close stops the live-update poller.
func (s *Server) Close() { s.events.close() }

type ctxKey struct{}

// Handler routes the API under /api/ and serves the web app everywhere
// else.
func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/health", s.health)
	m.HandleFunc("POST /api/pair", s.pair)
	m.HandleFunc("DELETE /api/pair", s.authed(s.unpair))
	m.HandleFunc("GET /api/session", s.authed(s.session))
	m.HandleFunc("POST /api/logout", s.logout)
	m.HandleFunc("GET /api/settings", s.authed(s.getSettings))
	m.HandleFunc("PUT /api/settings", s.authed(s.putSettings))
	m.HandleFunc("GET /api/autosleep", s.authed(s.getAutosleep))
	m.HandleFunc("PUT /api/autosleep/{project}", s.authed(s.putAutosleep))
	m.HandleFunc("GET /api/pairing", s.authed(s.pairingList))
	m.HandleFunc("POST /api/pairing/code", s.authed(s.appOnly(s.pairingCode)))
	m.HandleFunc("DELETE /api/pairing/{id}", s.authed(s.appOnly(s.pairingRemove)))
	m.HandleFunc("GET /api/activity", s.authed(s.activityList))
	m.HandleFunc("GET /api/activity/{id}", s.authed(s.activityOne))
	m.HandleFunc("GET /api/previews", s.authed(s.previews))
	m.HandleFunc("GET /api/previews/{project}/{slug}", s.authed(s.status))
	m.HandleFunc("GET /api/previews/{project}/{slug}/logs", s.authed(s.logs))
	m.HandleFunc("GET /api/previews/{project}/{slug}/logs/stream", s.authed(s.logStream))
	m.HandleFunc("POST /api/previews/{project}/{slug}/{action}", s.authed(s.action))
	m.HandleFunc("POST /api/previews/{project}/{slug}/services/{service}/{action}", s.authed(s.serviceAction))
	m.HandleFunc("POST /api/previews/{project}/{slug}/leftovers", s.authed(appOnly(s.removeLeftovers)))
	m.HandleFunc("GET /api/data", s.authed(s.stores))
	m.HandleFunc("DELETE /api/data/{id...}", s.authed(s.deleteData))
	m.HandleFunc("GET /api/doctor", s.authed(s.doctor))
	m.HandleFunc("GET /api/routes", s.authed(s.routes))
	m.HandleFunc("POST /api/routes", s.authed(s.addRoute))
	m.HandleFunc("POST /api/routes/remove", s.authed(s.removeRoutes))
	m.HandleFunc("GET /api/events", s.authed(s.stream))
	m.HandleFunc("GET /api/app/events", s.authed(s.appStream))
	s.routesW1c(m)
	s.routesResolve(m)
	s.routesShare(m)
	s.routesDoctor(m)
	s.routesRerun(m)
	api := s.guard(m)
	app := http.HandlerFunc(s.serveApp)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostOK(r.Host) {
			// A sleeping preview's hostname is linked here (M4).
			if s.serveWake(w, r) {
				return
			}
			fail(w, http.StatusForbidden, errors.New("wrong Host: use https://"+Hostname))
			return
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			api.ServeHTTP(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}

// guard checks Origin on every API request, answers CORS preflights and
// keeps answers out of caches. (Host is checked before it, in Handler.)
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !s.originOK(origin) && !fromExtension(r) && !sameOriginRead(r) {
			fail(w, http.StatusForbidden, errors.New("this API only answers the alm-preview browser extension"))
			return
		}
		h := w.Header()
		if origin != "" {
			h.Set("Access-Control-Allow-Origin", origin)
		}
		h.Set("Vary", "Origin")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostOK allows the proxy's name and the loopback address itself, which
// keeps DNS-rebinding pages out.
func (s *Server) hostOK(host string) bool {
	if host == Hostname {
		return true
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		return false
	}
	if h == Hostname {
		return true
	}
	return (h == "127.0.0.1" || h == "localhost") && port == strconv.Itoa(s.Port)
}

// fromExtension is a GET with no Origin that no page started: Chrome sends
// requests from an extension to a host in its host_permissions this way
// (Sec-Fetch-Site: none, the same as a typed address, which can't carry a
// token). A page's fetch or XHR always has an Origin or a cross-site or
// same-site Sec-Fetch-Site, and a page's plain GETs (images, links) can't set
// Authorization, which everything but /api/health needs.
func fromExtension(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") == "none"
}

// sameOriginRead is a GET from the web app itself: browsers send no Origin
// on a same-origin GET, but always Sec-Fetch-Site, which pages can't set.
// Previews on other .localhost names are same-site, not same-origin.
func sameOriginRead(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
		r.Header.Get("Origin") == "" && r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

func (s *Server) originOK(o string) bool {
	if o == "" || o == "null" {
		return false
	}
	if o == AppOrigin {
		return true
	}
	for _, a := range s.Origins {
		if o == a {
			return true
		}
	}
	return false
}

// authed lets in the extension's bearer token or the web app's session
// cookie (sessionAuth).
func (s *Server) authed(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			if _, err := r.Cookie(SessionCookie); err != nil {
				fail(w, http.StatusUnauthorized, pairing.ErrBadToken)
				return
			}
			if err := s.sessionAuth(r); err != nil {
				fail(w, http.StatusUnauthorized, err)
				return
			}
			fn(w, r)
			return
		}
		t, err := s.Pairing.Check(strings.TrimSpace(secret), r.Header.Get("Origin"))
		if err != nil {
			fail(w, http.StatusUnauthorized, err)
			return
		}
		fn(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, t)))
	}
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ok": true, "version": s.Version, "api": 1}
	// The unpacked copy's version on disk: an unpacked extension that is
	// older reloads itself to pick it up.
	if s.Home != "" && extension.Installed(s.Home) {
		out["extension"] = extension.Version(extension.Dir(s.Home))
	}
	reply(w, out)
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(in.Name) > 60 {
		in.Name = in.Name[:60]
	}
	t, secret, err := s.Pairing.Redeem(in.Code, r.Header.Get("Origin"), in.Name)
	if errors.Is(err, pairing.ErrBadCode) {
		time.Sleep(300 * time.Millisecond) // slows guessing; codes also die after a few misses
		fail(w, http.StatusUnauthorized, err)
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.events.stale(Stale{Kind: "pairing", Paths: []string{"/api/pairing"}})
	reply(w, map[string]any{"id": t.ID, "name": t.Name, "token": secret})
}

func (s *Server) unpair(w http.ResponseWriter, r *http.Request) {
	t := r.Context().Value(ctxKey{}).(*pairing.Token)
	if _, err := s.Pairing.Remove([]string{t.ID}, false); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	s.events.stale(Stale{Kind: "pairing", Paths: []string{"/api/pairing"}})
	reply(w, map[string]any{"removed": t.ID})
}

// Snapshot is what the popup shows, and what /api/events sends on a change.
type Snapshot struct {
	Previews []preview.Row      `json:"previews"`
	Hosts    []preview.HostInfo `json:"hosts"`
	Routes   []preview.RuleRow  `json:"routes"`
}

func (s *Server) snapshot(ctx context.Context, memory bool) (*Snapshot, error) {
	rows, err := s.Backend.List(ctx, memory)
	if err != nil {
		return nil, err
	}
	hosts, err := s.Backend.Hosts()
	if err != nil {
		return nil, err
	}
	routes, err := s.Backend.Routes(ctx)
	if err != nil {
		return nil, err
	}
	return &Snapshot{Previews: rows, Hosts: hosts, Routes: routes}, nil
}

func (s *Server) previews(w http.ResponseWriter, r *http.Request) {
	snap, err := s.snapshot(r.Context(), r.URL.Query().Get("memory") == "1")
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	s.ageHeader(w)
	reply(w, snap)
}

// stores is the Data page: every volume and area, from the cache.
func (s *Server) stores(w http.ResponseWriter, r *http.Request) {
	l, err := s.Backend.Stores(r.Context())
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, l)
}

// doctor is the Doctor page's report; ?fresh=1 waits for a new one.
func (s *Server) doctor(w http.ResponseWriter, r *http.Request) {
	rep, err := s.Backend.Doctor(r.Context(), r.URL.Query().Get("fresh") == "1")
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, rep)
}

func pathID(r *http.Request) string { return r.PathValue("project") + "/" + r.PathValue("slug") }

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.Backend.Status(r.Context(), pathID(r))
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	s.ageHeader(w)
	reply(w, st)
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if tail <= 0 || tail > 500 {
		tail = 40
	}
	text, err := s.Backend.Logs(r.Context(), pathID(r), r.URL.Query().Get("service"), tail)
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, map[string]string{"text": text})
}

// action is POST /api/previews/{project}/{slug}/{action}. Every action but
// down runs in the service as an activity (runAction): the answer carries
// its ID, and ?wait=0 answers at once. down keeps its two calls (the first
// only lists what would go) and answers when done.
func (s *Server) action(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	act := r.PathValue("action")
	sl, sleeps := s.Backend.(Sleeper)
	var fn func(ctx context.Context, e *Entry) (string, error)
	switch act {
	case KindStart:
		fn = func(ctx context.Context, e *Entry) (string, error) { return s.Backend.Start(ctx, id) }
	case KindStop:
		fn = func(ctx context.Context, e *Entry) (string, error) { return s.Backend.Stop(ctx, id) }
	case KindRestart:
		fn = func(ctx context.Context, e *Entry) (string, error) {
			e.Progress("stopping…")
			if _, err := s.Backend.Stop(ctx, id); err != nil {
				return "", err
			}
			s.events.poke()
			e.Progress("starting…")
			msg, err := s.Backend.Start(ctx, id)
			if err != nil {
				return "", err
			}
			return strings.Replace(msg, "started", "restarted", 1), nil
		}
	case KindUse:
		fn = func(ctx context.Context, e *Entry) (string, error) { return s.Backend.Use(ctx, id) }
	case KindSleep, KindWake:
		if !sleeps {
			fail(w, http.StatusNotFound, fmt.Errorf("unknown action %q", act))
			return
		}
		if act == KindSleep {
			fn = func(ctx context.Context, e *Entry) (string, error) { return sl.Sleep(ctx, id) }
		} else {
			fn = func(ctx context.Context, e *Entry) (string, error) { return sl.Wake(ctx, id) }
		}
	case "down":
		s.down(w, r, id)
		return
	default:
		fail(w, http.StatusNotFound, fmt.Errorf("unknown action %q", act))
		return
	}
	s.runAction(w, r, act, id, fn)
}

// down is the remove flow's two calls (W1c moves it onto the activity log).
func (s *Server) down(w http.ResponseWriter, r *http.Request, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), ActionTimeout)
	defer cancel()
	defer s.events.poke()
	var in struct {
		Volumes bool   `json:"volumes"`
		Token   string `json:"token"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.Backend.Down(ctx, id, in.Volumes, in.Token)
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, res)
}

func (s *Server) routes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Backend.Routes(r.Context())
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, rows)
}

// addRoute adds a header rule: the extension's per-tab switch needs one per
// target. Path and cookie rules stay with the CLI.
func (s *Server) addRoute(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string `json:"id"`
		Service string `json:"service"`
		Current bool   `json:"current"`
		To      string `json:"to"`
		Path    string `json:"path"`
		Header  string `json:"header"` // "NAME: VALUE"
		Cookie  string `json:"cookie"` // "NAME=VALUE"
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if in.ID == "" || in.To == "" || in.Path == "" && in.Header == "" && in.Cookie == "" {
		fail(w, http.StatusBadRequest, errors.New("id, to and a path, header ('NAME: VALUE') or cookie (NAME=VALUE) are required"))
		return
	}
	defer s.events.poke()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, err := s.Backend.Route(ctx, preview.RouteOptions{On: in.ID, Service: in.Service, Current: in.Current, To: in.To, Path: in.Path, Header: in.Header, Cookie: in.Cookie})
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, res)
}

func (s *Server) removeRoutes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Rules []string `json:"rules"`
	}
	if err := readJSON(r, &in); err != nil || len(in.Rules) == 0 {
		fail(w, http.StatusBadRequest, errors.New("rules is required"))
		return
	}
	defer s.events.poke()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	removed, err := s.Backend.Unroute(ctx, in.Rules)
	if err != nil {
		fail(w, statusOf(err), err)
		return
	}
	reply(w, map[string]any{"removed": removed})
}

func readJSON(r *http.Request, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("bad JSON: %w", err)
	}
	return nil
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func statusOf(err error) int {
	switch {
	case errors.Is(err, state.ErrUnknown):
		return http.StatusNotFound
	case errors.Is(err, preview.ErrUntrusted), errors.Is(err, preview.ErrRefused):
		return http.StatusConflict
	case errors.Is(err, preview.ErrNoWaker):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}
