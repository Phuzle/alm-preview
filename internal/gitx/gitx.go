// Package gitx answers the few questions preview asks git.
package gitx

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// Toplevel is the root of the checkout that holds dir, or "" outside git.
func Toplevel(dir string) string {
	s, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return s
}

// MainCheckout is the main worktree of the repository dir belongs to: the
// folder that holds the shared .git directory. Outside git it's "".
func MainCheckout(dir string) string {
	s, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || s == "" {
		return ""
	}
	if filepath.Base(s) == ".git" {
		return filepath.Dir(s)
	}
	return "" // a bare repository has no main checkout
}

// Branch is the checked-out branch, or "" when detached.
func Branch(dir string) string {
	s, err := git(dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return s
}

// Commit is the short hash of HEAD.
func Commit(dir string) string {
	s, _ := git(dir, "rev-parse", "--short", "HEAD")
	return s
}

// BranchExists reports whether refs/heads/NAME exists in dir's repository.
func BranchExists(dir, name string) bool {
	_, err := git(dir, "rev-parse", "--verify", "-q", "refs/heads/"+name)
	return err == nil
}

// Remotes are the repository's remote URLs, normalised with NormalizeRemote.
func Remotes(dir string) []string {
	s, err := git(dir, "remote")
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range strings.Fields(s) {
		if u, err := git(dir, "remote", "get-url", name); err == nil {
			if n := NormalizeRemote(u); n != "" {
				out = append(out, n)
			}
		}
	}
	return out
}

var scpLike = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):(.+)$`)

// NormalizeRemote turns any form of a remote URL into HOST/PATH, lower case:
// https://github.com/Acme/Shop.git, git@github.com:acme/shop and
// ssh://git@github.com/acme/shop all become github.com/acme/shop.
func NormalizeRemote(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
		if at := strings.LastIndex(strings.SplitN(u, "/", 2)[0], "@"); at >= 0 {
			u = u[at+1:]
		}
		host, path, _ := strings.Cut(u, "/")
		if h, _, ok := strings.Cut(host, ":"); ok { // drop a port
			host = h
		}
		u = host + "/" + path
	} else if m := scpLike.FindStringSubmatch(u); m != nil && !strings.HasPrefix(u, "/") {
		u = m[1] + "/" + m[2]
	} else {
		return "" // a local path
	}
	u = strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
	return strings.ToLower(u)
}
