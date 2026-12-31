package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// w1cFake adds the remove and shared services to fake. Its plan and run
// share one list, as Envs' do (planDown); preview's tests cover that the
// real ones match.
type w1cFake struct {
	*fake
	mu      sync.Mutex
	ran     []string
	changed bool
}

func (f *w1cFake) items(data bool) []preview.Item {
	it := []preview.Item{{Kind: "container", Name: "pv-hello-a-web-1"}, {Kind: "link", Name: "https://a.hello.localhost"}}
	if data {
		it = append(it, preview.Item{Kind: "volume", Name: "pv-hello-a_data", Size: "2GB", Bytes: 2e9})
	}
	return it
}

func (f *w1cFake) hash(data bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := preview.Digest([]preview.Deletion{{ID: "hello/a", Volumes: data, Items: f.items(data)}})
	if f.changed {
		h += "x"
	}
	return h
}

func (f *w1cFake) PlanRemove(ctx context.Context, id string, data bool) (*preview.RemovePlan, error) {
	p := &preview.RemovePlan{ID: id, Data: data, Items: f.items(data), Kept: []preview.Item{}, Hash: f.hash(data), Warnings: []string{}}
	if !data {
		p.Kept = []preview.Item{{Kind: "volume", Name: "pv-hello-a_data"}}
	}
	return p, nil
}
func (f *w1cFake) CheckRemove(ctx context.Context, id string, data bool, hash string) error {
	if hash != f.hash(data) {
		return preview.ErrPlanChanged
	}
	return nil
}
func (f *w1cFake) RunRemove(ctx context.Context, id string, data bool, hash string) (*preview.DownResult, error) {
	if err := f.CheckRemove(ctx, id, data, hash); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.ran = append(f.ran, id+" data="+map[bool]string{true: "yes", false: "no"}[data])
	f.mu.Unlock()
	return &preview.DownResult{Done: true, Message: "removed " + id}, nil
}
func (f *w1cFake) SharedServices(ctx context.Context) ([]preview.SharedService, error) {
	return []preview.SharedService{{Provider: "sso/main", Service: "keycloak", State: "running, healthy",
		Users: []preview.SharedUser{{ID: "shop/b", Service: "keycloak", State: "running"}}, Breaks: []string{"shop/b: sign-in fails"},
		SleepRefused: "previews use its shared services"}}, nil
}
func (f *w1cFake) RestartShared(ctx context.Context, provider, service string) (string, error) {
	f.mu.Lock()
	f.ran = append(f.ran, "restart "+provider+" "+service)
	f.mu.Unlock()
	return "restarted", nil
}

func setupW1c(t *testing.T) (*Server, *w1cFake, *httptest.Server, string) {
	t.Helper()
	f := &w1cFake{fake: &fake{}}
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	return s, f, ts, SessionCookie + "=" + signIn(t, s, ts)
}

