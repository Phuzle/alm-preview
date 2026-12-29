package preview

import (
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/tmpl"
)

func TestGuessArea(t *testing.T) {
	cases := []struct{ in, kind, name string }{
		{"postgres://shop:pw@pg.shop-main:5432/shop_checkout?sslmode=disable", "postgres", "shop_checkout"},
		{"postgresql://pg.shop-main/shop_a", "postgres", "shop_a"},
		{"mysql://root@db.billing-main:3306/billing_a", "mysql", "billing_a"},
		{"mongodb+srv://u:p@content.docs-main/docs_new_nav", "mongo", "docs_new_nav"},
		{"clickhouse://events.shop-main:9000/events_checkout", "clickhouse", "events_checkout"},
		{"redis://cache.shop-main:6379/3", "redis", "3"},
		{"redis://cache.shop-main:6379/0", "", ""}, // everyone's default
		{"redis://cache.shop-main:6379", "", ""},
		{"postgres://pg.shop-main:5432", "", ""}, // no database named
		{"http://keycloak.sso-main:8080/realms/shop", "", ""},
		{"shop_checkout", "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		kind, name, ok := guessArea(c.in)
		if kind != c.kind || name != c.name || ok != (c.kind != "") {
			t.Errorf("guessArea(%q) = %q %q %v, want %q %q", c.in, kind, name, ok, c.kind, c.name)
		}
	}
}

func TestPlanAreas(t *testing.T) {
	m := &manifest.Manifest{Name: "shop", Services: map[string]*manifest.Service{
		"pg": {ContainerPort: 5432, Data: []manifest.DataArea{
			{Kind: "postgres", Name: "shop_{{preview.key}}"},
			{Kind: "postgres", Name: "shop_{{preview.key}}"}, // twice: once
		}},
		"vault":   {ContainerPort: 8200, Data: []manifest.DataArea{{Kind: "vault", Name: "secret/{{project}}/{{preview.slug}}"}}},
		"events":  {ContainerPort: 9000},
		"content": {ContainerPort: 27017},
	}}
	shares := map[string]*state.Share{
		"pg":      {Provider: "shop/main", ProviderService: "pg"},
		"vault":   {Provider: "sso/main", ProviderService: "vault"},
		"events":  {Provider: "shop/main", ProviderService: "events"},
		"content": {Provider: "docs-site/main", ProviderService: "content"},
	}
	env := map[string]map[string]string{
		// pg's data: wins over its URL.
		"pg":      {"DATABASE_URL": "postgres://pg.shop-main:5432/something_else"},
		"events":  {"CH_URL": "clickhouse://events.shop-main:9000/events_search_v2", "CH_USER": "default"},
		"content": {"MONGO_HOST": "content.docs-main"},
	}
	got, err := planAreas(m, tmpl.New("shop", "search-v2", nil), shares, env)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, a := range got {
		lines = append(lines, AreaID(a)+" "+map[bool]string{true: "guessed", false: "named"}[a.Guessed])
	}
	want := "clickhouse:shop/main:events:events_search_v2 guessed\n" +
		"postgres:shop/main:pg:shop_search_v2 named\n" +
		"vault:sso/main:vault:secret/shop/search-v2 named"
	if s := strings.Join(lines, "\n"); s != want {
		t.Errorf("areas:\n%s\nwant:\n%s", s, want)
	}

	m.Services["pg"].Data = []manifest.DataArea{{Kind: "postgres", Name: "shop_{{preview.nope}}"}}
	if _, err := planAreas(m, tmpl.New("shop", "a", nil), shares, env); err == nil || !strings.Contains(err.Error(), "services.pg.data[0].name") {
		t.Errorf("unknown template: %v", err)
	}
}

func TestUnionAreas(t *testing.T) {
	t0, t1 := time.Unix(100, 0), time.Unix(200, 0)
	a := state.Area{Kind: "postgres", Name: "shop_a", Provider: "shop/main", Service: "pg", Guessed: true, Since: t0}
	named := a
	named.Guessed, named.Since = false, time.Time{}
	b := state.Area{Kind: "vault", Name: "secret/shop/a", Provider: "sso/main", Service: "vault"}
	got := unionAreas([]state.Area{a}, []state.Area{named, b}, t1)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	if got[0].Guessed || !got[0].Since.Equal(t0) {
		t.Errorf("a named area keeps its date and stops being a guess: %+v", got[0])
	}
	if !got[1].Since.Equal(t1) {
		t.Errorf("a new area is dated now: %+v", got[1])
	}
	// What an up no longer finds stays: its data does.
	if got := unionAreas([]state.Area{a}, nil, t1); len(got) != 1 {
		t.Errorf("forgot %+v", got)
	}
}
