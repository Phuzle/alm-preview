package preview

import (
	"reflect"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/state"
)

// usesState: shop/checkout takes six services from sso/main, docs-site/main
// takes one, and shop/old (down) takes one.
func usesState() *state.State {
	six := map[string]*state.Share{}
	for _, s := range []string{"clickhouse", "keycloak", "mongo", "postgres", "search", "vault"} {
		six[s] = &state.Share{Provider: "sso/main", ProviderService: s}
	}
	return &state.State{Previews: map[string]*state.Preview{
		"sso/main":       {ID: "sso/main", Project: "sso", Status: "running"},
		"shop/checkout":  {ID: "shop/checkout", Project: "shop", Status: "running", Shares: six},
		"docs-site/main": {ID: "docs-site/main", Project: "docs-site", Status: "running", Shares: map[string]*state.Share{"db": {Provider: "sso/main", ProviderService: "postgres"}}},
		"shop/old":       {ID: "shop/old", Project: "shop", Status: "down", Shares: map[string]*state.Share{"postgres": {Provider: "sso/main", ProviderService: "postgres"}}},
	}}
}

func TestUsedByNamesEachConsumerOnce(t *testing.T) {
	got := UsedBy(usesState().Consumers("sso/main"))
	want := []string{
		"docs-site/main (postgres)",
		"shop/checkout (clickhouse, keycloak, mongo, postgres, search, vault)",
		"shop/old (postgres)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UsedBy:\n got %q\nwant %q", got, want)
	}
}

func TestWhyAwakeNamesEachConsumerOnce(t *testing.T) {
	st := usesState()
	got := whyAwake(st, st.Previews["sso/main"])
	want := "previews use it over Docker's network, which wouldn't wake it: docs-site/main uses postgres; shop/checkout uses clickhouse, keycloak, mongo, postgres, search and vault"
	if got != want {
		t.Fatalf("whyAwake:\n got %q\nwant %q", got, want)
	}
}

func TestWhyAwakeWired(t *testing.T) {
	st := &state.State{Previews: map[string]*state.Preview{
		"sso/main":  {ID: "sso/main", Status: "running"},
		"shop/a":    {ID: "shop/a", Status: "running", Wires: map[string]map[string]string{"api": {"AUTH": "sso/main.keycloak"}, "web": {"AUTH": "sso/main.keycloak"}}},
		"shop/b":    {ID: "shop/b", Status: "running", Wires: map[string]map[string]string{"api": {"AUTH": "sso/main.keycloak"}}},
		"shop/gone": {ID: "shop/gone", Status: "down", Wires: map[string]map[string]string{"api": {"AUTH": "sso/main.keycloak"}}},
	}}
	if got, want := whyAwake(st, st.Previews["sso/main"]), "shop/a and shop/b are wired to it over Docker's network, which wouldn't wake it"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	delete(st.Previews, "shop/b")
	if got, want := whyAwake(st, st.Previews["sso/main"]), "shop/a is wired to it over Docker's network, which wouldn't wake it"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestUseWarningsOnePerRunningConsumer(t *testing.T) {
	got := useWarnings(usesState(), "sso/main")
	want := []string{
		"docs-site/main uses postgres: that stops working until sso/main is up again",
		"shop/checkout uses clickhouse, keycloak, mongo, postgres, search and vault: those stop working until sso/main is up again",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("useWarnings:\n got %q\nwant %q", got, want)
	}
}

func TestDetachItemsOnePerProvider(t *testing.T) {
	sh := usesState().Previews["shop/checkout"].Shares
	sh["cache"] = &state.Share{Provider: "shop/main", ProviderService: "redis"}
	got := detachItems(sh)
	want := []Item{
		{Kind: "hook", Name: "on_detach of shop/main for cache"},
		{Kind: "hook", Name: "on_detach of sso/main for clickhouse, keycloak, mongo, postgres, search, vault"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("detachItems:\n got %+v\nwant %+v", got, want)
	}
}

func TestHookFailedNamesTheConsumerOnce(t *testing.T) {
	st := usesState()
	var runs []state.HookRun
	for i, s := range []string{"clickhouse", "keycloak", "mongo", "postgres", "search", "vault"} {
		runs = append(runs, state.HookRun{ID: "r" + s, Hook: "on_attach", For: "shop/checkout", Service: s, Exit: 22, Error: "401 Unauthorized", Started: at(i)})
	}
	st.Previews["sso/main"].HookRuns = runs
	fs := buildFindings(st, nil, func(*state.Preview) string { return "" }, func(*state.Preview) (bool, bool) { return true, true }, nil)
	if len(fs) != 1 || len(fs[0].Previews) != 1 {
		t.Fatalf("want one finding touching one preview: %+v", fs)
	}
	if got, want := fs[0].Previews[0].Detail, "on_attach of clickhouse, keycloak, mongo, postgres, search and vault on sso/main: exit 22 (401 Unauthorized)"; got != want {
		t.Fatalf("detail:\n got %q\nwant %q", got, want)
	}

	runs[1].Exit, runs[1].Error = -1, ""
	st.Previews["sso/main"].HookRuns = runs
	fs = buildFindings(st, nil, func(*state.Preview) string { return "" }, func(*state.Preview) (bool, bool) { return true, true }, nil)
	if got, want := fs[0].Previews[0].Detail, "on_attach on sso/main: exit 22 (401 Unauthorized) for clickhouse, mongo, postgres, search and vault; didn't finish for keycloak"; got != want {
		t.Fatalf("mixed detail:\n got %q\nwant %q", got, want)
	}
}

func at(i int) time.Time { return time.Date(2026, 12, 31, 10, 0, i, 0, time.UTC) }
