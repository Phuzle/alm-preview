// Package override writes the compose file preview adds to a project's own
// with -f: labels on every service, the shared network for shareable services
// and wired backends, and stubs in place of services another preview shares
// (PLAN.md section 7). It never touches the project's files.
package override

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Config is the part of `docker compose config --format json` preview reads.
type Config struct {
	Services map[string]ConfigService `json:"services"`
}

// ConfigService is one service of Config.
type ConfigService struct {
	// Networks as compose resolved them; a service with none has "default".
	Networks map[string]any `json:"networks"`
	Ports    []any          `json:"ports"`
}

// ParseConfig reads `docker compose config --format json`.
func ParseConfig(b []byte) (*Config, error) {
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("reading docker compose config: %w", err)
	}
	return &c, nil
}

// Names are the services, sorted.
func (c *Config) Names() []string {
	out := make([]string, 0, len(c.Services))
	for n := range c.Services {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Stub kinds.
const (
	Forwarder = "forwarder"
	Inert     = "inert"
)

// Images the stubs use. Small, and pulled once.
const (
	ForwarderImage = "nginx:alpine"
	InertImage     = "busybox:latest"
)

// CAPath is where alm's CA is mounted in containers with public names.
const CAPath = "/etc/alm-preview/ca.pem"

// Replacement is a service replaced by another preview's shared one.
type Replacement struct {
	Stub   string // Forwarder or Inert
	Listen int    // the port the project's own clients call it on
	Alias  string // the shared service on the shared network
	Port   int    // and its port there
}

// Spec is everything the override does.
type Spec struct {
	Label     string // label name, set to PreviewID on every service
	PreviewID string
	Network   string // the shared network's name

	Join    map[string]string      // compose service → alias on the shared network
	Replace map[string]Replacement // compose service → what replaces it
	Inert   []string               // compose services replaced by inert stubs (skip_with)
	// Consumers are compose services that must reach shared services on the
	// network themselves (inert stubs, wired frontends).
	Consumers []string

	PublicNames []string // compose services that get SharedHosts and the CA
	SharedHosts []string // public hostnames of the shared services
	CAFile      string   // alm's CA on the host
	CAEnv       string   // env var naming a CA file for the runtime, or ""
}

// NeedsNetwork says whether the override uses the shared network.
func (s Spec) NeedsNetwork() bool {
	return len(s.Join) > 0 || len(s.Replace) > 0 || len(s.Consumers) > 0
}

// Generate renders the override for cfg. It checks that every service it
// names exists, so a typo fails before compose runs.
func Generate(cfg *Config, s Spec) (string, error) {
	var missing []string
	check := func(n string) {
		if _, ok := cfg.Services[n]; !ok && !slices.Contains(missing, n) {
			missing = append(missing, n)
		}
	}
	for n := range s.Join {
		check(n)
	}
	for n := range s.Replace {
		check(n)
	}
	for _, n := range append(append(slices.Clone(s.Inert), s.Consumers...), s.PublicNames...) {
		check(n)
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return "", fmt.Errorf("the compose project has no service %s", strings.Join(missing, ", "))
	}
	for n, r := range s.Replace {
		if r.Stub != Forwarder && r.Stub != Inert {
			return "", fmt.Errorf("%s: stub is %s or %s, not %q", n, Forwarder, Inert, r.Stub)
		}
		if r.Stub == Forwarder && (r.Listen < 1 || r.Port < 1 || r.Alias == "") {
			return "", fmt.Errorf("%s: a forwarder needs a port to listen on and the shared service's alias and port", n)
		}
	}

	var b strings.Builder
	w := func(depth int, f string, a ...any) {
		b.WriteString(strings.Repeat("  ", depth))
		fmt.Fprintf(&b, f, a...)
		b.WriteString("\n")
	}
	w(0, "# Written by alm-preview for %s. Regenerated on every `pv up`.", s.PreviewID)
	w(0, "services:")
	var configs []string
	for _, name := range cfg.Names() {
		w(1, "%s:", name)
		if s.Label != "" {
			w(2, "labels:")
			w(3, "%s: %s", s.Label, q(s.PreviewID))
		}
		r, replaced := s.Replace[name]
		if slices.Contains(s.Inert, name) && !replaced {
			r, replaced = Replacement{Stub: Inert}, true
		}
		if replaced {
			writeStub(w, name, r)
			if r.Stub == Forwarder {
				configs = append(configs, name)
			}
		}
		var nets []string // extra networks, besides the service's own
		alias := s.Join[name]
		if alias != "" || (replaced && r.Stub == Forwarder) || slices.Contains(s.Consumers, name) {
			nets = append(nets, s.Network)
		}
		if len(nets) > 0 {
			// Naming any network drops the implicit default, so list the
			// service's own networks again.
			w(2, "networks:")
			own := make([]string, 0, len(cfg.Services[name].Networks))
			for n := range cfg.Services[name].Networks {
				own = append(own, n)
			}
			if len(own) == 0 {
				own = []string{"default"}
			}
			sort.Strings(own)
			for _, n := range own {
				if n != s.Network {
					w(3, "%s: {}", n)
				}
			}
			if alias != "" {
				w(3, "%s:", s.Network)
				w(4, "aliases: [%s]", q(alias))
			} else {
				w(3, "%s: {}", s.Network)
			}
		}
		if slices.Contains(s.PublicNames, name) && !replaced {
			if len(s.SharedHosts) > 0 {
				w(2, "extra_hosts:")
				for _, h := range s.SharedHosts {
					w(3, "- %s", q(h+":host-gateway"))
				}
			}
			if s.CAFile != "" {
				w(2, "volumes:")
				w(3, "- %s", q(s.CAFile+":"+CAPath+":ro"))
				if s.CAEnv != "" {
					w(2, "environment:")
					w(3, "%s: %s", s.CAEnv, q(CAPath))
				}
			}
		}
	}
	if s.NeedsNetwork() {
		w(0, "networks:")
		w(1, "%s:", s.Network)
		w(2, "name: %s", q(s.Network))
		w(2, "external: true")
	}
	if len(configs) > 0 {
		w(0, "configs:")
		for _, name := range configs {
			r := s.Replace[name]
			w(1, "%s:", configName(name))
			w(2, "content: |")
			for _, line := range strings.Split(ForwarderConf(r.Listen, r.Alias, r.Port), "\n") {
				if line != "" {
					// Compose interpolates $NAME everywhere; $$ is a literal $.
					w(3, "%s", strings.ReplaceAll(line, "$", "$$"))
				}
			}
		}
	}
	return b.String(), nil
}

func configName(service string) string { return "alm-pv-forward-" + service }

// writeStub replaces a service's image and resets what it would otherwise
// keep from the project: ports, volumes, env, build and the rest. !reset and
// !override need Compose 2.24 or later.
func writeStub(w func(int, string, ...any), name string, r Replacement) {
	for _, k := range []string{"build", "user", "read_only", "working_dir", "pull_policy", "platform", "stop_signal"} {
		w(2, "%s: !reset null", k)
	}
	for _, k := range []string{"ports", "expose", "volumes", "volumes_from", "env_file", "secrets", "tmpfs", "cap_drop", "devices"} {
		w(2, "%s: !reset []", k)
	}
	for _, k := range []string{"environment", "depends_on", "sysctls", "ulimits"} {
		w(2, "%s: !reset {}", k)
	}
	w(2, "command: !reset []")
	if r.Stub == Forwarder {
		w(2, "init: !reset null")
		w(2, "image: %s", ForwarderImage)
		w(2, `entrypoint: !override ["nginx", "-g", "daemon off;"]`)
		w(2, "configs: !override")
		w(3, "- source: %s", configName(name))
		w(3, "  target: /etc/nginx/nginx.conf")
		w(2, "healthcheck: !override")
		w(3, `test: ["CMD", "nc", "-z", %s, "%d"]`, q(r.Alias), r.Port)
		w(3, "interval: 2s")
		w(3, "timeout: 2s")
		w(3, "retries: 900")
		return
	}
	w(2, "init: true") // tail ignores SIGTERM on its own
	w(2, "image: %s", InertImage)
	w(2, `entrypoint: !override ["tail", "-f", "/dev/null"]`)
	w(2, "configs: !reset []")
	w(2, "healthcheck: !override")
	w(3, `test: ["CMD", "true"]`)
	w(3, "interval: 1s")
}

// ForwarderConf is the nginx config of a forwarder stub. It resolves the
// shared service on each new connection through Docker's DNS, so a recreated
// provider (new address) keeps working.
func ForwarderConf(listen int, alias string, port int) string {
	return fmt.Sprintf(`events {}
stream {
  resolver 127.0.0.11 valid=10s ipv6=off;
  server {
    listen %d;
    set $upstream %s:%d;
    proxy_pass $upstream;
  }
}
`, listen, alias, port)
}

// q quotes a string for YAML (JSON strings are valid YAML).
func q(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
