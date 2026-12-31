// Package dock drives Docker through the docker and docker compose CLIs
// (PLAN.md section 11).
package dock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ProjectLabel is the label compose puts on everything of a project.
const ProjectLabel = "com.docker.compose.project"

// PreviewLabel is the label preview adds to a preview's containers.
const PreviewLabel = "alm.preview"

func run(ctx context.Context, args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("docker %s: %s", strings.Join(args[:min(2, len(args))], " "), msg)
	}
	return out.String(), nil
}

// Info checks Docker answers and returns the server version.
func Info(ctx context.Context) (string, error) {
	s, err := run(ctx, "info", "--format", "{{.ServerVersion}}")
	return strings.TrimSpace(s), err
}

// ComposeVersion returns docker compose's version.
func ComposeVersion(ctx context.Context) (string, error) {
	s, err := run(ctx, "compose", "version", "--short")
	return strings.TrimSpace(s), err
}

// Container is one container of a compose project.
type Container struct {
	Name    string `json:"name"`
	Service string `json:"service"`
	Number  string `json:"number"`
	State   string `json:"state"`  // running, exited, created…
	Health  string `json:"health"` // healthy, unhealthy, starting, none
	// Done: it exited with code 0, like a one-shot setup job (a database
	// init) that ran to the end.
	Done bool `json:"done,omitempty"`
	// Status is docker's own line, like "Exited (1) 3 minutes ago".
	Status string `json:"status,omitempty"`
	// Ports maps a container port (tcp) to the 127.0.0.1 address it is
	// published on. Only All fills it; nil means not read.
	Ports map[int]string `json:"-"`
}

// Finished tells whether c ran to the end with success.
func (c Container) Finished() bool { return c.State == "exited" && c.Done }

// Containers lists a compose project's containers, running or not.
func Containers(ctx context.Context, project string) ([]Container, error) {
	s, err := run(ctx, "ps", "-a", "--filter", "label="+ProjectLabel+"="+project, "--format",
		`{{.Names}}	{{.Label "com.docker.compose.service"}}	{{.Label "com.docker.compose.container-number"}}	{{.State}}	{{.HealthStatus}}	{{.Status}}`)
	if err != nil {
		return nil, err
	}
	var out []Container
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 5 {
			continue
		}
		c := Container{Name: f[0], Service: f[1], Number: f[2], State: f[3], Health: f[4]}
		if len(f) > 5 {
			c.Status = f[5]
		}
		c.Done = c.Status != "" && c.State == "exited" && exitCode(c.Status) == 0
		out = append(out, c)
	}
	sortContainers(out)
	return out, nil
}

// psFormat is docker ps's line for All: name, compose project, service,
// number, state, health, status and published ports.
const psFormat = `{{.Names}}	{{.Label "com.docker.compose.project"}}	{{.Label "com.docker.compose.service"}}	{{.Label "com.docker.compose.container-number"}}	{{.State}}	{{.HealthStatus}}	{{.Status}}	{{.Ports}}`

// All lists every compose container, running or not, by compose project,
// with its published ports: one docker ps for all previews, where
// Containers and HostPort take one call per project and per port.
func All(ctx context.Context) (map[string][]Container, error) {
	s, err := run(ctx, "ps", "-a", "--filter", "label="+ProjectLabel, "--format", psFormat)
	if err != nil {
		return nil, err
	}
	return parseAll(s), nil
}

func parseAll(s string) map[string][]Container {
	out := map[string][]Container{}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 7 || f[1] == "" {
			continue
		}
		c := Container{Name: f[0], Service: f[2], Number: f[3], State: f[4], Health: f[5], Status: f[6], Ports: map[int]string{}}
		c.Done = c.State == "exited" && exitCode(f[6]) == 0
		if len(f) > 7 {
			c.Ports = parsePorts(f[7])
		}
		out[f[1]] = append(out[f[1]], c)
	}
	for _, cs := range out {
		sortContainers(cs)
	}
	return out
}

