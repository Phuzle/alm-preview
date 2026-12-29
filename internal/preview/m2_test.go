package preview

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/trust"
)

// shopState is two previews of shop (checkout current, payments), and an
// sso/main provider that checkout takes keycloak from.
func shopState() *state.State {
	st := &state.State{Previews: map[string]*state.Preview{}, Projects: map[string]*state.Project{}}
	st.Previews["shop/checkout"] = &state.Preview{ID: "shop/checkout", Project: "shop", Slug: "checkout", Status: "up", Group: "pv-shop-checkout",
		Services: map[string]state.Service{
			"web":      {ComposeService: "web", ContainerPort: 8080, Container: "pv-shop-checkout-web-1", Host: "checkout.shop.localhost", Public: true},
			"api":      {ComposeService: "api", ContainerPort: 9000, Container: "pv-shop-checkout-api-1", Host: "api.checkout.shop.localhost"},
			"keycloak": {ComposeService: "keycloak", ContainerPort: 8080, Container: "pv-shop-checkout-keycloak-1", Host: "main.sso.localhost"},
		},
		Shares: map[string]*state.Share{"keycloak": {Provider: "sso/main", ProviderService: "keycloak", Alias: "keycloak.sso-main", Port: 8080, Host: "main.sso.localhost", Stub: "forwarder"}},
		Links:  []string{"checkout.shop.localhost", "api.checkout.shop.localhost"},
	}
	st.Previews["shop/payments"] = &state.Preview{ID: "shop/payments", Project: "shop", Slug: "payments", Status: "up",
		Services: map[string]state.Service{
			"web": {ComposeService: "web", ContainerPort: 8080, Container: "pv-shop-payments-web-1", Host: "payments.shop.localhost", Public: true},
			"api": {ComposeService: "api", ContainerPort: 9000, Container: "pv-shop-payments-api-1", Host: "api.payments.shop.localhost"},
		},
		Links: []string{"payments.shop.localhost", "api.payments.shop.localhost"},
	}
	st.Previews["sso/main"] = &state.Preview{ID: "sso/main", Project: "sso", Slug: "main", Status: "up", Group: "pv-sso-main",
		Services: map[string]state.Service{
			"keycloak": {ComposeService: "keycloak", ContainerPort: 8080, Container: "pv-sso-main-keycloak-1", Host: "main.sso.localhost", Public: true, Shareable: true},
		},
		Joined: map[string]string{"keycloak": "keycloak.sso-main"},
		Links:  []string{"main.sso.localhost"},
	}
	st.Projects["shop"] = &state.Project{Current: "shop/checkout", CurrentLink: "shop.localhost", Group: "pv-shop-current",
		Rules: []state.Rule{
			{ID: "r1", Host: "checkout.shop.localhost", HostOf: "shop/checkout", Header: &alm.Match{Name: "X-Preview", Value: "payments"}, Target: "shop/payments", TargetService: "web"},
			{ID: "r2", Host: "shop.localhost", HostOf: "current", Path: "/api/pay", Target: "shop/payments", TargetService: "api"},
			{ID: "r3", Host: "shop.localhost", HostOf: "current", Cookie: &alm.Match{Name: "pv", Value: "gone"}, Target: "shop/gone", TargetService: "web"},
		},
	}
	return st
}

func TestPreviewEntriesSkipShared(t *testing.T) {
	st := shopState()
	es, err := previewEntries(st.Previews["shop/checkout"], 0)
	if err != nil {
		t.Fatal(err)
	}
	var hosts []string
	for _, e := range es {
		hosts = append(hosts, e.Host+" "+e.Target)
		if !e.IsLink() || e.Source != "docker" {
			t.Errorf("not a docker link: %+v", e)
		}
	}
	want := []string{"api.checkout.shop.localhost pv-shop-checkout-api-1:9000", "checkout.shop.localhost pv-shop-checkout-web-1:8080"}
	if !slices.Equal(hosts, want) {
		t.Errorf("got %v, want %v (keycloak is the provider's link)", hosts, want)
	}
}

