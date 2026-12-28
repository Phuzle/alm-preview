package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/phuzle/alm-preview/internal/extension"
	"github.com/phuzle/alm-preview/internal/pairing"
)

// pluginDir is where this plugin's files are: ALM_PLUGIN_DIR, or the
// program's own folder.
func pluginDir() string {
	if d := os.Getenv("ALM_PLUGIN_DIR"); d != "" {
		return d
	}
	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

func extensionCmd(home string, rest []string) error {
	sub := "status"
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		sub, rest = rest[0], rest[1:]
	}
	switch sub {
	case "status":
		f, err := parse(rest, "json", "")
		if err != nil {
			return err
		}
		return extensionStatus(home, f.bools["json"])
	case "profiles":
		f, err := parse(rest, "json", "browser")
		if err != nil {
			return err
		}
		b, err := extension.FindBrowser(f.str("browser"))
		if err != nil {
			return err
		}
		ps, err := b.Profiles()
		if err != nil {
			return err
		}
		if f.bools["json"] {
			return printJSON(ps)
		}
		fmt.Printf("%s profiles:\n%s\n", b.Name, extension.ListProfiles(ps))
		return nil
	case "install":
		f, err := parse(rest, "unpacked print"+commonOpts, "browser profile")
		if err != nil {
			return err
		}
		common(nil, f)
		return extensionInstall(home, f.str("browser"), f.str("profile"), f.bools["unpacked"], f.bools["print"])
	case "update":
		f, err := parse(rest, commonOpts, "")
		if err != nil {
			return err
		}
		if err := f.maxArgs(0); err != nil {
			return err
		}
		common(nil, f)
		return extensionRefresh(home, false)
	default:
		return fmt.Errorf("unknown: extension %s (status, profiles, install, update)", sub)
	}
}

func extensionStatus(home string, asJSON bool) error {
	type status struct {
		StoreID     string `json:"store_id"`
		StoreURL    string `json:"store_url"`
		Unpacked    bool   `json:"unpacked"`
		Folder      string `json:"folder,omitempty"`
		Version     string `json:"version,omitempty"`
		Available   string `json:"available,omitempty"`
		PairedCount int    `json:"paired"`
	}
	s := status{StoreID: extension.StoreID, StoreURL: extension.StoreURL, Unpacked: extension.Installed(home)}
	if s.Unpacked {
		s.Folder = extension.Dir(home)
		s.Version = extension.Version(s.Folder)
	}
	if src, err := extension.Source(pluginDir()); err == nil {
		s.Available = sourceVersion(home, src)
	}
	if toks, err := (pairing.Store{Home: home}).List(); err == nil {
		s.PairedCount = len(toks)
	}
	if asJSON {
		return printJSON(s)
	}
	fmt.Printf("Chrome Web Store: %s (updates itself)\n", s.StoreURL)
	if s.Unpacked {
		fmt.Printf("unpacked copy:    %s, version %s; updated with the plugin, and the extension reloads itself\n", s.Folder, s.Version)
	} else {
		fmt.Println("unpacked copy:    none (`alm pv extension install --unpacked` makes one)")
	}
	if s.Available != "" {
		fmt.Printf("this plugin has:  %s\n", s.Available)
	}
	fmt.Printf("paired browsers:  %d (`alm pv pair ls`)\n", s.PairedCount)
	return nil
}

// sourceVersion reads the version of an unpacked build (a zip or folder).
func sourceVersion(home, src string) string {
	if st, err := os.Stat(src); err == nil && st.IsDir() {
		return extension.Version(src)
	}
	tmp, err := os.MkdirTemp("", "pvext-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(tmp)
	v, err := extension.Unpack(tmp, src)
	if err != nil {
		return ""
	}
	return v
}

func extensionInstall(home, browser, profile string, unpacked, print bool) error {
	b, err := extension.FindBrowser(browser)
	if err != nil {
		return err
	}
	p, err := chooseProfile(b, profile)
	if err != nil {
		return err
	}
	url := extension.StoreURL
	if unpacked {
		src, err := extension.Source(pluginDir())
		if err != nil {
			return err
		}
		v, err := extension.Unpack(home, src)
		if err != nil {
			return err
		}
		fmt.Printf("unpacked version %s into %s\n", v, extension.Dir(home))
		url = "chrome://extensions"
	}
	if print {
		args, err := b.OpenArgs(p.Dir, url)
		if err != nil {
			return err
		}
		fmt.Println(shellJoin(args))
		return nil
	}
	if err := b.Open(p.Dir, url); err != nil {
		return fmt.Errorf("opening %s: %w", b.Name, err)
	}
	who := p.Name
	if who == "" {
		who = p.Dir
	}
	if unpacked {
		fmt.Printf(`Opened %s's extensions page in %s (if it didn't, go to chrome://extensions).
1. Turn on Developer mode.
2. Click Load unpacked and choose %s
3. Run `+"`alm pv pair`"+` and type the code into the extension's popup.
The folder is updated with the plugin (alm plugins update), and the extension reloads itself.
`, b.Name, who, extension.Dir(home))
		return nil
	}
	fmt.Printf(`Opened the Chrome Web Store page in %s's profile %s.
1. Click Add to Chrome.
2. Run `+"`alm pv pair`"+` and type the code into the extension's popup.
Chrome keeps it up to date. If the store page isn't available, use --unpacked.
`, b.Name, who)
	return nil
}

// chooseProfile picks a profile by --profile, or asks when there are several
// and this is a terminal.
func chooseProfile(b extension.Browser, want string) (extension.Profile, error) {
	ps, err := b.Profiles()
	if err != nil {
		if want != "" {
			return extension.Profile{Dir: want}, nil // trust the folder name given
		}
		return extension.Profile{}, err
	}
	if len(ps) == 0 {
		return extension.Profile{Dir: "Default"}, nil
	}
	if want != "" || len(ps) == 1 || !isTerminal(os.Stdin) {
		return extension.PickProfile(ps, want)
	}
	fmt.Printf("%s profiles:\n", b.Name)
	for i, p := range ps {
		line := fmt.Sprintf("  %d. %s", i+1, p.Name)
		if p.Email != "" {
			line += " (" + p.Email + ")"
		}
		fmt.Println(line)
	}
	fmt.Print("Install into which? ")
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	n, err := strconv.Atoi(strings.TrimSpace(ans))
	if err != nil || n < 1 || n > len(ps) {
		return extension.Profile{}, errors.New("no profile picked")
	}
	return ps[n-1], nil
}

// extensionRefresh updates the unpacked copy from this plugin's files, if
// there is one. quiet is for __setup, which runs on every install and update.
func extensionRefresh(home string, quiet bool) error {
	if !extension.Installed(home) {
		if !quiet {
			fmt.Println("no unpacked copy to update (the Web Store build updates itself)")
		}
		return nil
	}
	src, err := extension.Source(pluginDir())
	if err != nil {
		if quiet {
			fmt.Fprintln(os.Stderr, "alm-preview: can't update the unpacked extension:", err)
			return nil
		}
		return err
	}
	old := extension.Version(extension.Dir(home))
	v, err := extension.Unpack(home, src)
	if err != nil {
		return err
	}
	if v != old {
		fmt.Printf("unpacked extension %s → %s; it reloads itself within a few minutes\n", old, v)
	} else if !quiet {
		fmt.Printf("unpacked extension is %s already\n", v)
	}
	return nil
}

func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " '\"$`\\!*?&;|<>()") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		out[i] = a
	}
	return strings.Join(out, " ")
}
