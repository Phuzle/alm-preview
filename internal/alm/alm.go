// Package alm runs alm's own commands. Preview never edits alm's files
// (PLAN.md section 2); it asks alm to link and unlink hostnames.
package alm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Bin is the alm to run: $ALM_BIN when alm started us, else alm on PATH.
func Bin() (string, error) {
	if b := os.Getenv("ALM_BIN"); b != "" {
		return b, nil
	}
	b, err := exec.LookPath("alm")
	if err != nil {
		return "", errors.New("can't find alm: run this through alm, or put alm on PATH")
	}
	return b, nil
}

func run(ctx context.Context, args ...string) (string, error) { return runIn(ctx, nil, args...) }

func runIn(ctx context.Context, stdin []byte, args ...string) (string, error) {
	bin, err := Bin()
	if err != nil {
		return "", err
	}
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	cmd.Stdout, cmd.Stderr = &out, &errb
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("alm %s: %s", strings.Join(args, " "), msg)
	}
	return out.String(), nil
}

// Route is one link as `alm proxy ls --json` prints it.
type Route struct {
	Host   string `json:"host"`
	Source string `json:"source"`
	Target string `json:"target"`
	Group  string `json:"group,omitempty"`
	URL    string `json:"url"`
	Status string `json:"status"`
	Addr   string `json:"addr"`
	Rules  []Rule `json:"rules,omitempty"`
}

// Match is a header or cookie condition of a rule.
type Match struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Rule is a rule under a link in `alm proxy ls --json`.
type Rule struct {
	Path   string `json:"path,omitempty"`
	Header *Match `json:"header,omitempty"`
	Cookie *Match `json:"cookie,omitempty"`
	Source string `json:"source"`
	Target string `json:"target"`
	Group  string `json:"group,omitempty"`
	Status string `json:"status,omitempty"`
}

// Entry is one line of a group for `alm proxy apply`: a link when it has no
// path, header or cookie, otherwise a rule on that host's link.
type Entry struct {
	Host   string `json:"host"`
	Path   string `json:"path,omitempty"`
	Header *Match `json:"header,omitempty"`
	Cookie *Match `json:"cookie,omitempty"`
	Source string `json:"source"`
	Target string `json:"target"`
}

// IsLink says whether e is a link rather than a rule.
func (e Entry) IsLink() bool { return e.Path == "" && e.Header == nil && e.Cookie == nil }

// Key identifies an entry by where it matches, not where it goes.
func (e Entry) Key() string {
	k := e.Host + e.Path
	if e.Header != nil {
		k += " header " + e.Header.Name + ": " + e.Header.Value
	}
	if e.Cookie != nil {
		k += " cookie " + e.Cookie.Name + "=" + e.Cookie.Value
	}
	return k
}

// GroupFile is what `alm proxy apply` reads on stdin.
type GroupFile struct {
	Links []Entry `json:"links"`
}

// DockerEntry is a link or rule to a container's port.
func DockerEntry(host, container string, cport int) Entry {
	return Entry{Host: host, Source: "docker", Target: fmt.Sprintf("%s:%d", container, cport)}
}

// Apply makes group exactly entries, in one step (alm 0.11.0). take names
// links made outside any group that the group may take over; callers pass
// only hostnames preview itself created.
func Apply(ctx context.Context, group string, entries []Entry, take []string) error {
	if entries == nil {
		entries = []Entry{}
	}
	b, err := json.Marshal(GroupFile{Links: entries})
	if err != nil {
		return err
	}
	args := []string{"proxy", "apply", group}
	for _, h := range take {
		args = append(args, "--take="+h)
	}
	_, err = runIn(ctx, b, args...)
	return err
}

// RemoveGroup removes every link and rule of a group.
func RemoveGroup(ctx context.Context, group string) error {
	_, err := run(ctx, "proxy", "rm", "-q", "--group", group)
	return err
}

// Group lists a group's links and rules: each host with only that group's
// rules under it.
func Group(ctx context.Context, group string) ([]Route, error) {
	s, err := run(ctx, "proxy", "ls", "--group", group, "--json")
	if err != nil {
		return nil, err
	}
	var rs []Route
	if err := json.Unmarshal([]byte(s), &rs); err != nil {
		return nil, fmt.Errorf("reading `alm proxy ls --group %s --json`: %w", group, err)
	}
	return rs, nil
}

// Entries flattens routes from Group into the entries of that group.
func Entries(group string, rs []Route) []Entry {
	var out []Entry
	for _, r := range rs {
		if r.Group == group {
			out = append(out, Entry{Host: r.Host, Source: r.Source, Target: r.Target})
		}
		for _, ru := range r.Rules {
			if ru.Group == group {
				out = append(out, Entry{Host: r.Host, Path: ru.Path, Header: ru.Header, Cookie: ru.Cookie, Source: ru.Source, Target: ru.Target})
			}
		}
	}
	return out
}

// Routes lists alm's proxy links, by hostname.
func Routes(ctx context.Context) (map[string]Route, error) {
	s, err := run(ctx, "proxy", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var rs []Route
	if err := json.Unmarshal([]byte(s), &rs); err != nil {
		return nil, fmt.Errorf("reading `alm proxy ls --json`: %w", err)
	}
	m := make(map[string]Route, len(rs))
	for _, r := range rs {
		m[r.Host] = r
	}
	return m, nil
}

// LinkContainer points host at a container's port. alm finds the published
// port again each time, so a recreated container keeps working.
func LinkContainer(ctx context.Context, host, container string, cport int) error {
	_, err := run(ctx, "proxy", "-q", "--source=docker", fmt.Sprintf("%s:%d", container, cport), host)
	return err
}

// Unlink removes a link.
func Unlink(ctx context.Context, host string) error {
	_, err := run(ctx, "proxy", "rm", "-q", host)
	return err
}

// Open opens a hostname in the browser.
func Open(ctx context.Context, host string) error {
	_, err := run(ctx, "proxy", "open", host)
	return err
}

// ProxyStatus is `alm proxy status`, as text.
func ProxyStatus(ctx context.Context) (string, error) {
	return run(ctx, "proxy", "status")
}
