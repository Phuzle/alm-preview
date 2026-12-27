package pairing

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"path/filepath"
	"time"

	"github.com/phuzle/alm-preview/internal/store"
)

// The web app at https://preview.localhost signs in with a cookie: `alm pv
// dashboard` makes a one-time link, and opening it trades the link's secret
// for a session. Both are kept in ALM_PLUGIN_HOME/sessions.json, as hashes.

// LoginTTL is how long a link from `pv dashboard` can be opened.
const LoginTTL = 2 * time.Minute

// SessionTTL is how long a session lasts after it was last used.
const SessionTTL = 30 * 24 * time.Hour

// Session is a signed-in browser of the web app.
type Session struct {
	Hash     string    `json:"hash"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used"`
}

type login struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
}

type sessionFile struct {
	Logins   []login   `json:"logins"`
	Sessions []Session `json:"sessions"`
}

func (s Store) sessionPath() string { return filepath.Join(s.Home, "sessions.json") }

func secret(prefix string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func (f *sessionFile) prune(now time.Time) {
	var ls []login
	for _, l := range f.Logins {
		if l.Expires.After(now) {
			ls = append(ls, l)
		}
	}
	f.Logins = ls
	var ss []Session
	for _, x := range f.Sessions {
		if now.Sub(x.LastUsed) < SessionTTL {
			ss = append(ss, x)
		}
	}
	f.Sessions = ss
}

// NewLogin makes the secret of a one-time sign-in link.
func (s Store) NewLogin() (string, time.Time, error) {
	sec, err := secret("pvl_")
	if err != nil {
		return "", time.Time{}, err
	}
	now := time.Now().UTC()
	exp := now.Add(LoginTTL).Truncate(time.Second)
	var f sessionFile
	err = store.Update(s.sessionPath(), &f, func() error {
		f.prune(now)
		f.Logins = append(f.Logins, login{Hash: hash(sec), Expires: exp})
		return nil
	})
	return sec, exp, err
}

// ErrBadLogin is a used, expired or unknown sign-in link.
var ErrBadLogin = errors.New("this sign-in link was used or has expired: run `alm pv dashboard` for a new one")

// RedeemLogin trades a link's secret for a session secret. The link works
// once.
func (s Store) RedeemLogin(sec string) (string, error) {
	if sec == "" {
		return "", ErrBadLogin
	}
	want := hash(sec)
	var out string
	var f sessionFile
	err := store.Update(s.sessionPath(), &f, func() error {
		now := time.Now().UTC()
		f.prune(now)
		hit := -1
		for i, l := range f.Logins {
			if subtle.ConstantTimeCompare([]byte(l.Hash), []byte(want)) == 1 {
				hit = i
			}
		}
		if hit < 0 {
			return nil
		}
		f.Logins = append(f.Logins[:hit], f.Logins[hit+1:]...)
		ss, err := secret("pvs_")
		if err != nil {
			return err
		}
		t := now.Truncate(time.Second)
		f.Sessions = append(f.Sessions, Session{Hash: hash(ss), Created: t, LastUsed: t})
		out = ss
		return nil
	})
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", ErrBadLogin
	}
	return out, nil
}

// ErrNoSession is a missing, unknown or expired session.
var ErrNoSession = errors.New("not signed in: run `alm pv dashboard` to open the dashboard")

// CheckSession says whether a session secret is live, and keeps it alive
// (writing at most once an hour).
func (s Store) CheckSession(sec string) error {
	if sec == "" {
		return ErrNoSession
	}
	want := hash(sec)
	var f sessionFile
	if err := store.Read(s.sessionPath(), &f); err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, x := range f.Sessions {
		if subtle.ConstantTimeCompare([]byte(x.Hash), []byte(want)) != 1 {
			continue
		}
		if now.Sub(x.LastUsed) >= SessionTTL {
			return ErrNoSession
		}
		if now.Sub(x.LastUsed) > time.Hour {
			_ = store.Update(s.sessionPath(), &f, func() error {
				for i := range f.Sessions {
					if f.Sessions[i].Hash == want {
						f.Sessions[i].LastUsed = now.Truncate(time.Second)
					}
				}
				f.prune(now)
				return nil
			})
		}
		return nil
	}
	return ErrNoSession
}

// EndSession signs a session out.
func (s Store) EndSession(sec string) error {
	want := hash(sec)
	var f sessionFile
	return store.Update(s.sessionPath(), &f, func() error {
		kept := f.Sessions[:0]
		for _, x := range f.Sessions {
			if x.Hash != want {
				kept = append(kept, x)
			}
		}
		f.Sessions = kept
		return nil
	})
}
