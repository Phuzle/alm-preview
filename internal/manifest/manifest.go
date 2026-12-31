// Package manifest finds, reads and checks a project's preview manifest
// (PLAN.md section 4).
package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/naming"
)

// RepoPath is where a manifest kept in the repository lives.
const RepoPath = ".alm/preview.yml"

// ComposeNames are the files compose itself looks for, in its order.
var ComposeNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// Manifest is a project's .alm/preview.yml.
type Manifest struct {
	Name     string              `yaml:"name"`
	Match    []string            `yaml:"match,omitempty"`
	Start    Start               `yaml:"start"`
	Isolate  Isolate             `yaml:"isolate,omitempty"`
	Services map[string]*Service `yaml:"services"`
	Env      map[string]string   `yaml:"env,omitempty"`

	// Hooks run code on the host, so trust covers them: on_attach and
	// on_detach run in a provider's checkout when a consumer starts or stops
	// using one of its shared services. on_create runs in the preview's own
	// checkout after its first up that works (again after a failed run), and
	// on_purge when `down --volumes` deletes its data: for data a preview
	// keeps outside its own volumes, such as a database on a shared server.
	Hooks map[string]any `yaml:"hooks,omitempty"`

	// CAEnv names the env var that tells this project's runtime about an
	// extra CA file, such as NODE_EXTRA_CA_CERTS. Services with public_names
	// get it set to alm's CA mounted in the container.
	CAEnv string `yaml:"ca_env,omitempty"`

	// Volumes are per-volume options, by compose volume key (the name under
	// the compose file's top-level volumes:). copy: true lets
	// `pv up --data-from` seed it from another preview of the project.
	Volumes map[string]*Volume `yaml:"volumes,omitempty"`

	Path     string `yaml:"-"` // the file it was read from
	Source   string `yaml:"-"` // "repo" or "local"
	Root     string `yaml:"-"` // the folder paths are relative to: the one holding .alm/
	Checkout string `yaml:"-"` // the git checkout holding Root (Root outside git)
}

// Start says how to bring the stack up.
type Start struct {
	Compose []string `yaml:"compose,omitempty"`
	// Overrides are compose files kept beside a local manifest, outside the
	// checkout, given after compose: every checkout gets them with no files
	// of its own. Paths are relative to the manifest's folder.
	Overrides    []string `yaml:"overrides,omitempty"`
	Command      string   `yaml:"command,omitempty"`
	Profiles     []string `yaml:"profiles,omitempty"`
	EnvFile      string   `yaml:"env_file,omitempty"`
	Ready        string   `yaml:"ready,omitempty"`         // wait (default) or none
	ReadyTimeout int      `yaml:"ready_timeout,omitempty"` // seconds, default 300
	Labels       *bool    `yaml:"labels,omitempty"`        // add alm.preview labels with an override file (default true)
}

// Isolate names the env vars that keep previews apart.
type Isolate struct {
	Project  string `yaml:"project,omitempty"`   // default COMPOSE_PROJECT_NAME
	ImageTag string `yaml:"image_tag,omitempty"` // optional
}

// Service is one endpoint of a preview.
type Service struct {
	ContainerPort int    `yaml:"container_port"`
	PortEnv       string `yaml:"port_env,omitempty"`
	// Host gives the service a fixed address, HOST.PROJECT.localhost, the
	// same for whichever preview runs it (one at a time): for a project's
	// shared infrastructure, such as keycloak.app.localhost.
	Host           string `yaml:"host,omitempty"`
	Public         bool   `yaml:"public,omitempty"`
	ComposeService string `yaml:"compose_service,omitempty"` // default: the service's own name
	HTTPCheck      string `yaml:"http_check,omitempty"`      // a path polled until it answers below 500

	// Provider side: other previews may use this service (`pv up --share`).
	// It joins the shared network with an alias.
	Shareable bool `yaml:"shareable,omitempty"`

	// Consumer side, when this service is replaced by a shared one.
	// ConsumeEnv is env set for compose, with {{shared.*}} templates.
	ConsumeEnv map[string]string `yaml:"consume_env,omitempty"`
	// Stub is what runs in its place: forwarder (default; a TCP forwarder
	// with the service's name) or inert (a healthy no-op; every reference
	// must go through consume_env).
	Stub string `yaml:"stub,omitempty"`
	// SkipWith are compose services only this one needs (its database);
	// they get inert stubs too when it's shared.
	SkipWith []string `yaml:"skip_with,omitempty"`
	// Data is what this preview keeps inside the shared service while it
	// uses it (its database, its Vault path), for the Data page. Names are
	// templates, like consume_env. Without it, database URLs in consume_env
	// are read for a guess.
	Data []DataArea `yaml:"data,omitempty"`

	// PublicNames gives this service's container the shared services' public
	// hostnames (extra_hosts to host-gateway) and alm's CA, for clients that
	// only take an issuer URL.
	PublicNames bool `yaml:"public_names,omitempty"`

	// Upstreams name the env var that points this service at another one:
	// upstream → VAR. `pv wire` sets VAR to another preview's service.
	Upstreams map[string]string `yaml:"upstreams,omitempty"`
}

