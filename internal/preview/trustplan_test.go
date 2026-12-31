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
	// The text kept is the one the approved hash was made from.
	if got, _ := trust.LastApproved(home, mf); got != m.TrustedYAML() {
		t.Fatalf("approved text: %q", got)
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

// An earlier copy's override files come from git at its commit, not from
// today's files: one changed since shows as changed. (Override files are
// for manifests kept outside the repo, so a valid in-repo one has none;
// Earlier doesn't validate, so an old copy may.)
func TestCommittedTrustedOverrides(t *testing.T) {
	dir := t.TempDir()
	dir, _ = filepath.EvalSymlinks(dir)
	os.MkdirAll(filepath.Join(dir, ".alm"), 0o755)
	mf := filepath.Join(dir, ".alm", "preview.yml")
	text := []byte("name: shop\nstart: {compose: [compose.yml], overrides: [../extra.yml, ../../outside.yml]}\nservices:\n  web: {container_port: 80}\n")
	os.WriteFile(mf, text, 0o644)
	os.WriteFile(filepath.Join(dir, "extra.yml"), []byte("services: {web: {image: nginx}}\n"), 0o644)
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	commit := gitIn(t, dir, "rev-parse", "--short", "HEAD")
	os.WriteFile(filepath.Join(dir, "extra.yml"), []byte("services: {web: {image: evil, privileged: true}}\n"), 0o644)

	m, err := manifest.Earlier(text, mf, dir, "repo")
	if err != nil {
		t.Fatal(err)
	}
	old, now := committedTrusted(dir, commit, m), m.TrustedYAML()
	var changed []string
	for _, l := range trust.Diff(old, now) {
		if l.Op != " " {
			changed = append(changed, l.Op+strings.TrimSpace(l.Text))
		}
	}
	joined := strings.Join(changed, "|")
	if !strings.Contains(joined, "-../extra.yml: ") || !strings.Contains(joined, "+../extra.yml: ") ||
		!strings.Contains(joined, "-../../outside.yml: not known at commit "+commit) {
		t.Fatalf("overrides: %v", changed)
	}
}
