package preview

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/state"
)

func none(string) string { return "" }

func TestSleepingEntries(t *testing.T) {
	st := shopState()
	st.Previews["shop/payments"].Status = Sleeping
	es, err := previewEntries(st.Previews["shop/payments"], 4321)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		if e.Source != "port" || e.Target != "4321" {
			t.Errorf("a sleeping preview's link should go to the API: %+v", e)
		}
	}
	// No API: the links stay on the containers.
	es, _ = previewEntries(st.Previews["shop/payments"], 0)
	if es[0].Source != "docker" {
		t.Errorf("without an API: %+v", es[0])
	}
	// Rules to a sleeping preview go to the API, with their conditions;
	// the fixed address of an awake current preview doesn't.
	pe, _ := ProjectEntries(st, "shop", 4321)
	b, _ := json.Marshal(alm.GroupFile{Links: pe})
	want := `{"links":[` +
		`{"host":"shop.localhost","source":"docker","target":"pv-shop-checkout-web-1:8080"},` +
		`{"host":"checkout.shop.localhost","header":{"name":"X-Preview","value":"payments"},"source":"port","target":"4321"},` +
		`{"host":"shop.localhost","path":"/api/pay","source":"port","target":"4321"}]}`
	if string(b) != want {
		t.Errorf("project group\n got %s\nwant %s", b, want)
	}
	// The current preview asleep: the fixed address goes to the API.
	st.Previews["shop/checkout"].Status = Sleeping
	pe, _ = ProjectEntries(st, "shop", 4321)
	if pe[0].Host != "shop.localhost" || pe[0].Target != "4321" {
		t.Errorf("fixed address of a sleeping current preview: %+v", pe[0])
	}
}

func TestWakeTarget(t *testing.T) {
	st := shopState()
	hdr := func(v string) func(string) string {
		return func(n string) string {
			if n == "X-Preview" {
				return v
			}
			return ""
		}
	}
	cases := []struct {
		host, path string
		header     func(string) string
		want       string
	}{
		{"payments.shop.localhost", "/", none, "shop/payments"},
		{"api.payments.shop.localhost:443", "/x", none, "shop/payments"},
		{"checkout.shop.localhost", "/", none, "shop/checkout"},
		{"checkout.shop.localhost", "/", hdr("payments"), "shop/payments"}, // header rule
		{"checkout.shop.localhost", "/", hdr("other"), "shop/checkout"},
		{"shop.localhost", "/", none, "shop/checkout"},          // current
		{"shop.localhost", "/api/pay/1", none, "shop/payments"}, // path rule
		{"shop.localhost", "/api/payx", none, "shop/checkout"},  // not under the prefix
		{"SHOP.localhost.", "/api/pay", none, "shop/payments"},  // case and trailing dot
		{"nothing.localhost", "/", none, ""},
	}
	for _, c := range cases {
		if got := WakeTarget(st, c.host, c.path, c.header, none); got != c.want {
			t.Errorf("%s%s: got %q, want %q", c.host, c.path, got, c.want)
		}
	}
	// The longest path wins over a header.
	st.Projects["shop"].Rules = append(st.Projects["shop"].Rules,
		stateRule("r4", "shop.localhost", "/api", &alm.Match{Name: "X-Preview", Value: "b"}, "shop/checkout"))
	if got := WakeTarget(st, "shop.localhost", "/api/pay", hdr("b"), none); got != "shop/payments" {
		t.Errorf("longest path should win: %s", got)
	}
}

func TestWhyAwake(t *testing.T) {
	st := shopState()
	if why := whyAwake(st, st.Previews["sso/main"]); !strings.Contains(why, "shop/checkout") {
		t.Errorf("a provider with consumers: %q", why)
	}
	if why := whyAwake(st, st.Previews["shop/payments"]); why != "" {
		t.Errorf("payments: %q", why)
	}
	st.Previews["shop/checkout"].Wires = map[string]map[string]string{"web": {"api": "shop/payments.api"}}
	if why := whyAwake(st, st.Previews["shop/payments"]); !strings.Contains(why, "wired") {
		t.Errorf("a wire target: %q", why)
	}
}

