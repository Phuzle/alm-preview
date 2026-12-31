package main

// The integration test brings up examples/hello twice (a main checkout and a
// worktree) in Docker, links both with alm's proxy, swaps the project's fixed
// address between them with `use`, and removes everything. It needs Docker,
// alm on PATH with its proxy running, and nginx:alpine. Run it with
// `make integration` (ALM_PREVIEW_INTEGRATION=1).

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/trust"
)

type harness struct {
	t    *testing.T
	bin  string
	home string
	env  []string
}

func (h *harness) run(dir string, stdin string, args ...string) (string, error) {
	h.t.Helper()
	cmd := exec.Command(h.bin, args...)
	cmd.Dir, cmd.Env = dir, h.env
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (h *harness) must(dir string, args ...string) string {
	h.t.Helper()
	out, err := h.run(dir, "", args...)
	if err != nil {
		h.t.Fatalf("alm-preview %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (h *harness) tool(name string, in map[string]any) (string, error) {
	h.t.Helper()
	b, _ := json.Marshal(in)
	cmd := exec.Command(h.bin, "__tool", name)
	cmd.Env = h.env
	cmd.Stdin = strings.NewReader(string(b))
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil && stderr.Len() > 0 {
		return string(out), &toolErr{stderr.String()}
	}
	return string(out), err
}

type toolErr struct{ s string }

func (e *toolErr) Error() string { return e.s }

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// get fetches an https .localhost URL through alm's proxy on 127.0.0.1:443.
func get(url string) (string, error) {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // alm's own CA; the hostname is what's tested
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, _ := net.SplitHostPort(addr)
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
		},
	}
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	resp, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), nil
}

