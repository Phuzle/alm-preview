// Package state is ALM_PLUGIN_HOME/state.json: every preview this plugin made
// and everything it created for it. Preview only ever stops, removes or
// relinks what this file says it created (PLAN.md section 6).
package state

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/phuzle/alm-preview/internal/store"
)

// Service is a service of a preview as it was linked.
type Service struct {
	ComposeService string `json:"compose_service"`
	ContainerPort  int    `json:"container_port"`
	Container      string `json:"container,omitempty"` // container name, once known
	Host           string `json:"host"`
	Public         bool   `json:"public,omitempty"`
}

// Preview is one preview.
type Preview struct {
	ID             string             `json:"id"`
	Project        string             `json:"project"`
	Slug           string             `json:"slug"`
	Dir            string             `json:"dir"`
	Manifest       string             `json:"manifest"`
	ManifestHash   string             `json:"manifest_hash"`
	ComposeProject string             `json:"compose_project"`
	ComposeFiles   []string           `json:"compose_files,omitempty"`
	Command        bool               `json:"command,omitempty"` // started with start.command
	ImageTag       string             `json:"image_tag"`
	Branch         string             `json:"branch,omitempty"` // at the last up
	Commit         string             `json:"commit,omitempty"`
	Services       map[string]Service `json:"services"`
	Links          []string           `json:"links"`             // hostnames this preview created
	Volumes        []string           `json:"volumes,omitempty"` // volumes it owns
	Images         []string           `json:"images,omitempty"`  // images built with its tag
	Status         string             `json:"status"`            // starting, up, failed, stopped
	Error          string             `json:"error,omitempty"`
	Created        time.Time          `json:"created"`
	Updated        time.Time          `json:"updated"`
}

// Project is per-project state.
type Project struct {
	Current     string `json:"current,omitempty"`      // the preview PROJECT.localhost shows
	CurrentLink string `json:"current_link,omitempty"` // that hostname, once linked
}

// State is state.json.
type State struct {
	Previews map[string]*Preview `json:"previews"`
	Projects map[string]*Project `json:"projects"`
}

// Store is state.json in one ALM_PLUGIN_HOME.
type Store struct{ Home string }

func (s Store) path() string { return filepath.Join(s.Home, "state.json") }

// Load reads the state.
func (s Store) Load() (*State, error) {
	st := &State{}
	if err := store.Read(s.path(), st); err != nil {
		return nil, fmt.Errorf("reading %s: %w", s.path(), err)
	}
	st.init()
	return st, nil
}

// Update changes the state under a lock.
func (s Store) Update(fn func(*State) error) error {
	st := &State{}
	return store.Update(s.path(), st, func() error {
		st.init()
		return fn(st)
	})
}

func (st *State) init() {
	if st.Previews == nil {
		st.Previews = map[string]*Preview{}
	}
	if st.Projects == nil {
		st.Projects = map[string]*Project{}
	}
}

// ErrUnknown means no preview has that ID.
var ErrUnknown = errors.New("no such preview")

// Get finds a preview by ID.
func (st *State) Get(id string) (*Preview, error) {
	if p, ok := st.Previews[id]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("%w: %s (see `alm pv ls`)", ErrUnknown, id)
}

// Sorted lists previews by ID, optionally of one project.
func (st *State) Sorted(project string) []*Preview {
	var out []*Preview
	for _, p := range st.Previews {
		if project == "" || p.Project == project {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Proj returns the project's state, creating it.
func (st *State) Proj(name string) *Project {
	p := st.Projects[name]
	if p == nil {
		p = &Project{}
		st.Projects[name] = p
	}
	return p
}

// HostOwner says which preview (or project's current link) owns a hostname.
func (st *State) HostOwner(host string) string {
	for _, p := range st.Previews {
		for _, l := range p.Links {
			if l == host {
				return p.ID
			}
		}
	}
	for name, p := range st.Projects {
		if p.CurrentLink == host {
			return name + " (current)"
		}
	}
	return ""
}

// AddLink records that p created host, once.
func (p *Preview) AddLink(host string) {
	for _, l := range p.Links {
		if l == host {
			return
		}
	}
	p.Links = append(p.Links, host)
}

// ServiceNames are p's services, sorted.
func (p *Preview) ServiceNames() []string {
	n := make([]string, 0, len(p.Services))
	for k := range p.Services {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// PublicService is p's public service, or "".
func (p *Preview) PublicService() string {
	for _, n := range p.ServiceNames() {
		if p.Services[n].Public {
			return n
		}
	}
	return ""
}

// Token is a pending two-step deletion: the plan a first MCP call showed,
// which a second call must name.
type Token struct {
	Token   string    `json:"token"`
	Action  string    `json:"action"` // "down:ID" or "gc"
	Digest  string    `json:"digest"` // hash of the plan shown
	Expires time.Time `json:"expires"`
}

type tokenFile struct {
	Tokens []Token `json:"tokens"`
}

// TokenTTL is how long a deletion token stays valid.
const TokenTTL = 10 * time.Minute

// IssueToken stores a token for action and digest.
func (s Store) IssueToken(action, digest string) (string, error) {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	var f tokenFile
	err := store.Update(filepath.Join(s.Home, "tokens.json"), &f, func() error {
		now := time.Now()
		kept := f.Tokens[:0]
		for _, t := range f.Tokens {
			if t.Expires.After(now) {
				kept = append(kept, t)
			}
		}
		f.Tokens = append(kept, Token{Token: tok, Action: action, Digest: digest, Expires: now.Add(TokenTTL)})
		return nil
	})
	return tok, err
}

// UseToken checks and spends a token. The digest must match the plan as it is
// now, so nothing changed between the two calls.
func (s Store) UseToken(tok, action, digest string) error {
	var f tokenFile
	var found *Token
	err := store.Update(filepath.Join(s.Home, "tokens.json"), &f, func() error {
		for i, t := range f.Tokens {
			if t.Token == tok {
				t := t
				found = &t
				f.Tokens = append(f.Tokens[:i], f.Tokens[i+1:]...)
				return nil
			}
		}
		return nil
	})
	switch {
	case err != nil:
		return err
	case found == nil:
		return errors.New("unknown or used token: call again without a token to get a new list")
	case time.Now().After(found.Expires):
		return errors.New("the token expired: call again without a token to get a new list")
	case found.Action != action:
		return fmt.Errorf("the token is for %s, not %s", found.Action, action)
	case found.Digest != digest:
		return errors.New("what would be deleted changed since the list was made: call again without a token to see it")
	}
	return nil
}
