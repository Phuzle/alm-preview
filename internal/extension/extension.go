// Package extension installs the browser extension: from the Chrome Web Store
// into a browser profile the user picks, or unpacked from a folder this
// plugin keeps up to date.
package extension

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// StoreID is the extension's ID in the Chrome Web Store (unlisted).
const StoreID = "ljcdbmhjjdimgnpdkfaaehmmomlnkdee"

// UnpackedID is the unpacked build's ID, fixed by the key in its manifest.
const UnpackedID = "ocibkcmekoflmdfahcmmldnhlhpbpejn"

// StoreURL is the store page that installs it.
const StoreURL = "https://chromewebstore.google.com/detail/" + StoreID

// ZipName is the unpacked build in a release archive.
const ZipName = "alm-preview-extension.zip"

// Browser is a Chromium-based browser that can run the extension.
type Browser struct {
	Key     string   // chrome, beta, chromium, brave, edge
	Name    string   // for messages
	MacApp  string   // the app's name for `open -a`
	MacData string   // under ~/Library/Application Support
	Linux   []string // programs to try
	LinData string   // under ~/.config
}

// Browsers are the ones this knows, in the order they're tried by default.
var Browsers = []Browser{
	{"chrome", "Google Chrome", "Google Chrome", "Google/Chrome", []string{"google-chrome", "google-chrome-stable"}, "google-chrome"},
	{"beta", "Google Chrome Beta", "Google Chrome Beta", "Google/Chrome Beta", []string{"google-chrome-beta"}, "google-chrome-beta"},
	{"chromium", "Chromium", "Chromium", "Chromium", []string{"chromium", "chromium-browser"}, "chromium"},
	{"brave", "Brave", "Brave Browser", "BraveSoftware/Brave-Browser", []string{"brave-browser", "brave"}, "BraveSoftware/Brave-Browser"},
	{"edge", "Microsoft Edge", "Microsoft Edge", "Microsoft Edge", []string{"microsoft-edge", "microsoft-edge-stable"}, "microsoft-edge"},
}

// FindBrowser returns the browser named key ("" is the first installed).
func FindBrowser(key string) (Browser, error) {
	if key == "" {
		for _, b := range Browsers {
			if b.Installed() {
				return b, nil
			}
		}
		return Browser{}, errors.New("no Chrome, Chromium, Brave or Edge found; name one with --browser")
	}
	var keys []string
	for _, b := range Browsers {
		if b.Key == key || strings.EqualFold(b.Name, key) {
			return b, nil
		}
		keys = append(keys, b.Key)
	}
	return Browser{}, fmt.Errorf("unknown browser %q: one of %s", key, strings.Join(keys, ", "))
}

// DataDir is the browser's user-data folder.
func (b Browser) DataDir() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", filepath.FromSlash(b.MacData))
	}
	return filepath.Join(home, ".config", filepath.FromSlash(b.LinData))
}

// Installed says whether the browser is on this machine.
func (b Browser) Installed() bool {
	if runtime.GOOS == "darwin" {
		for _, d := range []string{"/Applications", filepath.Join(os.Getenv("HOME"), "Applications")} {
			if _, err := os.Stat(filepath.Join(d, b.MacApp+".app")); err == nil {
				return true
			}
		}
		return false
	}
	return b.linuxBin() != ""
}

func (b Browser) linuxBin() string {
	for _, n := range b.Linux {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

// Profile is one of a browser's profiles.
type Profile struct {
	Dir   string `json:"dir"`   // folder name: Default, Profile 1, …
	Name  string `json:"name"`  // as the browser shows it
	Email string `json:"email"` // the signed-in account, if any
}

// Profiles reads the browser's profiles from its Local State file.
func (b Browser) Profiles() ([]Profile, error) {
	data, err := os.ReadFile(filepath.Join(b.DataDir(), "Local State"))
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, fmt.Errorf("can't read %s's profiles (macOS may need this terminal allowed under Privacy & Security); name the profile's folder with --profile, e.g. Default or \"Profile 1\"", b.Name)
		}
		return nil, fmt.Errorf("can't read %s's profiles: %w", b.Name, err)
	}
	return ParseProfiles(data)
}

