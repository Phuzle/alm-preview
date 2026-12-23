// Package dock drives Docker through the docker and docker compose CLIs
// (PLAN.md section 11).
package dock

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os/exec"
	"sort"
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
}

// Containers lists a compose project's containers, running or not.
func Containers(ctx context.Context, project string) ([]Container, error) {
	s, err := run(ctx, "ps", "-a", "--filter", "label="+ProjectLabel+"="+project, "--format",
		`{{.Names}}	{{.Label "com.docker.compose.service"}}	{{.Label "com.docker.compose.container-number"}}	{{.State}}	{{.HealthStatus}}`)
	if err != nil {
		return nil, err
	}
	var out []Container
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 5 {
			continue
		}
		out = append(out, Container{Name: f[0], Service: f[1], Number: f[2], State: f[3], Health: f[4]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].Number < out[j].Number
	})
	return out, nil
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

// HostPort is the 127.0.0.1 address a container publishes cport on, or "".
func HostPort(ctx context.Context, container string, cport int) string {
	s, err := run(ctx, "port", container, fmt.Sprint(cport))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(s), "\n") {
		host, port, err := net.SplitHostPort(strings.TrimSpace(line))
		if err != nil || strings.Contains(host, ":") && host != "::" {
			continue
		}
		return "127.0.0.1:" + port
	}
	return ""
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

// RemoveVolume removes a volume.
func RemoveVolume(ctx context.Context, name string) error {
	_, err := run(ctx, "volume", "rm", name)
	return err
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