func TestProjectEntries(t *testing.T) {
	st := shopState()
	es, warn := ProjectEntries(st, "shop", 0)
	b, _ := json.Marshal(alm.GroupFile{Links: es})
	got := string(b)
	want := `{"links":[` +
		`{"host":"shop.localhost","source":"docker","target":"pv-shop-checkout-web-1:8080"},` +
		`{"host":"checkout.shop.localhost","header":{"name":"X-Preview","value":"payments"},"source":"docker","target":"pv-shop-payments-web-1:8080"},` +
		`{"host":"shop.localhost","path":"/api/pay","source":"docker","target":"pv-shop-payments-api-1:9000"}]}`
	if got != want {
		t.Errorf("group JSON\n got %s\nwant %s", got, want)
	}
	if len(warn) != 1 || !strings.Contains(warn[0], "r3") || !strings.Contains(warn[0], "shop/gone") {
		t.Errorf("warnings: %v", warn)
	}

	// The current preview down: no fixed address, so rules on it wait too.
	st.Previews["shop/checkout"].Status = "down"
	es, warn = ProjectEntries(st, "shop", 0)
	if len(es) != 0 || len(warn) != 3 {
		t.Errorf("with checkout down: %+v %v", es, warn)
	}
}

func TestTakeover(t *testing.T) {
	st := shopState()
	routes := map[string]alm.Route{
		"checkout.shop.localhost":     {Host: "checkout.shop.localhost"},                                // M1 link of ours
		"api.checkout.shop.localhost": {Host: "api.checkout.shop.localhost", Group: "pv-shop-checkout"}, // already grouped
		"payments.shop.localhost":     {Host: "payments.shop.localhost"},                                // M1 link of another preview
		"shop.localhost":              {Host: "shop.localhost"},
	}
	es := []alm.Entry{
		{Host: "checkout.shop.localhost"}, {Host: "api.checkout.shop.localhost"},
		{Host: "payments.shop.localhost"}, {Host: "made-by-hand.localhost"},
		{Host: "checkout.shop.localhost", Path: "/x"},
	}
	got := takeover(routes, st, es, "shop/checkout")
	if !slices.Equal(got, []string{"checkout.shop.localhost"}) {
		t.Errorf("takeover = %v", got)
	}
	// The project's fixed address, made by M1's `use`.
	if got := takeover(routes, st, []alm.Entry{{Host: "shop.localhost"}}, "shop (current)"); !slices.Equal(got, []string{"shop.localhost"}) {
		t.Errorf("current takeover = %v", got)
	}
	// Never a name state doesn't record.
	routes["other.localhost"] = alm.Route{Host: "other.localhost"}
	if got := takeover(routes, st, []alm.Entry{{Host: "other.localhost"}}, "shop/checkout"); len(got) != 0 {
		t.Errorf("took a name preview didn't create: %v", got)
	}
}

func TestClaimHost(t *testing.T) {
	st := shopState()
	routes := map[string]alm.Route{
		"checkout.shop.localhost": {Group: "pv-shop-checkout"},
		"payments.shop.localhost": {},
		"x.shop.localhost":        {Group: "someone"},
		"hand.shop.localhost":     {},
	}
	if err := claimHost(routes, st, "checkout.shop.localhost", "shop/checkout", "pv-shop-checkout"); err != nil {
		t.Error(err)
	}
	if err := claimHost(routes, st, "free.shop.localhost", "shop/checkout", "pv-shop-checkout"); err != nil {
		t.Error(err)
	}
	if err := claimHost(routes, st, "payments.shop.localhost", "shop/payments", "pv-shop-payments"); err != nil {
		t.Errorf("own M1 link: %v", err)
	}
	if err := claimHost(routes, st, "payments.shop.localhost", "shop/checkout", "pv-shop-checkout"); err == nil {
		t.Error("took another preview's link")
	}
	if err := claimHost(routes, st, "x.shop.localhost", "shop/checkout", "pv-shop-checkout"); err == nil || !strings.Contains(err.Error(), "someone") {
		t.Errorf("another group: %v", err)
	}
	if err := claimHost(routes, st, "hand.shop.localhost", "shop/checkout", "pv-shop-checkout"); err == nil {
		t.Error("took a hand-made link")
	}
}

