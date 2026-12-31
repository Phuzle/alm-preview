// Package gitx answers the few questions preview asks git.
package gitx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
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

// Show is a file at rev, by its path relative to dir ("./x" style).
func Show(dir, rev, rel string) ([]byte, error) {
	cmd := exec.Command("git", "-C", dir, "show", rev+":./"+filepath.ToSlash(rel))
	return cmd.Output()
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

// Cache answers Branch and Commit for a folder from memory while its
// checkout's HEAD and HEAD's reflog are unchanged: a commit, checkout or
// reset moves one of them. A folder outside git is asked again after
// PlainTTL.
type Cache struct {
	PlainTTL time.Duration // 0 means a minute

	mu     sync.Mutex
	dirs   map[string]*gitEntry
	runGit func(dir string, args ...string) (string, error) // tests count calls
}

type gitEntry struct {
	gitDir         string // "" outside git
	key            string // HEAD's and logs/HEAD's size and time
	at             time.Time
	branch, commit string
}

// Info is Branch(dir) and Commit(dir).
func (c *Cache) Info(dir string) (branch, commit string) {
	c.mu.Lock()
	if c.dirs == nil {
		c.dirs = map[string]*gitEntry{}
	}
	e := c.dirs[dir]
	c.mu.Unlock()
	ttl := c.PlainTTL
	if ttl == 0 {
		ttl = time.Minute
	}
	gitf := c.runGit
	if gitf == nil {
		gitf = git
	}
	if e != nil {
		if e.gitDir == "" && time.Since(e.at) < ttl {
			return "", ""
		}
		if e.gitDir != "" {
			if k := headKey(e.gitDir); k != "" && k == e.key {
				return e.branch, e.commit
			}
		}
	}
	gd, err := gitf(dir, "rev-parse", "--absolute-git-dir")
	n := &gitEntry{at: time.Now()}
	if err == nil && gd != "" {
		n.gitDir = gd
		n.key = headKey(gd) // read before git, so a change during it is seen next time
		if b, err := gitf(dir, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
			n.branch = b
		}
		n.commit, _ = gitf(dir, "rev-parse", "--short", "HEAD")
	}
	c.mu.Lock()
	c.dirs[dir] = n
	c.mu.Unlock()
	return n.branch, n.commit
}

// headKey stamps a git dir's HEAD and its reflog (logs/HEAD, written on
// every move of HEAD, commits included). "" when HEAD can't be read.
func headKey(gitDir string) string {
	h, err := os.Stat(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	k := fmt.Sprintf("%d/%d", h.Size(), h.ModTime().UnixNano())
	if l, err := os.Stat(filepath.Join(gitDir, "logs", "HEAD")); err == nil {
		k += fmt.Sprintf(" %d/%d", l.Size(), l.ModTime().UnixNano())
	} else {
		// No reflog (turned off): only HEAD's own stamp, so a commit on
		// the branch shows after PlainTTL at most.
		k += " " + strconv.FormatInt(time.Now().Truncate(time.Minute).Unix(), 10)
	}
	return k
}
