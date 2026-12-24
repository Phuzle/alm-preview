package preview

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
)

// Row is one line of `pv ls`.
type Row struct {
	ID      string            `json:"id"`
	Project string            `json:"project"`
	Dir     string            `json:"dir"`
	Branch  string            `json:"branch,omitempty"`
	Commit  string            `json:"commit,omitempty"`
	State   string            `json:"state"`
	Current bool              `json:"current"`
	URLs    map[string]string `json:"urls"`
	Memory  string            `json:"memory,omitempty"`
	Missing bool              `json:"folder_missing,omitempty"`
}

// List is `pv ls`.
func (e *Env) List(ctx context.Context, project string, memory bool) ([]Row, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	rows := []Row{}
	var running []string
	containersOf := map[string][]dock.Container{}
	for _, p := range st.Sorted(project) {
		cs, err := dock.Containers(ctx, p.ComposeProject)
		if err != nil {
			return nil, err
		}
		containersOf[p.ID] = cs
		for _, c := range cs {
			if c.State == "running" {
				running = append(running, c.Name)
			}
		}
	}
	var mem map[string]string
	if memory {
		mem = dock.Memory(ctx, running)
	}
	for _, p := range st.Sorted(project) {
		r := Row{ID: p.ID, Project: p.Project, Dir: p.Dir, Branch: p.Branch, Commit: p.Commit, URLs: map[string]string{}}
		if _, err := os.Stat(p.Dir); err != nil {
			r.Missing = true
		} else {
			r.Branch, r.Commit = gitx.Branch(p.Dir), gitx.Commit(p.Dir)
		}
		r.State = stateWord(p, containersOf[p.ID])
		r.Current = st.Projects[p.Project] != nil && st.Projects[p.Project].Current == p.ID
		for _, n := range p.ServiceNames() {
			r.URLs[n] = naming.URL(p.Services[n].Host)
		}
		if memory {
			r.Memory = sumMemory(containersOf[p.ID], mem)
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func stateWord(p *state.Preview, cs []dock.Container) string {
	switch p.Status {
	case "starting", "failed":
		if len(cs) == 0 {
			return p.Status
		}
		return p.Status + ", " + summarise(cs)
	case "down":
		return "down (data kept)"
	}
	return summarise(cs)
}

// sumMemory adds up docker's memory figures (like "12.5MiB").
func sumMemory(cs []dock.Container, mem map[string]string) string {
	var total float64
	n := 0
	for _, c := range cs {
		if m, ok := mem[c.Name]; ok {
			total += parseBytes(m)
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return formatBytes(total)
}

func parseBytes(s string) float64 {
	var v float64
	var unit string
	fmt.Sscanf(s, "%f%s", &v, &unit)
	mult := map[string]float64{"B": 1, "KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40, "kB": 1e3, "MB": 1e6, "GB": 1e9}[unit]
	return v * mult
}

func formatBytes(b float64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1fGiB", b/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0fMiB", b/(1<<20))
	}
	return fmt.Sprintf("%.0fKiB", b/(1<<10))
}

// ServiceStatus is one service in `pv status`.
type ServiceStatus struct {
	Name      string `json:"name"`
	Container string `json:"container,omitempty"`
	State     string `json:"state"`
	Health    string `json:"health,omitempty"`
	HostPort  string `json:"host_port,omitempty"`
	URL       string `json:"url"`
	Link      string `json:"link"` // up, down, missing (from alm proxy ls)
	Public    bool   `json:"public,omitempty"`
}

// Status is `pv status`.
type Status struct {
	ID         string          `json:"id"`
	Dir        string          `json:"dir"`
	Branch     string          `json:"branch,omitempty"`
	Commit     string          `json:"commit,omitempty"`
	Compose    string          `json:"compose_project"`
	State      string          `json:"state"`
	Error      string          `json:"error,omitempty"`
	Current    bool            `json:"current"`
	CurrentURL string          `json:"current_url,omitempty"`
	Services   []ServiceStatus `json:"services"`
	Others     []string        `json:"other_containers,omitempty"` // containers of no manifest service
	Volumes    []string        `json:"volumes,omitempty"`
	Updated    time.Time       `json:"updated"`
}

// Status is `pv status ID`.
func (e *Env) Status(ctx context.Context, key string) (*Status, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return nil, err
	}
	cs, err := dock.Containers(ctx, p.ComposeProject)
	if err != nil {
		return nil, err
	}
	routes, err := alm.Routes(ctx)
	if err != nil {
		return nil, err
	}
	s := &Status{ID: p.ID, Dir: p.Dir, Branch: gitx.Branch(p.Dir), Commit: gitx.Commit(p.Dir), Compose: p.ComposeProject,
		State: stateWord(p, cs), Error: p.Error, Volumes: p.Volumes, Updated: p.Updated}
	if pr := st.Projects[p.Project]; pr != nil && pr.Current == p.ID {
		s.Current, s.CurrentURL = true, naming.URL(pr.CurrentLink)
	}
	by := dock.ByService(cs)
	used := map[string]bool{}
	for _, n := range p.ServiceNames() {
		svc := p.Services[n]
		ss := ServiceStatus{Name: n, URL: naming.URL(svc.Host), State: "missing", Link: "missing", Public: svc.Public}
		if c, ok := by[svc.ComposeService]; ok {
			used[c.Service] = true
			ss.Container, ss.State, ss.Health = c.Name, c.State, c.Health
			if c.State == "running" {
				ss.HostPort = dock.HostPort(ctx, c.Name, svc.ContainerPort)
			}
		}
		if r, ok := routes[svc.Host]; ok {
			ss.Link = r.Status
		}
		s.Services = append(s.Services, ss)
	}
	for _, c := range cs {
		if !used[c.Service] {
			s.Others = append(s.Others, fmt.Sprintf("%s (%s)", c.Name, c.State))
		}
	}
	return s, nil
}

// Use points PROJECT.localhost at a preview's public service.
func (e *Env) Use(ctx context.Context, key string) (string, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	pub := p.PublicService()
	if pub == "" {
		return "", fmt.Errorf("%s has no public service: mark one `public: true` in the manifest", p.ID)
	}
	svc := p.Services[pub]
	container := svc.Container
	if container == "" {
		cs, err := dock.Containers(ctx, p.ComposeProject)
		if err != nil {
			return "", err
		}
		c, ok := dock.ByService(cs)[svc.ComposeService]
		if !ok {
			return "", fmt.Errorf("%s has no %s container: start it with `alm pv up`", p.ID, svc.ComposeService)
		}
		container = c.Name
	}
	host := naming.CurrentHost(p.Project)
	routes, err := alm.Routes(ctx)
	if err != nil {
		return "", err
	}
	if err := claimHost(routes, st, host, p.Project+" (current)"); err != nil {
		return "", err
	}
	if err := alm.LinkContainer(ctx, host, container, svc.ContainerPort); err != nil {
		return "", err
	}
	err = e.store().Update(func(st *state.State) error {
		pr := st.Proj(p.Project)
		pr.Current, pr.CurrentLink = p.ID, host
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s → %s (%s)", naming.URL(host), p.ID, pub), nil
}

// OpenURL is the URL `pv open` opens.
func (e *Env) OpenURL(key, service string) (string, string, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return "", "", err
	}
	if service == "" {
		service = p.PublicService()
		if service == "" {
			names := p.ServiceNames()
			service = names[0]
		}
	}
	svc, ok := p.Services[service]
	if !ok {
		return "", "", fmt.Errorf("%s has no service %q (it has %v)", p.ID, service, p.ServiceNames())
	}
	return svc.Host, naming.URL(svc.Host), nil
}

// Open opens a preview's service in the browser through alm.
func (e *Env) Open(ctx context.Context, key, service string) (string, error) {
	host, url, err := e.OpenURL(key, service)
	if err != nil {
		return "", err
	}
	return url, alm.Open(ctx, host)
}

// Logs prints a preview's logs.
func (e *Env) Logs(ctx context.Context, key, service string, follow bool, tail int, w io.Writer) error {
	p, _, err := e.Lookup(key)
	if err != nil {
		return err
	}
	args := append(projectArgs(p), "logs", "--no-color", "--tail", fmt.Sprint(tail))
	if follow {
		args = append(args, "-f")
	}
	if service != "" {
		svc, ok := p.Services[service]
		if ok {
			service = svc.ComposeService
		}
		args = append(args, service)
	}
	return dock.Compose(ctx, composeDir(p), os.Environ(), w, w, args...)
}

// Stop stops a preview's containers, keeping them and their data.
func (e *Env) Stop(ctx context.Context, key string) (string, error) {
	return e.stopStart(ctx, key, "stop", "stopped")
}

// Start starts a stopped preview's containers again.
func (e *Env) Start(ctx context.Context, key string) (string, error) {
	return e.stopStart(ctx, key, "start", "up")
}

func (e *Env) stopStart(ctx context.Context, key, verb, status string) (string, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	if p.Status == "down" {
		return "", fmt.Errorf("%s has no containers: bring it up with `alm pv up %s`", p.ID, p.Dir)
	}
	if verb == "start" {
		// start runs no repo code, but only for a manifest that was approved.
		if err := e.trustedByHash(p); err != nil {
			return "", err
		}
	}
	if err := dock.Compose(ctx, composeDir(p), os.Environ(), e.out(), e.out(), append(projectArgs(p), verb)...); err != nil {
		return "", err
	}
	err = e.store().Update(func(st *state.State) error {
		if q := st.Previews[p.ID]; q != nil {
			q.Status, q.Updated = status, time.Now().UTC().Truncate(time.Second)
		}
		return nil
	})
	return fmt.Sprintf("%s %s", p.ID, map[string]string{"stop": "stopped", "start": "started"}[verb]), err
}
