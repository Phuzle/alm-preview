package naming

import (
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"checkout":            "checkout",
		"Feat/Checkout_Flow":  "feat-checkout-flow",
		"--weird..name--":     "weird-name",
		"":                    "preview",
		"___":                 "preview",
		"m1-d9afa2":           "m1-d9afa2",
		"ünïcode branch name": "n-code-branch-name",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlugifyLong(t *testing.T) {
	a := Slugify("a-very-long-worktree-folder-name-number-one")
	b := Slugify("a-very-long-worktree-folder-name-number-two")
	if len(a) > MaxSlug || len(b) > MaxSlug {
		t.Fatalf("too long: %q %q", a, b)
	}
	if a == b {
		t.Fatalf("long names collided: %q", a)
	}
	if !ValidLabel(a) || strings.HasSuffix(a, "-") {
		t.Fatalf("not a label: %q", a)
	}
}

func TestHosts(t *testing.T) {
	if got := Host("shop", "checkout", "web", true); got != "checkout.shop.localhost" {
		t.Errorf("public host = %q", got)
	}
	if got := Host("shop", "checkout", "api", false); got != "api.checkout.shop.localhost" {
		t.Errorf("service host = %q", got)
	}
	if got := CurrentHost("shop"); got != "shop.localhost" {
		t.Errorf("current = %q", got)
	}
	if got := ComposeProject("shop", "checkout"); got != "pv-shop-checkout" {
		t.Errorf("compose project = %q", got)
	}
	if got := URL("shop.localhost"); got != "https://shop.localhost" {
		t.Errorf("url = %q", got)
	}
}

func TestIDs(t *testing.T) {
	p, s, ok := SplitID("shop/checkout")
	if !ok || p != "shop" || s != "checkout" {
		t.Errorf("SplitID = %q %q %v", p, s, ok)
	}
	for _, bad := range []string{"shop", "/x", "x/", ""} {
		if _, _, ok := SplitID(bad); ok {
			t.Errorf("SplitID(%q) ok", bad)
		}
	}
	if err := CheckSlug("Bad_Name"); err == nil {
		t.Error("CheckSlug accepted Bad_Name")
	}
	if err := CheckSlug("good-name"); err != nil {
		t.Error(err)
	}
}

func TestGroupsAndAlias(t *testing.T) {
	if Group("shop", "checkout") != "pv-shop-checkout" || ProjectGroup("shop") != "pv-shop-current" {
		t.Error("group names")
	}
	if Alias("sso", "main", "keycloak") != "keycloak.sso-main" {
		t.Error("alias")
	}
	if CheckSlug("current") == nil {
		t.Error("the reserved slug was accepted")
	}
}
