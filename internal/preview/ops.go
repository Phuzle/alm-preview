package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/manifest"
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
	URL     string            `json:"url,omitempty"` // the public service's
	Memory  string            `json:"memory,omitempty"`
	Missing bool              `json:"folder_missing,omitempty"`
	// ServicesUp of ServicesTotal compose services run (one-shot jobs that
	// finished left out while others run).
	ServicesUp    int `json:"services_up"`
	ServicesTotal int `json:"services_total"`
	// Trouble says what is wrong when the preview fails ("api exited 1 ·
	// 3 min ago"), else "".
	Trouble string    `json:"trouble,omitempty"`
	Updated time.Time `json:"updated,omitzero"` // last up, stop, sleep or wake
}

// Active tells whether a plain ls shows the row: everything but stopped,
// taken down, or without containers. Sleeping, starting and failing
// previews count, since a request or a look is due.
func (r Row) Active() bool {
	for _, w := range []string{"stopped", "down", "no containers"} {
		if strings.HasPrefix(r.State, w) {
			return false
		}
	}
	return true
}

// List is `pv ls`.
func (e *Env) List(ctx context.Context, project string, memory bool) ([]Row, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	e.warm(st, st.Sorted(project)...)
	rows := []Row{}
	var running []string
	containersOf := map[string][]dock.Container{}
	for _, p := range st.Sorted(project) {
		cs, err := e.containersOf(ctx, p.ComposeProject)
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
		mem = e.memoryOf(ctx, running)
	}
	for _, p := range st.Sorted(project) {
		r := Row{ID: p.ID, Project: p.Project, Dir: p.Dir, Branch: p.Branch, Commit: p.Commit, URLs: map[string]string{}, Updated: p.Updated}
		if _, err := os.Stat(p.Dir); err != nil {
			r.Missing = true
		} else {
			r.Branch, r.Commit = e.gitInfo(p.Dir)
		}
		r.State = stateWord(p, containersOf[p.ID])
		r.ServicesUp, r.ServicesTotal = countServices(containersOf[p.ID], doneJobs(containersOf[p.ID], e.listLeftovers(ctx, p, containersOf[p.ID])))
		if failing(r.State) {
			r.Trouble = trouble(containersOf[p.ID])
		}
		r.Current = st.Projects[p.Project] != nil && st.Projects[p.Project].Current == p.ID
		for _, n := range p.ServiceNames() {
			if !p.Services[n].Addressed() {
				continue // nothing a browser can open
			}
			r.URLs[n] = naming.URL(p.Services[n].Host)
			if p.Services[n].Public {
				r.URL = r.URLs[n]
			}
		}
		if memory {
			r.Memory = sumMemory(containersOf[p.ID], mem)
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// listLeftovers is p's leftovers for the list's count, read only when a
// finished job could be one (an exited-0 container of a preview that is
// up): that's the one docker inspect the count needs.
func (e *Env) listLeftovers(ctx context.Context, p *state.Preview, cs []dock.Container) []Leftover {
	if p.Status != "up" || !slices.ContainsFunc(cs, dock.Container.Finished) {
		return nil
	}
	return leftoversOf(ctx, p, cs)
}

// countServices: running containers, and all of them but the done one-shot
// jobs (doneJobs: exited 0, not left over) while something runs (like
// summarise).
func countServices(cs []dock.Container, done map[string]bool) (up, total int) {
	finished := 0
	for _, c := range cs {
		if c.State == "running" {
			up++
		}
		if done[c.Name] {
			finished++
		}
	}
	if up > 0 {
		return up, len(cs) - finished
	}
	return 0, len(cs)
}

// failing tells whether a state word means something is wrong.
func failing(word string) bool {
	for _, w := range []string{"failed", "unhealthy", "partial"} {
		if strings.HasPrefix(word, w) {
			return true
		}
	}
	return false
}

// trouble names the first container that is wrong and how: "api
// unhealthy", "api exited 1 · 3 min ago", "api restarting".
func trouble(cs []dock.Container) string {
	for _, c := range cs {
		if c.Health == "unhealthy" {
			return c.Service + " unhealthy"
		}
	}
	for _, c := range cs {
		switch {
		case c.State == "exited" && !c.Done:
			s := c.Service + " exited"
			if code := exitCodeText(c.Status); code != "" {
				s += " " + code
			}
			if ago := agoText(c.Status); ago != "" {
				s += " · " + ago
			}
			return s
		case c.State == "restarting", c.State == "dead", c.State == "created":
			return c.Service + " " + c.State
		}
	}
	return ""
}

// exitCodeText reads "1" from "Exited (1) 3 minutes ago".
func exitCodeText(status string) string {
	_, rest, ok := strings.Cut(status, "(")
	if !ok {
		return ""
	}
	code, _, ok := strings.Cut(rest, ")")
	if !ok {
		return ""
	}
	return code
}

// agoText shortens docker's "3 minutes ago" to "3 min ago".
func agoText(status string) string {
	_, rest, ok := strings.Cut(status, ") ")
	if !ok || !strings.HasSuffix(rest, " ago") {
		return ""
	}
	if strings.HasPrefix(rest, "Less than a second") {
		return "just now"
	}
	rest = strings.NewReplacer("About an ", "1 ", "About a ", "1 ").Replace(rest)
	r := strings.NewReplacer(" seconds", " s", " second", " s", " minutes", " min", " minute", " min",
		" hours", " h", " hour", " h", " days", " d", " day", " d", " weeks", " wk", " week", " wk", " months", " mo", " month", " mo")
	return r.Replace(rest)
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
	case Sleeping:
		if summarise(cs) == "running" {
			return "sleeping (waking)"
		}
		return "sleeping"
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
	mult := map[string]float64{"B": 1, "KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40, "kB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12}[unit]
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
	URL       string `json:"url"`  // "" when it doesn't speak HTTP (state.Service.Addressed)
	Link      string `json:"link"` // up, down, missing (from alm proxy ls)
	Public    bool   `json:"public,omitempty"`
	// Network is its name and port on Docker's network, for a service with
	// no address: db:5432, or a shared one's alias.
	Network string `json:"network,omitempty"`
	// Done: a one-shot job (a database's setup) the latest up ran, exited
	// 0. It finished fine: not stopped, not a problem.
	Done bool `json:"done,omitempty"`
	// Failed: a manifest service of a preview that is up crashed, "exited
	// 1". Start or Restart it; it's not a leftover to remove.
	Failed string `json:"failed,omitempty"`
}

// Status is `pv status`.
type Status struct {
	ID         string `json:"id"`
	Dir        string `json:"dir"`
	Branch     string `json:"branch,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Compose    string `json:"compose_project"`
	State      string `json:"state"`
	Error      string `json:"error,omitempty"`
	Current    bool   `json:"current"`
	CurrentURL string `json:"current_url,omitempty"`
	// ProjectHost is the project's own address (PROJECT.localhost) and
	// ProjectHolder the preview it shows, "" when nobody holds it. UseWhy
	// says why Use can't point it here; "" when it can.
	ProjectHost   string `json:"project_host"`
	ProjectHolder string `json:"project_holder,omitempty"`
	// ProjectStale is the preview state names as the holder when alm's
	// link for the address is gone or in another group: then nobody really
	// holds it, and Use is offered on that preview too.
	ProjectStale string          `json:"project_stale,omitempty"`
	UseWhy       string          `json:"use_why,omitempty"`
	Services     []ServiceStatus `json:"services"`
	Others       []string        `json:"other_containers,omitempty"` // containers of no manifest service
	// NetworkOnly are those containers as services: no address, reached
	// over the preview's own network only.
	NetworkOnly []ServiceStatus `json:"network_only,omitempty"`
	// Leftovers are containers nothing needs: they failed, or the latest
	// up didn't start them. RemoveLeftovers removes them.
	Leftovers []Leftover `json:"leftovers,omitempty"`
	// Hooks are the manifest's hooks, with when on_create last ran to the
	// end. HookRuns are their last runs, newest last (on_attach and
	// on_detach for each consumer of its services).
	Hooks    []HookInfo      `json:"hooks,omitempty"`
	HookRuns []state.HookRun `json:"hook_runs,omitempty"`
	Volumes  []string        `json:"volumes,omitempty"`
	Updated  time.Time       `json:"updated"`

	Shares    map[string]*state.Share      `json:"shares,omitempty"`    // services it takes from other previews
	Consumers []state.Attachment           `json:"consumers,omitempty"` // previews using its services
	Wires     map[string]map[string]string `json:"wires,omitempty"`
	Rules     []state.Rule                 `json:"rules,omitempty"`  // route rules on or to it
	Groups    []GroupCheck                 `json:"groups,omitempty"` // what alm has against what state expects
}

// HookInfo is one of a manifest's hooks.
type HookInfo struct {
	Name string    `json:"name"`         // on_create, on_purge, on_attach, on_detach
	Run  string    `json:"run"`          // the command
	Ran  time.Time `json:"ran,omitzero"` // on_create: when it last ran to the end
}

// manifestOf loads the manifest p came up with, from where it was then.
func manifestOf(p *state.Preview) (*manifest.Manifest, error) {
	if p.Manifest == "" {
		return nil, errors.New("no manifest recorded")
	}
	src := "repo"
	if !strings.HasPrefix(p.Manifest, p.Dir+string(filepath.Separator)) {
		src = "local"
	}
	return manifest.Load(p.Manifest, p.Dir, src)
}

// hooksOf reads p's manifest for its hooks, in manifest.HookNames order.
// Only listed here, not run, so trust doesn't matter; a manifest that
// can't be read gives none.
func hooksOf(p *state.Preview) []HookInfo {
	m, err := manifestOf(p)
	if err != nil {
		return nil
	}
	var out []HookInfo
	for _, n := range manifest.HookNames {
		if run := m.Hook(n); run != "" {
			h := HookInfo{Name: n, Run: run}
			if n == "on_create" {
				h.Ran = p.Initialized
			}
			out = append(out, h)
		}
	}
	return out
}

// Status is `pv status ID`.
func (e *Env) Status(ctx context.Context, key string) (*Status, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return nil, err
	}
	e.warm(st, p) // Docker, alm's links and its groups at once
	cs, err := e.containersOf(ctx, p.ComposeProject)
	if err != nil {
		return nil, err
	}
	routes, err := e.almRoutes(ctx)
	if err != nil {
		return nil, err
	}
	branch, commit := e.gitInfo(p.Dir)
	s := &Status{ID: p.ID, Dir: p.Dir, Branch: branch, Commit: commit, Compose: p.ComposeProject,
		State: stateWord(p, cs), Error: p.Error, Volumes: p.Volumes, Updated: p.Updated}
	s.ProjectHost = naming.CurrentHost(p.Project)
	if pr := st.Projects[p.Project]; pr != nil && pr.Current != "" {
		if pr.CurrentLink != "" {
			s.ProjectHost = pr.CurrentLink
		}
		// State says who holds it; alm's link in the project's group says
		// whether that is still so.
		if r, ok := routes[s.ProjectHost]; ok && r.Group == naming.ProjectGroup(p.Project) {
			s.ProjectHolder = pr.Current
			if pr.Current == p.ID {
				s.Current, s.CurrentURL = true, naming.URL(s.ProjectHost)
			}
		} else {
			s.ProjectStale = pr.Current
		}
	}
	by := dock.ByService(cs)
	if !s.Current {
		s.UseWhy = useWhy(p, st, by, routes)
	}
	s.Leftovers = leftoversOf(ctx, p, cs)
	done := doneJobs(cs, s.Leftovers)
	failed := failedServices(p, cs, s.Leftovers)
	used := map[string]bool{}
	for _, n := range p.ServiceNames() {
		svc := p.Services[n]
		ss := ServiceStatus{Name: n, URL: naming.URL(svc.Host), State: "missing", Link: "missing", Public: svc.Public}
		if !svc.Addressed() {
			ss.URL, ss.Network = "", fmt.Sprintf("%s:%d", svc.ComposeService, svc.ContainerPort)
		}
		if c, ok := by[svc.ComposeService]; ok {
			used[c.Service] = true
			ss.Container, ss.State, ss.Health, ss.Done, ss.Failed = c.Name, c.State, c.Health, done[c.Name], failed[c.Name]
			if c.State == "running" {
				ss.HostPort = e.hostPort(ctx, c, svc.ContainerPort)
			}
		}
		if sh, shared := p.Shares[n]; shared {
			ss.Link = "shared from " + sh.Provider
			ss.URL, ss.Network = naming.URL(sh.Host), ""
			if !sharedAddressed(st, sh) {
				ss.URL, ss.Network = "", fmt.Sprintf("%s:%d", sh.Alias, sh.Port)
			}
			if r, ok := routes[sh.Host]; ok && r.Status != "" {
				ss.Link += " (" + r.Status + ")"
			}
		} else if r, ok := routes[svc.Host]; ok {
			ss.Link = r.Status
			if p.Group != "" && r.Group != p.Group {
				ss.Link += ", not in " + p.Group
			}
		}
		s.Services = append(s.Services, ss)
	}
	for _, c := range cs {
		if !used[c.Service] {
			s.Others = append(s.Others, fmt.Sprintf("%s (%s)", c.Name, c.State))
			s.NetworkOnly = append(s.NetworkOnly, ServiceStatus{Name: c.Service, Container: c.Name, State: c.State, Health: c.Health, Link: "network only", Done: done[c.Name]})
		}
	}
	s.Hooks, s.HookRuns = hooksOf(p), p.HookRuns
	s.Shares, s.Wires, s.Consumers = p.Shares, p.Wires, st.Consumers(p.ID)
	s.Groups, s.Rules = e.checkGroups(ctx, st, p)
	return s, nil
}

// checkGroups reads p's group and its project's group from alm (`alm proxy
// ls --group NAME --json`) and says what state expects that alm lacks, such
// as a rule removed by hand or with its link.
func (e *Env) checkGroups(ctx context.Context, st *state.State, p *state.Preview) ([]GroupCheck, []state.Rule) {
	var checks []GroupCheck
	if p.Group != "" && p.Status != "down" {
		want, err := previewEntries(p, e.wakePort())
		if err == nil {
			rs, err := e.almGroup(ctx, p.Group)
			if err == nil {
				checks = append(checks, CompareEntries(p.Group, want, alm.Entries(p.Group, rs)))
			}
		}
	}
	pr := st.Projects[p.Project]
	if pr == nil {
		return checks, nil
	}
	var mine []state.Rule
	for _, r := range pr.Rules {
		if r.HostOf == p.ID || r.Target == p.ID {
			mine = append(mine, r)
		}
	}
	if pr.Group == "" {
		return checks, mine
	}
	want, _ := ProjectEntries(st, p.Project, e.wakePort())
	rs, err := e.almGroup(ctx, pr.Group)
	if err != nil {
		return checks, mine
	}
	have := alm.Entries(pr.Group, rs)
	// Only what concerns p: its hostnames, its containers, or the fixed
	// address when it's current.
	hosts, targets := map[string]bool{}, map[string]bool{}
	for _, n := range p.ServiceNames() {
		hosts[p.Services[n].Host] = true
		if c := p.Services[n].Container; c != "" {
			targets[fmt.Sprintf("%s:%d", c, p.Services[n].ContainerPort)] = true
		}
	}
	if pr.Current == p.ID {
		hosts[pr.CurrentLink] = true
	}
	keep := func(es []alm.Entry) []alm.Entry {
		var out []alm.Entry
		for _, e := range es {
			if hosts[e.Host] || targets[e.Target] {
				out = append(out, e)
			}
		}
		return out
	}
	c := CompareEntries(pr.Group, keep(want), keep(have))
	if len(c.Missing) > 0 || len(c.Extra) > 0 || len(keep(want)) > 0 {
		checks = append(checks, c)
	}
	return checks, mine
}

// useWhy says why Use would refuse p, from what Status has already read;
// "" when Use can point the project's address at it.
func useWhy(p *state.Preview, st *state.State, by map[string]dock.Container, routes map[string]alm.Route) string {
	pub := p.PublicService()
	if pub == "" {
		return "It has no public service: its manifest marks none `public: true`"
	}
	if sh, shared := p.Shares[pub]; shared {
		return fmt.Sprintf("Its public service %s is %s's", pub, sh.Provider)
	}
	if _, ok := by[p.Services[pub].ComposeService]; !ok {
		return fmt.Sprintf("It has no %s container: start it first", pub)
	}
	host := naming.CurrentHost(p.Project)
	if r, taken := routes[host]; taken && r.Group != naming.ProjectGroup(p.Project) {
		if r.Group != "" {
			return fmt.Sprintf("%s is linked by the alm proxy group %s", host, r.Group)
		}
		switch got := st.HostOwner(host); got {
		case p.Project + " (current)":
		case "":
			return fmt.Sprintf("%s is linked in alm by something other than a preview", host)
		default:
			return fmt.Sprintf("%s belongs to %s", host, got)
		}
	}
	return ""
}

// Use points PROJECT.localhost at a preview's public service: one
// `alm proxy apply` of the project's group, which also carries its rules.
func (e *Env) Use(ctx context.Context, key string) (string, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	pub := p.PublicService()
	if pub == "" {
		return "", fmt.Errorf("%s has no public service: mark one `public: true` in the manifest", p.ID)
	}
	if _, shared := p.Shares[pub]; shared {
		return "", fmt.Errorf("%s's public service %s is another preview's; use that preview", p.ID, pub)
	}
	svc := p.Services[pub]
	if svc.Container == "" || p.Status == "down" {
		cs, err := dock.Containers(ctx, p.ComposeProject)
		if err != nil {
			return "", err
		}
		c, ok := dock.ByService(cs)[svc.ComposeService]
		if !ok {
			return "", fmt.Errorf("%s has no %s container: start it with `alm pv up`", p.ID, svc.ComposeService)
		}
		svc.Container = c.Name
	}
	host := naming.CurrentHost(p.Project)
	routes, err := alm.Routes(ctx)
	if err != nil {
		return "", err
	}
	if err := claimHost(routes, st, host, p.Project+" (current)", naming.ProjectGroup(p.Project)); err != nil {
		return "", err
	}
	var prev *state.Project
	err = e.store().Update(func(st *state.State) error {
		pr := st.Proj(p.Project)
		c := *pr
		prev = &c
		pr.Current, pr.CurrentLink = p.ID, host
		if q := st.Previews[p.ID]; q != nil {
			s := q.Services[pub]
			s.Container = svc.Container
			q.Services[pub] = s
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	warn, err := e.applyProject(ctx, p.Project)
	if err != nil {
		// Put the record back: alm changed nothing.
		_ = e.store().Update(func(st *state.State) error {
			if prev.Current == "" && len(prev.Rules) == 0 && prev.Group == "" {
				delete(st.Projects, p.Project)
			} else {
				st.Projects[p.Project] = prev
			}
			return nil
		})
		return "", err
	}
	msg := fmt.Sprintf("%s → %s (%s)", naming.URL(host), p.ID, pub)
	for _, w := range warn {
		msg += "\n  warning: " + w
	}
	return msg, nil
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
	if p, _, err := e.Lookup(key); err == nil && p.Status == Sleeping {
		return e.Wake(ctx, key)
	}
	msg, err := e.stopStart(ctx, key, "start", "up")
	if err != nil {
		return msg, err
	}
	// A provider that has consumers registers them again once it's healthy.
	p, st, err := e.Lookup(key)
	if err == nil && len(st.Consumers(p.ID)) > 0 {
		e.printf("waiting for %s to be healthy before re-attaching its consumers…\n", p.ID)
		if err := dock.WaitHealthy(ctx, p.ComposeProject, 10*time.Minute); err != nil {
			return msg + "\n  warning: consumers not re-attached: " + err.Error(), nil
		}
		for _, w := range e.reattach(ctx, p.ID) {
			msg += "\n  warning: " + w
		}
	}
	return msg, nil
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
	msg := fmt.Sprintf("%s %s", p.ID, map[string]string{"stop": "stopped", "start": "started"}[verb])
	if err == nil && p.Status == Sleeping {
		// Stopping a sleeping preview: its hostnames stop waking it.
		msg += e.relink(ctx, p)
	}
	return msg, err
}

// sharedAddressed says whether a share's provider service speaks HTTP, by
// the provider's own record, or by the share's port when the provider is gone.
func sharedAddressed(st *state.State, sh *state.Share) bool {
	if p := st.Previews[sh.Provider]; p != nil {
		if ps, ok := p.Services[sh.ProviderService]; ok {
			return ps.Addressed()
		}
	}
	return naming.SpeaksHTTP(sh.Port, false)
}
