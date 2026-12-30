package preview

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/state"
)

// fakeDocker answers the docker and alm commands a remove runs, from files
// in dir: containers until `compose down`, volumes and images while their
// file exists. Every call is appended to dir/calls.
const fakeDocker = `#!/bin/sh
echo "docker $*" >> "$FAKE/calls"
for last; do :; done
case "$1" in
ps)
  [ -f "$FAKE/down" ] && exit 0
  printf 'pv-hello-a-db-1\tdb\t1\trunning\thealthy\npv-hello-a-web-1\tweb\t1\trunning\thealthy\n'
  [ -f "$FAKE/extra" ] && printf 'pv-hello-a-worker-1\tworker\t1\trunning\tnone\n'
  exit 0;;
volume)
  case "$2" in
  inspect) [ -f "$FAKE/vol-$last" ] || exit 1; echo "$last";;
  rm) rm -f "$FAKE/vol-$last";;
  esac;;
image)
  case "$2" in
  inspect) [ -f "$FAKE/img-$last" ] || exit 1; echo sha256:x;;
  rm) rm -f "$FAKE/img-$last";;
  esac;;
system) echo '[{"Name":"pv-hello-a_data","Size":"2.04GB"},{"Name":"other_data","Size":"9GB"}]';;
images) echo 120MB;;
compose)
  case "$*" in *" down "*|*" down") touch "$FAKE/down";; esac
  case "$*" in *--volumes*) rm -f "$FAKE"/vol-*;; esac;;
network) exit 1;;
esac
exit 0
`

const fakeAlm = `#!/bin/sh
echo "alm $*" >> "$FAKE/calls"
case "$*" in *"ls --json"*) echo '[]';; esac
exit 0
`

