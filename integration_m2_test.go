package main

// M2 integration tests. TestIntegrationRoute runs testdata/route twice: links
// in alm groups, taking over a link made before groups, `use` as one apply,
// live header, cookie and path rules (WebSocket included), `status` noticing a
// rule that went, and `wire`. TestIntegrationSharedKeycloak runs
// examples/shared-keycloak: one Keycloak, two consumer previews signing in.
// Both need Docker and alm's proxy; the Keycloak one takes about five minutes
// and also needs ALM_PREVIEW_KEYCLOAK=1.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/trust"
)

// setup builds the plugin, makes a scratch home and checks the tools exist.
func setup(t *testing.T) (*harness, string, string) {
	t.Helper()
	if os.Getenv("ALM_PREVIEW_INTEGRATION") == "" {
		t.Skip("set ALM_PREVIEW_INTEGRATION=1 (needs Docker and alm's proxy)")
	}
	almBin, err := exec.LookPath("alm")
	if err != nil {
		t.Skip("alm isn't on PATH")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker isn't answering")
	}
	os.MkdirAll(".test-tmp", 0o755)
	tmp, err := os.MkdirTemp(".test-tmp", "it-")
	if err != nil {
		t.Fatal(err)
	}
	tmp, _ = filepath.Abs(tmp)
	tmp, _ = filepath.EvalSymlinks(tmp)
	t.Cleanup(func() { os.RemoveAll(tmp) })
	bin := filepath.Join(tmp, "alm-preview")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := filepath.Join(tmp, "home")
	h := &harness{t: t, bin: bin, home: home,
		env: append(os.Environ(), "ALM_PLUGIN_HOME="+home, "ALM_BIN="+almBin, "NO_COLOR=1")}
	return h, tmp, almBin
}

// repoFrom copies a fixture into a new git repository, renaming its project.
func repoFrom(t *testing.T, h *harness, fixture, dir, from, to string) {
	t.Helper()
	copyTree(t, fixture, dir)
	mf := filepath.Join(dir, manifest.RepoPath)
	body, _ := os.ReadFile(mf)
	os.WriteFile(mf, []byte(strings.Replace(string(body), "name: "+from, "name: "+to, 1)), 0o644)
	gitCmd(t, dir, "init", "-q", "-b", "main")
	gitCmd(t, dir, "add", ".")
	gitCmd(t, dir, "commit", "-q", "-m", "fixture")
	m, err := manifest.Find(dir, h.home)
	if err != nil {
		t.Fatal(err)
	}
	if err := trust.Approve(h.home, m.TrustHash(), m.Name, m.Path); err != nil {
		t.Fatal(err)
	}
}

// cleanupAll removes, whatever happened, every preview the test's state
// knows (consumers first), every alm group of the given projects, and the
// shared network if the test's state says preview created it.
func cleanupAll(t *testing.T, h *harness, tmp, almBin string, projects ...string) {
	t.Cleanup(func() {
		var rows []preview.Row
		out, _ := h.run(tmp, "", "ls", "-a", "--json", "--no-memory")
		json.Unmarshal([]byte(out), &rows)
		for pass := 0; pass < 2; pass++ { // a provider's down waits for its consumers'
			for _, r := range rows {
				h.run(tmp, "", "down", r.ID, "--volumes", "--yes")
			}
		}
		groups, _ := proxyLs(almBin, "--json").Output()
		var rs []struct {
			Group string `json:"group"`
			Rules []struct {
				Group string `json:"group"`
			} `json:"rules"`
		}
		json.Unmarshal(groups, &rs)
		seen := map[string]bool{}
		for _, r := range rs {
			names := []string{r.Group}
			for _, ru := range r.Rules {
				names = append(names, ru.Group)
			}
			for _, g := range names {
				for _, p := range projects {
					if strings.HasPrefix(g, "pv-"+p+"-") && !seen[g] {
						seen[g] = true
						exec.Command(almBin, "proxy", "rm", "-q", "--group", g).Run()
					}
				}
			}
		}
	})
}

func uniq(prefix string) string {
	b := make([]byte, 3)
	rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func proxyClient(jar http.CookieJar, follow bool) *http.Client {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, _ := net.SplitHostPort(addr)
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
		},
	}
	c := &http.Client{Transport: tr, Timeout: 15 * time.Second, Jar: jar}
	if !follow {
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return c
}

