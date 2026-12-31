package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A project's own autosleep from the dashboard (T-27): the same
// config.json entry as `alm pv autosleep --project P`, listed beside the
// default, and "default" takes it away again.
func TestAutosleepPerProject(t *testing.T) {
	s, _, ts := setupApp(t)
	h := map[string]string{"Cookie": SessionCookie + "=" + signIn(t, s, ts), "Sec-Fetch-Site": "same-origin", "Origin": AppOrigin}
	get := func() Autosleep {
		t.Helper()
		var a Autosleep
		resp, body := send(t, ts, hreq{path: "/api/autosleep", h: h})
		if resp.StatusCode != 200 {
			t.Fatalf("get: %d %s", resp.StatusCode, body)
		}
		json.Unmarshal([]byte(body), &a)
		return a
	}
	if a := get(); a.Default != "off" || len(a.Projects) != 0 {
		t.Fatalf("fresh: %+v", a)
	}
	send(t, ts, hreq{method: "PUT", path: "/api/settings", body: `{"sleep_after":"2h"}`, h: h})
	resp, body := send(t, ts, hreq{method: "PUT", path: "/api/autosleep/shop", body: `{"sleep_after":"off"}`, h: h})
	if resp.StatusCode != 200 {
		t.Fatalf("put: %d %s", resp.StatusCode, body)
	}
	send(t, ts, hreq{method: "PUT", path: "/api/autosleep/sso", body: `{"sleep_after":"30m"}`, h: h})
	if a := get(); a.Default != "2h" || a.Projects["shop"] != "off" || a.Projects["sso"] != "30m" {
		t.Fatalf("after puts: %+v", a)
	}
	c, _ := s.env().LoadConfig()
	if c.Projects["shop"] == nil || c.Projects["shop"].SleepAfter != "off" {
		t.Errorf("config.json: %+v", c)
	}
	send(t, ts, hreq{method: "PUT", path: "/api/autosleep/shop", body: `{"sleep_after":"default"}`, h: h})
	if a := get(); a.Projects["shop"] != "" || a.Projects["sso"] != "30m" {
		t.Errorf("after default: %+v", a)
	}
	// A value is trimmed before it is saved, so the picker finds it.
	send(t, ts, hreq{method: "PUT", path: "/api/autosleep/sso", body: `{"sleep_after":" 2h "}`, h: h})
	if a := get(); a.Projects["sso"] != "2h" {
		t.Errorf("untrimmed: %q", a.Projects["sso"])
	}
	// Junk names every accepted kind of value, default included.
	if _, body := send(t, ts, hreq{method: "PUT", path: "/api/autosleep/shop", body: `{"sleep_after":"soon"}`, h: h}); !strings.Contains(body, "default") {
		t.Errorf("junk: %s", body)
	}
	for _, bad := range []struct{ path, body string }{
		{"/api/autosleep/shop", `{"sleep_after":"soon"}`},
		{"/api/autosleep/shop", `{}`},
		{"/api/autosleep/Not_A_Project", `{"sleep_after":"1h"}`},
	} {
		if resp, body := send(t, ts, hreq{method: "PUT", path: bad.path, body: bad.body, h: h}); resp.StatusCode != 400 {
			t.Errorf("%s %s: %d %s", bad.path, bad.body, resp.StatusCode, body)
		}
	}
	// A good value that can't be written is the service's fault: 500.
	cfg := filepath.Join(s.Home, "config.json")
	os.Remove(cfg)
	os.Mkdir(cfg, 0o755)
	if resp, body := send(t, ts, hreq{method: "PUT", path: "/api/autosleep/shop", body: `{"sleep_after":"1h"}`, h: h}); resp.StatusCode != 500 {
		t.Errorf("unwritable config.json: %d %s", resp.StatusCode, body)
	}
}
