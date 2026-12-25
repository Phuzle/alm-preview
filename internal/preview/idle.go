package preview

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/store"
)

// Previews idle for a while are put to sleep by the API service. It's off
// unless configured, globally or per project, in ALM_PLUGIN_HOME/config.json
// (`pv autosleep`). Idle is judged from when each hostname last got a
// request through alm's proxy (alm 0.13.0); a preview whose times are
// unknown is never idle.

// Activity says when hostnames last got a request through alm's proxy.
//
// ProxyActivity reads alm's per-link times (R7, alm 0.13.0): per hostname,
// the latest across its link and rules of: now while a connection is open,
// otherwise the later of the last request and when counting began for the
// current target. So a never-opened preview can still go idle, an open
// WebSocket keeps it busy, and relinking a hostname starts it afresh.
// Nothing here health-checks through a hostname, which would count as use:
// waking checks containers and their published ports.
type Activity interface {
	// LastRequest maps hostnames to their last request. A hostname left out
	// is unknown, and unknown is never idle.
	LastRequest(ctx context.Context) (map[string]time.Time, error)
	// Name says where the times come from, for messages.
	Name() string
}

// NoActivity knows nothing, so nothing is ever idle.
type NoActivity struct{}

func (NoActivity) LastRequest(context.Context) (map[string]time.Time, error) { return nil, nil }
func (NoActivity) Name() string                                              { return "none" }

// ProxyActivity reads last-use times from `alm proxy ls --json`.
type ProxyActivity struct{}

func (ProxyActivity) LastRequest(ctx context.Context) (map[string]time.Time, error) {
	return alm.LastUsed(ctx, time.Now())
}
func (ProxyActivity) Name() string { return "alm proxy (per-link last use)" }

// DefaultActivity is where the CLI and the API service read last-request
// times from.
func DefaultActivity() Activity { return ProxyActivity{} }

// Config is ALM_PLUGIN_HOME/config.json.
type Config struct {
	// SleepAfter is how long a preview may go without a request before it
	// sleeps, as a Go duration ("4h"); "" or "off" means never.
	SleepAfter string                    `json:"sleep_after,omitempty"`
	Projects   map[string]*ProjectConfig `json:"projects,omitempty"`
}

// ProjectConfig overrides Config for one project.
type ProjectConfig struct {
	SleepAfter string `json:"sleep_after,omitempty"` // "off" turns it off for this project
}

func configPath(home string) string { return filepath.Join(home, "config.json") }