func TestCompareEntries(t *testing.T) {
	a := alm.DockerEntry("a.localhost", "c1", 80)
	r := alm.DockerEntry("a.localhost", "c2", 80)
	r.Header = &alm.Match{Name: "X", Value: "y"}
	c := CompareEntries("g", []alm.Entry{a, r}, []alm.Entry{a})
	if len(c.Missing) != 1 || !strings.Contains(c.Missing[0], "header X: y") || len(c.Extra) != 0 {
		t.Errorf("%+v", c)
	}
	moved := alm.DockerEntry("a.localhost", "c3", 80)
	c = CompareEntries("g", []alm.Entry{a}, []alm.Entry{moved})
	if len(c.Missing) != 1 || len(c.Extra) != 1 {
		t.Errorf("a changed target is missing and extra: %+v", c)
	}
}

func TestEntriesFlattenGroup(t *testing.T) {
	// What `alm proxy ls --group pv-shop-current --json` prints for a rule on
	// another group's link: the host with only this group's rules.
	raw := `[{"host":"checkout.shop.localhost","source":"docker","target":"pv-shop-checkout-web-1:8080","group":"pv-shop-checkout",
	  "rules":[{"header":{"name":"X-Preview","value":"b"},"source":"docker","target":"pv-shop-payments-web-1:8080","group":"pv-shop-current"}]},
	 {"host":"shop.localhost","source":"docker","target":"pv-shop-checkout-web-1:8080","group":"pv-shop-current"}]`
	var rs []alm.Route
	if err := json.Unmarshal([]byte(raw), &rs); err != nil {
		t.Fatal(err)
	}
	es := alm.Entries("pv-shop-current", rs)
	if len(es) != 2 || es[0].Header == nil || es[0].Target != "pv-shop-payments-web-1:8080" || !es[1].IsLink() {
		t.Errorf("%+v", es)
	}
}

