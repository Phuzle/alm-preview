package tmpl

import (
	"strings"
	"testing"
)

func vars() Vars {
	return New("shop", "checkout", map[string]string{
		"web":      "checkout.shop.localhost",
		"keycloak": "keycloak.checkout.shop.localhost",
	})
}

func TestExpand(t *testing.T) {
	cases := map[string]string{
		"{{url.web}}":                     "https://checkout.shop.localhost",
		"{{ url.keycloak }}/realms/shop":  "https://keycloak.checkout.shop.localhost/realms/shop",
		"{{host.web}}":                    "checkout.shop.localhost",
		"{{preview.slug}}-{{preview.id}}": "checkout-shop/checkout",
		"{{preview.key}}":                 "checkout",
		"{{project}}":                     "shop",
		"no templates here":               "no templates here",
		"${SHELL_VAR} stays {{project}}":  "${SHELL_VAR} stays shop",
		"{{url.web}},{{url.keycloak}}":    "https://checkout.shop.localhost,https://keycloak.checkout.shop.localhost",
	}
	v := vars()
	for in, want := range cases {
		got, err := v.Expand(in)
		if err != nil || got != want {
			t.Errorf("Expand(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestExpandUnknown(t *testing.T) {
	_, err := vars().Expand("{{url.api}} and {{nope}}")
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"{{url.api}}", "{{nope}}", "{{url.web}}"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q doesn't mention %s", err, want)
		}
	}
}

func TestExpandAll(t *testing.T) {
	out, err := vars().ExpandAll(map[string]string{"A": "{{url.web}}", "B": "plain"})
	if err != nil || out["A"] != "https://checkout.shop.localhost" || out["B"] != "plain" {
		t.Fatalf("ExpandAll = %v, %v", out, err)
	}
	if _, err := vars().ExpandAll(map[string]string{"X": "{{bad}}"}); err == nil || !strings.Contains(err.Error(), "env X") {
		t.Fatalf("error = %v", err)
	}
}

func TestKeyHasNoDashes(t *testing.T) {
	if got, err := New("shop", "my-feat", nil).Expand("{{preview.key}}"); err != nil || got != "my_feat" {
		t.Fatalf("preview.key = %q, %v", got, err)
	}
}
