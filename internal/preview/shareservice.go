package preview

import (
	"context"
	"fmt"
	"strings"

	"github.com/phuzle/alm-preview/internal/state"
)

// ShareService makes the preview key use provider's providerService in
// place of its own service (T-23): `alm pv up --share
// SERVICE=PROVIDER.PROVIDER_SERVICE` in the preview's folder. Compose
// recreates what changes, and the provider's on_attach runs.
func (e *Env) ShareService(ctx context.Context, key, service, provider, providerService string) (string, error) {
	if providerService == "" {
		providerService = service
	}
	p, st, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	if err := shareCheck(st, p, service, provider, providerService); err != nil {
		return "", err
	}
	res, err := e.Up(ctx, p.Dir, UpOptions{Name: p.Slug, NoBuild: true,
		Share: []ShareFlag{{Service: service, Provider: provider, ProviderService: providerService}}})
	if err != nil {
		return "", err
	}
	return withWarnings(fmt.Sprintf("%s now uses %s's %s", p.ID, provider, providerService), res.Warnings), nil
}

// UnshareService makes the preview key run its own service again: `alm pv
// up --unshare SERVICE`. The provider's on_detach runs.
func (e *Env) UnshareService(ctx context.Context, key, service string) (string, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	if p.Shares[service] == nil {
		return "", fmt.Errorf("%w: %s doesn't use a shared %s", ErrRefused, p.ID, service)
	}
	res, err := e.Up(ctx, p.Dir, UpOptions{Name: p.Slug, NoBuild: true, Unshare: []string{service}})
	if err != nil {
		return "", err
	}
	return withWarnings(fmt.Sprintf("%s runs its own %s again", p.ID, service), res.Warnings), nil
}

// shareCheck refuses, before anything runs, what planShares would.
func shareCheck(st *state.State, p *state.Preview, service, provider, providerService string) error {
	if provider == p.ID {
		return fmt.Errorf("%w: a preview can't use its own service", ErrRefused)
	}
	if _, ok := p.Services[service]; !ok {
		return fmt.Errorf("%w: %s isn't one of %s's manifest services; only those can be shared", ErrRefused, service, p.ID)
	}
	if sh := p.Shares[service]; sh != nil && sh.Provider == provider && sh.ProviderService == providerService {
		return fmt.Errorf("%w: %s already uses %s's %s", ErrRefused, p.ID, provider, providerService)
	}
	q := st.Previews[provider]
	if q == nil {
		return fmt.Errorf("%w: no preview %s", ErrRefused, provider)
	}
	ps, ok := q.Services[providerService]
	switch {
	case !ok:
		return fmt.Errorf("%w: %s has no service %s", ErrRefused, provider, providerService)
	case !ps.Shareable:
		return fmt.Errorf("%w: %s's %s isn't shareable (`shareable: true` in its manifest)", ErrRefused, provider, providerService)
	case q.Status == "down" || q.Joined[ps.ComposeService] == "":
		return fmt.Errorf("%w: %s isn't up on the shared network: bring it up first", ErrRefused, provider)
	}
	return nil
}

func withWarnings(msg string, warnings []string) string {
	if len(warnings) == 0 {
		return msg
	}
	return msg + "\n" + strings.Join(warnings, "\n")
}
