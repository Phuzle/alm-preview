package manifest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `
name: shop
start:
  compose: [docker-compose.yml]
  env_file: .env
isolate:
  image_tag: IMAGE_TAG
services:
  web:
    container_port: 8080
    port_env: WEB_PORT
    public: true
  api:
    container_port: 8080
    port_env: API_PORT
  keycloak:
    container_port: 8080
    port_env: KEYCLOAK_PORT
    shareable: true
env:
  PUBLIC_URL: "{{url.web}}"
`

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, RepoPath, sample)
	m, err := Load(p, dir, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if m.Isolate.Project != "COMPOSE_PROJECT_NAME" || m.Isolate.ImageTag != "IMAGE_TAG" {
		t.Errorf("isolate = %+v", m.Isolate)
	}
	if m.Start.Ready != "wait" || m.Start.ReadyTimeout != 300 {
		t.Errorf("ready = %q %d", m.Start.Ready, m.Start.ReadyTimeout)
	}
	if m.Public() != "web" {
		t.Errorf("public = %q", m.Public())
	}
	if got := strings.Join(m.ServiceNames(), ","); got != "api,keycloak,web" {
		t.Errorf("services = %s", got)
	}
	if m.Services["api"].Container("api") != "api" {
		t.Error("compose service should default to the name")
	}
}

func TestParseUnknownField(t *testing.T) {
	if _, err := Parse([]byte("name: x\nstrat: {}\n")); err == nil || !strings.Contains(err.Error(), "strat") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Parse([]byte("")); err == nil {
		t.Fatal("empty manifest accepted")
	}
}

func TestValidate(t *testing.T) {
	bad := `
name: Bad_Name
start: {compose: [a.yml], command: make up, ready: soon}
services:
  web: {container_port: 0, public: true, port_env: P}
  api: {container_port: 80, public: true, port_env: P}
`
	m, err := Parse([]byte(bad))
	if err != nil {
		t.Fatal(err)
	}
	m.defaults()
	err = m.Validate()
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"name", "not both", "ready", "container_port", "only one service", "same port_env"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error doesn't mention %q:\n%v", want, err)
		}
	}
	escape := "name: x\nstart: {compose: [../other.yml]}\nservices: {web: {container_port: 80}}\n"
	m, _ = Parse([]byte(escape))
	m.defaults()
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "inside the checkout") {
		t.Errorf("path escape: %v", err)
	}
}

func TestSingleServiceIsPublic(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "compose.yaml", "services: {}\n")
	p := write(t, dir, RepoPath, "name: one\nservices:\n  app: {container_port: 80}\n")
	m, err := Load(p, dir, "repo")
	if err != nil {
		t.Fatal(err)
	}
	if m.Public() != "app" {
		t.Errorf("public = %q", m.Public())
	}
	if len(m.Start.Compose) != 1 || m.Start.Compose[0] != "compose.yaml" {
		t.Errorf("compose not found: %v", m.Start.Compose)
	}
}

func TestTrustHash(t *testing.T) {
	a, _ := Parse([]byte(sample))
	b, _ := Parse([]byte(sample + "match: [github.com/acme/shop]\n"))
	if a.TrustHash() != b.TrustHash() {
		t.Error("match changed the trust hash")
	}
	c, _ := Parse([]byte(strings.Replace(sample, "compose: [docker-compose.yml]", "command: make up", 1)))
	if a.TrustHash() == c.TrustHash() {
		t.Error("start.command didn't change the trust hash")
	}
	d, _ := Parse([]byte(strings.Replace(sample, "{{url.web}}", "{{url.api}}", 1)))
	if a.TrustHash() == d.TrustHash() {
		t.Error("env didn't change the trust hash")
	}
	if !strings.Contains(c.TrustedYAML(), "make up") {
		t.Error("TrustedYAML misses the command")
	}
}