// getH fetches url through alm's proxy with extra headers.
func getH(url string, hdr map[string]string) (string, error) {
	req, _ := http.NewRequest("GET", url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := proxyClient(nil, true).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), nil
}

func eventuallyH(t *testing.T, url string, hdr map[string]string, want string) {
	t.Helper()
	var last string
	for range 30 {
		body, err := getH(url, hdr)
		if err == nil && strings.Contains(body, want) {
			return
		}
		last = body
		if err != nil {
			last = err.Error()
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("%s %v never answered with %q; last: %s", url, hdr, want, last)
}

// wsFirst opens a WebSocket through alm's proxy and returns the first text
// message.
func wsFirst(host string, hdr map[string]string) (string, error) {
	conn, err := tls.Dial("tcp", "127.0.0.1:443", &tls.Config{ServerName: host, InsecureSkipVerify: true})
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	key := make([]byte, 16)
	rand.Read(key)
	req := fmt.Sprintf("GET /socket HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n",
		host, base64.StdEncoding.EncodeToString(key))
	for k, v := range hdr {
		req += k + ": " + v + "\r\n"
	}
	if _, err := conn.Write([]byte(req + "\r\n")); err != nil {
		return "", err
	}
	r := bufio.NewReader(conn)
	status, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	if !strings.Contains(status, " 101 ") {
		rest, _ := io.ReadAll(r)
		return "", fmt.Errorf("no upgrade: %s%s", status, rest)
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", err
		}
		if line == "\r\n" {
			break
		}
	}
	head := make([]byte, 2)
	if _, err := io.ReadFull(r, head); err != nil {
		return "", err
	}
	msg := make([]byte, head[1]&0x7f)
	if _, err := io.ReadFull(r, msg); err != nil {
		return "", err
	}
	return string(msg), nil
}

type groupEntry struct {
	Host   string `json:"host"`
	Source string `json:"source"`
	Target string `json:"target"`
	Group  string `json:"group"`
	Rules  []struct {
		Path   string `json:"path"`
		Target string `json:"target"`
		Group  string `json:"group"`
	} `json:"rules"`
}

func almGroup(t *testing.T, almBin, group string) []groupEntry {
	t.Helper()
	out, err := proxyLs(almBin, "--group", group, "--json").Output()
	if err != nil {
		t.Fatalf("alm proxy ls --group %s: %v", group, err)
	}
	var es []groupEntry
	if err := json.Unmarshal(out, &es); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	return es
}

func TestIntegrationRoute(t *testing.T) {
	h, tmp, almBin := setup(t)
	project := uniq("pvrt")
	repo := filepath.Join(tmp, "main")
	repoFrom(t, h, "testdata/route", repo, "routefix", project)
	feat := filepath.Join(tmp, "feat")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "feat", feat)
	mainID, featID := project+"/main", project+"/feat"
	mainHost, featHost := "main."+project+".localhost", "feat."+project+".localhost"
	cleanupAll(t, h, tmp, almBin, project)

	h.must(repo, "up")
	h.must(feat, "up")
	eventually(t, "https://"+mainHost, "web of "+mainID)
	eventually(t, "https://"+featHost, "web of "+featID)

	// Each preview's links are one group.
	g := almGroup(t, almBin, "pv-"+project+"-main")
	if len(g) != 2 || g[0].Group != "pv-"+project+"-main" {
		t.Fatalf("main's group: %+v", g)
	}

	// A link made before groups (as M1 did) is taken over once, because
	// state says preview made it.
	exec.Command(almBin, "proxy", "rm", "-q", "--group", "pv-"+project+"-feat").Run()
	for _, l := range []struct{ c, host string }{{"pv-" + project + "-feat-web-1:8080", featHost}, {"pv-" + project + "-feat-api-1:8080", "api." + featHost}} {
		if out, err := exec.Command(almBin, "proxy", "-q", "--source=docker", l.c, l.host).CombinedOutput(); err != nil {
			t.Fatalf("hand link: %v %s", err, out)
		}
	}
	stPath := filepath.Join(h.home, "state.json")
	raw, _ := os.ReadFile(stPath)
	var st map[string]any
	json.Unmarshal(raw, &st)
	st["previews"].(map[string]any)[featID].(map[string]any)["group"] = ""
	raw, _ = json.Marshal(st)
	os.WriteFile(stPath, raw, 0o644)
	h.must(feat, "up", "--no-build")
	if g := almGroup(t, almBin, "pv-"+project+"-feat"); len(g) != 2 {
		t.Fatalf("feat's links weren't taken into its group: %+v", g)
	}

	// use: the project's group, swapped in one apply each time. Before it,
	// status says nobody holds the project's address and Use can take it
	// (T-25); after, it names the holder.
	holder := func(id string) (host, by, why string) {
		var s struct {
			Host   string `json:"project_host"`
			Holder string `json:"project_holder"`
			Why    string `json:"use_why"`
		}
		json.Unmarshal([]byte(h.must(repo, "status", id, "--json")), &s)
		return s.Host, s.Holder, s.Why
	}
	if host, by, why := holder(featID); host != project+".localhost" || by != "" || why != "" {
		t.Fatalf("before use: host %q holder %q why %q", host, by, why)
	}
	h.must(repo, "use", mainID)
	if _, by, why := holder(featID); by != mainID || why != "" {
		t.Fatalf("after use: holder %q why %q", by, why)
	}
	eventually(t, "https://"+project+".localhost", "web of "+mainID)
	cur := almGroup(t, almBin, "pv-"+project+"-current")
	if len(cur) != 1 || !strings.Contains(cur[0].Target, "-main-web-1") {
		t.Fatalf("current group: %+v", cur)
	}
	h.must(repo, "use", featID)
	eventually(t, "https://"+project+".localhost", "web of "+featID)
	if cur := almGroup(t, almBin, "pv-"+project+"-current"); len(cur) != 1 || !strings.Contains(cur[0].Target, "-feat-web-1") {
		t.Fatalf("current group after the swap: %+v", cur)
	}

	// A header rule on main's own hostname sends tagged requests to feat.
	h.must(repo, "route", mainID, "--header", "X-Preview: feat", "--to", featID)
	tag := map[string]string{"X-Preview": "feat"}
	eventuallyH(t, "https://"+mainHost, tag, "web of "+featID)
	eventuallyH(t, "https://"+mainHost, nil, "web of "+mainID)
	if msg, err := wsFirst(mainHost, tag); err != nil || msg != "ws web of "+featID {
		t.Fatalf("WebSocket with the header: %q %v", msg, err)
	}
	if msg, err := wsFirst(mainHost, nil); err != nil || msg != "ws web of "+mainID {
		t.Fatalf("WebSocket without: %q %v", msg, err)
	}

	// Cookie and path rules, the path one over MCP.
	h.must(repo, "route", mainID, "--cookie", "pv=feat", "--to", featID)
	eventuallyH(t, "https://"+mainHost, map[string]string{"Cookie": "pv=feat"}, "web of "+featID)
	if out, err := h.tool("route", map[string]any{"id": mainID, "path": "/api", "to": featID + ".api"}); err != nil {
		t.Fatalf("MCP route: %v %s", err, out)
	}
	eventuallyH(t, "https://"+mainHost+"/api/x", nil, "api of "+featID+" path=/api/x")

	var rows []preview.RuleRow
	json.Unmarshal([]byte(h.must(repo, "route", "ls", "--json")), &rows)
	if len(rows) != 3 {
		t.Fatalf("route ls: %+v", rows)
	}
	for _, r := range rows {
		if !r.Live {
			t.Errorf("rule %s not live: %+v", r.ID, r)
		}
	}

	// The path rule removed behind preview's back: status notices.
	if out, err := exec.Command(almBin, "proxy", "rm", "-q", mainHost+"/api").CombinedOutput(); err != nil {
		t.Fatalf("alm proxy rm: %v %s", err, out)
	}
	var s preview.Status
	json.Unmarshal([]byte(h.must(repo, "status", mainID, "--json")), &s)
	missing := ""
	for _, g := range s.Groups {
		missing += strings.Join(g.Missing, ";")
	}
	if !strings.Contains(missing, mainHost+"/api") {
		t.Fatalf("status didn't notice the missing rule: %+v", s.Groups)
	}
	// Re-applying puts it back.
	h.must(repo, "use", featID)
	eventuallyH(t, "https://"+mainHost+"/api/x", nil, "api of "+featID)

	// Removing the header rule.
	var hdrRule string
	for _, r := range rows {
		if r.Header != nil {
			hdrRule = r.ID
		}
	}
	h.must(repo, "route", "rm", hdrRule)
	eventuallyH(t, "https://"+mainHost, tag, "web of "+mainID)

	// wire: main's web calls feat's api, after recreating only web.
	eventually(t, "https://"+mainHost+"/upstream", "web of "+mainID+" -> api of "+mainID)
	h.must(repo, "wire", mainID, "web", "--api", featID)
	eventually(t, "https://"+mainHost+"/upstream", "web of "+mainID+" -> api of "+featID)
	h.must(repo, "wire", mainID, "web", "api=-")
	eventually(t, "https://"+mainHost+"/upstream", "web of "+mainID+" -> api of "+mainID)

	// down takes the rules on or to it with it, and its group.
	h.must(tmp, "down", featID, "--volumes", "--yes")
	if g := almGroup(t, almBin, "pv-"+project+"-feat"); len(g) != 0 {
		t.Fatalf("feat's group left: %+v", g)
	}
	json.Unmarshal([]byte(h.must(repo, "route", "ls", "--json")), &rows)
	if len(rows) != 0 {
		t.Fatalf("rules left: %+v", rows)
	}
	h.must(tmp, "down", mainID, "--volumes", "--yes")
	links, _ := proxyLs(almBin, "--json").Output()
	if strings.Contains(string(links), project) {
		t.Fatalf("links left in alm:\n%s", links)
	}
	if out, _ := exec.Command("docker", "network", "inspect", "alm-pv-shared").CombinedOutput(); !sharedNetBefore && !strings.Contains(string(out), "No such network") && !strings.Contains(string(out), "not found") {
		t.Fatalf("shared network left: %s", out)
	}
}