func waitAction(t *testing.T, ts *httptest.Server, ck, id string) Activity {
	t.Helper()
	for range 100 {
		_, body := send(t, ts, hreq{path: "/api/activity/" + id, h: map[string]string{"Cookie": ck, "Sec-Fetch-Site": "same-origin"}})
		var a Activity
		json.Unmarshal([]byte(body), &a)
		if a.Outcome != "running" {
			return a
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("action still running")
	return Activity{}
}

func TestRemovePlanAndRun(t *testing.T) {
	s, f, ts, ck := setupW1c(t)
	tok := pair(t, s, ts)
	read := map[string]string{"Cookie": ck, "Sec-Fetch-Site": "same-origin"}
	change := map[string]string{"Cookie": ck, "Origin": AppOrigin, "Content-Type": "application/json"}

	// The plan: data kept unless asked.
	resp, body := send(t, ts, hreq{path: "/api/previews/hello/a/remove", h: read})
	var plan preview.RemovePlan
	if json.Unmarshal([]byte(body), &plan); resp.StatusCode != 200 || plan.Data || len(plan.Items) != 2 || len(plan.Kept) != 1 {
		t.Fatalf("plan %d %s", resp.StatusCode, body)
	}
	_, body = send(t, ts, hreq{path: "/api/previews/hello/a/remove?data=1", h: read})
	var withData preview.RemovePlan
	if json.Unmarshal([]byte(body), &withData); !withData.Data || len(withData.Items) != 3 || withData.Hash == plan.Hash {
		t.Fatalf("plan with data %s", body)
	}

	run := `{"hash":"` + plan.Hash + `"}`
	refused := []struct {
		name string
		r    hreq
		want int
	}{
		{"plan without a session", hreq{path: "/api/previews/hello/a/remove", h: map[string]string{"Sec-Fetch-Site": "same-origin"}}, 401},
		{"plan with the extension's token", hreq{path: "/api/previews/hello/a/remove", h: map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}}, 403},
		{"plan from a preview page", hreq{path: "/api/previews/hello/a/remove", h: map[string]string{"Cookie": ck, "Origin": "https://shop.localhost", "Sec-Fetch-Site": "same-site"}}, 403},
		{"run without a session", hreq{method: "POST", path: "/api/previews/hello/a/remove", body: run, h: map[string]string{"Origin": AppOrigin}}, 401},
		{"run without Origin", hreq{method: "POST", path: "/api/previews/hello/a/remove", body: run, h: read}, 403},
		{"run from a preview", hreq{method: "POST", path: "/api/previews/hello/a/remove", body: run, h: map[string]string{"Cookie": ck, "Origin": "https://shop.localhost"}}, 403},
		{"run with the extension's token", hreq{method: "POST", path: "/api/previews/hello/a/remove", body: run, h: map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}}, 403},
		{"run without a hash", hreq{method: "POST", path: "/api/previews/hello/a/remove", body: `{}`, h: change}, 400},
		{"data with the keep-data hash", hreq{method: "POST", path: "/api/previews/hello/a/remove", body: `{"data":true,"hash":"` + plan.Hash + `"}`, h: change}, 409},
	}
	for _, c := range refused {
		if resp, body := send(t, ts, c.r); resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, resp.StatusCode, c.want, body)
		}
	}
	// Something changed since the plan: refused, nothing runs.
	f.mu.Lock()
	f.changed = true
	f.mu.Unlock()
	if resp, body := send(t, ts, hreq{method: "POST", path: "/api/previews/hello/a/remove", body: run, h: change}); resp.StatusCode != 409 || !strings.Contains(body, "changed") {
		t.Errorf("changed: %d %s", resp.StatusCode, body)
	}
	f.mu.Lock()
	f.changed = false
	f.mu.Unlock()
	if len(f.ran) != 0 {
		t.Fatalf("ran %v", f.ran)
	}
	// The run: a long action, data kept.
	resp, body = send(t, ts, hreq{method: "POST", path: "/api/previews/hello/a/remove", body: run, h: change})
	var started LongStarted
	if json.Unmarshal([]byte(body), &started); resp.StatusCode != 202 || started.Action == "" {
		t.Fatalf("run %d %s", resp.StatusCode, body)
	}
	if a := waitAction(t, ts, ck, started.Action); a.Outcome != "ok" || a.Kind != "remove" || a.Message != "removed hello/a" {
		t.Errorf("action %+v", a)
	}
	if strings.Join(f.ran, ",") != "hello/a data=no" {
		t.Errorf("ran %v", f.ran)
	}
}

func TestSharedEndpoints(t *testing.T) {
	_, f, ts, ck := setupW1c(t)
	read := map[string]string{"Cookie": ck, "Sec-Fetch-Site": "same-origin"}
	change := map[string]string{"Cookie": ck, "Origin": AppOrigin}
	resp, body := send(t, ts, hreq{path: "/api/shared", h: read})
	if resp.StatusCode != 200 || !strings.Contains(body, `"shop/b"`) {
		t.Fatalf("shared %d %s", resp.StatusCode, body)
	}
	// The fake isn't a Sleeper: no sleep here. Restart runs as a long action.
	if resp, _ := send(t, ts, hreq{method: "POST", path: "/api/shared/sso/main/keycloak/sleep", h: change}); resp.StatusCode != 404 {
		t.Errorf("sleep without a sleeper: %d", resp.StatusCode)
	}
	if resp, _ := send(t, ts, hreq{method: "POST", path: "/api/shared/sso/main/nope/restart", h: change}); resp.StatusCode != 404 {
		t.Errorf("unknown service: %d", resp.StatusCode)
	}
	if resp, _ := send(t, ts, hreq{method: "POST", path: "/api/shared/sso/main/keycloak/restart", h: read}); resp.StatusCode != 403 {
		t.Errorf("restart without Origin: %d", resp.StatusCode)
	}
	resp, body = send(t, ts, hreq{method: "POST", path: "/api/shared/sso/main/keycloak/restart", h: change})
	var started LongStarted
	if json.Unmarshal([]byte(body), &started); resp.StatusCode != 202 {
		t.Fatalf("restart %d %s", resp.StatusCode, body)
	}
	if a := waitAction(t, ts, ck, started.Action); a.Outcome != "ok" || strings.Join(f.ran, ",") != "restart sso/main keycloak" {
		t.Errorf("%+v %v", a, f.ran)
	}
}

// sleepyW1c is a Sleeper too, to check that a refused sleep is refused at
// once.
type sleepyW1c struct{ *w1cFake }

