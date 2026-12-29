package preview

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

func storesState() *state.State {
	st := &state.State{Previews: map[string]*state.Preview{}, Projects: map[string]*state.Project{}}
	st.Previews["shop/main"] = &state.Preview{ID: "shop/main", ComposeProject: "pv-shop-main", Status: "up",
		Volumes: []string{"pv-shop-main_pg"}}
	st.Previews["shop/checkout"] = &state.Preview{ID: "shop/checkout", ComposeProject: "pv-shop-checkout", Status: "up",
		Volumes: []string{"pv-shop-checkout_data", "pv-shop-checkout_gone"},
		Areas: []state.Area{
			{Kind: "postgres", Name: "shop_checkout", Provider: "shop/main", Service: "pg", Since: time.Unix(100, 0)},
			{Kind: "vault", Name: "secret/shop/checkout", Provider: "sso/main", Service: "vault"},
		}}
	st.Previews["docs-site/old"] = &state.Preview{ID: "docs-site/old", ComposeProject: "pv-docs-site-old", Status: "down",
		Volumes: []string{"pv-docs-site-old_data"}}
	return st
}

func TestBuildStores(t *testing.T) {
	vols := []dock.VolumeInfo{
		{Name: "pv-shop-main_pg", Size: "120MB", Project: "pv-shop-main", Key: "pg"},
		{Name: "pv-shop-checkout_data", Size: "0B", Project: "pv-shop-checkout", Key: "data"},
		{Name: "pv-shop-checkout_cache", Size: "1kB", Project: "pv-shop-checkout", Key: "cache"}, // made after its up
		{Name: "pv-docs-site-old_data", Size: "2.04GB", Project: "pv-docs-site-old", Key: "data"},
		{Name: "pv-shop-old-cart_db", Size: "1.4GB", Project: "pv-shop-old-cart", Key: "db"}, // its preview is gone
		{Name: "mail_data", Size: "9GB", Project: "mail"},                                    // not a preview's
		{Name: "3b9b03bafd57", Size: "N/A"},
	}
	purge := func(p *state.Preview) string {
		if p.ID == "shop/checkout" {
			return "./scripts/drop-db.sh"
		}
		return ""
	}
	at := time.Unix(500, 0)
	l := buildStores(storesState(), vols, at, purge)
	var lines []string
	for _, s := range l.Stores {
		size := "-"
		if s.Size != nil {
			size = strconv.FormatInt(*s.Size, 10)
		}
		line := s.ID + " owner=" + s.Owner + " " + s.Removal + " " + size
		if s.OwnerDown {
			line += " down"
		}
		if s.OwnerGone != "" {
			line += " gone=" + s.OwnerGone
		}
		if s.ProviderGone {
			line += " provider-gone"
		}
		if s.Purge != "" {
			line += " purge=" + s.Purge
		}
		lines = append(lines, line)
	}
	want := []string{
		"volume:pv-shop-old-cart_db owner= none 1400000000 gone=pv-shop-old-cart",
		"volume:pv-docs-site-old_data owner=docs-site/old deleted 2040000000 down",
		"volume:pv-shop-checkout_cache owner=shop/checkout deleted 1000",
		"volume:pv-shop-checkout_data owner=shop/checkout deleted 0",
		"vault:sso/main:vault:secret/shop/checkout owner=shop/checkout on_purge - provider-gone purge=./scripts/drop-db.sh",
		"postgres:shop/main:pg:shop_checkout owner=shop/checkout on_purge - purge=./scripts/drop-db.sh",
		"volume:pv-shop-main_pg owner=shop/main deleted 120000000",
	}
	if got := strings.Join(lines, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("stores:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
	if !l.SizedAt.Equal(at) {
		t.Errorf("sized_at %v", l.SizedAt)
	}
}

// Before Docker has answered, the volumes in state show without sizes
// (even one Docker may no longer have), and nothing is nobody's yet.
func TestBuildStoresBeforeDocker(t *testing.T) {
	l := buildStores(storesState(), nil, time.Time{}, func(*state.Preview) string { return "" })
	n := 0
	for _, s := range l.Stores {
		if s.Kind == "volume" {
			n++
			if s.Size != nil || s.Owner == "" {
				t.Errorf("%+v", s)
			}
		} else if s.Removal != "kept" {
			t.Errorf("an area with no on_purge: %+v", s)
		}
	}
	if n != 4 || !l.SizedAt.IsZero() {
		t.Errorf("%d volumes, sized_at %v", n, l.SizedAt)
	}
}