func TestIntegrationSharedKeycloak(t *testing.T) {
	if os.Getenv("ALM_PREVIEW_KEYCLOAK") == "" {
		t.Skip("set ALM_PREVIEW_KEYCLOAK=1 too: starts a real Keycloak (about five minutes, ~600 MiB)")
	}
	h, tmp, almBin := setup(t)
	sso, app := uniq("pvsso"), uniq("pvapp")
	ssoDir := filepath.Join(tmp, "sso")
	repoFrom(t, h, "examples/shared-keycloak/sso", ssoDir, "sso", sso)
	appDir := filepath.Join(tmp, "app")
	repoFrom(t, h, "examples/shared-keycloak/app", appDir, "app", app)
	bDir := filepath.Join(tmp, "b")
	gitCmd(t, appDir, "worktree", "add", "-q", "-b", "b", bDir)
	ssoID, bID := sso+"/main", app+"/b"
	cleanupAll(t, h, tmp, almBin, sso, app)

	start := time.Now()
	out := h.must(ssoDir, "up", "--name", "main")
	t.Logf("provider up in %s:\n%s", time.Since(start).Round(time.Second), out)
	kc := "https://main." + sso + ".localhost"

	out = h.must(appDir, "up", "--name", "main", "--share", "keycloak="+ssoID)
	if strings.Contains(out, "warning") {
		t.Fatalf("consumer a: %s", out)
	}
	if res, err := h.tool("up", map[string]any{"dir": bDir, "share": []string{"keycloak=" + ssoID}}); err != nil || strings.Contains(res, "warnings") {
		t.Fatalf("consumer b over MCP: %v\n%s", err, res)
	}

	// No Keycloak of their own: the forwarder stub stands in.
	ps, _ := exec.Command("docker", "ps", "--filter", "label=com.docker.compose.project=pv-"+app+"-main", "--format", `{{.Label "com.docker.compose.service"}} {{.Image}}`).Output()
	if !strings.Contains(string(ps), "keycloak nginx:alpine") {
		t.Fatalf("consumer a's containers: %s", ps)
	}
	var shares []preview.ShareRow
	json.Unmarshal([]byte(h.must(tmp, "share", "ls", "--json")), &shares)
	if len(shares) != 1 || len(shares[0].Consumers) != 2 {
		t.Fatalf("share ls: %s", h.must(tmp, "share", "ls"))
	}
	for _, c := range shares[0].Consumers {
		if c.HookError != "" || c.Attached.IsZero() {
			t.Fatalf("on_attach for %s: %+v", c.Consumer, c)
		}
	}

	// Both sign in through Keycloak's real login form; each backend
	// exchanges the code through its forwarder.
	jar, _ := cookiejar.New(nil)
	for _, slug := range []string{"main", "b"} {
		base := "https://" + slug + "." + app + ".localhost"
		user, err := signIn(jar, base, slug == "main")
		if err != nil {
			t.Fatalf("sign-in at %s: %v", base, err)
		}
		if user != "alice" {
			t.Fatalf("signed in at %s as %q", base, user)
		}
	}

	// The provider recreated without its data (realm imported afresh) loses
	// the registrations; its up re-runs on_attach for both consumers.
	h.must(tmp, "down", ssoID)
	if r := h.must(ssoDir, "up", "--name", "main"); strings.Contains(r, "warning") {
		t.Fatalf("provider up again: %s", r)
	}
	if r := adminRedirects(t, kc); !strings.Contains(r, "main."+app) || !strings.Contains(r, "b."+app) {
		t.Fatalf("not re-attached after the provider was recreated: %s", r)
	}
	jar2, _ := cookiejar.New(nil)
	if user, err := signIn(jar2, "https://b."+app+".localhost", true); err != nil || user != "alice" {
		t.Fatalf("sign-in after the provider was recreated: %q %v", user, err)
	}

	// on_detach: b's redirect URI goes when b goes down.
	h.must(tmp, "down", bID, "--volumes", "--yes")
	redirects := adminRedirects(t, kc)
	if strings.Contains(redirects, "b."+app) || !strings.Contains(redirects, "main."+app) {
		t.Fatalf("redirect URIs after b's down: %s", redirects)
	}
	// The rest goes; nothing of the test stays in Docker or alm.
	h.must(tmp, "down", app+"/main", "--volumes", "--yes")
	h.must(tmp, "down", ssoID, "--volumes", "--yes")
	left, _ := exec.Command("docker", "ps", "-a", "--format", "{{.Names}}").Output()
	links, _ := proxyLs(almBin, "--json").Output()
	nets, _ := exec.Command("docker", "network", "ls", "--format", "{{.Name}}").Output()
	if strings.Contains(string(left), sso) || strings.Contains(string(left), app) || strings.Contains(string(links), sso) ||
		strings.Contains(string(links), app) || (!sharedNetBefore && strings.Contains(string(nets), "alm-pv-shared")) {
		t.Fatalf("left behind:\n%s\n%s\n%s", left, nets, links)
	}
	t.Logf("whole test %s", time.Since(start).Round(time.Second))
}