func (sleepyW1c) Sleep(ctx context.Context, id string) (string, error) { return "asleep", nil }
func (sleepyW1c) Wake(ctx context.Context, id string) (string, error)  { return "awake", nil }
func (sleepyW1c) WakeTarget(host, path string, header, cookie func(string) string) (string, string) {
	return "", ""
}
func (sleepyW1c) SleepIdle(ctx context.Context, now time.Time) ([]preview.IdleRow, error) {
	return nil, nil
}
func (sleepyW1c) Rewake(ctx context.Context) []string { return nil }

func TestSharedSleepRefused(t *testing.T) {
	s := New(sleepyW1c{&w1cFake{fake: &fake{}}}, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	ck := SessionCookie + "=" + signIn(t, s, ts)
	resp, body := send(t, ts, hreq{method: "POST", path: "/api/shared/sso/main/keycloak/sleep", h: map[string]string{"Cookie": ck, "Origin": AppOrigin}})
	if resp.StatusCode != 409 || !strings.Contains(body, "can't sleep") {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	resp, _ = send(t, ts, hreq{method: "POST", path: "/api/shared/sso/main/keycloak/wake", h: map[string]string{"Cookie": ck, "Origin": AppOrigin}})
	if resp.StatusCode != 202 {
		t.Errorf("wake %d", resp.StatusCode)
	}
}

// doctorFake adds Doctor's fixes (T-22) to w1cFake.
type doctorFake struct {
	*w1cFake
	trusted string
	gcHash  string
}

func (f *doctorFake) PlanTrust(ctx context.Context, id string) (*preview.TrustPlan, error) {
	return &preview.TrustPlan{ID: id, Manifest: "/code/a/.alm/preview.yml", Hash: "h1", Base: "the last approved copy"}, nil
}
func (f *doctorFake) ApproveTrust(ctx context.Context, id, hash string) (string, error) {
	if hash != "h1" {
		return "", fmt.Errorf("%w: changed again since it was shown", preview.ErrRefused)
	}
	f.trusted = id
	return "trusted /code/a/.alm/preview.yml; " + id + " can come up again", nil
}
func (f *doctorFake) PlanGC(ctx context.Context) (*preview.GCPlan, error) {
	return &preview.GCPlan{Previews: []preview.Deletion{{ID: "hello/old", Reason: "folder is gone", Volumes: true}}, Hash: "g1"}, nil
}
func (f *doctorFake) CheckGC(ctx context.Context, hash string) ([]string, error) {
	if hash != "g1" {
		return nil, preview.ErrPlanChanged
	}
	return []string{"hello/old"}, nil
}
func (f *doctorFake) RunGC(ctx context.Context, hash string) (*preview.DownResult, error) {
	f.gcHash = hash
	return &preview.DownResult{Done: true, Message: "removed 1 stale preview(s)"}, nil
}

func TestDoctorFixEndpoints(t *testing.T) {
	f := &doctorFake{w1cFake: &w1cFake{fake: &fake{}}}
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	ck := SessionCookie + "=" + signIn(t, s, ts)
	tok := pair(t, s, ts)
	read := map[string]string{"Cookie": ck, "Sec-Fetch-Site": "same-origin"}
	change := map[string]string{"Cookie": ck, "Origin": AppOrigin, "Content-Type": "application/json"}
	token := map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}

	if resp, body := send(t, ts, hreq{path: "/api/previews/hello/a/trust", h: read}); resp.StatusCode != 200 || !strings.Contains(body, `"hash":"h1"`) {
		t.Fatalf("trust plan %d %s", resp.StatusCode, body)
	}
	for name, c := range map[string]struct {
		r    hreq
		want int
	}{
		"trust plan with the extension's token": {hreq{path: "/api/previews/hello/a/trust", h: token}, 403},
		"approve with the extension's token":    {hreq{method: "POST", path: "/api/previews/hello/a/trust", body: `{"hash":"h1"}`, h: token}, 403},
		"approve without a hash":                {hreq{method: "POST", path: "/api/previews/hello/a/trust", body: `{}`, h: change}, 400},
		"approve a stale hash":                  {hreq{method: "POST", path: "/api/previews/hello/a/trust", body: `{"hash":"h0"}`, h: change}, 409},
		"gc plan with the extension's token":    {hreq{path: "/api/gc", h: token}, 403},
		"gc without a hash":                     {hreq{method: "POST", path: "/api/gc", body: `{}`, h: change}, 400},
		"gc with a stale hash":                  {hreq{method: "POST", path: "/api/gc", body: `{"hash":"g0"}`, h: change}, 409},
		"gc without Origin":                     {hreq{method: "POST", path: "/api/gc", body: `{"hash":"g1"}`, h: read}, 403},
	} {
		if resp, body := send(t, ts, c.r); resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d (%s)", name, resp.StatusCode, c.want, body)
		}
	}
	if f.trusted != "" || f.gcHash != "" {
		t.Fatalf("ran: %q %q", f.trusted, f.gcHash)
	}
	resp, body := send(t, ts, hreq{method: "POST", path: "/api/previews/hello/a/trust", body: `{"hash":"h1"}`, h: change})
	if resp.StatusCode != 200 || f.trusted != "hello/a" || !strings.Contains(body, "can come up again") {
		t.Fatalf("approve %d %s", resp.StatusCode, body)
	}
	if resp, body := send(t, ts, hreq{path: "/api/gc", h: read}); resp.StatusCode != 200 || !strings.Contains(body, "folder is gone") {
		t.Fatalf("gc plan %d %s", resp.StatusCode, body)
	}
	// One of the previews it removes is busy: refused, nothing runs.
	busy := s.Activity.Start("up", "hello/old", "cli")
	if resp, body := send(t, ts, hreq{method: "POST", path: "/api/gc", body: `{"hash":"g1"}`, h: change}); resp.StatusCode != 409 || !strings.Contains(body, "hello/old is busy") || f.gcHash != "" {
		t.Fatalf("gc while busy: %d %s %q", resp.StatusCode, body, f.gcHash)
	}
	busy.Finish("done", nil)
	resp, body = send(t, ts, hreq{method: "POST", path: "/api/gc", body: `{"hash":"g1"}`, h: change})
	var started LongStarted
	if json.Unmarshal([]byte(body), &started); resp.StatusCode != 202 {
		t.Fatalf("gc %d %s", resp.StatusCode, body)
	}
	if a := waitAction(t, ts, ck, started.Action); a.Outcome != "ok" || a.Kind != KindGC || f.gcHash != "g1" {
		t.Errorf("gc action %+v %q", a, f.gcHash)
	}
}