func gitInit(t *testing.T, dir string, remote string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", remote}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestFind(t *testing.T) {
	home := t.TempDir()
	repo := t.TempDir()
	gitInit(t, repo, "git@github.com:Acme/Shop.git")
	write(t, repo, "docker-compose.yml", "services: {}\n")
	sub := filepath.Join(repo, "deep", "dir")
	os.MkdirAll(sub, 0o755)

	if _, err := Find(sub, home); err == nil {
		t.Fatal("found a manifest that isn't there")
	}

	local := strings.Replace(sample, "name: shop\n", "match: [github.com/acme/shop]\n", 1)
	write(t, home, "projects/shop.yml", local)
	write(t, home, "projects/other.yml", "match: [github.com/acme/other]\nservices: {x: {container_port: 1}}\n")
	m, err := Find(sub, home)
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "local" || m.Name != "shop" {
		t.Errorf("local manifest: source %q name %q", m.Source, m.Name)
	}
	if real, _ := filepath.EvalSymlinks(repo); m.Root != repo && m.Root != real {
		t.Errorf("root = %q", m.Root)
	}

	write(t, repo, RepoPath, strings.Replace(sample, "name: shop", "name: shop-repo", 1))
	m, err = Find(sub, home)
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "repo" || m.Name != "shop-repo" {
		t.Errorf("repo manifest should win: %q %q", m.Source, m.Name)
	}
}

func TestDraft(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "docker-compose.yml", `
services:
  web:
    image: nginx
    ports: ["${WEB_PORT:-8080}:80"]
    environment:
      API_URL: http://localhost:8081
  api:
    image: api
    ports:
      - "127.0.0.1:${API_PORT:-8081}:3000/tcp"
      - target: 9229
        published: "${API_DEBUG_PORT:-9229}"
  db:
    image: postgres
    ports: ["5432:5432"]
`)
	write(t, dir, ".env", "CALLBACK=http://localhost:8080/cb\n")
	d, err := MakeDraft(dir, "shop", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]DraftService{}
	for _, s := range d.Services {
		got[s.PortEnv] = s
	}
	if s := got["WEB_PORT"]; s.Name != "web" || s.ContainerPort != 80 || s.DefaultPort != 8080 {
		t.Errorf("web = %+v", s)
	}
	if s := got["API_PORT"]; s.Name != "api" || s.ContainerPort != 3000 {
		t.Errorf("api = %+v", s)
	}
	if s := got["API_DEBUG_PORT"]; s.Name != "api-api-debug-port" || s.ComposeService != "api" || s.ContainerPort != 9229 {
		t.Errorf("api debug = %+v", s)
	}
	warn := strings.Join(d.Warnings, "\n")
	for _, want := range []string{"fixed port (5432:5432)", "localhost:8081", "localhost:8080/cb"} {
		if !strings.Contains(warn, want) {
			t.Errorf("warnings miss %q:\n%s", want, warn)
		}
	}

	// The draft must load as a manifest.
	p := write(t, dir, RepoPath, d.YAML(nil))
	m, err := Load(p, dir, "repo")
	if err != nil {
		t.Fatalf("draft doesn't load: %v\n%s", err, d.YAML(nil))
	}
	if m.Public() != "web" || m.Start.EnvFile != ".env" {
		t.Errorf("public %q env_file %q", m.Public(), m.Start.EnvFile)
	}
}

func TestFindNested(t *testing.T) {
	repo := t.TempDir()
	gitInit(t, repo, "https://github.com/acme/mono")
	write(t, repo, "apps/hello/compose.yaml", "services: {}\n")
	write(t, repo, "apps/hello/"+RepoPath, "name: hello\nservices:\n  web: {container_port: 80}\n")
	m, err := Find(filepath.Join(repo, "apps", "hello"), "")
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(repo)
	if m.Root != filepath.Join(real, "apps", "hello") || m.Checkout != real {
		t.Errorf("root %q checkout %q", m.Root, m.Checkout)
	}
	if _, err := Find(repo, ""); err == nil {
		t.Error("a nested manifest applied to the repository root")
	}
}