// parsePorts reads docker ps's Ports column, like
// "0.0.0.0:32768->80/tcp, [::]:32768->80/tcp, 5432/tcp", into what
// HostPort would answer for each tcp port: the first port published on an
// IPv4 address or on every address, as 127.0.0.1:PORT.
func parsePorts(s string) map[int]string {
	out := map[int]string{}
	for _, p := range strings.Split(s, ",") {
		hostSide, cont, ok := strings.Cut(strings.TrimSpace(p), "->")
		if !ok {
			continue // not published
		}
		cports, proto, _ := strings.Cut(cont, "/")
		if proto != "tcp" {
			continue
		}
		host, hports, err := net.SplitHostPort(hostSide)
		if err != nil || !usableHost(host) {
			continue
		}
		cfrom, cto, ok1 := portRange(cports)
		hfrom, hto, ok2 := portRange(hports)
		if !ok1 || !ok2 || cto-cfrom != hto-hfrom {
			continue
		}
		for i := 0; i <= cto-cfrom; i++ {
			if _, seen := out[cfrom+i]; !seen {
				out[cfrom+i] = reachAt(host, hfrom+i)
			}
		}
	}
	return out
}

// portRange reads "80" or "8000-8002".
func portRange(s string) (int, int, bool) {
	a, b, isRange := strings.Cut(s, "-")
	from, err := strconv.Atoi(a)
	if err != nil {
		return 0, 0, false
	}
	if !isRange {
		return from, from, true
	}
	to, err := strconv.Atoi(b)
	if err != nil || to < from {
		return 0, 0, false
	}
	return from, to, true
}

func sortContainers(cs []Container) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Service != cs[j].Service {
			return cs[i].Service < cs[j].Service
		}
		return cs[i].Number < cs[j].Number
	})
}

// exitCode reads the code from docker's status, like "Exited (0) 9 minutes
// ago"; -1 when there is none.
func exitCode(status string) int {
	_, rest, ok := strings.Cut(status, "(")
	code, _, ok2 := strings.Cut(rest, ")")
	n, err := strconv.Atoi(code)
	if !ok || !ok2 || err != nil {
		return -1
	}
	return n
}

// ByService picks the first container of each compose service.
func ByService(cs []Container) map[string]Container {
	m := map[string]Container{}
	for _, c := range cs {
		if _, ok := m[c.Service]; !ok {
			m[c.Service] = c
		}
	}
	return m
}

// HostPort is the local address a container publishes cport on, or "".
func HostPort(ctx context.Context, container string, cport int) string {
	s, err := run(ctx, "port", container, fmt.Sprint(cport))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		host, port, err := net.SplitHostPort(strings.TrimSpace(line))
		n, perr := strconv.Atoi(port)
		if err != nil || perr != nil || !usableHost(host) {
			continue
		}
		return reachAt(host, n)
	}
	return ""
}

// usableHost: an IPv4 host, or "::" (every address). Other IPv6 hosts are
// skipped: the proxy dials IPv4.
func usableHost(host string) bool {
	return !strings.Contains(host, ":") || host == "::"
}

// reachAt is the address to dial a port published on host: 127.0.0.1 for
// every address (0.0.0.0, ::, empty), else the host it is bound to (a port
// bound to 127.0.0.2 isn't reachable on 127.0.0.1).
func reachAt(host string, port int) string {
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return host + ":" + strconv.Itoa(port)
}

// Volumes lists the volumes labelled with a compose project.
func Volumes(ctx context.Context, project string) ([]string, error) {
	s, err := run(ctx, "volume", "ls", "-q", "--filter", "label="+ProjectLabel+"="+project)
	return fields(s), err
}

// Images lists images compose built for a project, as REPO:TAG.
func Images(ctx context.Context, project string) ([]string, error) {
	s, err := run(ctx, "images", "--filter", "label="+ProjectLabel+"="+project, "--format", "{{.Repository}}:{{.Tag}}")
	var out []string
	for _, f := range fields(s) {
		if !strings.Contains(f, "<none>") {
			out = append(out, f)
		}
	}
	return out, err
}

