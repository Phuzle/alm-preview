package preview

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/state"
)

func TestHooksOf(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".alm", "preview.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("name: shop\nstart:\n  compose: [compose.yml]\nservices:\n  web: {container_port: 80, public: true}\nhooks:\n  on_purge: ./purge.sh\n  on_create: ./seed.sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ran := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	got := hooksOf(&state.Preview{Dir: dir, Manifest: path, Initialized: ran})
	if len(got) != 2 || got[0].Name != "on_create" || got[0].Run != "./seed.sh" || !got[0].Ran.Equal(ran) || got[1].Name != "on_purge" || !got[1].Ran.IsZero() {
		t.Fatalf("hooksOf = %+v", got)
	}
	if hooksOf(&state.Preview{Dir: dir}) != nil || hooksOf(&state.Preview{Dir: dir, Manifest: filepath.Join(dir, "gone.yml")}) != nil {
		t.Error("no manifest should give no hooks")
	}
}