type rerunFake struct {
	*doctorFake
	ran string
}

func (f *rerunFake) CheckRerun(ctx context.Context, id, run string) (preview.Rerun, error) {
	if run != "r1" {
		return preview.Rerun{}, fmt.Errorf("%w: on_detach of keycloak for shop/a can't run again", preview.ErrRefused)
	}
	return preview.Rerun{Title: "on_attach of keycloak for shop/a", Touches: []string{id, "shop/a"}}, nil
}
func (f *rerunFake) RerunHook(ctx context.Context, id, run string) (string, error) {
	f.ran = id + " " + run
	return "on_attach of keycloak for shop/a ran again and worked", nil
}

func TestRerunHookEndpoint(t *testing.T) {
	f := &rerunFake{doctorFake: &doctorFake{w1cFake: &w1cFake{fake: &fake{}}}}
	s := New(f, t.TempDir(), []string{ext}, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { ts.Close(); s.Close() })
	setPort(s, ts)
	ck := SessionCookie + "=" + signIn(t, s, ts)
	tok := pair(t, s, ts)
	change := map[string]string{"Cookie": ck, "Origin": AppOrigin, "Content-Type": "application/json"}
	token := map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}
	path := "/api/previews/sso/main/hook-runs/%s/rerun"

	for name, c := range map[string]struct {
		r    hreq
		want int
	}{
		"with the extension's token": {hreq{method: "POST", path: fmt.Sprintf(path, "r1"), body: `{}`, h: token}, 403},
		"a run that can't run again": {hreq{method: "POST", path: fmt.Sprintf(path, "r2"), body: `{}`, h: change}, 409},
	} {
		if resp, body := send(t, ts, c.r); resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d (%s)", name, resp.StatusCode, c.want, body)
		}
	}
	// Busy: the provider, or the consumer the on_attach is for.
	for _, target := range []string{"sso/main", "shop/a"} {
		busy := s.Activity.Start("up", target, "cli")
		if resp, body := send(t, ts, hreq{method: "POST", path: fmt.Sprintf(path, "r1"), body: `{}`, h: change}); resp.StatusCode != 409 || !strings.Contains(body, target+" is busy") {
			t.Errorf("%s busy: %d %s", target, resp.StatusCode, body)
		}
		busy.Finish("done", nil)
	}
	if f.ran != "" {
		t.Fatalf("ran %q", f.ran)
	}
	resp, body := send(t, ts, hreq{method: "POST", path: fmt.Sprintf(path, "r1"), body: `{}`, h: change})
	var started LongStarted
	if json.Unmarshal([]byte(body), &started); resp.StatusCode != 202 {
		t.Fatalf("rerun %d %s", resp.StatusCode, body)
	}
	a := waitAction(t, ts, ck, started.Action)
	if a.Outcome != "ok" || a.Kind != KindRerun || a.Target != "sso/main" || f.ran != "sso/main r1" || !strings.Contains(a.Title, "Run on_attach of keycloak for shop/a again") {
		t.Errorf("rerun action %+v %q", a, f.ran)
	}
}