// ParseProfiles reads profiles from a Local State file's contents.
func ParseProfiles(localState []byte) ([]Profile, error) {
	var ls struct {
		Profile struct {
			InfoCache map[string]struct {
				Name     string `json:"name"`
				UserName string `json:"user_name"`
			} `json:"info_cache"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(localState, &ls); err != nil {
		return nil, fmt.Errorf("reading Local State: %w", err)
	}
	var out []Profile
	for dir, p := range ls.Profile.InfoCache {
		out = append(out, Profile{Dir: dir, Name: p.Name, Email: p.UserName})
	}
	sort.Slice(out, func(i, j int) bool { return profileOrder(out[i].Dir) < profileOrder(out[j].Dir) })
	return out, nil
}

func profileOrder(dir string) int {
	if dir == "Default" {
		return -1
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(dir, "Profile "))
	return n
}

// PickProfile finds want among ps by folder, name or email (case ignored).
// With want empty it returns the only profile, or an error listing them.
func PickProfile(ps []Profile, want string) (Profile, error) {
	if want == "" {
		if len(ps) == 1 {
			return ps[0], nil
		}
		return Profile{}, fmt.Errorf("pick a profile with --profile:\n%s", ListProfiles(ps))
	}
	var hits []Profile
	for _, p := range ps {
		if strings.EqualFold(p.Dir, want) || strings.EqualFold(p.Name, want) || (p.Email != "" && strings.EqualFold(p.Email, want)) {
			hits = append(hits, p)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return Profile{}, fmt.Errorf("no profile %q:\n%s", want, ListProfiles(ps))
	default:
		return Profile{}, fmt.Errorf("%q matches more than one profile; give its folder:\n%s", want, ListProfiles(hits))
	}
}

// ListProfiles formats ps one per line.
func ListProfiles(ps []Profile) string {
	var b strings.Builder
	for _, p := range ps {
		fmt.Fprintf(&b, "  %-12s %s", p.Dir, p.Name)
		if p.Email != "" {
			fmt.Fprintf(&b, " (%s)", p.Email)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// OpenArgs is the command that opens url in the browser's profile dir.
func (b Browser) OpenArgs(profileDir, url string) ([]string, error) {
	args := []string{"--profile-directory=" + profileDir, url}
	if runtime.GOOS == "darwin" {
		return append([]string{"open", "-na", b.MacApp, "--args"}, args...), nil
	}
	bin := b.linuxBin()
	if bin == "" {
		return nil, fmt.Errorf("%s isn't installed", b.Name)
	}
	return append([]string{bin}, args...), nil
}

// Open opens url in the browser's profile dir, in the background.
func (b Browser) Open(profileDir, url string) error {
	args, err := b.OpenArgs(profileDir, url)
	if err != nil {
		return err
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		return cmd.Wait()
	}
	return cmd.Process.Release()
}

// ---- the unpacked copy ----

// Dir is where the unpacked extension lives, in the plugin's home: a fixed
// folder, so the browser keeps loading it across updates.
func Dir(home string) string { return filepath.Join(home, "extension") }

// marker says the folder is ours to refresh on updates.
const marker = ".alm-preview"

// Source finds the unpacked build in the plugin's files (pluginDir): the
// release's zip, or in a clone the built zip or extension/dist.
func Source(pluginDir string) (string, error) {
	for _, p := range []string{
		filepath.Join(pluginDir, ZipName),
		filepath.Join(pluginDir, "build", ZipName),
		filepath.Join(pluginDir, "extension", "dist"),
	} {
		if st, err := os.Stat(p); err == nil && (st.IsDir() || st.Mode().IsRegular()) {
			if st.IsDir() {
				if _, err := os.Stat(filepath.Join(p, "manifest.json")); err != nil {
					continue
				}
			}
			return p, nil
		}
	}
	return "", fmt.Errorf("no extension build in %s (a clone needs `make extension`)", pluginDir)
}

// Version reads the version in dir/manifest.json ("" if none).
func Version(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return ""
	}
	var m struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(b, &m)
	return m.Version
}

// Installed says whether home has an unpacked copy this plugin manages.
func Installed(home string) bool {
	_, err := os.Stat(filepath.Join(Dir(home), marker))
	return err == nil
}

// Unpack replaces home's unpacked copy with src (a zip or a folder) and
// returns the new version. The folder is swapped whole, so the browser never
// sees half of it.
func Unpack(home, src string) (string, error) {
	dst := Dir(home)
	tmp, err := os.MkdirTemp(home, ".extension-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		err = copyDir(src, tmp)
	} else {
		err = unzip(src, tmp)
	}
	if err != nil {
		return "", err
	}
	v := Version(tmp)
	if v == "" {
		return "", fmt.Errorf("%s has no manifest.json with a version", src)
	}
	if err := os.WriteFile(filepath.Join(tmp, marker), []byte("managed by alm-preview; replaced on updates\n"), 0o644); err != nil {
		return "", err
	}
	old := dst + ".old"
	os.RemoveAll(old)
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Rename(old, dst)
		return "", err
	}
	os.RemoveAll(old)
	return v, nil
}

func unzip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		name := filepath.Clean(filepath.FromSlash(f.Name))
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return fmt.Errorf("%s: bad path %q", src, f.Name)
		}
		p := filepath.Join(dst, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		err = writeFile(p, rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(t, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return writeFile(t, f)
	})
}

func writeFile(p string, r io.Reader) error {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Newer says whether version a is later than b (dotted numbers).
func Newer(a, b string) bool {
	if a == "" {
		return false
	}
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}