// Exists reports which of the named objects ("volume" or "image") exist.
func Exists(ctx context.Context, kind string, names []string) []string {
	var out []string
	for _, n := range names {
		if _, err := run(ctx, kind, "inspect", "--format", "{{.Id}}", n); err == nil || kind == "volume" && volumeExists(ctx, n) {
			out = append(out, n)
		}
	}
	return out
}

func volumeExists(ctx context.Context, name string) bool {
	_, err := run(ctx, "volume", "inspect", "--format", "{{.Name}}", name)
	return err == nil
}

// VolumeSizes maps volume names to their disk use, as docker prints it.
// Docker has no cheaper way to ask, and it can take half a minute with many
// images; after a minute it gives up and sizes are left out.
func VolumeSizes(ctx context.Context) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	s, err := run(ctx, "system", "df", "-v", "--format", "{{json .Volumes}}")
	out := map[string]string{}
	if err != nil {
		return out
	}
	var vols []struct{ Name, Size string }
	if json.Unmarshal([]byte(strings.TrimSpace(s)), &vols) == nil {
		for _, v := range vols {
			out[v.Name] = v.Size
		}
	}
	return out
}

// VolumeInfo is one volume, from VolumeList.
type VolumeInfo struct {
	Name    string
	Size    string // as docker prints it (2.04GB); "" when it didn't say
	Project string // the compose project that made it, if any
	Key     string // its compose volume key, if any
}

// VolumeList lists every volume with its size and compose labels. It is
// the slow call VolumeSizes makes: callers keep its answer (Cache).
func VolumeList(ctx context.Context) ([]VolumeInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	s, err := run(ctx, "system", "df", "-v", "--format", "{{json .Volumes}}")
	if err != nil {
		return nil, err
	}
	return parseVolumeList(s)
}

func parseVolumeList(s string) ([]VolumeInfo, error) {
	var vols []struct{ Name, Size, Labels string }
	if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &vols); err != nil {
		return nil, fmt.Errorf("docker system df: %w", err)
	}
	out := make([]VolumeInfo, 0, len(vols))
	for _, v := range vols {
		vi := VolumeInfo{Name: v.Name}
		if _, ok := ParseSize(v.Size); ok {
			vi.Size = v.Size
		}
		for _, kv := range strings.Split(v.Labels, ",") {
			k, val, _ := strings.Cut(kv, "=")
			switch k {
			case ProjectLabel:
				vi.Project = val
			case VolumeLabel:
				vi.Key = val
			}
		}
		out = append(out, vi)
	}
	return out, nil
}

// sizeUnits are docker's (decimal) size units.
var sizeUnits = map[string]float64{"B": 1, "kB": 1e3, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12, "PB": 1e15}

// ParseSize reads a size as docker prints it (2.04GB, 0B, 512kB) in bytes.
func ParseSize(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if i <= 0 {
		return 0, false
	}
	n, err := strconv.ParseFloat(s[:i], 64)
	u, ok := sizeUnits[strings.TrimSpace(s[i:])]
	if err != nil || !ok {
		return 0, false
	}
	return int64(n*u + 0.5), true
}

// ImageSize is an image's size, as docker prints it.
func ImageSize(ctx context.Context, ref string) string {
	s, _ := run(ctx, "images", "--format", "{{.Size}}", ref)
	return strings.TrimSpace(s)
}

// Memory maps running container names to their memory use.
func Memory(ctx context.Context, names []string) map[string]string {
	out := map[string]string{}
	if len(names) == 0 {
		return out
	}
	s, err := run(ctx, append([]string{"stats", "--no-stream", "--format", "{{.Name}}\t{{.MemUsage}}"}, names...)...)
	if err != nil {
		return out
	}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		name, mem, ok := strings.Cut(line, "\t")
		if ok {
			out[name] = strings.TrimSpace(strings.SplitN(mem, "/", 2)[0])
		}
	}
	return out
}

// ErrVolumeInUse: Docker refused to remove a volume a container uses.
var ErrVolumeInUse = errors.New("volume is in use")

