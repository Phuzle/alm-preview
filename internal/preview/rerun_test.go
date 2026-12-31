package preview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/trust"
)

func TestRerunHook(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".alm"), 0o755)
	mf := filepath.Join(dir, ".alm", "preview.yml")
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services: {}\n"), 0o644)
	// Each hook fails until the file "ok" exists.
	os.WriteFile(mf, []byte(`name: sso
start: {compose: [compose.yml]}
services:
  keycloak: {container_port: 8080, shareable: true}
hooks:
  on_create: echo create >> hook.log; test -f ok
  on_attach: echo "attach $PV_CONSUMER_ID" >> hook.log; test -f ok
  on_detach: echo detach >> hook.log
`), 0o644)
	m, err := manifest.Load(mf, dir, "repo")
	if err != nil {
		t.Fatal(err)
	}
	trust.Approve(home, m.TrustHash(), "sso", mf)
	st := shopState()
	prov := st.Previews["sso/main"]
	prov.Dir, prov.Manifest, prov.ManifestHash = dir, mf, m.TrustHash()
	prov.HookRuns = []state.HookRun{
		{ID: "c1", Hook: "on_create", Exit: 1},
		{ID: "a1", Hook: "on_attach", For: "shop/checkout", Service: "keycloak", Exit: 1},
		{ID: "a2", Hook: "on_attach", For: "shop/gone", Service: "keycloak", Exit: 1},
		{ID: "d1", Hook: "on_detach", For: "shop/old", Service: "keycloak", Exit: 1},
	}
	e := &Env{Home: home}
	e.store().Update(func(s *state.State) error { *s = *st; return nil })
	ctx := context.Background()

	// Fails again: the hook's error, and a new run is recorded.
	if _, err := e.RerunHook(ctx, "sso/main", "c1"); err == nil || !strings.Contains(err.Error(), "on_create of sso/main failed") {
		t.Fatalf("still failing: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "ok"), nil, 0o644)
	msg, err := e.RerunHook(ctx, "sso/main", "c1")
	if err != nil || msg != "on_create of sso/main ran again and worked" {
		t.Fatalf("on_create: %q %v", msg, err)
	}
	msg, err = e.RerunHook(ctx, "sso/main", "a1")
	if err != nil || msg != "on_attach of keycloak for shop/checkout ran again and worked" {
		t.Fatalf("on_attach: %q %v", msg, err)
	}
	got, _ := e.store().Load()
	if sh := got.Previews["shop/checkout"].Shares["keycloak"]; sh.HookError != "" || sh.Attached.IsZero() {
		t.Errorf("attach not recorded on the share: %+v", sh)
	}
	if got.Previews["sso/main"].Initialized.IsZero() {
		t.Error("on_create worked but Initialized is unset")
	}
	if b := mustRead(t, filepath.Join(dir, "hook.log")); b != "create\ncreate\nattach shop/checkout\n" {
		t.Errorf("hook log: %q", b)
	}
	runs := got.Previews["sso/main"].HookRuns
	if last := runs[len(runs)-1]; last.Hook != "on_attach" || last.For != "shop/checkout" || last.Exit != 0 {
		t.Errorf("new run: %+v", last)
	}

	// Refused, running nothing.
	for run, want := range map[string]string{
		"a2":   "shop/gone is gone",
		"d1":   "not again from here",
		"nope": "has no hook run",
	} {
		if _, err := e.RerunHook(ctx, "sso/main", run); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", run, err)
		}
	}
	// The preview's state matters: refused, running nothing.
	set := func(id, status string) {
		e.store().Update(func(s *state.State) error { s.Previews[id].Status = status; return nil })
	}
	for _, c := range []struct{ id, status, run, want string }{
		{"sso/main", "starting", "c1", "sso/main is starting"},
		{"sso/main", "failed", "c1", "sso/main is failed"},
		{"sso/main", Sleeping, "a1", "sso/main, which provides keycloak, is asleep"},
		{"sso/main", "stopped", "a1", "sso/main, which provides keycloak, is stopped"},
		{"shop/checkout", "starting", "a1", "shop/checkout is starting"},
		{"shop/checkout", "down", "a1", "shop/checkout is down"},
	} {
		set(c.id, c.status)
		if _, err := e.RerunHook(ctx, "sso/main", c.run); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %s, %s: %v", c.id, c.status, c.run, err)
		}
		set(c.id, "up")
	}
	if b := mustRead(t, filepath.Join(dir, "hook.log")); b != "create\ncreate\nattach shop/checkout\n" {
		t.Errorf("a refused rerun ran: %q", b)
	}

	// Approved, but not the manifest it came up with: those hooks wait for
	// an up.
	changed := strings.Replace(mustRead(t, mf), "echo create", "echo again", 1)
	os.WriteFile(mf, []byte(changed), 0o644)
	m2, _ := manifest.Load(mf, dir, "repo")
	trust.Approve(home, m2.TrustHash(), "sso", mf)
	if _, err := e.RerunHook(ctx, "sso/main", "c1"); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "changed since it came up") {
		t.Errorf("manifest since up: %v", err)
	}
	os.WriteFile(mf, []byte(strings.Replace(changed, "echo again", "echo create", 1)), 0o644)

	// Changed since approved: the hook doesn't run.
	os.WriteFile(mf, []byte(strings.Replace(mustRead(t, mf), "echo create", "echo CREATE", 1)), 0o644)
	if _, err := e.RerunHook(ctx, "sso/main", "c1"); !errors.Is(err, ErrUntrusted) {
		t.Errorf("untrusted: %v", err)
	}
	if b := mustRead(t, filepath.Join(dir, "hook.log")); strings.Contains(b, "CREATE") {
		t.Error("an unapproved hook ran")
	}
}
