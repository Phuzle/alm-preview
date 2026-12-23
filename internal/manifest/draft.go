package manifest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// DraftService is a service found in compose files.
type DraftService struct {
	Name           string
	ComposeService string
	ContainerPort  int
	PortEnv        string
	DefaultPort    int
}

// Draft is what `pv init` found.
type Draft struct {
	Name     string
	Compose  []string
	EnvFile  string
	Services []DraftService
	Warnings []string
}

var portVar = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([0-9]+))?\}$`)
var localhostPort = regexp.MustCompile(`(?:localhost|127\.0\.0\.1):([0-9]{2,5})`)

type composeFile struct {
	Services map[string]struct {
		Ports       []any `yaml:"ports"`
		Environment any   `yaml:"environment"`
	} `yaml:"services"`
}

// MakeDraft reads the compose files in root and drafts a manifest: every
// ${VAR:-1234} in a ports: entry becomes a service with port_env VAR.
func MakeDraft(root, name string, compose []string) (*Draft, error) {
	d := &Draft{Name: name}
	if len(compose) == 0 {
		for _, n := range ComposeNames {
			if _, err := os.Stat(filepath.Join(root, n)); err == nil {
				compose = []string{n}
				break
			}
		}
	}
	if len(compose) == 0 {
		return nil, fmt.Errorf("no compose file in %s (name one with --compose)", root)
	}
	d.Compose = compose
	if _, err := os.Stat(filepath.Join(root, ".env")); err == nil {
		d.EnvFile = ".env"
	} else if _, err := os.Stat(filepath.Join(root, ".env.example")); err == nil {
		d.Warnings = append(d.Warnings, "there's a .env.example but no .env: set start.env_file if the stack needs one")
	}

	var envText []string
	seen := map[string]bool{}
	for _, f := range compose {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			return nil, err
		}
		var cf composeFile
		if err := yaml.Unmarshal(b, &cf); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		names := make([]string, 0, len(cf.Services))
		for n := range cf.Services {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, svc := range names {
			def := cf.Services[svc]
			envText = append(envText, flattenEnv(def.Environment)...)
			for _, p := range def.Ports {
				hostPart, cport := splitPort(p)
				if cport == 0 {
					continue
				}
				m := portVar.FindStringSubmatch(hostPart)
				if m == nil {
					if hostPart != "" {
						d.Warnings = append(d.Warnings, fmt.Sprintf("%s publishes a fixed port (%s:%d): two previews will clash; use ${VAR:-%s} instead", svc, hostPart, cport, hostPart))
					}
					continue
				}
				if seen[m[1]] {
					continue
				}
				seen[m[1]] = true
				ds := DraftService{Name: draftName(svc), ComposeService: svc, ContainerPort: cport, PortEnv: m[1]}
				ds.DefaultPort, _ = strconv.Atoi(m[2])
				for _, other := range d.Services {
					if other.Name == ds.Name {
						ds.Name = draftName(svc + "-" + strings.ToLower(m[1]))
					}
				}
				d.Services = append(d.Services, ds)
			}
		}
	}
	if len(d.Services) == 0 {
		return nil, fmt.Errorf("no ports: entry in %s uses ${VAR:-PORT}; write services by hand (see PLAN.md section 4)", strings.Join(compose, ", "))
	}
	if d.EnvFile != "" {
		if b, err := os.ReadFile(filepath.Join(root, d.EnvFile)); err == nil {
			envText = append(envText, strings.Split(string(b), "\n")...)
		}
	}
	d.Warnings = append(d.Warnings, d.portWarnings(envText)...)
	return d, nil
}

// portWarnings finds localhost:NNNN strings whose port is a port_env default:
// those break once the port is picked by Docker.
func (d *Draft) portWarnings(lines []string) []string {
	defaults := map[int]string{}
	for _, s := range d.Services {
		if s.DefaultPort != 0 {
			defaults[s.DefaultPort] = s.Name
		}
	}
	var out []string
	done := map[string]bool{}
	for _, l := range lines {
		for _, m := range localhostPort.FindAllStringSubmatch(l, -1) {
			p, _ := strconv.Atoi(m[1])
			svc, ok := defaults[p]
			key := strings.TrimSpace(l)
			if !ok || done[key] {
				continue
			}
			done[key] = true
			out = append(out, fmt.Sprintf("%q names port %d, which previews pick at random: use {{url.%s}} in env instead", key, p, svc))
		}
	}
	return out
}

func flattenEnv(v any) []string {
	switch e := v.(type) {
	case []any:
		var out []string
		for _, x := range e {
			out = append(out, fmt.Sprint(x))
		}
		return out
	case map[string]any:
		var out []string
		for k, x := range e {
			out = append(out, k+"="+fmt.Sprint(x))
		}
		return out
	}
	return nil
}

// splitPort reads a compose ports: entry, short or long form, and returns the
// host part as written and the container port.
func splitPort(p any) (string, int) {
	switch v := p.(type) {
	case string:
		v = strings.SplitN(v, "/", 2)[0] // drop /tcp
		// The container port is after the last colon that isn't inside ${…}.
		depth, cut := 0, -1
		for i, r := range v {
			switch r {
			case '{':
				depth++
			case '}':
				depth--
			case ':':
				if depth == 0 {
					cut = i
				}
			}
		}
		if cut < 0 {
			return "", 0
		}
		cport, err := strconv.Atoi(v[cut+1:])
		if err != nil {
			return "", 0
		}
		host := v[:cut]
		// IP:HOST: keep only the host port part.
		depth, cut = 0, -1
		for i, r := range host {
			switch r {
			case '{':
				depth++
			case '}':
				depth--
			case ':':
				if depth == 0 {
					cut = i
				}
			}
		}
		if cut >= 0 {
			host = host[cut+1:]
		}
		return host, cport
	case int:
		return "", 0 // container port only: Docker picks the host port already
	case map[string]any:
		t, _ := strconv.Atoi(fmt.Sprint(v["target"]))
		if v["published"] == nil {
			return "", 0
		}
		return fmt.Sprint(v["published"]), t
	}
	return "", 0
}

func draftName(s string) string {
	s = strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 32 {
		s = strings.TrimRight(s[:32], "-")
	}
	return s
}

// YAML renders the draft. match is written only for a manifest kept outside
// the repository.
func (d *Draft) YAML(match []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Preview manifest drafted by `alm pv init`. See PLAN.md section 4.\nname: %s\n", d.Name)
	if len(match) > 0 {
		fmt.Fprintf(&b, "match: [%s]\n", strings.Join(match, ", "))
	}
	b.WriteString("\nstart:\n")
	fmt.Fprintf(&b, "  compose: [%s]\n", strings.Join(d.Compose, ", "))
	if d.EnvFile != "" {
		fmt.Fprintf(&b, "  env_file: %s   # copied from the main checkout when a worktree has none\n", d.EnvFile)
	}
	b.WriteString("  ready: wait        # docker compose up --wait\n")
	b.WriteString("\nisolate:\n  project: COMPOSE_PROJECT_NAME\n  # image_tag: IMAGE_TAG   # if images are tagged with a variable\n")
	b.WriteString("\nservices:\n")
	public := d.publicIndex()
	for i, s := range d.Services {
		fmt.Fprintf(&b, "  %s:\n", s.Name)
		if s.ComposeService != s.Name {
			fmt.Fprintf(&b, "    compose_service: %s\n", s.ComposeService)
		}
		fmt.Fprintf(&b, "    container_port: %d\n    port_env: %s\n", s.ContainerPort, s.PortEnv)
		if i == public {
			b.WriteString("    public: true\n")
		}
	}
	b.WriteString("\n# env:\n#   PUBLIC_URL: \"{{url." + d.Services[max(public, 0)].Name + "}}\"\n")
	return b.String()
}

func (d *Draft) publicIndex() int {
	for _, want := range []string{"web", "frontend", "app", "ui", "client"} {
		if i := slices.IndexFunc(d.Services, func(s DraftService) bool { return s.Name == want }); i >= 0 {
			return i
		}
	}
	return 0
}