// RemoveVolume removes a volume, never with -f.
func RemoveVolume(ctx context.Context, name string) error {
	_, err := run(ctx, "volume", "rm", "--", name)
	if err != nil && strings.Contains(err.Error(), "in use") {
		return fmt.Errorf("%w: %v", ErrVolumeInUse, err)
	}
	return err
}

// ContainerDo runs `docker start|stop|restart NAME` on one container.
func ContainerDo(ctx context.Context, verb, name string) error {
	switch verb {
	case "start", "stop", "restart":
	default:
		return fmt.Errorf("unknown container action %q", verb)
	}
	_, err := run(ctx, verb, name)
	return err
}

// ExitCode is the exit code in docker ps's status line, "Exited (1) 3
// minutes ago", or -1.
func ExitCode(status string) int { return exitCode(status) }

// RemoveContainer removes one stopped container, never its volumes: no
// -v and no -f, so Docker refuses a running one.
func RemoveContainer(ctx context.Context, name string) error {
	_, err := run(ctx, "rm", name)
	return err
}

// Times is when a container was made, last started and last finished, and
// its last exit code: what docker ps doesn't say.
type Times struct {
	ID       string // the container's full ID: a later container of the same name has another
	Created  time.Time
	Started  time.Time // zero: never started
	Finished time.Time // zero: still running or never started
	Exit     int
}

// Inspect reads Times for each named container, in one docker inspect.
// Containers that are gone by then are left out.
func Inspect(ctx context.Context, names []string) (map[string]Times, error) {
	out := map[string]Times{}
	if len(names) == 0 {
		return out, nil
	}
	args := append([]string{"inspect", "--format", `{{.Name}}	{{.Created}}	{{.State.StartedAt}}	{{.State.FinishedAt}}	{{.State.ExitCode}}	{{.Id}}`, "--"}, names...)
	s, err := run(ctx, args...)
	if err != nil && strings.TrimSpace(s) == "" {
		// docker inspect fails when any name is gone; ask one by one then.
		if len(names) == 1 {
			if strings.Contains(strings.ToLower(err.Error()), "no such") {
				return out, nil
			}
			return nil, err
		}
		for _, n := range names {
			one, err := Inspect(ctx, []string{n})
			if err != nil {
				return nil, err
			}
			maps.Copy(out, one)
		}
		return out, nil
	}
	return parseInspect(s), nil
}

func parseInspect(s string) map[string]Times {
	out := map[string]Times{}
	at := func(v string) time.Time {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil || t.Year() < 2000 { // docker writes 0001-01-01 for never
			return time.Time{}
		}
		return t
	}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 5 {
			continue
		}
		code, err := strconv.Atoi(strings.TrimSpace(f[4]))
		if err != nil {
			code = -1
		}
		t := Times{Created: at(f[1]), Started: at(f[2]), Finished: at(f[3]), Exit: code}
		if len(f) > 5 {
			t.ID = strings.TrimSpace(f[5])
		}
		out[strings.TrimPrefix(f[0], "/")] = t
	}
	return out
}

// VolumeProject is the compose project that made the volume name ("" for
// none), and whether Docker has it at all. An error is Docker failing, not
// a missing volume.
func VolumeProject(ctx context.Context, name string) (string, bool, error) {
	out, err := run(ctx, "volume", "inspect", "--format", `{{index .Labels "com.docker.compose.project"}}`, "--", name)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such volume") {
			return "", false, nil
		}
		return "", false, err
	}
	return strings.TrimSpace(out), true, nil
}

// VolumeUsers lists the containers, running or not, that mount the volume
// name: "NAME (STATE)".
func VolumeUsers(ctx context.Context, name string) ([]string, error) {
	out, err := run(ctx, "ps", "-a", "--filter", "volume="+name, "--format", "{{.Names}} ({{.State}})")
	if err != nil {
		return nil, err
	}
	var users []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			users = append(users, l)
		}
	}
	return users, nil
}

// RemoveImage removes an image by reference.
func RemoveImage(ctx context.Context, ref string) error {
	_, err := run(ctx, "image", "rm", ref)
	return err
}

