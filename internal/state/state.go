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

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/store"
)

// Service is a service of a preview as it was linked.
type Service struct {
	ComposeService string `json:"compose_service"`
	ContainerPort  int    `json:"container_port"`
	Container      string `json:"container,omitempty"` // container name, once known
	Host           string `json:"host"`
	Public         bool   `json:"public,omitempty"`
	Shareable      bool   `json:"shareable,omitempty"`  // other previews may use it
	HTTPCheck      bool   `json:"http_check,omitempty"` // its manifest sets http_check: it speaks HTTP
}

// Addressed says whether the service's address is worth showing: it speaks
// HTTP (naming.SpeaksHTTP). A database's link exists, but nothing a browser
// can open answers there.
func (s Service) Addressed() bool { return naming.SpeaksHTTP(s.ContainerPort, s.HTTPCheck) }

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

	// M2.
	Group  string            `json:"group,omitempty"`  // the alm proxy group of its links, once applied
	Shares map[string]*Share `json:"shares,omitempty"` // its services replaced by another preview's, by service
	// Wires are upstreams pointed at another preview: service → upstream →
	// TARGET-ID.SERVICE.
	Wires map[string]map[string]string `json:"wires,omitempty"`
	// Joined are its compose services on the shared network, with the alias
	// each has there (shareable services and wire targets).
	Joined map[string]string `json:"joined,omitempty"`

	// M4.
	SeededFrom string    `json:"seeded_from,omitempty"` // the preview its volumes were copied from
	Slept      time.Time `json:"slept,omitzero"`        // when it was put to sleep
	// Initialized: when its manifest's on_create hook ran to the end (zero
	// with no hook, or until it works).
	Initialized time.Time `json:"initialized,omitzero"`
	Woken       time.Time `json:"woken,omitzero"` // when it last woke
	// UpAt is when its latest full up began (not `up --only`): a container
	// that finished before it wasn't started by it, so it is left over.
	// Zero for previews last brought up before it was recorded.
	UpAt time.Time `json:"up_at,omitzero"`
	// HookRuns are the last runs of its manifest's hooks, newest last, at
	// most MaxHookRuns. on_attach and on_detach runs are the provider's.
	HookRuns []HookRun `json:"hook_runs,omitempty"`
	// Areas are what it keeps inside other previews' shared services (a
	// database, a Vault path): from its manifest's data:, or guessed from
	// consume_env, recorded at each up and kept until it's removed with
	// its data.
	Areas []Area `json:"areas,omitempty"`

	Error   string    `json:"error,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// MaxHookRuns is how many hook runs a preview keeps.
const MaxHookRuns = 20

// HookRun is one run of a manifest hook.
type HookRun struct {
	ID      string    `json:"id"`                // unique within the preview, for links
	Hook    string    `json:"hook"`              // on_create, on_attach, on_detach, on_purge
	For     string    `json:"for,omitempty"`     // the consumer preview, for on_attach and on_detach
	Service string    `json:"service,omitempty"` // the provider's service it ran for
	Started time.Time `json:"started"`
	Millis  int64     `json:"duration_ms"`
	// Exit is the hook's exit code; -1 when it had none (it couldn't
	// start, or ran out of time).
	Exit   int    `json:"exit"`
	Error  string `json:"error,omitempty"`  // why it failed, in one line
	Output string `json:"output,omitempty"` // its last lines, stdout and stderr together
}

// AddHookRun records r, keeping the last MaxHookRuns.
func (p *Preview) AddHookRun(r HookRun) {
	p.HookRuns = append(p.HookRuns, r)
	if n := len(p.HookRuns) - MaxHookRuns; n > 0 {
		p.HookRuns = append([]HookRun(nil), p.HookRuns[n:]...)
	}
}

// Area is one place a preview keeps data inside a shared service.
type Area struct {
	Kind     string    `json:"kind"` // postgres, mysql, mongo, clickhouse, redis, vault
	Name     string    `json:"name"`
	Provider string    `json:"provider"`          // the providing preview's ID
	Service  string    `json:"service"`           // its service
	Guessed  bool      `json:"guessed,omitempty"` // read from a consume_env URL, not named in data:
	Since    time.Time `json:"since"`             // when an up first recorded it
}

// Same reports whether a and b name the same place.
func (a Area) Same(b Area) bool {
	return a.Kind == b.Kind && a.Name == b.Name && a.Provider == b.Provider && a.Service == b.Service
}

// Share is a consumer's use of another preview's service: an attachment.
type Share struct {
	Provider        string    `json:"provider"`         // the providing preview's ID
	ProviderService string    `json:"provider_service"` // its service
	Alias           string    `json:"alias"`            // its name on the shared network
	Port            int       `json:"port"`             // its container port
	Host            string    `json:"host"`             // its public hostname
	Stub            string    `json:"stub"`             // forwarder or inert
	Attached        time.Time `json:"attached,omitempty"`
	HookError       string    `json:"hook_error,omitempty"` // the last on_attach failure
}

// Rule is a route rule `pv route` made. It lives in the project's alm group.
type Rule struct {
	ID            string     `json:"id"`
	Host          string     `json:"host"`             // the hostname it applies to
	HostOf        string     `json:"host_of"`          // the preview owning Host, or "current"
	Path          string     `json:"path,omitempty"`   // path prefix
	Header        *alm.Match `json:"header,omitempty"` // header condition
	Cookie        *alm.Match `json:"cookie,omitempty"` // cookie condition
	Target        string     `json:"target"`           // preview ID
	TargetService string     `json:"target_service"`   // its service
	Added         time.Time  `json:"added"`
}

// Project is per-project state.
type Project struct {
	Current     string `json:"current,omitempty"`      // the preview PROJECT.localhost shows
	CurrentLink string `json:"current_link,omitempty"` // that hostname, once linked
	Group       string `json:"group,omitempty"`        // its alm proxy group, once applied
	Rules       []Rule `json:"rules,omitempty"`
}

// Network is the shared Docker network, when preview created it.
type Network struct {
	Name    string `json:"name"`
	Created bool   `json:"created"` // preview created it, so it may remove it
}

// State is state.json.
type State struct {
	Previews map[string]*Preview `json:"previews"`
	Projects map[string]*Project `json:"projects"`
	Network  *Network            `json:"network,omitempty"`
}

// Consumers are the previews attached to provider, by ID, with the service
// of each that uses it.
func (st *State) Consumers(provider string) []Attachment {
	var out []Attachment
	for _, p := range st.Sorted("") {
		for _, svc := range sortedKeys(p.Shares) {
			if sh := p.Shares[svc]; sh.Provider == provider {
				out = append(out, Attachment{Consumer: p.ID, Service: svc, Share: *sh})
			}
		}
	}
	return out
}

// Attachment is one consumer's use of a provider.
type Attachment struct {
	Consumer string `json:"consumer"`
	Service  string `json:"service"`
	Share
}

// UsesNetwork says whether any preview still joins or uses the shared network.
func (st *State) UsesNetwork() bool {
	for _, p := range st.Previews {
		if p.Status != "down" && (len(p.Joined) > 0 || len(p.Shares) > 0 || len(p.Wires) > 0) {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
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