// DataArea is one place a consumer keeps data inside a shared service.
type DataArea struct {
	Kind string `yaml:"kind"` // one of DataKinds
	Name string `yaml:"name"` // a template: shop_{{preview.key}}
}

// DataKinds are the kinds of DataArea.
var DataKinds = []string{"postgres", "mysql", "mongo", "clickhouse", "redis", "vault"}

// Volume is a compose volume's preview options.
type Volume struct {
	Copy bool `yaml:"copy,omitempty"` // `pv up --data-from` may copy it
}

// CopyableVolumes are the compose volume keys marked copy: true, sorted.
func (m *Manifest) CopyableVolumes() []string {
	var out []string
	for k, v := range m.Volumes {
		if v != nil && v.Copy {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// HookNames are the hooks a manifest may have.
var HookNames = []string{"on_attach", "on_detach", "on_create", "on_purge"}

// OverrideFiles are start.overrides as absolute paths.
func (m *Manifest) OverrideFiles() []string {
	var out []string
	for _, f := range m.Start.Overrides {
		out = append(out, filepath.Join(filepath.Dir(m.Path), f))
	}
	return out
}

// ComposeFiles are the files compose gets: start.compose (relative to the
// checkout), then start.overrides (absolute).
func (m *Manifest) ComposeFiles() []string {
	return append(slices.Clone(m.Start.Compose), m.OverrideFiles()...)
}

// FixedHost is the fixed address of a service with host:, or "".
func (m *Manifest) FixedHost(service string) string {
	if s := m.Services[service]; s != nil && s.Host != "" {
		return s.Host + "." + m.Name + "." + naming.Domain
	}
	return ""
}

// Hook is the command of a hook, or "".
func (m *Manifest) Hook(name string) string {
	s, _ := m.Hooks[name].(string)
	return s
}

// Container is the compose service that runs s.
func (s *Service) Container(name string) string {
	if s.ComposeService != "" {
		return s.ComposeService
	}
	return name
}

// Parse reads a manifest from YAML. Unknown fields are errors, so typos show.
func Parse(b []byte) (*Manifest, error) {
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the manifest is empty")
		}
		return nil, err
	}
	return &m, nil
}

// Load reads and checks the manifest at path, for the checkout at root.
func Load(path, root, source string) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m.Path, m.Root, m.Source = path, root, source
	if m.Name == "" && source == "local" {
		m.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	m.defaults()
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// Earlier reads an earlier copy of the manifest at path (from git, say),
// with defaults but without checks, only to compare its TrustedYAML.
func Earlier(b []byte, path, root, source string) (*Manifest, error) {
	m, err := Parse(b)
	if err != nil {
		return nil, err
	}
	m.Path, m.Root, m.Source = path, root, source
	m.defaults()
	return m, nil
}

func (m *Manifest) defaults() {
	if m.Isolate.Project == "" {
		m.Isolate.Project = "COMPOSE_PROJECT_NAME"
	}
	if m.Start.Ready == "" {
		m.Start.Ready = "wait"
	}
	if m.Start.ReadyTimeout == 0 {
		m.Start.ReadyTimeout = 300
	}
	if len(m.Start.Compose) == 0 && m.Start.Command == "" && m.Root != "" {
		for _, n := range ComposeNames {
			if _, err := os.Stat(filepath.Join(m.Root, n)); err == nil {
				m.Start.Compose = []string{n}
				break
			}
		}
	}
	if len(m.Services) == 1 {
		for _, s := range m.Services {
			s.Public = true
		}
	}
}

// Validate says what's wrong with a manifest, all at once.
func (m *Manifest) Validate() error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if m.Name == "" {
		add("name is missing")
	} else if !naming.ValidLabel(m.Name) || len(m.Name) > 30 {
		add("name %q: use lower-case letters, digits and dashes, 30 at most", m.Name)
	}
	if len(m.Start.Compose) > 0 && m.Start.Command != "" {
		add("start: give compose or command, not both")
	}
	if len(m.Start.Compose) == 0 && m.Start.Command == "" {
		add("start: give compose files or a command (no compose file found)")
	}
	for _, f := range append(m.Start.Compose, m.Start.EnvFile) {
		if filepath.IsAbs(f) || strings.HasPrefix(filepath.Clean(f), "..") {
			add("start: %q must be a path inside the checkout", f)
		}
	}
	for _, f := range m.Start.Overrides {
		switch {
		case m.Source != "local":
			add("start.overrides is for a manifest kept outside the repo; list %q under start.compose", f)
		case filepath.IsAbs(f) || strings.HasPrefix(filepath.Clean(f), ".."):
			add("start.overrides: %q must be a path inside the manifest's folder", f)
		}
	}
	if len(m.Start.Overrides) > 0 && m.Start.Command != "" {
		add("start.overrides go with compose, not command")
	}
	if !slices.Contains([]string{"wait", "none"}, m.Start.Ready) {
		add("start.ready is wait or none, not %q", m.Start.Ready)
	}
	if len(m.Services) == 0 {
		add("services: name at least one")
	}
	var public []string
	ports := map[string]string{}
	for _, name := range m.ServiceNames() {
		s := m.Services[name]
		if s == nil {
			add("services.%s is empty", name)
			continue
		}
		if !naming.ValidService(name) {
			add("services.%s: use lower-case letters, digits and dashes", name)
		}
		if s.ContainerPort < 1 || s.ContainerPort > 65535 {
			add("services.%s.container_port is missing or out of range", name)
		}
		if s.Public {
			public = append(public, name)
		}
		if s.Host != "" && (!naming.ValidLabel(s.Host) || naming.CheckSlug(s.Host) != nil) {
			add("services.%s.host %q: one label of lower-case letters, digits and dashes", name, s.Host)
		}
		if s.PortEnv != "" {
			if other, dup := ports[s.PortEnv]; dup {
				add("services.%s and %s use the same port_env %s", other, name, s.PortEnv)
			}
			ports[s.PortEnv] = name
		}
	}
	for _, name := range m.ServiceNames() {
		s := m.Services[name]
		if s == nil {
			continue
		}
		if !slices.Contains([]string{"", "forwarder", "inert"}, s.Stub) {
			add("services.%s.stub is forwarder or inert, not %q", name, s.Stub)
		}
		for i, d := range s.Data {
			if !slices.Contains(DataKinds, d.Kind) {
				add("services.%s.data[%d].kind is one of %s, not %q", name, i, strings.Join(DataKinds, ", "), d.Kind)
			}
			if strings.TrimSpace(d.Name) == "" {
				add("services.%s.data[%d].name is missing", name, i)
			}
		}
		for up, v := range s.Upstreams {
			if v == "" || strings.ContainsAny(v, "= ") {
				add("services.%s.upstreams.%s: give the env var it sets", name, up)
			}
		}
	}
	for k, v := range m.Hooks {
		if !slices.Contains(HookNames, k) {
			add("hooks.%s: known hooks are %s", k, strings.Join(HookNames, ", "))
		} else if _, ok := v.(string); !ok {
			add("hooks.%s is a shell command (a string)", k)
		}
	}
	for k, v := range m.Volumes {
		if !volumeKeyRe(k) {
			add("volumes.%s: give the compose volume's key (letters, digits, '.', '_' and '-')", k)
		}
		if v == nil {
			add("volumes.%s is empty (give copy: true)", k)
		}
	}
	if len(public) > 1 {
		add("only one service can be public: %s are", strings.Join(public, ", "))
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n  "))
	}
	return nil
}

// volumeKeyRe matches compose's volume keys: [a-zA-Z0-9][a-zA-Z0-9_.-]*.
func volumeKeyRe(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !alnum && (i == 0 || !strings.ContainsRune("_.-", r)) {
			return false
		}
	}
	return true
}