// Compose runs `docker compose ARGS…` in dir with env, streaming output.
func Compose(ctx context.Context, dir string, env []string, stdout, stderr io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	var tail tailBuf
	cmd.Stdout = stdout
	cmd.Stderr = io.MultiWriter(stderr, &tail)
	if err := cmd.Run(); err != nil {
		if t := strings.TrimSpace(tail.String()); t != "" {
			return fmt.Errorf("docker compose %s failed: %s", args[len(args)-1], lastLines(t, 8))
		}
		return fmt.Errorf("docker compose failed: %w", err)
	}
	return nil
}

// ComposeOutput runs `docker compose ARGS…` and returns its stdout.
func ComposeOutput(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose"}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker compose: %s", lastLines(strings.TrimSpace(errb.String()), 8))
	}
	return out.String(), nil
}

func fields(s string) []string { return strings.Fields(s) }

func lastLines(s string, n int) string {
	l := strings.Split(s, "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}

// tailBuf keeps the last 16 KiB written to it.
type tailBuf struct{ b []byte }

func (t *tailBuf) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 16<<10 {
		t.b = t.b[len(t.b)-16<<10:]
	}
	return len(p), nil
}

func (t *tailBuf) String() string { return string(t.b) }

// NetworkExists reports whether a Docker network exists.
func NetworkExists(ctx context.Context, name string) bool {
	_, err := run(ctx, "network", "inspect", "--format", "{{.Name}}", name)
	return err == nil
}

// CreateNetwork creates a bridge network, labelled as preview's.
func CreateNetwork(ctx context.Context, name string) error {
	_, err := run(ctx, "network", "create", "--label", PreviewLabel+"=shared", name)
	return err
}

// NetworkInUse reports whether any container is attached to a network.
func NetworkInUse(ctx context.Context, name string) bool {
	s, err := run(ctx, "network", "inspect", "--format", "{{len .Containers}}", name)
	return err == nil && strings.TrimSpace(s) != "0"
}

// RemoveNetwork removes a network.
func RemoveNetwork(ctx context.Context, name string) error {
	_, err := run(ctx, "network", "rm", name)
	return err
}

// ConnectNetwork attaches a running container to a network with an alias.
// Already being attached is fine.
func ConnectNetwork(ctx context.Context, network, container, alias string) error {
	_, err := run(ctx, "network", "connect", "--alias", alias, network, container)
	if err != nil && strings.Contains(err.Error(), "already exists") {
		return nil
	}
	return err
}

// WaitHealthy waits until no container of a project is starting its health
// check, and fails when one is unhealthy or the time is up.
func WaitHealthy(ctx context.Context, project string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		cs, err := Containers(ctx, project)
		if err != nil {
			return err
		}
		waiting := ""
		for _, c := range cs {
			if c.Health == "unhealthy" {
				return fmt.Errorf("%s is unhealthy", c.Name)
			}
			if c.State == "running" && c.Health == "starting" {
				waiting = c.Name
			}
		}
		if waiting == "" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s still starting after %s", waiting, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// VolumeLabel is the label compose puts on a volume with its key in the
// compose file.
const VolumeLabel = "com.docker.compose.volume"

// CopyImage runs the throwaway container that copies one volume into another.
const CopyImage = "alpine:3"

// VolumesByKey maps a compose project's volumes by their compose key.
func VolumesByKey(ctx context.Context, project string) (map[string]string, error) {
	s, err := run(ctx, "volume", "ls", "--filter", "label="+ProjectLabel+"="+project,
		"--format", `{{.Name}}	{{.Label "`+VolumeLabel+`"}}`)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		name, key, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && key != "" {
			out[key] = name
		}
	}
	return out, nil
}

// CopyVolume copies everything in volume from into volume to, keeping
// owners, modes and times, with a throwaway container (`cp -a`). from is
// mounted read-only.
func CopyVolume(ctx context.Context, from, to, label string) error {
	_, err := run(ctx, "run", "--rm", "--network", "none", "--label", label,
		"-v", from+":/from:ro", "-v", to+":/to", CopyImage, "cp", "-a", "/from/.", "/to/")
	return err
}
