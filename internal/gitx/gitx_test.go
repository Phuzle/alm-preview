package gitx

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestNormalizeRemote(t *testing.T) {
	cases := map[string]string{
		"https://github.com/Acme/Shop.git":      "github.com/acme/shop",
		"https://user:tok@github.com/acme/shop": "github.com/acme/shop",
		"git@github.com:acme/shop.git":          "github.com/acme/shop",
		"ssh://git@github.com:22/acme/shop":     "github.com/acme/shop",
		"github.com:acme/shop":                  "github.com/acme/shop",
		"/srv/git/shop.git":                     "",
		"":                                      "",
	}
	for in, want := range cases {
		if got := NormalizeRemote(in); got != want {
			t.Errorf("NormalizeRemote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCacheFollowsHEAD(t *testing.T) {
	dir := t.TempDir()
	g := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	g("init", "-q", "-b", "main")
	g("commit", "-q", "--allow-empty", "-m", "one")
	calls := 0
	c := &Cache{runGit: func(d string, args ...string) (string, error) { calls++; return git(d, args...) }}
	b, first := c.Info(dir)
	if b != "main" || first == "" || first != Commit(dir) {
		t.Fatalf("Info = %q %q", b, first)
	}
	n := calls
	c.Info(dir)
	c.Info(dir)
	if calls != n {
		t.Fatalf("unchanged HEAD ran git again: %d calls, want %d", calls, n)
	}
	time.Sleep(10 * time.Millisecond) // a new modification time
	g("commit", "-q", "--allow-empty", "-m", "two")
	if _, second := c.Info(dir); second == first || second != Commit(dir) {
		t.Fatalf("after a commit Info = %q, want %q", second, Commit(dir))
	}
	g("checkout", "-q", "-b", "feat")
	if b, _ := c.Info(dir); b != "feat" {
		t.Fatalf("after a checkout branch = %q", b)
	}
}

func TestCachePlainFolder(t *testing.T) {
	calls := 0
	c := &Cache{runGit: func(d string, args ...string) (string, error) { calls++; return git(d, args...) }}
	dir := t.TempDir()
	for range 3 {
		if b, h := c.Info(dir); b != "" || h != "" {
			t.Fatalf("a plain folder has %q %q", b, h)
		}
	}
	if calls != 1 {
		t.Fatalf("a plain folder ran git %d times within PlainTTL, want 1", calls)
	}
}