func TestIdleCheck(t *testing.T) {
	st := shopState()
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	st.Previews["shop/payments"].Updated = now.Add(-10 * time.Hour)
	st.Previews["shop/checkout"].Updated = now.Add(-10 * time.Hour)
	cfg := &Config{}
	verdict := func(rows []IdleRow, id string) string {
		for _, r := range rows {
			if r.ID == id {
				return r.Verdict
			}
		}
		return "missing"
	}
	if v := verdict(IdleCheck(st, cfg, nil, now), "shop/payments"); v != "off" {
		t.Errorf("default: %s", v)
	}
	cfg.SleepAfter = "4h"
	if v := verdict(IdleCheck(st, cfg, nil, now), "shop/payments"); v != "unknown" {
		t.Errorf("no times: %s (unknown is never idle)", v)
	}
	seen := map[string]time.Time{"payments.shop.localhost": now.Add(-5 * time.Hour)}
	if v := verdict(IdleCheck(st, cfg, seen, now), "shop/payments"); v != "idle" {
		t.Errorf("5h idle: %s", v)
	}
	// Traffic on a rule's hostname counts for its target (r2 on shop.localhost).
	seen["shop.localhost"] = now.Add(-time.Hour)
	if v := verdict(IdleCheck(st, cfg, seen, now), "shop/payments"); v != "busy" {
		t.Errorf("rule host traffic: %s", v)
	}
	delete(seen, "shop.localhost")
	// A recent start counts as activity.
	st.Previews["shop/payments"].Woken = now.Add(-time.Hour)
	if v := verdict(IdleCheck(st, cfg, seen, now), "shop/payments"); v != "busy" {
		t.Errorf("just woken: %s", v)
	}
	st.Previews["shop/payments"].Woken = time.Time{}
	cfg.Projects = map[string]*ProjectConfig{"shop": {SleepAfter: "off"}}
	if v := verdict(IdleCheck(st, cfg, seen, now), "shop/payments"); v != "off" {
		t.Errorf("project off: %s", v)
	}
	cfg.Projects["shop"].SleepAfter = "6h"
	if v := verdict(IdleCheck(st, cfg, seen, now), "shop/payments"); v != "busy" {
		t.Errorf("project 6h: %s", v)
	}
	// A provider with consumers is kept awake.
	cfg.Projects = nil
	seen["main.sso.localhost"] = now.Add(-9 * time.Hour)
	st.Previews["sso/main"].Updated = now.Add(-9 * time.Hour)
	if v := verdict(IdleCheck(st, cfg, seen, now), "sso/main"); v != "kept awake" {
		t.Errorf("provider: %s", v)
	}
	st.Previews["shop/payments"].Status = Sleeping
	if v := verdict(IdleCheck(st, cfg, seen, now), "shop/payments"); v != "not up" {
		t.Errorf("sleeping: %s", v)
	}
}

func TestConfig(t *testing.T) {
	e := &Env{Home: t.TempDir()}
	if err := e.SetSleepAfter("", "30s"); err == nil {
		t.Error("30s accepted")
	}
	if err := e.SetSleepAfter("", "soon"); err == nil {
		t.Error("soon accepted")
	}
	if err := e.SetSleepAfter("", "default"); err == nil {
		t.Error("global default accepted")
	}
	for _, kv := range [][2]string{{"", "4h"}, {"shop", "off"}, {"sso", "90m"}} {
		if err := e.SetSleepAfter(kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
	}
	c, err := e.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.SleepAfterFor("other") != 4*time.Hour || c.SleepAfterFor("shop") != 0 || c.SleepAfterFor("sso") != 90*time.Minute {
		t.Errorf("config: %+v", c)
	}
	_ = e.SetSleepAfter("shop", "default")
	c, _ = e.LoadConfig()
	if c.SleepAfterFor("shop") != 4*time.Hour {
		t.Errorf("default didn't remove the project's own: %+v", c)
	}
}

func TestSleepIdleOffAsksNothing(t *testing.T) {
	e := &Env{Home: t.TempDir()}
	rows, err := e.SleepIdle(context.Background(), panicActivity{}, time.Now())
	if err != nil || len(rows) != 0 {
		t.Errorf("%v %v", rows, err)
	}
}

type panicActivity struct{}

func (panicActivity) LastRequest(context.Context) (map[string]time.Time, error) {
	panic("asked alm with autosleep off")
}
func (panicActivity) Name() string { return "panic" }

func stateRule(id, host, path string, h *alm.Match, target string) (r state.Rule) {
	r.ID, r.Host, r.HostOf, r.Path, r.Header, r.Target, r.TargetService = id, host, "current", path, h, target, "web"
	return r
}
