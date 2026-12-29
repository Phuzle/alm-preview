package preview

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
)

// The web app's Shared services page (PLAN.md section 15, W1c): every
// shareable service, its state, who uses it and what breaks if it sleeps
// or stops. Built on M2's shares and M4's sleep rules.

// NotKnown is the state word when Docker doesn't answer.
const NotKnown = "not known"

// SharedUser is one preview using a shared service.
type SharedUser struct {
	ID        string `json:"id"`         // the consumer preview
	Service   string `json:"service"`    // its service the shared one replaces
	State     string `json:"state"`      // the consumer's state word
	Stub      string `json:"stub"`       // forwarder or inert
	HookError string `json:"hook_error"` // the last on_attach failure
	// Attached: when it started using the service (its on_attach ran then,
	// when the provider has one).
	Attached time.Time `json:"attached,omitzero"`
	// HookRun is the ID of the provider's last on_attach run for it, among
	// the provider's hook_runs ("" when none is kept).
	HookRun string `json:"hook_run,omitempty"`
}

// SharedService is one shareable service of a provider preview.
type SharedService struct {
	Provider      string       `json:"provider"`       // the providing preview
	Service       string       `json:"service"`        // its service
	URL           string       `json:"url"`            // its address; "" when it doesn't speak HTTP
	Alias         string       `json:"alias"`          // its name on the shared network
	Port          int          `json:"port"`           // its container port, there
	State         string       `json:"state"`          // the service's container: running, running, healthy… or "not known"
	ProviderState string       `json:"provider_state"` // the provider preview's state word
	Asleep        bool         `json:"asleep"`
	Users         []SharedUser `json:"users"`
	Wired         []string     `json:"wired"` // previews wired to the provider
	// Breaks says what stops working while it sleeps or stops, one line per
	// preview affected.
	Breaks []string `json:"breaks"`
	// SleepRefused is why it can't sleep (M4: nothing would wake it), or "".
	SleepRefused string `json:"sleep_refused"`
}

// SharedServices lists every shareable service.
func (e *Env) SharedServices(ctx context.Context) ([]SharedService, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	out := []SharedService{}
	for _, p := range st.Sorted("") {
		names := []string{}
		for _, n := range p.ServiceNames() {
			// A service it takes from another preview isn't one it offers.
			if _, taken := p.Shares[n]; p.Services[n].Shareable && !taken {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			continue
		}
		cs, derr := e.containersOf(ctx, p.ComposeProject)
		provState := NotKnown
		if derr == nil {
			provState = stateWord(p, cs)
		}
		wired := wiredTo(st, p.ID)
		for _, n := range names {
			s := p.Services[n]
			r := SharedService{Provider: p.ID, Service: n, URL: naming.URL(s.Host), Alias: p.Joined[s.ComposeService], Port: s.ContainerPort,
				ProviderState: provState, Asleep: p.Status == Sleeping, Users: []SharedUser{}, Wired: wired, Breaks: []string{}}
			if !s.Addressed() {
				r.URL = ""
			}
			switch {
			case derr != nil:
				r.State = NotKnown
			case p.Status == "down":
				r.State = "down"
			default:
				if c, ok := dock.ByService(cs)[s.ComposeService]; ok {
					r.State = c.State
					if c.Health != "" && c.Health != "none" {
						r.State += ", " + c.Health
					}
				} else {
					r.State = "no container"
				}
			}
			for _, a := range st.Consumers(p.ID) {
				if a.ProviderService != n {
					continue
				}
				u := SharedUser{ID: a.Consumer, Service: a.Service, Stub: a.Stub, HookError: a.HookError, Attached: a.Attached, State: NotKnown,
					HookRun: lastAttachRun(p.HookRuns, a.Consumer, n)}
				if c := st.Previews[a.Consumer]; c != nil {
					if derr == nil {
						if ccs, err := e.containersOf(ctx, c.ComposeProject); err == nil {
							u.State = stateWord(c, ccs)
						}
					}
					if c.Status == "down" {
						u.State = "down (data kept)"
					}
				}
				r.Users = append(r.Users, u)
				if u.State != "down (data kept)" {
					r.Breaks = append(r.Breaks, breakLine(u, p.ID, n))
				}
			}
			for _, w := range wired {
				r.Breaks = append(r.Breaks, fmt.Sprintf("%s is wired to %s: its calls there fail", w, p.ID))
			}
			r.SleepRefused = whyAwake(st, p)
			out = append(out, r)
		}
	}
	return out, nil
}

func breakLine(u SharedUser, provider, svc string) string {
	if u.Stub == "inert" {
		return fmt.Sprintf("%s: calls to %s's %s fail (its %s points there directly)", u.ID, provider, svc, u.Service)
	}
	return fmt.Sprintf("%s: its %s stops answering (the forwarder to %s's %s turns unhealthy)", u.ID, u.Service, provider, svc)
}

func wiredTo(st *state.State, id string) []string {
	out := []string{}
	for _, q := range st.Sorted("") {
		if q.Status == "down" {
			continue
		}
		for _, ups := range q.Wires {
			for _, t := range ups {
				if strings.HasPrefix(t, id+".") && !contains(out, q.ID) {
					out = append(out, q.ID)
				}
			}
		}
	}
	return out
}

// RestartShared restarts one shareable service of provider, waits for it
// to be healthy and registers its consumers again (on_attach): a restarted
// provider may have lost them.
func (e *Env) RestartShared(ctx context.Context, provider, service string) (string, error) {
	p, _, err := e.Lookup(provider)
	if err != nil {
		return "", err
	}
	s, ok := p.Services[service]
	if !ok || !s.Shareable {
		return "", fmt.Errorf("%s has no shared service %q", p.ID, service)
	}
	switch p.Status {
	case "down":
		return "", fmt.Errorf("%s has no containers", p.ID)
	case Sleeping:
		return "", fmt.Errorf("%s is asleep: wake it instead", p.ID)
	}
	if err := e.trustedByHash(p); err != nil {
		return "", err
	}
	if err := dock.Compose(ctx, composeDir(p), os.Environ(), e.out(), e.out(), append(projectArgs(p), "restart", s.ComposeService)...); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("%s's %s restarted", p.ID, service)
	if err := dock.WaitHealthy(ctx, p.ComposeProject, 10*time.Minute); err != nil {
		return msg + "\n  warning: consumers not re-attached: " + err.Error(), nil
	}
	for _, w := range e.reattach(ctx, p.ID) {
		msg += "\n  warning: " + w
	}
	return msg, nil
}

// lastAttachRun is the ID of the newest on_attach run for consumer's use
// of service, or "".
func lastAttachRun(runs []state.HookRun, consumer, service string) string {
	for i := len(runs) - 1; i >= 0; i-- {
		if r := runs[i]; r.Hook == "on_attach" && r.For == consumer && r.Service == service {
			return r.ID
		}
	}
	return ""
}