func eventually(t *testing.T, url, want string) {
	t.Helper()
	var last string
	for range 30 {
		body, err := get(url)
		if err == nil && strings.Contains(body, want) {
			return
		}
		last = body
		if err != nil {
			last = err.Error()
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("%s never answered with %q; last: %s", url, want, last)
}

func TestIntegration(t *testing.T) {
	if os.Getenv("ALM_PREVIEW_INTEGRATION") == "" {
		t.Skip("set ALM_PREVIEW_INTEGRATION=1 (needs Docker and alm's proxy)")
	}
	almBin, err := exec.LookPath("alm")
	if err != nil {
		t.Skip("alm isn't on PATH")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker isn't answering")
	}

	// Under the repository, not the system temp folder: Docker VMs such as
	// Colima share only the home folder, so bind mounts from /var/folders
	// would be empty.
	os.MkdirAll(".test-tmp", 0o755)
	tmp, err := os.MkdirTemp(".test-tmp", "it-")
	if err != nil {
		t.Fatal(err)
	}
	tmp, _ = filepath.Abs(tmp)
	tmp, _ = filepath.EvalSymlinks(tmp)
	t.Cleanup(func() { os.RemoveAll(tmp) })
	bin := filepath.Join(tmp, "alm-preview")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := filepath.Join(tmp, "home")
	h := &harness{t: t, bin: bin, home: home,
		env: append(os.Environ(), "ALM_PLUGIN_HOME="+home, "ALM_BIN="+almBin, "NO_COLOR=1")}

	// A repository holding the example, with a unique project name so the
	// test never touches anyone's links.
	b := make([]byte, 3)
	rand.Read(b)
	project := "pvit" + hex.EncodeToString(b)
	repo := filepath.Join(tmp, "main")
	copyTree(t, "examples/hello", repo)
	mf := filepath.Join(repo, manifest.RepoPath)
	body, _ := os.ReadFile(mf)
	os.WriteFile(mf, []byte(strings.Replace(string(body), "name: hello", "name: "+project, 1)), 0o644)
	gitCmd(t, repo, "init", "-q", "-b", "main")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "example")
	feat := filepath.Join(tmp, "feat")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "feat", feat)

	mainID, featID := project+"/main", project+"/feat"
	t.Cleanup(func() {
		// Whatever happened, remove what this test made.
		for _, id := range []string{mainID, featID} {
			h.run(tmp, "", "down", id, "--volumes", "--yes")
		}
	})

	// Untrusted: up is refused without a terminal, and over MCP.
	if out, err := h.run(repo, "", "up"); err == nil || !strings.Contains(out, "not trusted") {
		t.Fatalf("untrusted up ran: %v\n%s", err, out)
	}
	if _, err := h.tool("up", map[string]any{"dir": repo}); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("untrusted MCP up: %v", err)
	}
	m, err := manifest.Find(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	if err := trust.Approve(home, m.TrustHash(), m.Name, m.Path); err != nil {
		t.Fatal(err)
	}

	// Up both: one from the CLI, one through MCP.
	out := h.must(repo, "up")
	if !strings.Contains(out, "https://main."+project+".localhost") {
		t.Fatalf("up output lacks the URL:\n%s", out)
	}
	if out, err := h.tool("up", map[string]any{"dir": feat}); err != nil {
		t.Fatalf("MCP up: %v\n%s", err, out)
	}

	var rows []preview.Row
	if err := json.Unmarshal([]byte(h.must(repo, "ls", "-a", "--json", "--project", project)), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].State != "running" || rows[1].State != "running" {
		t.Fatalf("ls: %+v", rows)
	}
	if rows[1].Branch != "main" || rows[0].Branch != "feat" {
		t.Errorf("branches: %q %q", rows[0].Branch, rows[1].Branch)
	}

	// Each preview has its own hostnames, and templates filled in env.
	eventually(t, "https://main."+project+".localhost", "hello from "+mainID+"\napi: https://api.main."+project+".localhost")
	eventually(t, "https://feat."+project+".localhost", "hello from "+featID)
	eventually(t, "https://api.feat."+project+".localhost", `"preview":"`+featID+`"`)

	// use swaps the fixed address.
	h.must(repo, "use", mainID)
	eventually(t, "https://"+project+".localhost", "hello from "+mainID)
	if out, err := h.tool("use", map[string]any{"id": featID}); err != nil {
		t.Fatalf("MCP use: %v %s", err, out)
	}
	eventually(t, "https://"+project+".localhost", "hello from "+featID)

	// stop and start keep the containers.
	h.must(feat, "stop")
	var st preview.Status
	json.Unmarshal([]byte(h.must(feat, "status", "--json")), &st)
	if st.State != "stopped" {
		t.Fatalf("after stop: %s", st.State)
	}
	h.must(feat, "start", featID)
	eventually(t, "https://feat."+project+".localhost", "hello from "+featID)

	// One service at a time (T-19): stop api, refuse to start it twice or
	// remove it running, remove it stopped (its container only), and up
	// brings it back.
	env := &preview.Env{Home: home}
	ctx := context.Background()
	apiState := func() string {
		cs, _ := dock.Containers(ctx, "pv-"+project+"-feat")
		for _, c := range cs {
			if c.Service == "api" {
				return c.State
			}
		}
		return "gone"
	}
	if _, err := env.ServiceAction(ctx, featID, "api", "start"); !errors.Is(err, preview.ErrRefused) {
		t.Fatalf("start a running api: %v", err)
	}
	if _, err := env.ServiceAction(ctx, featID, "api", "remove"); !errors.Is(err, preview.ErrRefused) {
		t.Fatalf("remove a running api: %v", err)
	}
	if msg, err := env.ServiceAction(ctx, featID, "api", "stop"); err != nil || apiState() != "exited" {
		t.Fatalf("stop api: %v %q, now %s", err, msg, apiState())
	}
	if msg, err := env.ServiceAction(ctx, featID, "api", "start"); err != nil || apiState() != "running" {
		t.Fatalf("start api: %v %q, now %s", err, msg, apiState())
	}
	eventually(t, "https://api.feat."+project+".localhost", `"preview":"`+featID+`"`)
	env.ServiceAction(ctx, featID, "api", "stop")
	if msg, err := env.ServiceAction(ctx, featID, "api", "remove"); err != nil || apiState() != "gone" || !strings.Contains(msg, "volumes stay") {
		t.Fatalf("remove api: %v %q, now %s", err, msg, apiState())
	}
	h.must(feat, "up")
	eventually(t, "https://api.feat."+project+".localhost", `"preview":"`+featID+`"`)

	// down without --volumes keeps the data and the record of it.
	h.must(tmp, "down", featID)
	json.Unmarshal([]byte(h.must(repo, "ls", "-a", "--json", "--project", project)), &rows)
	if len(rows) != 2 || rows[0].State != "down (data kept)" {
		t.Fatalf("after down: %+v", rows)
	}

	// Deleting data from the Data page (T-21): never a running preview's
	// volume; a down one's, yes; one nobody owns once no container mounts it.
	// Only volumes and a container this test makes.
	env := &preview.Env{Home: home}
	ctx := context.Background()
	if _, err := env.DeleteData(ctx, preview.VolumeID("pv-"+project+"-main_hits")); !errors.Is(err, preview.ErrRefused) || !strings.Contains(err.Error(), "running") {
		t.Fatalf("delete a running preview's volume: %v", err)
	}
	if msg, err := env.DeleteData(ctx, preview.VolumeID("pv-"+project+"-feat_hits")); err != nil || !strings.Contains(msg, featID) {
		t.Fatalf("delete a down preview's volume: %v %q", err, msg)
	}
	orphan, user := "pv-"+project+"-gone_data", "pv-"+project+"-gone-db-1"
	t.Cleanup(func() {
		exec.Command("docker", "rm", user).Run()
		exec.Command("docker", "volume", "rm", orphan).Run()
	})
	if out, err := exec.Command("docker", "volume", "create", "--label", "com.docker.compose.project=pv-"+project+"-gone", orphan).CombinedOutput(); err != nil {
		t.Fatalf("volume create: %v %s", err, out)
	}
	if out, err := exec.Command("docker", "create", "--name", user, "-v", orphan+":/data", "nginx:alpine").CombinedOutput(); err != nil {
		t.Fatalf("container create: %v %s", err, out)
	}
	if _, err := env.DeleteData(ctx, preview.VolumeID(orphan)); !errors.Is(err, preview.ErrRefused) || !strings.Contains(err.Error(), "mounted by "+user) {
		t.Fatalf("delete a mounted volume: %v", err)
	}
	exec.Command("docker", "rm", user).Run()
	if msg, err := env.DeleteData(ctx, preview.VolumeID(orphan)); err != nil || msg != "deleted volume "+orphan {
		t.Fatalf("delete an orphan: %v %q", err, msg)
	}
	if err := exec.Command("docker", "volume", "inspect", orphan).Run(); err == nil {
		t.Fatal("the orphan is still there")
	}

	// The worktree goes away; gc finds it and deletes in two MCP steps.
	gitCmd(t, repo, "worktree", "remove", "--force", feat)
	gitCmd(t, repo, "branch", "-D", "feat")
	first, err := h.tool("gc", nil)
	if err != nil {
		t.Fatalf("gc list: %v", err)
	}
	if !strings.Contains(first, "Nothing was deleted") || !strings.Contains(first, featID) || strings.Contains(first, mainID+" (") {
		t.Fatalf("gc list:\n%s", first)
	}
	var res preview.DownResult
	json.Unmarshal([]byte(first[strings.Index(first, "{"):]), &res)
	if res.Token == "" {
		t.Fatalf("no token:\n%s", first)
	}
	if _, err := h.tool("gc", map[string]any{"token": "wrong"}); err == nil {
		t.Fatal("gc accepted a wrong token")
	}
	if out, err := h.tool("gc", map[string]any{"token": res.Token}); err != nil || !strings.Contains(out, "removed 1") {
		t.Fatalf("gc delete: %v\n%s", err, out)
	}

	// The last one, with its data, from the CLI.
	h.must(tmp, "down", mainID, "--volumes", "--yes")
	json.Unmarshal([]byte(h.must(repo, "ls", "-a", "--json", "--project", project)), &rows)
	if len(rows) != 0 {
		t.Fatalf("previews left: %+v", rows)
	}
	links, _ := proxyLs(almBin, "--json").Output()
	if strings.Contains(string(links), project) {
		t.Fatalf("links left in alm:\n%s", links)
	}
	left, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=com.docker.compose.project=pv-"+project+"-main").Output()
	vols, _ := exec.Command("docker", "volume", "ls", "-q", "--filter", "name=pv-"+project).Output()
	if strings.TrimSpace(string(left)+string(vols)) != "" {
		t.Fatalf("left in Docker: %s %s", left, vols)
	}
}

// proxyLs runs `alm proxy ls ARGS…` for every link, up or not: alm 0.15.0's
// plain ls shows only links that answer, and older alm has no -a.
func proxyLs(almBin string, args ...string) *exec.Cmd {
	out, _ := exec.Command(almBin, "--version").Output()
	var major, minor int
	fmt.Sscanf(strings.TrimPrefix(strings.TrimSpace(string(out)), "alm "), "%d.%d", &major, &minor)
	all := []string{"proxy", "ls"}
	if major > 0 || minor >= 15 {
		all = append(all, "-a")
	}
	return exec.Command(almBin, append(all, args...)...)
}