func TestParseShare(t *testing.T) {
	f, err := ParseShare("keycloak=sso/main")
	if err != nil || f.Service != "keycloak" || f.Provider != "sso/main" || f.ProviderService != "keycloak" {
		t.Errorf("%+v %v", f, err)
	}
	f, err = ParseShare("auth=sso/main.keycloak")
	if err != nil || f.Service != "auth" || f.ProviderService != "keycloak" {
		t.Errorf("%+v %v", f, err)
	}
	for _, bad := range []string{"keycloak", "keycloak=", "=sso/main", "keycloak=main"} {
		if _, err := ParseShare(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPlanShares(t *testing.T) {
	st := shopState()
	m := &manifest.Manifest{Name: "shop", Services: map[string]*manifest.Service{
		"web": {ContainerPort: 8080}, "keycloak": {ContainerPort: 8080, Stub: "inert"}, "db": {ContainerPort: 5432},
	}}
	// A new preview of shop takes keycloak from sso/main.
	got, err := planShares(st, m, "shop/new", []ShareFlag{{Service: "keycloak", Provider: "sso/main", ProviderService: "keycloak"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sh := got["keycloak"]
	if sh == nil || sh.Alias != "keycloak.sso-main" || sh.Host != "main.sso.localhost" || sh.Port != 8080 || sh.Stub != "inert" {
		t.Errorf("%+v", sh)
	}
	// Remembered from state, and --unshare drops it.
	got, err = planShares(st, m, "shop/checkout", nil, nil)
	if err != nil || got["keycloak"] == nil {
		t.Errorf("sticky share: %+v %v", got, err)
	}
	got, err = planShares(st, m, "shop/checkout", nil, []string{"keycloak"})
	if err != nil || len(got) != 0 {
		t.Errorf("unshare: %+v %v", got, err)
	}
	if _, err := planShares(st, m, "shop/checkout", nil, []string{"db"}); err == nil {
		t.Error("unshare of an unshared service accepted")
	}
	// Not shareable, unknown, down, or itself.
	cases := map[string]ShareFlag{
		"isn't shareable": {Service: "web", Provider: "shop/payments", ProviderService: "web"},
		"no preview":      {Service: "keycloak", Provider: "sso/none", ProviderService: "keycloak"},
		"has no service":  {Service: "keycloak", Provider: "sso/main", ProviderService: "kc"},
		"its own":         {Service: "keycloak", Provider: "shop/new", ProviderService: "keycloak"},
	}
	for want, f := range cases {
		if _, err := planShares(st, m, "shop/new", []ShareFlag{f}, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	st.Previews["sso/main"].Status = "down"
	if _, err := planShares(st, m, "shop/new", []ShareFlag{{Service: "keycloak", Provider: "sso/main", ProviderService: "keycloak"}}, nil); err == nil || !strings.Contains(err.Error(), "isn't up") {
		t.Errorf("provider down: %v", err)
	}
}

func TestStateConsumers(t *testing.T) {
	st := shopState()
	cs := st.Consumers("sso/main")
	if len(cs) != 1 || cs[0].Consumer != "shop/checkout" || cs[0].Service != "keycloak" {
		t.Errorf("%+v", cs)
	}
	if !st.UsesNetwork() {
		t.Error("UsesNetwork with a share and a provider")
	}
	for _, p := range st.Previews {
		p.Status = "down"
	}
	if st.UsesNetwork() {
		t.Error("UsesNetwork with everything down")
	}
}

func TestHookEnv(t *testing.T) {
	st := shopState()
	c := st.Previews["shop/checkout"]
	env := HookEnv("on_attach", st.Previews["sso/main"], c, "keycloak", c.Shares["keycloak"], "/ca.pem")
	want := []string{
		"PV_HOOK=on_attach", "PV_PROVIDER_ID=sso/main", "PV_SHARED_URL=https://main.sso.localhost",
		"PV_SHARED_ALIAS=keycloak.sso-main", "PV_CONSUMER_ID=shop/checkout", "PV_CONSUMER_URL=https://checkout.shop.localhost",
		"PV_CONSUMER_URLS=https://api.checkout.shop.localhost https://checkout.shop.localhost", "PV_ALM_CA=/ca.pem",
	}
	for _, w := range want {
		if !slices.Contains(env, w) {
			t.Errorf("missing %s in %v", w, env)
		}
	}
}

// TestHooksAttachDetach runs a provider's hooks for real (a shell script that
// writes what it got) and checks what state records.
func TestHooksAttachDetach(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	log := filepath.Join(dir, "hook.log")
	os.MkdirAll(filepath.Join(dir, ".alm"), 0o755)
	mf := filepath.Join(dir, ".alm", "preview.yml")
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services: {}\n"), 0o644)
	os.WriteFile(mf, []byte(`name: sso
start: {compose: [compose.yml]}
services:
  keycloak: {container_port: 8080, shareable: true}
hooks:
  on_attach: echo "attach $PV_CONSUMER_ID $PV_CONSUMER_URL $PV_SHARED_ALIAS" >> hook.log
  on_detach: echo "detach $PV_CONSUMER_ID" >> hook.log; test "$PV_CONSUMER_ID" != shop/fails
`), 0o644)
	m, err := manifest.Load(mf, dir, "repo")
	if err != nil {
		t.Fatal(err)
	}
	st := shopState()
	prov := st.Previews["sso/main"]
	prov.Dir, prov.Manifest, prov.ManifestHash = dir, mf, m.TrustHash()
	e := &Env{Home: home}
	if err := e.store().Update(func(s *state.State) error { *s = *st; return nil }); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// Untrusted: the hook doesn't run, and the failure is recorded.
	warn := e.attach(ctx, "shop/checkout", nil)
	if len(warn) != 1 || !strings.Contains(warn[0], "not trusted") {
		t.Fatalf("untrusted: %v", warn)
	}
	got, _ := e.store().Load()
	if sh := got.Previews["shop/checkout"].Shares["keycloak"]; sh.HookError == "" || !sh.Attached.IsZero() {
		t.Errorf("untrusted attach recorded: %+v", sh)
	}

	trust.Approve(home, m.TrustHash(), "sso", mf)
	if warn := e.attach(ctx, "shop/checkout", nil); len(warn) != 0 {
		t.Fatalf("attach: %v", warn)
	}
	got, _ = e.store().Load()
	if sh := got.Previews["shop/checkout"].Shares["keycloak"]; sh.HookError != "" || sh.Attached.IsZero() {
		t.Errorf("attach not recorded: %+v", sh)
	}
	// The provider restarting re-attaches every consumer.
	if warn := e.reattach(ctx, "sso/main"); len(warn) != 0 {
		t.Fatalf("reattach: %v", warn)
	}
	c := got.Previews["shop/checkout"]
	if warn := e.detach(ctx, c, c.Shares); len(warn) != 0 {
		t.Fatalf("detach: %v", warn)
	}
	b, _ := os.ReadFile(log)
	wantLog := "attach shop/checkout https://checkout.shop.localhost keycloak.sso-main\n" +
		"attach shop/checkout https://checkout.shop.localhost keycloak.sso-main\n" +
		"detach shop/checkout\n"
	if string(b) != wantLog {
		t.Errorf("hook log:\n%s\nwant:\n%s", b, wantLog)
	}
	// A failing hook is a warning naming the hook.
	c.ID = "shop/fails"
	if warn := e.detach(ctx, c, c.Shares); len(warn) != 1 || !strings.Contains(warn[0], "on_detach") {
		t.Errorf("failing hook: %v", warn)
	}
	// Each run that ran is kept on the provider (the untrusted one didn't run).
	got, _ = e.store().Load()
	runs := got.Previews["sso/main"].HookRuns
	var seen []string
	for _, r := range runs {
		seen = append(seen, fmt.Sprintf("%s %s %s %d", r.Hook, r.For, r.Service, r.Exit))
	}
	want := []string{"on_attach shop/checkout keycloak 0", "on_attach shop/checkout keycloak 0", "on_detach shop/checkout keycloak 0", "on_detach shop/fails keycloak 1"}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Errorf("hook runs:\n%s\nwant:\n%s", strings.Join(seen, "\n"), strings.Join(want, "\n"))
	}
	if last := runs[len(runs)-1]; last.Error != "exit status 1" || last.ID == "" || last.Started.IsZero() || last.ID == runs[0].ID {
		t.Errorf("failed run: %+v", last)
	}
	if got.Previews["shop/checkout"].HookRuns != nil {
		t.Error("a consumer keeps the provider's runs")
	}
	// A changed hook needs trust again.
	os.WriteFile(mf, []byte(strings.Replace(mustRead(t, mf), "attach $PV", "ATTACH $PV", 1)), 0o644)
	if warn := e.attach(ctx, "shop/checkout", nil); len(warn) != 1 || !strings.Contains(warn[0], "not trusted") {
		t.Errorf("changed hook ran: %v", warn)
	}
}

func mustRead(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAtLeast(t *testing.T) {
	for v, want := range map[string]bool{"5.8.1": true, "v2.24.0": true, "2.23.9": false, "v2.29.1-desktop.1": true, "1.29": false, "weird": true} {
		if AtLeast(v, 2, 24) != want {
			t.Errorf("AtLeast(%q) != %v", v, want)
		}
	}
}
