package preview

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/store"
)

// Sleep and wake (PLAN.md section 9). A sleeping preview's containers are
// stopped and its hostnames (and the project's fixed address or rules that
// lead to it) point at preview's own API service, which shows a "starting…"
// page, starts the preview and points them back. alm needs no change: it's
// the same `alm proxy apply` of the preview's and project's groups.

// wakePort is the port of the API service that wakes sleeping previews, or
// 0 when it isn't running.
func (e *Env) wakePort() int {
	if e.WakePort > 0 {
		return e.WakePort
	}
	var info struct {
		Port int `json:"port"`
	}
	if err := store.Read(filepath.Join(e.Home, "api.json"), &info); err != nil || info.Port == 0 {
		return 0
	}
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(info.Port), time.Second)
	if err != nil {
		return 0
	}
	c.Close()
	return info.Port
}

// ErrNoWaker means the API service, which wakes sleeping previews, isn't
// running.
var ErrNoWaker = errors.New("the API service isn't running, so nothing would wake the preview: use `alm pv stop` instead, or see `alm plugins ls`")

// wiredVerb is " is" for one preview, " are" for more.
func wiredVerb(n int) string {
	if n == 1 {
		return " is"
	}
	return " are"
}

// whyAwake says why p mustn't sleep, or "": traffic that doesn't pass its
// hostnames couldn't wake it.
func whyAwake(st *state.State, p *state.Preview) string {
	uses := GroupUses(st.Consumers(p.ID), func(a state.Attachment) bool {
		q := st.Previews[a.Consumer]
		return q != nil && q.Status != "down"
	})
	if len(uses) > 0 {
		var said []string
		for _, u := range uses {
			said = append(said, u.Sentence())
		}
		if len(said) == 1 {
			return said[0] + " over Docker's network, which wouldn't wake it"
		}
		return "previews use it over Docker's network, which wouldn't wake it: " + strings.Join(said, "; ")
	}
	var wired []string
	for _, q := range st.Sorted("") {
		if q.Status == "down" {
			continue
		}
		for _, ups := range q.Wires {
			for _, target := range ups {
				if strings.HasPrefix(target, p.ID+".") && !contains(wired, q.ID) {
					wired = append(wired, q.ID)
				}
			}
		}
	}
	if len(wired) > 0 {
		return andList(wired) + wiredVerb(len(wired)) + " wired to it over Docker's network, which wouldn't wake it"
	}
	return ""
}

// Sleep stops a preview and points its hostnames at the waking API.
func (e *Env) Sleep(ctx context.Context, key string) (string, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	return e.sleep(ctx, st, p, "")
}