// LoadConfig reads config.json (empty when missing).
func (e *Env) LoadConfig() (*Config, error) {
	var c Config
	if err := store.Read(configPath(e.Home), &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// ParseAfter reads a sleep_after value: 0 means off.
func ParseAfter(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "off" || s == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("sleep_after %q: give a duration like 30m or 4h, or off", s)
	}
	if d < time.Minute {
		return 0, fmt.Errorf("sleep_after %q: a minute at least", s)
	}
	return d, nil
}

// SleepAfter is the idle time after which project's previews sleep; 0 is off.
func (c *Config) SleepAfterFor(project string) time.Duration {
	v := c.SleepAfter
	if pc := c.Projects[project]; pc != nil && pc.SleepAfter != "" {
		v = pc.SleepAfter
	}
	d, _ := ParseAfter(v)
	return d
}

// SetSleepAfter sets sleep_after globally (project "") or for one project.
// value "default" removes a project's own setting.
func (e *Env) SetSleepAfter(project, value string) error {
	if value != "default" {
		if _, err := ParseAfter(value); err != nil {
			return err
		}
	} else if project == "" {
		return errors.New("default only applies to a project (--project P)")
	}
	var c Config
	return store.Update(configPath(e.Home), &c, func() error {
		if project == "" {
			c.SleepAfter = value
			return nil
		}
		if c.Projects == nil {
			c.Projects = map[string]*ProjectConfig{}
		}
		if value == "default" {
			delete(c.Projects, project)
		} else {
			c.Projects[project] = &ProjectConfig{SleepAfter: value}
		}
		if len(c.Projects) == 0 {
			c.Projects = nil
		}
		return nil
	})
}

// IdleRow is one preview's idle check.
type IdleRow struct {
	ID         string    `json:"id"`
	Status     string    `json:"status"`
	SleepAfter string    `json:"sleep_after"`           // "off" or a duration
	LastSeen   time.Time `json:"last_request,omitzero"` // the latest known request on its hostnames
	Since      time.Time `json:"idle_since,omitzero"`   // the later of that and its last start
	Verdict    string    `json:"verdict"`               // off, not up, unknown, busy, idle, kept awake, slept, failed
	Detail     string    `json:"detail,omitempty"`
}

// hostsOf are the hostnames whose traffic counts as p's: its own, the
// project's fixed address while p is current, and those of rules leading to
// it (their hostname's traffic may be someone else's, which only makes p
// look busier).
func hostsOf(st *state.State, p *state.Preview) []string {
	var hs []string
	for _, n := range p.ServiceNames() {
		if _, shared := p.Shares[n]; !shared {
			hs = append(hs, p.Services[n].Host)
		}
	}
	if pr := st.Projects[p.Project]; pr != nil {
		if pr.Current == p.ID && pr.CurrentLink != "" {
			hs = append(hs, pr.CurrentLink)
		}
		for _, r := range pr.Rules {
			if r.Target == p.ID && !contains(hs, r.Host) {
				hs = append(hs, r.Host)
			}
		}
	}
	return hs
}

// IdleCheck judges every preview without changing anything.
func IdleCheck(st *state.State, cfg *Config, seen map[string]time.Time, now time.Time) []IdleRow {
	var out []IdleRow
	for _, p := range st.Sorted("") {
		r := IdleRow{ID: p.ID, Status: p.Status, SleepAfter: "off"}
		after := cfg.SleepAfterFor(p.Project)
		if after > 0 {
			r.SleepAfter = after.String()
		}
		switch {
		case after == 0:
			r.Verdict = "off"
		case p.Status != "up":
			r.Verdict = "not up"
		default:
			for _, h := range hostsOf(st, p) {
				if t, ok := seen[h]; ok && t.After(r.LastSeen) {
					r.LastSeen = t
				}
			}
			if r.LastSeen.IsZero() {
				r.Verdict, r.Detail = "unknown", "no last-request time for its hostnames"
				break
			}
			r.Since = r.LastSeen
			for _, t := range []time.Time{p.Updated, p.Woken} {
				if t.After(r.Since) {
					r.Since = t
				}
			}
			idle := now.Sub(r.Since)
			if idle < after {
				r.Verdict, r.Detail = "busy", fmt.Sprintf("idle %s of %s", idle.Truncate(time.Minute), after)
			} else if why := whyAwake(st, p); why != "" {
				r.Verdict, r.Detail = "kept awake", why
			} else {
				r.Verdict, r.Detail = "idle", fmt.Sprintf("idle %s", idle.Truncate(time.Minute))
			}
		}
		out = append(out, r)
	}
	return out
}

// SleepIdle puts every idle preview to sleep (the API service's loop). It
// returns every preview's check, with slept or failed for those it acted on.
func (e *Env) SleepIdle(ctx context.Context, act Activity, now time.Time) ([]IdleRow, error) {
	cfg, err := e.LoadConfig()
	if err != nil {
		return nil, err
	}
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	rows := IdleCheck(st, cfg, nil, now)
	configured := false
	for _, r := range rows {
		if r.Verdict != "off" && r.Verdict != "not up" {
			configured = true
		}
	}
	if !configured {
		return rows, nil // nothing configured: don't ask alm
	}
	seen, err := act.LastRequest(ctx)
	if err != nil {
		return nil, err
	}
	rows = IdleCheck(st, cfg, seen, now)
	for i, r := range rows {
		if r.Verdict != "idle" {
			continue
		}
		p := st.Previews[r.ID]
		msg, err := e.sleep(ctx, st, p, "idle "+now.Sub(r.Since).Truncate(time.Minute).String())
		if err != nil {
			rows[i].Verdict, rows[i].Detail = "failed", err.Error()
			continue
		}
		rows[i].Verdict, rows[i].Detail = "slept", msg
	}
	return rows, nil
}

// AutosleepStatus is `pv autosleep` with no value: the settings and each
// preview's check (with times from act).
func (e *Env) AutosleepStatus(ctx context.Context, act Activity) (*Config, []IdleRow, error) {
	cfg, err := e.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	st, err := e.store().Load()
	if err != nil {
		return nil, nil, err
	}
	seen, err := act.LastRequest(ctx)
	if err != nil {
		return cfg, nil, err
	}
	rows := IdleCheck(st, cfg, seen, time.Now())
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	return cfg, rows, nil
}
