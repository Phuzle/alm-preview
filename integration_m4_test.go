package main

// M4 integration test on examples/hello: seeding a worktree's preview from
// the main checkout's volume (refused while it runs, then --stop-source),
// sleep, wake through the starting page on the preview's own hostname and on
// the project's fixed address, the links pointing back, the API moving
// sleeping links to its new port after a restart, and autosleep reporting
// alm's per-link last-use times (alm 0.13.0) putting an idle preview to sleep
// by itself, then waking it through its hostname. It runs its own API
// service with --no-link, on a scratch home, so the installed one is never
// touched. Needs Docker, alm's proxy and nginx:alpine and alpine:3.

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// fetch gets url through alm's proxy as a browser would ask for a page.
func fetch(url string) (int, string, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	resp, err := proxyClient(nil, true).Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), nil
}

// startAPI runs `alm-preview serve-api --no-link` on h's home and returns
// its port and a stop function.
func startAPI(t *testing.T, h *harness) (int, func()) {
	t.Helper()
	os.Remove(filepath.Join(h.home, "api.json"))
	cmd := exec.Command(h.bin, "serve-api", "--no-link")
	cmd.Env = append(h.env, "ALM_PREVIEW_SLEEP_EVERY=5s")
	logf, _ := os.Create(filepath.Join(h.home, "api-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".log"))
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			cmd.Process.Signal(os.Interrupt)
			cmd.Wait()
			logf.Close()
		}
	}
	t.Cleanup(stop)
	for range 50 {
		var info struct {
			Port int `json:"port"`
			PID  int `json:"pid"`
		}
		b, err := os.ReadFile(filepath.Join(h.home, "api.json"))
		if err == nil && json.Unmarshal(b, &info) == nil && info.Port > 0 && info.PID == cmd.Process.Pid {
			return info.Port, stop
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the API service didn't start")
	return 0, nil
}

func groupTargets(t *testing.T, almBin, group string) []string {
	t.Helper()
	var out []string
	for _, e := range almGroup(t, almBin, group) {
		out = append(out, e.Source+":"+e.Target)
	}
	return out
}

func rowState(t *testing.T, h *harness, dir, id string) string {
	t.Helper()
	var rows []preview.Row
	json.Unmarshal([]byte(h.must(dir, "ls", "-a", "--json", "--no-memory")), &rows)
	for _, r := range rows {
		if r.ID == id {
			return r.State
		}
	}
	return "missing"
}

// wakeThrough requests url while its preview sleeps: the first answer is the
// starting page, and within a minute the preview itself answers.
func wakeThrough(t *testing.T, url, id, want string) {
	t.Helper()
	code, body, err := fetch(url)
	if err != nil || code != http.StatusServiceUnavailable || !strings.Contains(body, "Starting "+id) {
		t.Fatalf("%s while asleep: %d %v\n%s", url, code, err, body)
	}
	var last string
	for range 60 {
		code, body, err := fetch(url)
		if err == nil && code == 200 && strings.Contains(body, want) {
			return
		}
		last = strconv.Itoa(code) + " " + body
		time.Sleep(time.Second)
	}
	t.Fatalf("%s never woke; last: %s", url, last)
}

func TestIntegrationM4(t *testing.T) {
	h, tmp, almBin := setup(t)
	if err := exec.Command("docker", "image", "inspect", "alpine:3").Run(); err != nil {
		if out, err := exec.Command("docker", "pull", "-q", "alpine:3").CombinedOutput(); err != nil {
			t.Skipf("can't pull alpine:3: %v %s", err, out)
		}
	}
	project := uniq("pvm4")
	repo := filepath.Join(tmp, "main")
	repoFrom(t, h, "examples/hello", repo, "hello", project)
	feat := filepath.Join(tmp, "feat")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "feat", feat)
	mainID, featID := project+"/main", project+"/feat"
	featURL := "https://feat." + project + ".localhost"
	cleanupAll(t, h, tmp, almBin, project)

	// --- Seeding.
	h.must(repo, "up")
	mainWeb := "pv-" + project + "-main-web-1"
	if out, err := exec.Command("docker", "exec", mainWeb, "sh", "-c", "echo seeded-from-main > /var/log/hello/data.txt").CombinedOutput(); err != nil {
		t.Fatalf("writing main's data: %v %s", err, out)
	}
	eventually(t, "https://main."+project+".localhost/data.txt", "seeded-from-main")

	out, err := h.run(feat, "", "up", "--data-from", mainID)
	if err == nil || !strings.Contains(out, "is running") || !strings.Contains(out, "--stop-source") {
		t.Fatalf("seeding from a running preview wasn't refused: %v\n%s", err, out)
	}
	if rowState(t, h, tmp, featID) != "missing" {
		t.Fatalf("a refused seed left a preview behind")
	}
	if _, err := h.tool("up", map[string]any{"dir": feat, "data_from": mainID, "live_copy": true, "stop_source": true}); err == nil {
		t.Fatal("MCP up took both live_copy and stop_source")
	}
	out = h.must(feat, "up", "--data-from", "main", "--stop-source")
	if !strings.Contains(out, "data from "+mainID) || !strings.Contains(out, "hits:") || !strings.Contains(out, "stopped during the copy") {
		t.Fatalf("seed output:\n%s", out)
	}
	eventually(t, featURL+"/data.txt", "seeded-from-main")
	eventually(t, "https://main."+project+".localhost", "hello from "+mainID) // started again
	if rowState(t, h, tmp, mainID) != "running" {
		t.Fatalf("main after the copy: %s", rowState(t, h, tmp, mainID))
	}
	// The copy is the new preview's own: writing to it leaves main alone.
	exec.Command("docker", "exec", "pv-"+project+"-feat-web-1", "sh", "-c", "echo feat-only > /var/log/hello/data.txt").Run()
	eventually(t, featURL+"/data.txt", "feat-only")
	eventually(t, "https://main."+project+".localhost/data.txt", "seeded-from-main")
	// Only new volumes are filled.
	if out, err := h.run(feat, "", "up", "--data-from", mainID, "--live-copy"); err == nil || !strings.Contains(out, "only fills new volumes") {
		t.Fatalf("seeding into existing data wasn't refused: %v\n%s", err, out)
	}

	// --- Sleep needs the API service.
	if out, err := h.run(feat, "", "sleep"); err == nil || !strings.Contains(out, "API service isn't running") {
		t.Fatalf("sleep without the API: %v\n%s", err, out)
	}
	port, stopAPI := startAPI(t, h)
	h.must(repo, "use", featID)
	eventually(t, "https://"+project+".localhost", "hello from "+featID)

	out = h.must(feat, "sleep")
	if !strings.Contains(out, "asleep") {
		t.Fatalf("sleep: %s", out)
	}
	if s := rowState(t, h, tmp, featID); s != "sleeping" {
		t.Fatalf("ls after sleep: %s", s)
	}
	wantAPI := "port:" + strconv.Itoa(port)
	for _, tg := range groupTargets(t, almBin, "pv-"+project+"-feat") {
		if tg != wantAPI {
			t.Fatalf("feat's links while asleep: %v, want all %s", groupTargets(t, almBin, "pv-"+project+"-feat"), wantAPI)
		}
	}
	if cur := groupTargets(t, almBin, "pv-"+project+"-current"); len(cur) != 1 || cur[0] != wantAPI {
		t.Fatalf("fixed address while its preview sleeps: %v", cur)
	}

	// --- Wake through its own hostname; the links point back.
	wakeThrough(t, featURL, featID, "hello from "+featID)
	if s := rowState(t, h, tmp, featID); s != "running" {
		t.Fatalf("ls after wake: %s", s)
	}
	for _, tg := range groupTargets(t, almBin, "pv-"+project+"-feat") {
		if !strings.HasPrefix(tg, "docker:pv-"+project+"-feat-") {
			t.Fatalf("feat's links after waking: %v", groupTargets(t, almBin, "pv-"+project+"-feat"))
		}
	}
	eventually(t, featURL+"/data.txt", "feat-only") // the data survived

	// --- A restarted API moves sleeping links to its new port.
	h.must(feat, "sleep", featID)
	stopAPI()
	port2, _ := startAPI(t, h)
	want2 := "port:" + strconv.Itoa(port2)
	var got, cur []string
	for range 50 {
		got = groupTargets(t, almBin, "pv-"+project+"-feat")
		cur = groupTargets(t, almBin, "pv-"+project+"-current")
		if len(got) > 0 && got[0] == want2 && len(cur) == 1 && cur[0] == want2 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if len(got) == 0 || got[0] != want2 || len(cur) != 1 || cur[0] != want2 {
		t.Fatalf("after the API restarted on %d: preview %v, current %v", port2, got, cur)
	}

	// --- Wake through the project's fixed address.
	wakeThrough(t, "https://"+project+".localhost", featID, "hello from "+featID)
	if cur := groupTargets(t, almBin, "pv-"+project+"-current"); len(cur) != 1 || !strings.HasPrefix(cur[0], "docker:pv-"+project+"-feat-web") {
		t.Fatalf("fixed address after waking: %v", cur)
	}

	// --- Autosleep: off by default; with a setting, alm's last-use times
	// make the running previews busy, then idle, and the API puts them to sleep.
	var as struct {
		Previews []preview.IdleRow `json:"previews"`
	}
	json.Unmarshal([]byte(h.must(tmp, "autosleep", "--json")), &as)
	for _, r := range as.Previews {
		if r.Verdict != "off" {
			t.Fatalf("autosleep should be off by default: %+v", r)
		}
	}
	h.must(tmp, "autosleep", "--project", project, "1m")
	defer h.run(tmp, "", "autosleep", "--project", project, "default")
	// alm records a relinked hostname within about 10s; until then it's unknown.
	featRow := func() preview.IdleRow {
		json.Unmarshal([]byte(h.must(tmp, "autosleep", "--json")), &as)
		for _, r := range as.Previews {
			if r.ID == featID {
				return r
			}
		}
		return preview.IdleRow{}
	}
	r := featRow()
	for i := 0; r.Verdict == "unknown" && i < 30; i++ {
		time.Sleep(time.Second)
		r = featRow()
	}
	if r.Verdict != "busy" || r.LastSeen.IsZero() {
		t.Fatalf("just woken through its hostname, feat should be busy with a known time: %+v", r)
	}
	if out, err := h.tool("autosleep", nil); err != nil || !strings.Contains(out, `"busy"`) {
		t.Fatalf("MCP autosleep: %v %s", err, out)
	}
	// Nothing touches feat's hostnames now; the API checks every 5s.
	deadline := time.Now().Add(3 * time.Minute)
	for rowState(t, h, tmp, featID) != "sleeping" {
		if time.Now().After(deadline) {
			json.Unmarshal([]byte(h.must(tmp, "autosleep", "--json")), &as)
			t.Fatalf("feat never slept by itself: %+v", as.Previews)
		}
		time.Sleep(5 * time.Second)
	}
	if got := groupTargets(t, almBin, "pv-"+project+"-feat"); len(got) == 0 || got[0] != "port:"+strconv.Itoa(port2) {
		t.Fatalf("feat's links after autosleep: %v, want port:%d", got, port2)
	}
	wakeThrough(t, featURL, featID, "hello from "+featID)
	if s := rowState(t, h, tmp, featID); s != "running" {
		t.Fatalf("after waking from autosleep: %s", s)
	}
}