func (e *Env) sleep(ctx context.Context, st *state.State, p *state.Preview, why string) (string, error) {
	switch p.Status {
	case Sleeping:
		return p.ID + " is already asleep", nil
	case "down":
		return "", fmt.Errorf("%s has no containers", p.ID)
	case "starting":
		return "", fmt.Errorf("%s is starting", p.ID)
	}
	if reason := whyAwake(st, p); reason != "" {
		return "", fmt.Errorf("%s can't sleep: %s", p.ID, reason)
	}
	for _, n := range p.ServiceNames() {
		if _, shared := p.Shares[n]; !shared && p.Services[n].Container == "" {
			return "", fmt.Errorf("%s: no container known for %s; bring it up with `alm pv up` first", p.ID, n)
		}
	}
	if e.wakePort() == 0 {
		return "", ErrNoWaker
	}
	if err := dock.Compose(ctx, composeDir(p), os.Environ(), e.out(), e.out(), append(projectArgs(p), "stop")...); err != nil {
		return "", err
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := e.setStatus(p.ID, func(q *state.Preview) { q.Status, q.Slept, q.Updated = Sleeping, now, now }); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("%s is asleep: its addresses wake it", p.ID)
	if why != "" {
		msg += " (" + why + ")"
	}
	return msg + e.relink(ctx, p),
		nil
}

// relink re-applies p's group and its project's group after p's status
// changed, and returns warnings as text.
func (e *Env) relink(ctx context.Context, p *state.Preview) string {
	var msg string
	if err := e.applyPreview(ctx, p.ID); err != nil {
		msg += "\n  warning: relinking its hostnames: " + err.Error()
	}
	st, err := e.store().Load()
	if err == nil {
		if pr := st.Projects[p.Project]; pr != nil && (pr.Current != "" || len(pr.Rules) > 0) {
			warn, err := e.applyProject(ctx, p.Project)
			if err != nil {
				msg += "\n  warning: relinking the project's group: " + err.Error()
			}
			for _, w := range warn {
				if !strings.Contains(w, "isn't up") {
					msg += "\n  warning: " + w
				}
			}
		}
	}
	return msg
}

func (e *Env) setStatus(id string, fn func(*state.Preview)) error {
	return e.store().Update(func(st *state.State) error {
		if q := st.Previews[id]; q != nil {
			fn(q)
		}
		return nil
	})
}

// Wake starts a sleeping preview, waits until its services take
// connections, and points its hostnames back at its containers.
func (e *Env) Wake(ctx context.Context, key string) (string, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	if p.Status != Sleeping {
		return "", fmt.Errorf("%s isn't asleep (%s)", p.ID, p.Status)
	}
	if err := e.trustedByHash(p); err != nil {
		return "", err
	}
	if err := dock.Compose(ctx, composeDir(p), os.Environ(), e.out(), e.out(), append(projectArgs(p), "start")...); err != nil {
		return "", err
	}
	timeout := 10 * time.Minute
	if err := dock.WaitHealthy(ctx, p.ComposeProject, timeout); err != nil {
		return "", fmt.Errorf("%s started but isn't healthy: %w", p.ID, err)
	}
	if err := waitPorts(ctx, p, timeout); err != nil {
		return "", err
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := e.setStatus(p.ID, func(q *state.Preview) { q.Status, q.Woken, q.Updated = "up", now, now }); err != nil {
		return "", err
	}
	return p.ID + " is awake" + e.relink(ctx, p), nil
}

// waitPorts waits until each of p's services accepts TCP connections on its
// published port, so the first request after relinking doesn't fail.
func waitPorts(ctx context.Context, p *state.Preview, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for _, n := range p.ServiceNames() {
		if _, shared := p.Shares[n]; shared {
			continue
		}
		s := p.Services[n]
		for {
			if addr := dock.HostPort(ctx, s.Container, s.ContainerPort); addr != "" {
				if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
					c.Close()
					break
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s: %s doesn't take connections on %d", p.ID, n, s.ContainerPort)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	return nil
}

// Rewake re-points every sleeping preview at the API's current port. The
// API service calls it when it starts, since its port changes each time.
func (e *Env) Rewake(ctx context.Context) []string {
	st, err := e.store().Load()
	if err != nil {
		return []string{err.Error()}
	}
	var warn []string
	for _, p := range st.Sorted("") {
		if p.Status == Sleeping {
			if msg := e.relink(ctx, p); msg != "" {
				warn = append(warn, p.ID+":"+msg)
			}
		}
	}
	return warn
}

// WakeTarget says which sleeping preview a request on host would reach:
// a route rule's target when one matches the request (alm's order: the
// longest path, then a header, then a cookie), else the preview owning the
// hostname or, for the fixed address, the current preview. header and cookie
// read the request. It returns "" when the hostname leads to no preview.
func WakeTarget(st *state.State, host, path string, header, cookie func(string) string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	type cand struct {
		target string
		path   int
		header bool
		cookie bool
	}
	var best *cand
	projects := make([]string, 0, len(st.Projects))
	for name := range st.Projects {
		projects = append(projects, name)
	}
	sort.Strings(projects)
	for _, name := range projects {
		for _, r := range st.Projects[name].Rules {
			if r.Host != host {
				continue
			}
			if r.Path != "" && !(path == r.Path || strings.HasPrefix(path, strings.TrimSuffix(r.Path, "/")+"/")) {
				continue
			}
			if r.Header != nil && header(r.Header.Name) != r.Header.Value {
				continue
			}
			if r.Cookie != nil && cookie(r.Cookie.Name) != r.Cookie.Value {
				continue
			}
			c := cand{r.Target, len(r.Path), r.Header != nil, r.Cookie != nil}
			if best == nil || c.path > best.path || c.path == best.path && (c.header && !best.header || c.header == best.header && c.cookie && !best.cookie) {
				best = &c
			}
		}
	}
	if best != nil {
		return best.target
	}
	if owner := st.HostOwner(host); owner != "" {
		if name, ok := strings.CutSuffix(owner, " (current)"); ok {
			if pr := st.Projects[name]; pr != nil {
				return pr.Current
			}
			return ""
		}
		return owner
	}
	return ""
}
