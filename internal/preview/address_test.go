package preview

import (
	"context"
	"testing"

	"github.com/phuzle/alm-preview/internal/state"
)

// A provider's database has an alm link like any service, but nothing a
// browser can open answers there: no address on the preview page, the
// Shared pages, the list or the host list's openable entries. An HTTP
// service keeps its address, and http_check makes any port HTTP.
func TestNetworkOnlyServicesHaveNoAddress(t *testing.T) {
	e, _ := setupRemove(t)
	ctx := context.Background()
	err := e.store().Update(func(st *state.State) error {
		p := st.Previews["hello/a"]
		p.Services["db"] = state.Service{ComposeService: "db", ContainerPort: 5432, Host: "db.a.hello.localhost", Shareable: true}
		p.Services["admin"] = state.Service{ComposeService: "admin", ContainerPort: 5432, Host: "admin.a.hello.localhost", HTTPCheck: true}
		p.Joined = map[string]string{"db": "db.hello-a"}
		st.Previews["shop/b"] = &state.Preview{ID: "shop/b", Project: "shop", Slug: "b", ComposeProject: "pv-shop-b", Status: "up", Dir: t.TempDir(),
			Services: map[string]state.Service{
				"db":  {ComposeService: "db", ContainerPort: 5432, Host: "db.a.hello.localhost"},
				"web": {ComposeService: "web", ContainerPort: 80, Host: "b.shop.localhost"},
			},
			Shares: map[string]*state.Share{"db": {Provider: "hello/a", ProviderService: "db", Alias: "db.hello-a", Port: 5432, Host: "db.a.hello.localhost", Stub: "forwarder"}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	byName := func(ss []ServiceStatus) map[string]ServiceStatus {
		m := map[string]ServiceStatus{}
		for _, s := range ss {
			m[s.Name] = s
		}
		return m
	}
	prov, err := e.Status(ctx, "hello/a")
	if err != nil {
		t.Fatal(err)
	}
	ps := byName(prov.Services)
	if ps["db"].URL != "" || ps["db"].Network != "db:5432" {
		t.Errorf("provider db: %+v", ps["db"])
	}
	if ps["web"].URL != "https://a.hello.localhost" || ps["web"].Network != "" {
		t.Errorf("provider web: %+v", ps["web"])
	}
	if ps["admin"].URL != "https://admin.a.hello.localhost" {
		t.Errorf("http_check on 5432 lost its address: %+v", ps["admin"])
	}

	cons, err := e.Status(ctx, "shop/b")
	if err != nil {
		t.Fatal(err)
	}
	cs := byName(cons.Services)
	if cs["db"].URL != "" || cs["db"].Network != "db.hello-a:5432" {
		t.Errorf("consumer's shared db: %+v", cs["db"])
	}

	shared, err := e.SharedServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(shared) != 1 || shared[0].URL != "" || shared[0].Alias != "db.hello-a" || shared[0].Port != 5432 {
		t.Errorf("shared: %+v", shared)
	}
	rows, err := e.ShareList(ctx, "")
	if err != nil || len(rows) != 1 || rows[0].URL != "" {
		t.Errorf("share ls: %+v %v", rows, err)
	}

	list, err := e.List(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		if _, ok := r.URLs["db"]; ok {
			t.Errorf("%s lists db's address: %v", r.ID, r.URLs)
		}
	}

	hosts, err := e.Hosts()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, h := range hosts {
		seen[h.Host] = true
		if want := h.Host == "db.a.hello.localhost"; h.NoHTTP != want {
			t.Errorf("host %s: no_http %v", h.Host, h.NoHTTP)
		}
	}
	if !seen["db.a.hello.localhost"] {
		t.Error("db's host left out: the extension still needs to know it")
	}
}
