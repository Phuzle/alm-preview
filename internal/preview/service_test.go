package preview

import (
	"errors"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

func TestServiceTarget(t *testing.T) {
	p := &state.Preview{ID: "shop/checkout", Status: "running", Shares: map[string]*state.Share{"keycloak": {Provider: "sso/main"}}}
	cs := []dock.Container{
		{Name: "pv-shop-checkout-api-1", Service: "api", State: "running"},
		{Name: "pv-shop-checkout-old-db-1", Service: "old-db", State: "exited"},
		{Name: "pv-shop-checkout-worker-1", Service: "worker", State: "running"},
		{Name: "pv-shop-checkout-worker-2", Service: "worker", State: "running"},
	}
	cases := []struct {
		service, action string
		container       string // the target, when allowed
		refused         string // part of the refusal
	}{
		{"api", "restart", "pv-shop-checkout-api-1", ""},
		{"api", "stop", "pv-shop-checkout-api-1", ""},
		{"api", "start", "", "already running"},
		{"api", "remove", "", "running: stop it first"},
		{"old-db", "remove", "pv-shop-checkout-old-db-1", ""},
		{"old-db", "start", "pv-shop-checkout-old-db-1", ""},
		{"old-db", "stop", "", "isn't running"},
		{"keycloak", "restart", "", "takes its keycloak from sso/main"},
		{"worker", "restart", "", "2 containers"},
		{"nope", "start", "", "no container for nope"},
		{"api", "explode", "", "unknown service action"},
	}
	for _, c := range cases {
		got, err := serviceTarget(p, cs, c.service, c.action)
		if c.refused == "" {
			if err != nil || got.Name != c.container {
				t.Errorf("%s %s: got %q, %v; want %q", c.action, c.service, got.Name, err, c.container)
			}
			continue
		}
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), c.refused) {
			t.Errorf("%s %s: err %v; want refused with %q", c.action, c.service, err, c.refused)
		}
	}

	p.Status = Sleeping
	if _, err := serviceTarget(p, cs, "old-db", "start"); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "asleep") {
		t.Errorf("asleep start: %v", err)
	}
	if _, err := serviceTarget(p, cs, "old-db", "remove"); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "asleep") {
		t.Errorf("asleep remove: %v", err)
	}
	p.Status = "down"
	if _, err := serviceTarget(p, nil, "api", "start"); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "no containers") {
		t.Errorf("down: %v", err)
	}
}

func TestServiceAllowedGuardsAProvider(t *testing.T) {
	sso := &state.Preview{ID: "sso/main", Status: "running", Services: map[string]state.Service{"keycloak": {ComposeService: "kc"}}}
	st := &state.State{Previews: map[string]*state.Preview{
		"sso/main":      sso,
		"shop/checkout": {ID: "shop/checkout", Status: "running", Shares: map[string]*state.Share{"auth": {Provider: "sso/main", ProviderService: "keycloak"}}},
		"shop/old":      {ID: "shop/old", Status: "down", Shares: map[string]*state.Share{"keycloak": {Provider: "sso/main", ProviderService: "keycloak"}}},
	}}
	for _, action := range []string{"stop", "remove"} {
		err := serviceAllowed(st, sso, "kc", action)
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "used by shop/checkout:") {
			t.Errorf("%s kc: %v", action, err)
		}
	}
	if err := serviceAllowed(st, sso, "kc", "restart"); err != nil {
		t.Errorf("restart kc: %v", err)
	}
	if err := serviceAllowed(st, sso, "other", "stop"); err != nil {
		t.Errorf("stop other: %v", err)
	}
}
