package web

import (
	"os"
	"testing"
)

// CI and the release build the app first and set ALM_PREVIEW_REQUIRE_WEB=1,
// so a release can't ship without the dashboard.
func TestEmbedHasTheApp(t *testing.T) {
	if os.Getenv("ALM_PREVIEW_REQUIRE_WEB") != "1" {
		t.Skip("set ALM_PREVIEW_REQUIRE_WEB=1 after building web/ to check the embed")
	}
	if !Built() {
		t.Fatal("web/dist/app/index.html isn't embedded: build the app first (cd web && bun install && bun run build)")
	}
}