var actionRe = regexp.MustCompile(`<form[^>]+action="([^"]+)"`)

// signIn follows the code flow like a browser and returns the user name the
// app shows. The first sign-in fills in Keycloak's form; later ones reuse its
// session cookie (single sign-on across previews).
func signIn(jar http.CookieJar, base string, form bool) (string, error) {
	c := proxyClient(jar, true)
	resp, err := c.Get(base + "/login")
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if form {
		m := actionRe.FindSubmatch(body)
		if m == nil {
			return "", fmt.Errorf("no login form at %s: %d %.300s", resp.Request.URL, resp.StatusCode, body)
		}
		action := html.UnescapeString(string(m[1]))
		resp, err = c.PostForm(action, url.Values{"username": {"alice"}, "password": {"alice"}, "credentialId": {""}})
		if err != nil {
			return "", err
		}
		body, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	m := regexp.MustCompile(`signed in as <b>([^<]+)</b>`).FindSubmatch(body)
	if m == nil {
		return "", fmt.Errorf("not signed in, at %s: %d %.400s", resp.Request.URL, resp.StatusCode, body)
	}
	return string(m[1]), nil
}

// adminRedirects reads demo-app's redirect URIs through Keycloak's admin API.
func adminRedirects(t *testing.T, kc string) string {
	t.Helper()
	c := proxyClient(nil, true)
	resp, err := c.PostForm(kc+"/realms/master/protocol/openid-connect/token", url.Values{"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {"admin"}, "password": {"admin"}})
	if err != nil {
		t.Fatal(err)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(resp.Body).Decode(&tok)
	resp.Body.Close()
	req, _ := http.NewRequest("GET", kc+"/admin/realms/demo/clients?clientId=demo-app", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	resp, err = c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// sharedNetBefore: the shared network was there before the tests (another
// preview on this machine uses it), so they can't expect it to go.
var sharedNetBefore = exec.Command("docker", "network", "inspect", "alm-pv-shared").Run() == nil
