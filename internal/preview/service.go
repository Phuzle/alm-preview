package preview

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

// Service actions.
const (
	ServiceStart   = "start"
	ServiceStop    = "stop"
	ServiceRestart = "restart"
	// ServiceRemove removes the service's stopped container, never its
	// volumes: a database whose job moved to a shared one, say.
	ServiceRemove = "remove"
)

// ServiceAction starts, stops, restarts or removes one service's container
// of the preview key. service is the compose service's name, as the
// Services tab lists it (its own services and its network-only ones).
func (e *Env) ServiceAction(ctx context.Context, key, service, action string) (string, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	if err := serviceAllowed(st, p, service, action); err != nil {
		return "", err
	}
	cs, err := dock.Containers(ctx, p.ComposeProject)
	if err != nil {
		return "", err
	}
	c, err := serviceTarget(p, cs, service, action)
	if err != nil {
		return "", err
	}
	if action == ServiceStart || action == ServiceRestart {
		if err := e.trustedByHash(p); err != nil {
			return "", err
		}
	}
	what := p.ID + "'s " + service
	switch action {
	case ServiceRemove:
		if err := dock.RemoveContainer(ctx, c.Name); err != nil {
			return "", err
		}
		return fmt.Sprintf("%s removed (container %s; its volumes stay)", what, c.Name), nil
	default:
		if err := dock.ContainerDo(ctx, action, c.Name); err != nil {
			return "", err
		}
		return what + " " + map[string]string{ServiceStart: "started", ServiceStop: "stopped", ServiceRestart: "restarted"}[action], nil
	}
}

// serviceAllowed says why action can't run on service before Docker is
// asked: an unknown action, a service taken from another preview, a preview
// that is down or asleep, or one whose service other previews use.
func serviceAllowed(st *state.State, p *state.Preview, service, action string) error {
	switch action {
	case ServiceStart, ServiceStop, ServiceRestart, ServiceRemove:
	default:
		return fmt.Errorf("%w: unknown service action %q", ErrRefused, action)
	}
	if sh := p.Shares[service]; sh != nil {
		return fmt.Errorf("%w: %s takes its %s from %s: act on it there", ErrRefused, p.ID, service, sh.Provider)
	}
	switch p.Status {
	case "down":
		return fmt.Errorf("%w: %s has no containers", ErrRefused, p.ID)
	case Sleeping:
		return fmt.Errorf("%w: %s is asleep: wake it first", ErrRefused, p.ID)
	}
	if action == ServiceStop || action == ServiceRemove {
		if users := usersOf(st, p, service); len(users) > 0 {
			return fmt.Errorf("%w: %s's %s is used by %s: they would lose it", ErrRefused, p.ID, service, strings.Join(users, ", "))
		}
	}
	return nil
}

// usersOf lists the previews (not down) that take compose service service
// from p.
func usersOf(st *state.State, p *state.Preview, service string) []string {
	if st == nil {
		return nil
	}
	var out []string
	for _, a := range st.Consumers(p.ID) {
		name := a.ProviderService
		if name == "" {
			name = a.Service
		}
		compose := name
		if s, ok := p.Services[name]; ok && s.ComposeService != "" {
			compose = s.ComposeService
		}
		if compose != service {
			continue
		}
		if q := st.Previews[a.Consumer]; q != nil && q.Status != "down" && !slices.Contains(out, a.Consumer) {
			out = append(out, a.Consumer)
		}
	}
	return out
}

// serviceTarget is the container action acts on, or why it can't.
func serviceTarget(p *state.Preview, cs []dock.Container, service, action string) (dock.Container, error) {
	if err := serviceAllowed(nil, p, service, action); err != nil {
		return dock.Container{}, err
	}
	var found []dock.Container
	for _, c := range cs {
		if c.Service == service {
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return dock.Container{}, fmt.Errorf("%w: %s has no container for %s", ErrRefused, p.ID, service)
	}
	if len(found) > 1 {
		return dock.Container{}, fmt.Errorf("%w: %s has %d containers for %s; use docker compose", ErrRefused, p.ID, len(found), service)
	}
	c := found[0]
	running := c.State == "running" || c.State == "restarting"
	switch {
	case action == ServiceStart && running:
		return c, fmt.Errorf("%w: %s's %s is already running", ErrRefused, p.ID, service)
	case action == ServiceStop && !running:
		return c, fmt.Errorf("%w: %s's %s isn't running", ErrRefused, p.ID, service)
	case action == ServiceRemove && running:
		return c, fmt.Errorf("%w: %s's %s is running: stop it first", ErrRefused, p.ID, service)
	}
	return c, nil
}
