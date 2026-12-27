package api

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/pairing"
)

// AppOrigin is the web app's own origin (PLAN.md section 15).
const AppOrigin = "https://" + Hostname

// SessionCookie holds the web app's session. It is host-only (no Domain),
// HttpOnly, Secure and SameSite=Strict.
const SessionCookie = "pv_session"

// CSP keeps the app to its own files: no inline scripts (the theme is set by
// /theme.js), no framing. Inline styles are allowed for Radix's positioning.
const CSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'"

func appHeaders(h http.Header) {
	h.Set("Content-Security-Policy", CSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
}

// serveApp serves the embedded web app: files from assets/ are cached for a
// year (their names change with their content), everything else is
// revalidated, and an unknown path with no extension is a page of the app,
// so it gets index.html.
func (s *Server) serveApp(w http.ResponseWriter, r *http.Request) {
	appHeaders(w.Header())
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/login":
		s.login(w, r)
		return
	case "/theme.js":
		s.themeJS(w, r)
		return
	}
	if s.App == nil || !hasFile(s.App, "index.html") {
		notBuilt(w)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if hasFile(s.App, name) {
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		serveFile(w, r, s.App, name)
		return
	}
	if path.Ext(name) != "" || strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "no-cache")
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	serveFile(w, r, s.App, "index.html")
}

func hasFile(f fs.FS, name string) bool {
	st, err := fs.Stat(f, name)
	return err == nil && !st.IsDir()
}

func serveFile(w http.ResponseWriter, r *http.Request, f fs.FS, name string) {
	b, err := fs.ReadFile(f, name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	// ServeContent sets the type from the name and answers Range and HEAD.
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(b))
}

func page(w http.ResponseWriter, code int, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>%s</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>body{font:15px/1.5 system-ui,sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem;color:#e5e5e5;background:#0a0a0a}
code,pre{font-family:ui-monospace,monospace;background:#1c1c1c;border-radius:6px;padding:.1rem .35rem}pre{padding:.75rem 1rem}
@media (prefers-color-scheme: light){body{color:#171717;background:#fff}code,pre{background:#f2f2f2}}</style></head>
<body><h1>%s</h1>%s</body></html>`, html.EscapeString(title), html.EscapeString(title), body)
}

func notBuilt(w http.ResponseWriter) {
	page(w, http.StatusServiceUnavailable, "The dashboard isn't built into this program",
		`<p>This copy of alm-preview was built without its web app. From the repository:</p>
<pre>cd web &amp;&amp; bun install &amp;&amp; bun run build
cd .. &amp;&amp; go build -o alm-preview .</pre>
<p>or <code>make web build</code>. Releases include it. The API under <code>/api</code> works without it.</p>`)
}

// safeNext keeps a sign-in redirect on this site: a path, never a scheme or
// another host ("//evil", "/\evil").
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	for _, c := range next {
		if c < 0x20 || c == 0x7f {
			return "/"
		}
	}
	return next
}

// login is GET /login?t=SECRET&next=/path: the one-time link from `alm pv
// dashboard`. It sets the session cookie and goes on to next.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	sec, err := s.Pairing.RedeemLogin(r.URL.Query().Get("t"))
	if errors.Is(err, pairing.ErrBadLogin) {
		// An old link in a browser that is signed in already just goes on.
		if c, cerr := r.Cookie(SessionCookie); cerr == nil && s.Pairing.CheckSession(c.Value) == nil {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		time.Sleep(300 * time.Millisecond)
		page(w, http.StatusUnauthorized, "This sign-in link doesn't work any more",
			`<p>Links from <code>alm pv dashboard</code> work once, for two minutes. Run it again for a new one:</p><pre>alm pv dashboard</pre>`)
		return
	}
	if err != nil {
		page(w, http.StatusInternalServerError, "Couldn't sign in", "<p>"+html.EscapeString(err.Error())+"</p>")
		return
	}
	http.SetCookie(w, sessionCookie(sec, int(pairing.SessionTTL/time.Second)))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: SessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode}
}

// sessionAuth checks the session cookie. Anything but a read must also come
// from the app's own origin: SameSite=Strict keeps other sites' requests
// cookie-free, but previews on other .localhost names count as the same
// site.
func (s *Server) sessionAuth(r *http.Request) error {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return pairing.ErrNoSession
	}
	if err := s.Pairing.CheckSession(c.Value); err != nil {
		return err
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != AppOrigin {
		return errors.New("changes need the Origin " + AppOrigin)
	}
	return nil
}

// session is GET /api/session: whether the caller is signed in, and how.
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	via := "token"
	if r.Context().Value(ctxKey{}) == nil {
		via = "cookie"
	}
	reply(w, SessionInfo{SignedIn: true, Via: via, Version: s.Version})
}

// SessionInfo is GET /api/session.
type SessionInfo struct {
	SignedIn bool   `json:"signed_in"`
	Via      string `json:"via"` // cookie or token
	Version  string `json:"version"`
}

// logout is POST /api/logout: ends the cookie's session.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != AppOrigin {
		fail(w, http.StatusForbidden, errors.New("sign out from "+AppOrigin))
		return
	}
	if c, err := r.Cookie(SessionCookie); err == nil {
		if err := s.Pairing.EndSession(c.Value); err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
	}
	http.SetCookie(w, sessionCookie("", -1))
	reply(w, map[string]bool{"signed_out": true})
}

// themeJS is /theme.js, loaded in <head> before anything is drawn: it sets
// the theme the settings ask for, so the page never flashes the wrong one.
func (s *Server) themeJS(w http.ResponseWriter, r *http.Request) {
	theme := s.settings().Theme
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	// theme is one of three fixed words (settings are checked on the way in).
	io.WriteString(w, `(function(){var t=`+jsString(theme)+`;
var d=t==="dark"||(t==="system"&&window.matchMedia("(prefers-color-scheme: dark)").matches);
var e=document.documentElement;e.classList.toggle("dark",d);e.dataset.theme=t;e.style.colorScheme=d?"dark":"light"})();
`)
}

func jsString(s string) string {
	switch s {
	case "light", "dark", "system":
		return `"` + s + `"`
	}
	return `"system"`
}
