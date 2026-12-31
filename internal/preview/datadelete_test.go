package preview

import (
	"errors"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/state"
)

func TestDeleteCheck(t *testing.T) {
	st := storesState() // shop/main and shop/checkout up, docs-site/old down
	st.Previews["shop/payments"] = &state.Preview{ID: "shop/payments", ComposeProject: "pv-shop-payments", Status: Sleeping, Volumes: []string{"pv-shop-payments_db"}}
	st.Previews["shop/cart"] = &state.Preview{ID: "shop/cart", ComposeProject: "pv-shop-cart", Status: "stopped", Volumes: []string{"pv-shop-cart_db"}}
	cases := []struct {
		name, project string
		users         []string
		owner         string // when allowed
		refused       string // part of the refusal
	}{
		{"pv-old-thing_data", "pv-old-thing", nil, "", ""},                      // nobody owns it
		{"pv-docs-site-old_data", "pv-docs-site-old", nil, "docs-site/old", ""}, // owner down
		{"pv-shop-cart_db", "pv-shop-cart", nil, "shop/cart", ""},               // owner stopped
		{"pv-shop-cart_new", "pv-shop-cart", nil, "shop/cart", ""},              // made after its last up
		{"pv-shop-main_pg", "pv-shop-main", nil, "", "shop/main is running"},
		{"pv-shop-payments_db", "pv-shop-payments", nil, "", "asleep"},
		{"pv-old-thing_data", "pv-old-thing", []string{"pv-old-thing-db-1 (exited)"}, "", "mounted by pv-old-thing-db-1 (exited): remove that container first"},
		{"pv-shop-cart_db", "pv-shop-cart", []string{"a (exited)", "b (exited)"}, "", "remove those containers first"},
		{"hello_hits", "hello", nil, "", "isn't a preview's volume"},
		{"loose", "", nil, "", "isn't a preview's volume"},
	}
	for _, c := range cases {
		owner, err := deleteCheck(st, c.name, c.project, c.users)
		if c.refused == "" {
			if err != nil || owner != c.owner {
				t.Errorf("%s: owner %q, %v; want %q", c.name, owner, err, c.owner)
			}
			continue
		}
		if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), c.refused) {
			t.Errorf("%s: %v; want refused with %q", c.name, err, c.refused)
		}
	}
}
