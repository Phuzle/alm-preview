package preview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/trust"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPlanAndApproveTrust(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	os.MkdirAll(filepath.Join(dir, ".alm"), 0o755)
	mf := filepath.Join(dir, ".alm", "preview.yml")
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services: {}\n"), 0o644)
	write := func(hook string) *manifest.Manifest {
		os.WriteFile(mf, []byte("name: shop\nstart: {compose: [compose.yml]}\nservices:\n  web: {container_port: 80}\nhooks:\n  on_create: "+hook+"\n"), 0o644)
		m, err := manifest.Load(mf, dir, "repo")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	write("./seed.sh")
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	commit := gitIn(t, dir, "rev-parse", "--short", "HEAD")
	m := write("./seed.sh --fresh") // changed since that commit, not committed

	e := &Env{Home: home}
	e.store().Update(func(s *state.State) error {
		s.Previews["shop/main"] = &state.Preview{ID: "shop/main", Project: "shop", Slug: "main", Dir: dir, Manifest: mf, Commit: commit, Status: "up"}
		return nil
	})
	ctx := context.Background()

	// Nothing approved with text: the diff is against the commit of its last up.
	plan, err := e.PlanTrust(ctx, "shop/main")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Trusted || plan.Hash != m.TrustHash() || !strings.Contains(plan.Base, "commit "+commit) {
		t.Fatalf("plan: %+v", plan)
	}
	var changes []string
	for _, l := range plan.Lines {
		if l.Op != " " {
			changes = append(changes, l.Op+strings.TrimSpace(l.Text))
		}
	}
	if strings.Join(changes, "|") != "-on_create: ./seed.sh|+on_create: ./seed.sh --fresh" {
		t.Fatalf("changes: %v", changes)
	}

	// A hash that isn't the manifest's now: refused, nothing approved.
	if _, err := e.ApproveTrust(ctx, "shop/main", "old"); !errors.Is(err, ErrRefused) {
		t.Fatalf("stale hash: %v", err)
	}
	if ok, _ := trust.IsTrusted(home, m.TrustHash()); ok {
		t.Fatal("approved with a stale hash")
	}
	msg, err := e.ApproveTrust(ctx, "shop/main", plan.Hash)
	if err != nil || !strings.Contains(msg, "trusted "+mf) {
		t.Fatalf("approve: %q %v", msg, err)
	}
	if ok, _ := trust.IsTrusted(home, m.TrustHash()); !ok {
		t.Fatal("not approved")
	}

	// Changed again: now the diff is against the copy just approved.
	write("./seed.sh --fresh --quiet")
	plan, _ = e.PlanTrust(ctx, "shop/main")
	if plan.Base != "the last approved copy" || plan.Trusted {
		t.Fatalf("second plan: %+v", plan)
	}
	n := 0
	for _, l := range plan.Lines {
		if l.Op == "-" && strings.Contains(l.Text, "--fresh") && !strings.Contains(l.Text, "--quiet") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("second diff: %v", plan.Lines)
	}
}
