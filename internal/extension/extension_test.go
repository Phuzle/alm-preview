package extension

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const localState = `{"profile":{"info_cache":{
  "Profile 2":{"name":"Work","user_name":"me@work.example"},
  "Default":{"name":"Personal","user_name":""},
  "Profile 10":{"name":"Testing","user_name":"t@example.com"}}}}`

func TestProfiles(t *testing.T) {
	ps, err := ParseProfiles([]byte(localState))
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, p := range ps {
		dirs = append(dirs, p.Dir)
	}
	if strings.Join(dirs, ",") != "Default,Profile 2,Profile 10" {
		t.Fatalf("order: %v", dirs)
	}
	for _, want := range []string{"work", "Profile 2", "ME@work.example"} {
		if p, err := PickProfile(ps, want); err != nil || p.Dir != "Profile 2" {
			t.Errorf("%q: %v %v", want, p, err)
		}
	}
	if _, err := PickProfile(ps, ""); err == nil || !strings.Contains(err.Error(), "Personal") {
		t.Errorf("no choice with three profiles should list them: %v", err)
	}
	if _, err := PickProfile(ps, "nope"); err == nil {
		t.Error("unknown profile accepted")
	}
	if p, err := PickProfile(ps[:1], ""); err != nil || p.Dir != "Default" {
		t.Errorf("only profile: %v %v", p, err)
	}
}

func TestFindBrowser(t *testing.T) {
	if b, err := FindBrowser("brave"); err != nil || b.Name != "Brave" {
		t.Fatal(b, err)
	}
	if _, err := FindBrowser("netscape"); err == nil {
		t.Fatal("unknown browser accepted")
	}
	b, _ := FindBrowser("chrome")
	args, err := b.OpenArgs("Profile 2", StoreURL)
	if runtime.GOOS == "darwin" {
		if err != nil || strings.Join(args, "|") != "open|-na|Google Chrome|--args|--profile-directory=Profile 2|"+StoreURL {
			t.Fatalf("%q %v", args, err)
		}
	}
}

func manifest(v string) string { return `{"manifest_version":3,"name":"x","version":"` + v + `"}` }

func TestUnpack(t *testing.T) {
	home := t.TempDir()
	// from a folder (a clone's extension/dist)
	dist := filepath.Join(t.TempDir(), "dist")
	os.MkdirAll(filepath.Join(dist, "icons"), 0o755)
	os.WriteFile(filepath.Join(dist, "manifest.json"), []byte(manifest("0.5.0")), 0o644)
	os.WriteFile(filepath.Join(dist, "icons", "16.png"), []byte("png"), 0o644)
	os.WriteFile(filepath.Join(dist, "old.js"), []byte("gone later"), 0o644)
	if Installed(home) {
		t.Fatal("installed before unpacking")
	}
	if v, err := Unpack(home, dist); err != nil || v != "0.5.0" {
		t.Fatal(v, err)
	}
	if !Installed(home) || Version(Dir(home)) != "0.5.0" {
		t.Fatal("not installed after unpacking")
	}
	if _, err := os.Stat(filepath.Join(Dir(home), "icons", "16.png")); err != nil {
		t.Fatal(err)
	}
	// from a zip (a release), replacing the folder whole
	zp := filepath.Join(t.TempDir(), ZipName)
	f, _ := os.Create(zp)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("manifest.json")
	w.Write([]byte(manifest("0.6.0")))
	w, _ = zw.Create("popup.js")
	w.Write([]byte("js"))
	zw.Close()
	f.Close()
	if v, err := Unpack(home, zp); err != nil || v != "0.6.0" {
		t.Fatal(v, err)
	}
	if _, err := os.Stat(filepath.Join(Dir(home), "old.js")); err == nil {
		t.Error("files of the old version left behind")
	}
	ents, _ := os.ReadDir(home)
	if len(ents) != 1 {
		t.Errorf("temporary folders left in home: %v", ents)
	}
	// a zip with a path outside the folder
	bad := filepath.Join(t.TempDir(), "bad.zip")
	f, _ = os.Create(bad)
	zw = zip.NewWriter(f)
	w, _ = zw.Create("../evil")
	w.Write([]byte("x"))
	zw.Close()
	f.Close()
	if _, err := Unpack(home, bad); err == nil {
		t.Error("zip with ../ accepted")
	}
	if Version(Dir(home)) != "0.6.0" {
		t.Error("a failed unpack changed the installed copy")
	}
}

func TestSource(t *testing.T) {
	dir := t.TempDir()
	if _, err := Source(dir); err == nil {
		t.Fatal("found a build in an empty folder")
	}
	os.MkdirAll(filepath.Join(dir, "extension", "dist"), 0o755)
	if _, err := Source(dir); err == nil {
		t.Fatal("dist without a manifest accepted")
	}
	os.WriteFile(filepath.Join(dir, "extension", "dist", "manifest.json"), []byte(manifest("1.0.0")), 0o644)
	if p, _ := Source(dir); !strings.HasSuffix(p, filepath.Join("extension", "dist")) {
		t.Fatal(p)
	}
	os.WriteFile(filepath.Join(dir, ZipName), []byte("zip"), 0o644)
	if p, _ := Source(dir); filepath.Base(p) != ZipName {
		t.Fatalf("the release's zip should win: %s", p)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.6.0", "0.5.9", true}, {"0.10.0", "0.9.0", true}, {"0.6.0", "0.6.0", false}, {"0.5.0", "0.6.0", false}, {"", "0.1.0", false}} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
