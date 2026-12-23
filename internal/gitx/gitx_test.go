package gitx

import "testing"

func TestNormalizeRemote(t *testing.T) {
	cases := map[string]string{
		"https://github.com/Acme/Shop.git":      "github.com/acme/shop",
		"https://user:tok@github.com/acme/shop": "github.com/acme/shop",
		"git@github.com:acme/shop.git":          "github.com/acme/shop",
		"ssh://git@github.com:22/acme/shop":     "github.com/acme/shop",
		"github.com:acme/shop":                  "github.com/acme/shop",
		"/srv/git/shop.git":                     "",
		"":                                      "",
	}
	for in, want := range cases {
		if got := NormalizeRemote(in); got != want {
			t.Errorf("NormalizeRemote(%q) = %q, want %q", in, got, want)
		}
	}
}
