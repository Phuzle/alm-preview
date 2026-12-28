package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/phuzle/alm-preview/internal/state"
)

var subcommands = [][2]string{
	{"init", "Draft a manifest from the compose files"},
	{"up", "Start this checkout's preview"},
	{"ls", "List previews"},
	{"status", "Services, health, links and ports"},
	{"use", "Point PROJECT.localhost at a preview"},
	{"open", "Open a service in the browser"},
	{"logs", "Show a preview's logs"},
	{"stop", "Stop, keeping containers and data"},
	{"start", "Start a stopped preview"},
	{"sleep", "Stop; a request on its addresses wakes it"},
	{"wake", "Start a sleeping preview"},
	{"autosleep", "Sleep idle previews: show or set"},
	{"down", "Remove containers and links"},
	{"gc", "Remove previews whose folder or branch is gone"},
	{"doctor", "Check Docker, alm proxy and the manifest"},
	{"trust", "Review and approve the manifest"},
	{"share", "Shareable services and who uses them"},
	{"wire", "Recreate a service with another preview's upstream"},
	{"route", "Live header, cookie and path rules"},
	{"pair", "Pair the browser extension; ls, rm"},
	{"dashboard", "Open the dashboard at https://preview.localhost"},
	{"extension", "Install the browser extension: status, profiles, install, update"},
}

// changing are the options of every command that changes something.
var changing = []string{"--quiet", "--yes"}

var commandFlags = map[string][]string{
	"init":      append([]string{"--local", "--name", "--compose", "--force"}, changing...),
	"up":        append([]string{"--name", "--no-build", "--profile", "--share", "--unshare", "--data-from", "--stop-source", "--live-copy"}, changing...),
	"autosleep": append([]string{"--project", "--json"}, changing...),
	"route":     append([]string{"--to", "--path", "--header", "--cookie", "--service", "--current", "--json"}, changing...),
	"share":     {"--project", "--json"},
	"ls": {"--all", "--inactive", "--filter", "--format", "--json", "--quiet", "--no-trunc", "--long", "--time", "--reverse", "--human",
		"--project", "--no-memory"},
	"status":    {"--json"},
	"open":      {"--print"},
	"logs":      {"--follow", "--tail"},
	"use":       changing,
	"stop":      changing,
	"start":     changing,
	"sleep":     changing,
	"wake":      changing,
	"trust":     changing,
	"wire":      changing,
	"down":      append([]string{"--volumes"}, changing...),
	"rm":        append([]string{"--volumes"}, changing...),
	"gc":        append([]string{"--json"}, changing...),
	"doctor":    {"--json"},
	"pair":      append([]string{"--name", "--json", "--all"}, changing...),
	"dashboard": {"--print"},
	"extension": append([]string{"--browser", "--profile", "--unpacked", "--print", "--json"}, changing...),
}

// complete answers `__complete COMMAND CURRENT PRIOR…`. It must be quick:
// it reads state only, never Docker.
func complete(args []string) {
	if len(args) < 2 {
		return
	}
	cur, prior := args[1], args[2:]
	if len(prior) == 0 {
		for _, s := range subcommands {
			if strings.HasPrefix(s[0], cur) {
				fmt.Printf("%s\t%s\n", s[0], s[1])
			}
		}
		return
	}
	sub := verb(prior[0])
	if strings.HasPrefix(cur, "-") {
		for _, f := range commandFlags[sub] {
			fmt.Println(f)
		}
		return
	}
	var pos []string
	for _, p := range prior[1:] {
		if !strings.HasPrefix(p, "-") {
			pos = append(pos, p)
		}
	}
	switch sub {
	case "up", "init", "doctor", "trust":
		if len(prior) > 1 && prior[len(prior)-1] == "--data-from" {
			previewIDs()
		} else if len(pos) == 0 {
			fmt.Println("@dirs")
		}
	case "share":
		if len(pos) == 0 {
			fmt.Println("ls\tShareable services and who uses them")
		}
	case "route":
		if len(pos) == 0 {
			fmt.Println("ls\tList rules")
			fmt.Println("rm\tRemove rules")
			previewIDs()
		}
	case "wire":
		switch len(pos) {
		case 0:
			previewIDs()
		case 1:
			services(pos[0])
		}
	case "autosleep":
		if len(prior) > 1 && prior[len(prior)-1] == "--project" {
			projects()
		} else if len(pos) == 0 {
			fmt.Println("4h\tSleep after four idle hours")
			fmt.Println("off\tNever")
			fmt.Println("default\tThe global setting (with --project)")
		}
	case "status", "use", "stop", "start", "down", "rm", "sleep", "wake":
		if len(pos) == 0 {
			previewIDs()
		}
	case "open", "logs":
		switch len(pos) {
		case 0:
			previewIDs()
		case 1:
			services(pos[0])
		}
	case "ls":
		switch prior[len(prior)-1] {
		case "--project":
			projects()
		case "-f", "--filter":
			for _, k := range []string{"id=", "project=", "state=", "branch=", "commit=", "url=", "folder="} {
				fmt.Println(k)
			}
		case "--format":
			fmt.Println("table\tAligned columns (the default)")
			fmt.Println("json\tOne JSON object a line")
		}
	}
}

func loadState() *state.State {
	home := os.Getenv("ALM_PLUGIN_HOME")
	if home == "" {
		return nil
	}
	st, err := state.Store{Home: home}.Load()
	if err != nil {
		return nil
	}
	return st
}

func previewIDs() {
	st := loadState()
	if st == nil {
		return
	}
	for _, p := range st.Sorted("") {
		fmt.Printf("%s\t%s\n", p.ID, p.Dir)
	}
}

func services(id string) {
	st := loadState()
	if st == nil {
		return
	}
	if p, ok := st.Previews[id]; ok {
		for _, n := range p.ServiceNames() {
			fmt.Printf("%s\t%s\n", n, "https://"+p.Services[n].Host)
		}
	}
}

func projects() {
	st := loadState()
	if st == nil {
		return
	}
	seen := map[string]bool{}
	for _, p := range st.Sorted("") {
		if !seen[p.Project] {
			seen[p.Project] = true
			fmt.Println(p.Project)
		}
	}
}
