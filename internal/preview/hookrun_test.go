package preview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
)

func TestLineTailKeepsTheLastLines(t *testing.T) {
	tl := &lineTail{lines: 3, bytes: 1 << 10}
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(tl, "line %d\n", i)
	}
	tl.Write([]byte("part"))
	tl.Write([]byte("ial\n"))
	if got := tl.String(); got != "line 4\nline 5\npartial" {
		t.Errorf("tail = %q", got)
	}
	// A line longer than the byte limit keeps its end.
	big := &lineTail{lines: 40, bytes: 8}
	big.Write([]byte("0123456789abcdef"))
	if got := big.String(); got != "89abcdef" {
		t.Errorf("long line = %q", got)
	}
}

func TestOwnHookRunIsRecorded(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	mf := filepath.Join(dir, ".alm", "preview.yml")
	os.MkdirAll(filepath.Dir(mf), 0o755)
	os.WriteFile(filepath.Join(dir, "compose.yml"), []byte("services: {}\n"), 0o644)
	os.WriteFile(mf, []byte(`name: shop
start: {compose: [compose.yml]}
services:
  web: {container_port: 80, public: true}
hooks:
  on_create: for i in $(seq 1 50); do echo "out $i"; done; echo "seed failed" >&2; exit 3
`), 0o644)
	m, err := manifest.Load(mf, dir, "repo")
	if err != nil {
		t.Fatal(err)
	}
	e := &Env{Home: home}
	p := &state.Preview{ID: "shop/a", Project: "shop", Slug: "a", Dir: dir, Manifest: mf, Services: map[string]state.Service{"web": {Host: "a.shop.localhost", Public: true}}}
	if err := e.store().Update(func(s *state.State) error { s.Previews[p.ID] = p; return nil }); err != nil {
		t.Fatal(err)
	}
	err = e.runOwnHook(context.Background(), "on_create", p, m)
	if err == nil || !strings.Contains(err.Error(), "on_create of shop/a failed: exit status 3: seed failed") {
		t.Fatalf("error = %v", err)
	}
	st, _ := e.store().Load()
	runs := st.Previews["shop/a"].HookRuns
	if len(runs) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	r := runs[0]
	if r.Hook != "on_create" || r.Exit != 3 || r.For != "" || r.Error != "exit status 3" || r.Millis < 0 {
		t.Errorf("run = %+v", r)
	}
	// stdout and stderr come through two pipes, so their order may mix: the
	// stderr line can arrive early and fall out of the tail (the error above
	// carries it either way).
	lines := strings.Split(r.Output, "\n")
	if len(lines) != hookTailLines || !strings.Contains(r.Output, "out 50") || strings.Contains(r.Output, "out 1\n") {
		t.Errorf("output kept %d lines:\n%s", len(lines), r.Output)
	}
}

func TestLastAttachRun(t *testing.T) {
	runs := []state.HookRun{
		{ID: "1", Hook: "on_attach", For: "shop/a", Service: "keycloak"},
		{ID: "2", Hook: "on_attach", For: "shop/b", Service: "keycloak"},
		{ID: "3", Hook: "on_attach", For: "shop/a", Service: "keycloak"},
		{ID: "4", Hook: "on_detach", For: "shop/a", Service: "keycloak"},
		{ID: "5", Hook: "on_attach", For: "shop/a", Service: "vault"},
	}
	if got := lastAttachRun(runs, "shop/a", "keycloak"); got != "3" {
		t.Errorf("shop/a keycloak = %q, want 3", got)
	}
	if got := lastAttachRun(runs, "shop/c", "keycloak"); got != "" {
		t.Errorf("unknown consumer = %q", got)
	}
}
