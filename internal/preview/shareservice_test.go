package preview

import (
	"errors"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/state"
)

func TestShareCheck(t *testing.T) {
	st := &state.State{Previews: map[string]*state.Preview{}}
	st.Previews["sso/main"] = &state.Preview{ID: "sso/main", Status: "up",
		Services: map[string]state.Service{
			"keycloak": {ComposeService: "keycloak", Shareable: true},
			"mailer":   {ComposeService: "mailer"},
		},
		Joined: map[string]string{"keycloak": "keycloak.sso-main"}}
	st.Previews["sso/old"] = &state.Preview{ID: "sso/old", Status: "down",
		Services: map[string]state.Service{"keycloak": {ComposeService: "keycloak", Shareable: true}}}
	p := &state.Preview{ID: "shop/checkout", Status: "up", Shares: map[string]*state.Share{"vault": {Provider: "sso/main", ProviderService: "vault"}},
		Services: map[string]state.Service{"keycloak": {}, "auth": {}, "mailer": {}, "vault": {}}}
	st.Previews[p.ID] = p
	cases := []struct {
		service, provider, psvc string
		refused                 string
	}{
		{"keycloak", "sso/main", "keycloak", ""},
		{"auth", "sso/main", "keycloak", ""}, // another name on the consumer
		{"keycloak", "shop/checkout", "keycloak", "its own service"},
		{"worker", "sso/main", "keycloak", "isn't one of shop/checkout's manifest services"},
		{"keycloak", "sso/nope", "keycloak", "no preview sso/nope"},
		{"keycloak", "sso/main", "ldap", "has no service ldap"},
		{"mailer", "sso/main", "mailer", "isn't shareable"},
		{"keycloak", "sso/old", "keycloak", "isn't up on the shared network"},
		{"vault", "sso/main", "vault", "already uses sso/main's vault"},
	}
	for _, c := range cases {
		err := shareCheck(st, p, c.service, c.provider, c.psvc)
		if c.refused == "" {
			if err != nil {
				t.Errorf("%s from %s: %v", c.service, c.provider, err)
			}
			continue
		}
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), c.refused) {
			t.Errorf("%s from %s: %v; want refused with %q", c.service, c.provider, err, c.refused)
		}
	}
}
