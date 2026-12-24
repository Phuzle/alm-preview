package override

import (
	"os"
	"strings"
	"testing"
)

var cfgJSON = `{"services":{
 "keycloak":{"networks":{"default":null},"ports":[{"target":8080}]},
 "kcdb":{"networks":{"back":null}},
 "api":{"networks":{"default":null}},
 "web":{}
}}`

func spec() Spec {
	return Spec{
		Label: "alm.preview", PreviewID: "shop/checkout", Network: "alm-pv-shared",
		Replace:     map[string]Replacement{"keycloak": {Stub: Forwarder, Listen: 8080, Alias: "keycloak.sso-main", Port: 8080}},
		Inert:       []string{"kcdb"},
		PublicNames: []string{"api"},
		SharedHosts: []string{"keycloak.main.sso.localhost"},
		CAFile:      "/Users/x/.config/alm/proxy/ca.pem",
		CAEnv:       "NODE_EXTRA_CA_CERTS",
	}
}

func TestGenerate(t *testing.T) {
	cfg, err := ParseConfig([]byte(cfgJSON))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(cfg, spec())
	if err != nil {
		t.Fatal(err)
	}
	if p := os.Getenv("OVERRIDE_DUMP"); p != "" {
		os.WriteFile(p, []byte(out), 0o644)
	}
	for _, want := range []string{
		`alm.preview: "shop/checkout"`,
		"image: nginx:alpine",
		"ports: !reset []",
		"volumes: !reset []",
		"environment: !reset {}",
		"build: !reset null",
		`test: ["CMD", "nc", "-z", "keycloak.sso-main", "8080"]`,
		"set $$upstream keycloak.sso-main:8080;",
		"proxy_pass $$upstream;",
		"listen 8080;",
		"image: busybox:latest",
		`- "keycloak.main.sso.localhost:host-gateway"`,
		`- "/Users/x/.config/alm/proxy/ca.pem:/etc/alm-preview/ca.pem:ro"`,
		`NODE_EXTRA_CA_CERTS: "/etc/alm-preview/ca.pem"`,
		"external: true",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// The forwarder keeps its own network and joins the shared one.
	kc := section(out, "  keycloak:")
	if !strings.Contains(kc, "default: {}") || !strings.Contains(kc, "alm-pv-shared: {}") {
		t.Errorf("keycloak networks:\n%s", kc)
	}
	// An inert stub joins nothing; web is only labelled.
	if strings.Contains(section(out, "  kcdb:"), "networks:") {
		t.Errorf("kcdb joined a network:\n%s", out)
	}
	if web := section(out, "  web:"); strings.Contains(web, "networks") || strings.Contains(web, "image") || !strings.Contains(web, "labels") {
		t.Errorf("web should only be labelled:\n%s", web)
	}
}

func TestGenerateJoinKeepsOwnNetworks(t *testing.T) {
	cfg, _ := ParseConfig([]byte(cfgJSON))
	out, err := Generate(cfg, Spec{Network: "alm-pv-shared", Join: map[string]string{"kcdb": "kcdb.sso-main"}, Consumers: []string{"web"}})
	if err != nil {
		t.Fatal(err)
	}
	db := section(out, "  kcdb:")
	if !strings.Contains(db, "back: {}") || !strings.Contains(db, `aliases: ["kcdb.sso-main"]`) || strings.Contains(db, "default") {
		t.Errorf("kcdb:\n%s", db)
	}
	if web := section(out, "  web:"); !strings.Contains(web, "default: {}") || !strings.Contains(web, "alm-pv-shared: {}") {
		t.Errorf("web (no networks of its own) must keep default:\n%s", web)
	}
	if strings.Contains(out, "configs:") {
		t.Errorf("no forwarder, no configs:\n%s", out)
	}
}

func TestGenerateErrors(t *testing.T) {
	cfg, _ := ParseConfig([]byte(cfgJSON))
	if _, err := Generate(cfg, Spec{Replace: map[string]Replacement{"nope": {Stub: Inert}}}); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown service: %v", err)
	}
	if _, err := Generate(cfg, Spec{Replace: map[string]Replacement{"api": {Stub: "magic"}}}); err == nil {
		t.Error("bad stub accepted")
	}
	if _, err := Generate(cfg, Spec{Replace: map[string]Replacement{"api": {Stub: Forwarder}}}); err == nil {
		t.Error("forwarder without a target accepted")
	}
}

func TestNoNetworkWhenNotSharing(t *testing.T) {
	cfg, _ := ParseConfig([]byte(cfgJSON))
	out, _ := Generate(cfg, Spec{Label: "alm.preview", PreviewID: "a/b", Network: "alm-pv-shared"})
	if strings.Contains(out, "networks:") {
		t.Errorf("labels only:\n%s", out)
	}
}

// section is the block of out starting at the line head, up to the next line
// with the same or less indent.
func section(out, head string) string {
	i := strings.Index(out, "\n"+head+"\n")
	if i < 0 {
		return ""
	}
	rest := out[i+1:]
	ind := len(head) - len(strings.TrimLeft(head, " "))
	lines := strings.Split(rest, "\n")
	end := 1
	for end < len(lines) {
		l := lines[end]
		if l != "" && len(l)-len(strings.TrimLeft(l, " ")) <= ind {
			break
		}
		end++
	}
	return strings.Join(lines[:end], "\n")
}