func setupRemove(t *testing.T) (*Env, string) {
	t.Helper()
	fake := t.TempDir()
	bin := filepath.Join(fake, "bin")
	os.MkdirAll(bin, 0o755)
	os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755)
	os.WriteFile(filepath.Join(bin, "alm"), []byte(fakeAlm), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ALM_BIN", filepath.Join(bin, "alm"))
	t.Setenv("FAKE", fake)
	os.WriteFile(filepath.Join(fake, "vol-pv-hello-a_data"), nil, 0o644)
	os.WriteFile(filepath.Join(fake, "img-hello-a-web:pv"), nil, 0o644)
	home := t.TempDir()
	e := &Env{Home: home, Out: &bytes.Buffer{}}
	err := e.store().Update(func(st *state.State) error {
		st.Previews["hello/a"] = &state.Preview{ID: "hello/a", Project: "hello", Slug: "a", Dir: t.TempDir(),
			ComposeProject: "pv-hello-a", Status: "up", Group: "pv-hello-a",
			Links:    []string{"a.hello.localhost"},
			Volumes:  []string{"pv-hello-a_data", "pv-hello-a_gone"},
			Images:   []string{"hello-a-web:pv"},
			Services: map[string]state.Service{"web": {ComposeService: "web", ContainerPort: 80, Host: "a.hello.localhost"}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return e, fake
}

func names(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Kind+" "+it.Name)
	}
	return out
}

func calls(t *testing.T, fake string) string {
	b, _ := os.ReadFile(filepath.Join(fake, "calls"))
	return string(b)
}

func TestRemoveKeepsDataByDefault(t *testing.T) {
	e, fake := setupRemove(t)
	ctx := context.Background()
	plan, err := e.PlanRemove(ctx, "hello/a", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"container pv-hello-a-db-1", "container pv-hello-a-web-1", "link https://a.hello.localhost"}
	if !slices.Equal(names(plan.Items), want) {
		t.Fatalf("plan %v, want %v", names(plan.Items), want)
	}
	if got := names(plan.Kept); !slices.Equal(got, []string{"volume pv-hello-a_data", "image hello-a-web:pv"}) {
		t.Errorf("kept %v", got)
	}
	if plan.Bytes != 0 || plan.Hash == "" {
		t.Errorf("bytes %d hash %q", plan.Bytes, plan.Hash)
	}
	if strings.Contains(calls(t, fake), "docker compose") || strings.Contains(calls(t, fake), " rm ") {
		t.Fatalf("the plan ran something:\n%s", calls(t, fake))
	}
	res, err := e.RunRemove(ctx, "hello/a", false, plan.Hash)
	if err != nil {
		t.Fatal(err)
	}
	// The dry run matches the run: the same list, item for item.
	if got := names(res.Deletions[0].Items); !slices.Equal(got, names(plan.Items)) {
		t.Errorf("ran %v, planned %v", got, names(plan.Items))
	}
	c := calls(t, fake)
	if !strings.Contains(c, "compose -p pv-hello-a down --remove-orphans") || strings.Contains(c, "--volumes") {
		t.Errorf("compose: %s", c)
	}
	if strings.Contains(c, "volume rm") || strings.Contains(c, "image rm") {
		t.Errorf("data removed: %s", c)
	}
	if _, err := os.Stat(filepath.Join(fake, "vol-pv-hello-a_data")); err != nil {
		t.Error("volume gone")
	}
	st, _ := e.store().Load()
	if p := st.Previews["hello/a"]; p == nil || p.Status != "down" || !slices.Equal(p.Volumes, []string{"pv-hello-a_data"}) {
		t.Errorf("record %+v", p)
	}
}

func TestRemoveWithData(t *testing.T) {
	e, fake := setupRemove(t)
	ctx := context.Background()
	plan, err := e.PlanRemove(ctx, "hello/a", true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"container pv-hello-a-db-1", "container pv-hello-a-web-1", "link https://a.hello.localhost", "volume pv-hello-a_data", "image hello-a-web:pv"}
	if !slices.Equal(names(plan.Items), want) {
		t.Fatalf("plan %v", names(plan.Items))
	}
	if plan.Bytes != 2_040_000_000+120_000_000 || len(plan.Kept) != 0 {
		t.Errorf("bytes %d kept %v", plan.Bytes, plan.Kept)
	}
	// A hash for the plan without data doesn't delete data.
	keep, _ := e.PlanRemove(ctx, "hello/a", false)
	if _, err := e.RunRemove(ctx, "hello/a", true, keep.Hash); !errors.Is(err, ErrPlanChanged) {
		t.Fatalf("mismatched hash: %v", err)
	}
	if strings.Contains(calls(t, fake), "docker compose") {
		t.Fatal("ran compose after a refusal")
	}
	res, err := e.RunRemove(ctx, "hello/a", true, plan.Hash)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(res.Deletions[0].Items); !slices.Equal(got, want) {
		t.Errorf("ran %v", got)
	}
	if _, err := os.Stat(filepath.Join(fake, "img-hello-a-web:pv")); err == nil {
		t.Error("image kept")
	}
	st, _ := e.store().Load()
	if st.Previews["hello/a"] != nil {
		t.Error("record kept")
	}
}

func TestRemoveRefusedWhenChanged(t *testing.T) {
	e, fake := setupRemove(t)
	ctx := context.Background()
	plan, _ := e.PlanRemove(ctx, "hello/a", false)
	os.WriteFile(filepath.Join(fake, "extra"), nil, 0o644) // a container appeared
	if err := e.CheckRemove(ctx, "hello/a", false, plan.Hash); !errors.Is(err, ErrPlanChanged) {
		t.Errorf("check: %v", err)
	}
	if _, err := e.RunRemove(ctx, "hello/a", false, plan.Hash); !errors.Is(err, ErrPlanChanged) {
		t.Errorf("run: %v", err)
	}
	if strings.Contains(calls(t, fake), "docker compose") {
		t.Error("removed anyway")
	}
	if _, err := e.RunRemove(ctx, "hello/a", false, ""); err == nil {
		t.Error("no hash accepted")
	}
}

func TestSharedServicesUnknownAndBreaks(t *testing.T) {
	e, fake := setupRemove(t)
	ctx := context.Background()
	attached := time.Date(2026, 12, 29, 17, 41, 0, 0, time.UTC)
	err := e.store().Update(func(st *state.State) error {
		p := st.Previews["hello/a"]
		p.Services["sso"] = state.Service{ComposeService: "web", Host: "sso.hello.localhost", Shareable: true}
		// shop/b's manifest marks keycloak shareable too, but it takes it
		// from hello/a: it doesn't offer it.
		st.Previews["shop/b"] = &state.Preview{ID: "shop/b", Project: "shop", Slug: "b", ComposeProject: "pv-shop-b", Status: "up",
			Services: map[string]state.Service{"keycloak": {ComposeService: "keycloak", Host: "sso.hello.localhost", Shareable: true}},
			Shares:   map[string]*state.Share{"keycloak": {Provider: "hello/a", ProviderService: "sso", Stub: "forwarder", Attached: attached}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := e.SharedServices(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %v", rows, err)
	}
	r := rows[0]
	if r.State != "running, healthy" || len(r.Users) != 1 || r.Users[0].ID != "shop/b" || len(r.Breaks) != 1 || r.SleepRefused == "" {
		t.Errorf("%+v", r)
	}
	if !r.Users[0].Attached.Equal(attached) {
		t.Errorf("attached %v, want %v", r.Users[0].Attached, attached)
	}
	if !strings.Contains(r.Breaks[0], "shop/b") || !strings.Contains(r.Breaks[0], "keycloak") {
		t.Errorf("breaks %q", r.Breaks)
	}
	// Docker not answering: every state says "not known".
	os.WriteFile(filepath.Join(fake, "bin", "docker"), []byte("#!/bin/sh\necho 'Cannot connect' >&2\nexit 1\n"), 0o755)
	rows, err = e.SharedServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].State != NotKnown || rows[0].ProviderState != NotKnown || rows[0].Users[0].State != NotKnown {
		t.Errorf("%+v", rows[0])
	}
}

func TestGCKeepsPlainFolders(t *testing.T) {
	dir := t.TempDir() // not a git checkout
	if why := GCReason(&state.Preview{Dir: dir}); why != "" {
		t.Fatalf("a plain folder's preview is stale: %s", why)
	}
	if why := GCReason(&state.Preview{Dir: dir, Commit: "abc1234"}); why == "" {
		t.Fatal("a checkout that stopped being one isn't stale")
	}
	if why := GCReason(&state.Preview{Dir: filepath.Join(dir, "gone")}); why == "" {
		t.Fatal("a gone folder isn't stale")
	}
}

// A preview removed without its data keeps its record while it keeps
// data in shared services, even with no volume left; removed with data,
// its on_purge ran and the record goes.
func TestRemoveKeepsAreas(t *testing.T) {
	e, fake := setupRemove(t)
	ctx := context.Background()
	os.Remove(filepath.Join(fake, "vol-pv-hello-a_data"))
	os.Remove(filepath.Join(fake, "img-hello-a-web:pv"))
	area := state.Area{Kind: "postgres", Name: "hello_a", Provider: "shop/main", Service: "pg"}
	e.store().Update(func(st *state.State) error {
		st.Previews["hello/a"].Areas = []state.Area{area}
		return nil
	})
	plan, _ := e.PlanRemove(ctx, "hello/a", false)
	if _, err := e.RunRemove(ctx, "hello/a", false, plan.Hash); err != nil {
		t.Fatal(err)
	}
	st, _ := e.store().Load()
	p := st.Previews["hello/a"]
	if p == nil || p.Status != "down" || len(p.Areas) != 1 {
		t.Fatalf("record: %+v", p)
	}
	plan, _ = e.PlanRemove(ctx, "hello/a", true)
	if _, err := e.RunRemove(ctx, "hello/a", true, plan.Hash); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.store().Load(); st.Previews["hello/a"] != nil {
		t.Fatalf("removed with data, the record stayed: %+v", st.Previews["hello/a"])
	}
}
