// Package pairing keeps the browser extension's one-time pairing codes and
// the tokens they are traded for, in ALM_PLUGIN_HOME/pairing.json. Only
// hashes are stored: a leaked file doesn't let anyone call the API.
package pairing

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/store"
)

// CodeTTL is how long a code from `pv pair` can be used.
const CodeTTL = 5 * time.Minute

// MaxFailures wrong codes in a row void every pending code.
const MaxFailures = 5

// codeAlphabet has no 0/O, 1/I/L: codes are read off a terminal and typed.
const codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// Code is a pending pairing code.
type Code struct {
	Hash    string    `json:"hash"`
	Name    string    `json:"name,omitempty"`
	Expires time.Time `json:"expires"`
}

// Token is a paired client.
type Token struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Origin   string    `json:"origin"` // the origin it paired from; only that origin may use it
	Hash     string    `json:"hash"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used,omitempty"`
}

type file struct {
	Codes    []Code  `json:"codes"`
	Tokens   []Token `json:"tokens"`
	Failures int     `json:"failures,omitempty"`
}

// Store is the pairing file of one plugin home.
type Store struct{ Home string }

func (s Store) path() string { return filepath.Join(s.Home, "pairing.json") }

func hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// NormalizeCode upper-cases a code and drops spaces and dashes.
func NormalizeCode(c string) string {
	c = strings.ToUpper(c)
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, c)
}

// NewCode makes a one-time code, shown as XXXX-XXXX.
func (s Store) NewCode(name string) (string, time.Time, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	var c strings.Builder
	for i, x := range b {
		if i == 4 {
			c.WriteByte('-')
		}
		c.WriteByte(codeAlphabet[int(x)%len(codeAlphabet)])
	}
	code := c.String()
	exp := time.Now().Add(CodeTTL).UTC().Truncate(time.Second)
	var f file
	err := store.Update(s.path(), &f, func() error {
		f.Codes = append(live(f.Codes), Code{Hash: hash(NormalizeCode(code)), Name: name, Expires: exp})
		f.Failures = 0
		return nil
	})
	return code, exp, err
}

func live(cs []Code) []Code {
	now := time.Now()
	var out []Code
	for _, c := range cs {
		if c.Expires.After(now) {
			out = append(out, c)
		}
	}
	return out
}

// ErrBadCode is a wrong, used or expired code.
var ErrBadCode = errors.New("wrong or expired pairing code: run `alm pv pair` for a new one")

// Redeem trades a code for a token, kept for origin. The secret is returned
// once and never stored.
func (s Store) Redeem(code, origin, name string) (Token, string, error) {
	want := hash(NormalizeCode(code))
	var tok Token
	var secret string
	var bad bool
	var f file
	err := store.Update(s.path(), &f, func() error {
		f.Codes = live(f.Codes)
		hit := -1
		for i, c := range f.Codes {
			if subtle.ConstantTimeCompare([]byte(c.Hash), []byte(want)) == 1 {
				hit = i
			}
		}
		if hit < 0 {
			bad = true
			f.Failures++
			if f.Failures >= MaxFailures {
				f.Codes, f.Failures = nil, 0
			}
			return nil
		}
		c := f.Codes[hit]
		f.Codes = append(f.Codes[:hit], f.Codes[hit+1:]...)
		f.Failures = 0
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		secret = "pvt_" + base64.RawURLEncoding.EncodeToString(raw)
		idb := make([]byte, 3)
		if _, err := rand.Read(idb); err != nil {
			return err
		}
		if name == "" {
			name = c.Name
		}
		if name == "" {
			name = "browser"
		}
		tok = Token{ID: hex.EncodeToString(idb), Name: name, Origin: origin, Hash: hash(secret), Created: time.Now().UTC().Truncate(time.Second)}
		f.Tokens = append(f.Tokens, tok)
		return nil
	})
	if err != nil {
		return Token{}, "", err
	}
	if bad {
		return Token{}, "", ErrBadCode
	}
	return tok, secret, nil
}

// ErrBadToken is an unknown or revoked token, or one used from another origin.
var ErrBadToken = errors.New("not paired: run `alm pv pair` and enter the code in the extension")

// Check finds the token for secret and origin, and notes when it was used
// (at most once a minute, to keep writes rare). An empty origin (a GET from
// the extension, which Chrome sends without one) matches a token of any
// origin.
func (s Store) Check(secret, origin string) (*Token, error) {
	if secret == "" {
		return nil, ErrBadToken
	}
	want := hash(secret)
	var f file
	if err := store.Read(s.path(), &f); err != nil {
		return nil, err
	}
	var found *Token
	for i := range f.Tokens {
		t := f.Tokens[i]
		if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(want)) == 1 && (origin == "" || t.Origin == origin) {
			found = &t
		}
	}
	if found == nil {
		return nil, ErrBadToken
	}
	if time.Since(found.LastUsed) > time.Minute {
		now := time.Now().UTC().Truncate(time.Second)
		_ = store.Update(s.path(), &f, func() error {
			for i := range f.Tokens {
				if f.Tokens[i].ID == found.ID {
					f.Tokens[i].LastUsed = now
				}
			}
			return nil
		})
		found.LastUsed = now
	}
	return found, nil
}

// List returns the paired tokens (hashes included; callers drop them).
func (s Store) List() ([]Token, error) {
	var f file
	if err := store.Read(s.path(), &f); err != nil {
		return nil, err
	}
	return f.Tokens, nil
}

// Pending says how many codes can still be used.
func (s Store) Pending() (int, error) {
	var f file
	if err := store.Read(s.path(), &f); err != nil {
		return 0, err
	}
	return len(live(f.Codes)), nil
}

// Remove revokes tokens by ID; all revokes every token and pending code.
func (s Store) Remove(ids []string, all bool) ([]Token, error) {
	var removed []Token
	var f file
	err := store.Update(s.path(), &f, func() error {
		kept := f.Tokens[:0]
		for _, t := range f.Tokens {
			hit := all
			for _, id := range ids {
				hit = hit || id == t.ID
			}
			if hit {
				removed = append(removed, t)
			} else {
				kept = append(kept, t)
			}
		}
		f.Tokens = kept
		if all {
			f.Codes = nil
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, id := range ids {
		ok := false
		for _, t := range removed {
			ok = ok || t.ID == id
		}
		if !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return removed, errors.New("no paired client with ID " + strings.Join(missing, ", ") + " (see `alm pv pair ls`)")
	}
	return removed, nil
}
