package main

// The infra integration test covers what a project's shared infrastructure
// needs: a local manifest whose compose override lives beside it (no files
// in the checkout), a service at a fixed address that one preview at a time
// may hold, and on_create / on_purge hooks. Needs what TestIntegration does.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/trust"
)

func TestIntegrationInfra(t *testing.T) {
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
	os.MkdirAll(".test-tmp", 0o755)
	tmp, err := os.MkdirTemp(".test-tmp", "infra-")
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

	b := make([]byte, 3)
	rand.Read(b)
	project := "pvinf" + hex.EncodeToString(b)
	repo := filepath.Join(tmp, "main")
	copyTree(t, "examples/hello", repo)
	os.RemoveAll(filepath.Join(repo, ".alm")) // the manifest is local
	gitCmd(t, repo, "init", "-q", "-b", "main")
	gitCmd(t, repo, "remote", "add", "origin", "https://example.com/pv/"+project+".git")
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "example")
	other := filepath.Join(tmp, "other")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "other", other)

	// The local manifest and its override, side by side.
	pdir := filepath.Join(home, "projects")
	os.MkdirAll(filepath.Join(pdir, project), 0o755)
	marks := filepath.Join(tmp, "marks")
	os.MkdirAll(marks, 0o755)
	os.WriteFile(filepath.Join(pdir, project, "override.yml"), []byte("services:\n  api:\n    environment:\n      PREVIEW_ID: from-override\n"), 0o644)
	os.WriteFile(filepath.Join(pdir, project+".yml"), []byte(`name: `+project+`
match: [example.com/pv/`+project+`]
start:
  compose: [compose.yaml]
  overrides: [`+project+`/override.yml]
services:
  web: {container_port: 80, port_env: WEB_PORT, public: true, shareable: true}
  api:
    container_port: 80
    port_env: API_PORT
    host: infra
    shareable: true
    data: [{kind: postgres, name: "`+project+`_{{preview.key}}"}]
hooks:
  on_create: echo "$PV_ID $PV_KEY $PV_URL_API" > `+marks+`/"$PV_KEY"
  on_purge: rm `+marks+`/"$PV_KEY"
`), 0o644)

	mainID, otherID := project+"/main", project+"/other"
	t.Cleanup(func() {
		for _, id := range []string{mainID, otherID} {
			h.run(tmp, "", "down", id, "--volumes", "--yes")
		}
	})
	m, err := manifest.Find(repo, home)
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "local" || len(m.ComposeFiles()) != 2 {
		t.Fatalf("manifest: source %s, files %v", m.Source, m.ComposeFiles())
	}
	if err := trust.Approve(home, m.TrustHash(), m.Name, m.Path); err != nil {
		t.Fatal(err)
	}

	// The override counts, the fixed address answers, on_create ran once.
	h.must(repo, "up")
	fixed := "https://infra." + project + ".localhost"
	eventually(t, fixed, `"preview":"from-override"`)
	mark, err := os.ReadFile(filepath.Join(marks, "main"))
	if err != nil || strings.TrimSpace(string(mark)) != mainID+" main "+fixed {
		t.Fatalf("on_create: %q %v", mark, err)
	}
	// The run is kept, for the Hooks tab.
	var st preview.Status
	json.Unmarshal([]byte(h.must(repo, "status", mainID, "--json")), &st)
	if len(st.HookRuns) != 1 || st.HookRuns[0].Hook != "on_create" || st.HookRuns[0].Exit != 0 {
		t.Fatalf("hook runs after up: %+v", st.HookRuns)
	}
	os.Remove(filepath.Join(marks, "main"))
	h.must(repo, "up")
	if _, err := os.Stat(filepath.Join(marks, "main")); err == nil {
		t.Fatal("on_create ran again on the second up")
	}
	os.WriteFile(filepath.Join(marks, "main"), mark, 0o644)

	// Another preview can't take the fixed address.
	if out, err := h.run(other, "", "up"); err == nil || !strings.Contains(out, "address is taken") {
		t.Fatalf("a second holder of %s: %v\n%s", fixed, err, out)
	}

	// A consumer of the fixed-address service isn't refused its address.
	sharer := filepath.Join(tmp, "sharer")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "sharer", sharer)
	t.Cleanup(func() { h.run(tmp, "", "down", project+"/sharer", "--volumes", "--yes") })
	if out, err := h.run(sharer, "", "up", "--share", "api="+mainID); err != nil {
		t.Fatalf("a consumer of %s was refused: %v\n%s", fixed, err, out)
	}
	// What the consumer keeps in the shared service is on the Data page,
	// and a plain down keeps it.
	area := "postgres:" + mainID + ":api:" + project + "_sharer"
	findArea := func() *preview.Store {
		t.Helper()
		l, err := (&preview.Env{Home: home}).Stores(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for i, s := range l.Stores {
			if s.ID == area {
				return &l.Stores[i]
			}
		}
		return nil
	}
	if s := findArea(); s == nil || s.Owner != project+"/sharer" || s.Removal != "on_purge" || s.Guessed {
		t.Fatalf("the consumer's area: %+v", s)
	}
	// The dashboard's switch (T-23): take main's web too, run its own web
	// again, and refuse what can't be: sharing what it already shares,
	// unsharing what it doesn't share, and running its own api, whose fixed
	// address is main's.
	sharerID := project + "/sharer"
	env := &preview.Env{Home: home}
	ctx := context.Background()
	sharedFrom := func(svc string) string {
		var st preview.Status
		json.Unmarshal([]byte(h.must(tmp, "status", sharerID, "--json")), &st)
		if sh := st.Shares[svc]; sh != nil {
			return sh.Provider
		}
		return ""
	}
	if msg, err := env.ShareService(ctx, sharerID, "web", mainID, ""); err != nil || sharedFrom("web") != mainID || sharedFrom("api") != mainID {
		t.Fatalf("share web: %v %q, web from %q, api from %q", err, msg, sharedFrom("web"), sharedFrom("api"))
	}
	if _, err := env.ShareService(ctx, sharerID, "web", mainID, "web"); !errors.Is(err, preview.ErrRefused) {
		t.Fatalf("share web twice: %v", err)
	}
	if msg, err := env.UnshareService(ctx, sharerID, "web"); err != nil || sharedFrom("web") != "" || sharedFrom("api") != mainID {
		t.Fatalf("unshare web: %v %q, web from %q", err, msg, sharedFrom("web"))
	}
	if _, err := env.UnshareService(ctx, sharerID, "web"); !errors.Is(err, preview.ErrRefused) {
		t.Fatalf("unshare web twice: %v", err)
	}
	if _, err := env.UnshareService(ctx, sharerID, "api"); err == nil || !strings.Contains(err.Error(), "address is taken") || sharedFrom("api") != mainID {
		t.Fatalf("its own api, at main's fixed address: %v, api from %q", err, sharedFrom("api"))
	}

	// The provider can come up again while a consumer uses it.
	h.must(repo, "up")
	h.must(tmp, "down", project+"/sharer", "--yes")
	if s := findArea(); s == nil || !s.OwnerDown {
		t.Fatalf("after a plain down: %+v", s)
	}

	// Changing the override needs approval again.
	os.WriteFile(filepath.Join(pdir, project, "override.yml"), []byte("services: {}\n"), 0o644)
	if out, err := h.run(repo, "", "up"); err == nil || !strings.Contains(out, "not trusted") {
		t.Fatalf("a changed override ran unapproved: %v\n%s", err, out)
	}
	// Doctor says so, about the preview that runs it.
	rep, err := (&preview.Env{Home: home}).DoctorReport(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range rep.Findings {
		for _, p := range f.Previews {
			found = found || f.Cause == "untrusted" && p.ID == mainID
		}
	}
	if !found || len(rep.Machine) == 0 {
		t.Fatalf("doctor after the override changed: %+v", rep)
	}

	// Down keeps the data; down --volumes runs on_purge.
	h.must(tmp, "down", mainID, "--yes")
	if _, err := os.Stat(filepath.Join(marks, "main")); err != nil {
		t.Fatal("plain down ran on_purge")
	}
	m, _ = manifest.Find(repo, home)
	trust.Approve(home, m.TrustHash(), m.Name, m.Path)
	h.must(repo, "up")
	out := h.must(tmp, "down", mainID, "--volumes", "--yes")
	if !strings.Contains(out, "on_purge") {
		t.Fatalf("down --volumes didn't list on_purge:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(marks, "main")); err == nil {
		t.Fatal("on_purge didn't run")
	}
	// Free again.
	h.must(other, "up")
	eventually(t, fixed, `"preview":"`)
}