// ServiceNames are the services, sorted.
func (m *Manifest) ServiceNames() []string {
	n := make([]string, 0, len(m.Services))
	for k := range m.Services {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// Public is the public service's name, or "".
func (m *Manifest) Public() string {
	for _, n := range m.ServiceNames() {
		if m.Services[n] != nil && m.Services[n].Public {
			return n
		}
	}
	return ""
}

// TrustHash is the hash approval is stored under: everything in the manifest
// that decides what code runs and with which environment (start, isolate,
// env, hooks, and which volumes may be filled with another preview's data).
// Services and match only pick ports and names.
func (m *Manifest) TrustHash() string {
	h, _ := m.TrustSnapshot()
	return h
}

// TrustSnapshot is TrustHash and TrustedYAML from one reading of the
// override files, so the text shown is exactly what the hash approves.
func (m *Manifest) TrustSnapshot() (hash, text string) {
	part := m.TrustedPart()
	return hashOf(part), yamlOf(part)
}

func hashOf(part map[string]any) string {
	b, _ := json.Marshal(part)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func yamlOf(part map[string]any) string {
	b, _ := yaml.Marshal(part)
	return string(b)
}

// TrustedPart is what TrustHash covers, shown to the user when asking.
func (m *Manifest) TrustedPart() map[string]any {
	return m.trustedPart(func(abs string) string {
		b, err := os.ReadFile(abs)
		if err != nil {
			return "missing"
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	})
}

// TrustedYAMLFrom renders TrustedPart with each override file's checksum
// from sum (given its absolute path): for an earlier copy, the files as
// they were then.
func (m *Manifest) TrustedYAMLFrom(sum func(abs string) string) string {
	return yamlOf(m.trustedPart(sum))
}

func (m *Manifest) trustedPart(sum func(abs string) string) map[string]any {
	part := map[string]any{"start": m.Start, "isolate": m.Isolate}
	if len(m.Env) > 0 {
		part["env"] = m.Env
	}
	if len(m.Hooks) > 0 {
		part["hooks"] = m.Hooks
	}
	// Only when set, so manifests approved before M4 keep their hash.
	if c := m.CopyableVolumes(); len(c) > 0 {
		part["copy_volumes"] = c
	}
	// Override files decide what runs, so their content is approved too.
	if len(m.Start.Overrides) > 0 {
		sums := map[string]string{}
		for i, f := range m.OverrideFiles() {
			sums[m.Start.Overrides[i]] = sum(f)
		}
		part["override_files"] = sums
	}
	return part
}

// TrustedYAML renders TrustedPart for a prompt.
func (m *Manifest) TrustedYAML() string {
	_, t := m.TrustSnapshot()
	return t
}

// ErrNotFound means no manifest applies to a checkout.
var ErrNotFound = errors.New("no preview manifest")

// Find looks for the manifest that applies to dir: .alm/preview.yml in its
// checkout, then a file in home/projects whose match names one of the
// checkout's git remotes.
func Find(dir, home string) (*Manifest, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real // git answers with real paths (/private/var, not /var)
	}
	root := gitx.Toplevel(abs)
	if root == "" {
		root = abs
	}
	// The nearest .alm/preview.yml between dir and the checkout's root wins,
	// so one repository can hold several projects.
	for d := abs; ; d = filepath.Dir(d) {
		for _, name := range []string{RepoPath, ".alm/preview.yaml"} {
			p := filepath.Join(d, name)
			if _, err := os.Stat(p); err == nil {
				m, err := Load(p, d, "repo")
				if m != nil {
					m.Checkout = root
				}
				return m, err
			}
		}
		if d == root || !strings.HasPrefix(d, root) || filepath.Dir(d) == d {
			break
		}
	}
	remotes := gitx.Remotes(root)
	if home != "" && len(remotes) > 0 {
		files, _ := filepath.Glob(filepath.Join(home, "projects", "*.yml"))
		more, _ := filepath.Glob(filepath.Join(home, "projects", "*.yaml"))
		for _, p := range append(files, more...) {
			b, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			var head struct {
				Match []string `yaml:"match"`
			}
			if yaml.Unmarshal(b, &head) != nil {
				continue
			}
			for _, want := range head.Match {
				if slices.Contains(remotes, gitx.NormalizeRemote("https://"+strings.TrimPrefix(strings.TrimPrefix(want, "https://"), "http://"))) {
					m, err := Load(p, root, "local")
					if m != nil {
						m.Checkout = root
					}
					return m, err
				}
			}
		}
	}
	where := filepath.Join(root, RepoPath)
	if home != "" {
		where += " or " + filepath.Join(home, "projects", "NAME.yml")
	}
	return nil, fmt.Errorf("%w for %s (looked for %s; `alm pv init` drafts one)", ErrNotFound, root, where)
}
