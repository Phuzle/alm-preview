package preview

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A service that only a profile of start.profiles enables counts: up passes
// those profiles to compose, so doctor must too.
func TestDoctorSeesProfileServices(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("no docker compose")
	}
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("compose.yml", "services:\n  web:\n    image: nginx\n  extra:\n    image: nginx\n    profiles: [more]\n")
	write(".alm/preview.yml", "name: doc\nstart:\n  compose: [compose.yml]\n  profiles: [more]\nservices:\n  web: {container_port: 80, public: true}\n  extra: {container_port: 80}\n")
	e := &Env{Home: t.TempDir()}
	for _, c := range e.Doctor(context.Background(), dir) {
		if c.Name == "services" {
			if c.Status != "ok" {
				t.Fatalf("services: %s %s", c.Status, c.Detail)
			}
			return
		}
	}
	t.Fatal("no services check")
}
