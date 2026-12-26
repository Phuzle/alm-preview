package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/phuzle/alm-preview/internal/extension"
)

func TestStoreOrigin(t *testing.T) {
	if !slices.Contains(Origins(), "chrome-extension://"+extension.StoreID) {
		t.Fatal("the Web Store build's origin isn't allowed")
	}
}

func TestHealthReportsUnpackedVersion(t *testing.T) {
	home := t.TempDir()
	s := New(nil, home, Origins(), "0.6.0")
	get := func() map[string]any {
		rec := httptest.NewRecorder()
		s.health(rec, httptest.NewRequest("GET", "/api/health", nil))
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}
	if _, ok := get()["extension"]; ok {
		t.Fatal("extension version without an unpacked copy")
	}
	dist := t.TempDir()
	os.WriteFile(filepath.Join(dist, "manifest.json"), []byte(`{"version":"0.6.0"}`), 0o644)
	if _, err := extension.Unpack(home, dist); err != nil {
		t.Fatal(err)
	}
	if v := get()["extension"]; v != "0.6.0" {
		t.Fatalf("extension version: %v", v)
	}
}
