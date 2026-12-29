package state

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestAddHookRunKeepsTheLast(t *testing.T) {
	p := &Preview{ID: "shop/a"}
	for i := range MaxHookRuns + 5 {
		p.AddHookRun(HookRun{ID: strconv.Itoa(i), Hook: "on_attach"})
	}
	if len(p.HookRuns) != MaxHookRuns {
		t.Fatalf("kept %d runs, want %d", len(p.HookRuns), MaxHookRuns)
	}
	if p.HookRuns[0].ID != "5" || p.HookRuns[MaxHookRuns-1].ID != strconv.Itoa(MaxHookRuns+4) {
		t.Errorf("kept %s..%s, want the newest", p.HookRuns[0].ID, p.HookRuns[MaxHookRuns-1].ID)
	}
}

func TestHookRunsRoundTripAndOldStateLoads(t *testing.T) {
	s := Store{Home: t.TempDir()}
	// A state file from before hook runs were kept.
	old := `{"previews":{"shop/a":{"id":"shop/a","project":"shop","slug":"a","services":{},"links":[],"status":"up","initialized":"2026-12-01T10:00:00Z"}}}`
	if err := os.MkdirAll(filepath.Dir(s.path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := s.Load()
	if err != nil {
		t.Fatalf("old state: %v", err)
	}
	p := st.Previews["shop/a"]
	if p == nil || p.HookRuns != nil || p.Initialized.IsZero() {
		t.Fatalf("old state read as %+v", p)
	}
	started := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	err = s.Update(func(st *State) error {
		st.Previews["shop/a"].AddHookRun(HookRun{ID: "1", Hook: "on_attach", For: "shop/b", Service: "keycloak", Started: started, Millis: 1200, Exit: 1, Error: "exit status 1", Output: "a\nb"})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err = s.Load()
	if err != nil {
		t.Fatal(err)
	}
	got := st.Previews["shop/a"].HookRuns
	if len(got) != 1 || got[0].For != "shop/b" || got[0].Exit != 1 || !got[0].Started.Equal(started) || got[0].Output != "a\nb" {
		t.Errorf("runs after a round trip: %+v", got)
	}
}
