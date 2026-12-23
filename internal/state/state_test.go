package state

import (
	"strings"
	"testing"
)

func TestStateRoundTrip(t *testing.T) {
	s := Store{Home: t.TempDir()}
	err := s.Update(func(st *State) error {
		p := &Preview{ID: "shop/a", Project: "shop", Slug: "a", Services: map[string]Service{
			"web": {Host: "a.shop.localhost", Public: true}, "api": {Host: "api.a.shop.localhost"},
		}}
		p.AddLink("a.shop.localhost")
		p.AddLink("a.shop.localhost")
		st.Previews[p.ID] = p
		st.Previews["other/b"] = &Preview{ID: "other/b", Project: "other"}
		st.Proj("shop").Current = "shop/a"
		st.Proj("shop").CurrentLink = "shop.localhost"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.Get("shop/a")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Links) != 1 {
		t.Errorf("links = %v", p.Links)
	}
	if p.PublicService() != "web" || strings.Join(p.ServiceNames(), ",") != "api,web" {
		t.Errorf("services: %q %v", p.PublicService(), p.ServiceNames())
	}
	if got := st.Sorted("shop"); len(got) != 1 || got[0].ID != "shop/a" {
		t.Errorf("Sorted(shop) = %v", got)
	}
	if len(st.Sorted("")) != 2 {
		t.Error("Sorted all")
	}
	if st.HostOwner("a.shop.localhost") != "shop/a" || st.HostOwner("shop.localhost") != "shop (current)" || st.HostOwner("x.localhost") != "" {
		t.Error("HostOwner")
	}
	if _, err := st.Get("shop/zzz"); err == nil {
		t.Error("Get unknown")
	}
}

func TestTokens(t *testing.T) {
	s := Store{Home: t.TempDir()}
	tok, err := s.IssueToken("down:shop/a", "d1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UseToken(tok, "gc", "d1"); err == nil {
		t.Error("token for another action accepted")
	}
	// A wrong action spends the token too.
	if err := s.UseToken(tok, "down:shop/a", "d1"); err == nil {
		t.Error("spent token accepted")
	}
	tok, _ = s.IssueToken("down:shop/a", "d1")
	if err := s.UseToken(tok, "down:shop/a", "d2"); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("changed plan: %v", err)
	}
	tok, _ = s.IssueToken("down:shop/a", "d1")
	if err := s.UseToken(tok, "down:shop/a", "d1"); err != nil {
		t.Errorf("good token: %v", err)
	}
	if err := s.UseToken(tok, "down:shop/a", "d1"); err == nil {
		t.Error("token reused")
	}
}