func TestValidateM2(t *testing.T) {
	m, err := Parse([]byte(`name: shop
start: {compose: [c.yml]}
ca_env: NODE_EXTRA_CA_CERTS
services:
  web: {container_port: 80, public: true, public_names: true, upstreams: {api: API_UPSTREAM}}
  keycloak: {container_port: 8080, stub: inert, skip_with: [kcdb], consume_env: {OIDC: "{{shared.url}}"}}
hooks:
  on_attach: ./attach.sh add
`))
	if err != nil {
		t.Fatal(err)
	}
	m.defaults()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if m.Hook("on_attach") != "./attach.sh add" || m.Hook("on_detach") != "" {
		t.Errorf("hooks: %v", m.Hooks)
	}
	h := m.TrustHash()
	m.Hooks["on_attach"] = "./attach.sh add --other"
	if m.TrustHash() == h {
		t.Error("a changed hook kept the trust hash")
	}
	m.Hooks["on_attach"] = "./attach.sh add"
	m.Services["keycloak"].Stub = "magic"
	m.Services["web"].Upstreams["api"] = ""
	m.Hooks["on_boot"] = "x"
	err = m.Validate()
	for _, want := range []string{"stub is forwarder or inert", "upstreams.api", "hooks.on_boot"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
}

func TestVolumesM4(t *testing.T) {
	a, _ := Parse([]byte(sample))
	b, err := Parse([]byte(sample + "volumes:\n  pgdata: {copy: true}\n  cache: {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	b.defaults()
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := b.CopyableVolumes(); len(got) != 1 || got[0] != "pgdata" {
		t.Errorf("copyable: %v", got)
	}
	if a.TrustHash() == b.TrustHash() {
		t.Error("a copyable volume didn't change the trust hash")
	}
	// A volume without copy changes nothing, so older approvals hold.
	c, _ := Parse([]byte(sample + "volumes:\n  cache: {}\n"))
	if a.TrustHash() != c.TrustHash() {
		t.Error("a volume without copy changed the trust hash")
	}
	if !strings.Contains(b.TrustedYAML(), "pgdata") {
		t.Error("TrustedYAML misses the copyable volume")
	}
	d, _ := Parse([]byte(sample + "volumes:\n  _bad: {copy: true}\n  empty:\n"))
	d.defaults()
	err = d.Validate()
	for _, want := range []string{"volumes._bad", "volumes.empty is empty"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
	if _, err := Parse([]byte(sample + "volumes:\n  pgdata: {copy: true, size: 1}\n")); err == nil {
		t.Error("unknown volume key accepted")
	}
}

func TestHostAndOverrides(t *testing.T) {
	m := &Manifest{Name: "app", Source: "repo", Start: Start{Compose: []string{"c.yml"}, Overrides: []string{"x.yml"}, Ready: "wait"},
		Services: map[string]*Service{"kc": {ContainerPort: 80, Host: "Bad_Host"}}}
	err := m.Validate()
	if err == nil || !strings.Contains(err.Error(), "start.overrides is for a manifest kept outside") || !strings.Contains(err.Error(), "services.kc.host") {
		t.Fatalf("Validate: %v", err)
	}
	m.Source, m.Start.Overrides, m.Services["kc"].Host = "local", []string{"../x.yml"}, "keycloak"
	if err := m.Validate(); err == nil || !strings.Contains(err.Error(), "inside the manifest's folder") {
		t.Fatalf("Validate: %v", err)
	}

	dir := t.TempDir()
	m.Path, m.Start.Overrides = filepath.Join(dir, "app.yml"), []string{"app/o.yml"}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := m.FixedHost("kc"); got != "keycloak.app.localhost" {
		t.Fatalf("FixedHost = %q", got)
	}
	if f := m.ComposeFiles(); len(f) != 2 || f[1] != filepath.Join(dir, "app", "o.yml") {
		t.Fatalf("ComposeFiles = %v", f)
	}
	os.MkdirAll(filepath.Join(dir, "app"), 0o755)
	os.WriteFile(filepath.Join(dir, "app", "o.yml"), []byte("a"), 0o644)
	h1 := m.TrustHash()
	os.WriteFile(filepath.Join(dir, "app", "o.yml"), []byte("b"), 0o644)
	if m.TrustHash() == h1 {
		t.Fatal("an override's content isn't part of the trust hash")
	}
}

func TestDataAreas(t *testing.T) {
	m, err := Parse([]byte(`name: shop
start: {compose: [c.yml]}
services:
  web: {container_port: 80, public: true}
  pg:
    container_port: 5432
    data:
      - {kind: postgres, name: "shop_{{preview.key}}"}
      - {kind: vault, name: "secret/shop/{{preview.slug}}"}
`))
	if err != nil {
		t.Fatal(err)
	}
	m.defaults()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if d := m.Services["pg"].Data; len(d) != 2 || d[0].Kind != "postgres" || d[1].Name != "secret/shop/{{preview.slug}}" {
		t.Errorf("data: %+v", d)
	}
	h := m.TrustHash()
	m.Services["pg"].Data = append(m.Services["pg"].Data, DataArea{Kind: "oracle", Name: " "})
	if m.TrustHash() != h {
		t.Error("data: names no code, so it isn't covered by trust")
	}
	err = m.Validate()
	for _, want := range []string{"data[2].kind is one of postgres", "data[2].name is missing"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
}
