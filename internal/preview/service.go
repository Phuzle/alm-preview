package preview

import (
	"context"
	"fmt"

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
	p, _, err := e.Lookup(key)
	if err != nil {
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

// serviceTarget is the container action acts on, or why it can't.
func serviceTarget(p *state.Preview, cs []dock.Container, service, action string) (dock.Container, error) {
	switch action {
	case ServiceStart, ServiceStop, ServiceRestart, ServiceRemove:
	default:
		return dock.Container{}, fmt.Errorf("%w: unknown service action %q", ErrRefused, action)
	}
	if sh := p.Shares[service]; sh != nil {
		return dock.Container{}, fmt.Errorf("%w: %s takes its %s from %s: act on it there", ErrRefused, p.ID, service, sh.Provider)
	}
	switch p.Status {
	case "down":
		return dock.Container{}, fmt.Errorf("%w: %s has no containers", ErrRefused, p.ID)
	case Sleeping:
		if action != ServiceRemove {
			return dock.Container{}, fmt.Errorf("%w: %s is asleep: wake it first", ErrRefused, p.ID)
		}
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
