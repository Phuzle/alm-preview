// alm-preview is an alm plugin: one copy of a project's stack per worktree,
// with readable .localhost addresses. See PLAN.md.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/state"
)

var version = "dev"

const usage = `usage: alm preview COMMAND (or alm pv COMMAND)

  init [DIR] [--local] [--name N] [--compose F]   draft a manifest from the compose files
  up [DIR] [--name S] [--no-build] [--profile P]  start this checkout's preview
     [--share SERVICE=PROJECT/SLUG[.SERVICE]]     use another preview's service instead of its own
     [--unshare SERVICE]                          run its own copy again
     [--data-from ID [--stop-source|--live-copy]] copy ID's copyable volumes into the new ones first
  ls [-a|-d] [-f KEY=VALUE] [--format F] [-q]     active previews: folder, branch, state, URLs,
     [-l] [-t] [-r] [-h] [--json] [--project P]   memory (-a for all; alm pv ls --help)
  status [ID] [--json]                            services, health, links, ports
  use ID                                          point PROJECT.localhost at ID
  open [ID [SERVICE]] [--print]                   open a service in the browser
  dashboard [PAGE] [--print]                      sign in to https://preview.localhost and open it
  logs [ID [SERVICE]] [-f] [-n LINES]
  stop [ID] | start [ID]                          keep containers and data
  sleep [ID] | wake [ID]                          stop, and let a request on its addresses start it
  autosleep [--project P] [AFTER|off|default]     sleep previews idle for AFTER (4h); no value shows
  down [ID] [--volumes] [-y]                      remove containers and links; --volumes also data
  gc [-y]                                         previews whose folder or branch is gone
  doctor [DIR] [--json]                           Docker, alm proxy, CA, manifest checks
  trust [DIR]                                     review and approve this checkout's manifest
  pair [--name N]                                 a one-time code for the browser extension
  pair ls [--json] | pair rm ID…|--all            paired browsers; rm revokes
  extension [status] [--json]                     the browser extension: store link, unpacked copy
  extension install [--browser B] [--profile P]   open its Chrome Web Store page in that profile
            [--unpacked] [--print]                or unpack it to a folder that updates itself
  extension profiles [--browser B] [--json]       the browser's profiles
  extension update                                refresh the unpacked copy from this plugin

  share ls [--project P] [--json]                 shareable services and who uses them
  wire ID SERVICE --UPSTREAM TARGET[.SERVICE]     recreate SERVICE with an upstream from another
                                                  preview (UPSTREAM=TARGET also works; - resets)
  route ID --to TARGET[.SERVICE] [--path P] [--header 'N: V'] [--cookie N=V]
        [--service S | --current]                 a live rule in alm's proxy, no restart
  route ls [PROJECT] [--json] | route rm RULE|ID…

ID is PROJECT/SLUG, or just SLUG when it's unique. Left out, it's the preview
of the current folder.

Every command that changes something takes -q (print only errors and
questions) and -y (answer yes; it never trusts a manifest, except in
alm pv trust -y). Short options combine (-qy); --name=VALUE works too.
Other words: list or ps for ls, rm, remove or delete for down, log for logs.`

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Println(usage)
		return
	}
	var err error
	switch args[0] {
	case "__complete":
		complete(args[1:])
		return
	case "__tool":
		os.Exit(tool(args[1:]))
	case "preview", "pv":
		err = cli(args[1:])
	case "__setup": // after install and every update (plugin.json)
		err = extensionRefresh(os.Getenv("ALM_PLUGIN_HOME"), true)
	case "serve-api": // the plugin's service (plugin.json)
		err = serveAPI(args[1:])
	case "--version", "version":
		fmt.Println("alm-preview", version)
	case "-h", "--help", "help":
		fmt.Println(usage)
	default:
		err = cli(args) // run directly: alm-preview up …
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "alm pv:", err)
		os.Exit(1)
	}
}

// listFlags take comma-separated lists; other values are kept whole (a
// header value may hold a comma).
var listFlags = map[string]bool{"profile": true, "compose": true, "share": true, "unshare": true}

// flags is a small parser that lets flags go anywhere. It reads options the
// way alm does: --name VALUE and --name=VALUE, -abc for -a -b -c, -- to end
// the options, and an error for an option the command doesn't have.
type flags struct {
	pos   []string
	bools map[string]bool
	strs  map[string][]string
}

// commonOpts go with every command that changes something: -q prints only
// errors and questions, -y answers yes.
const commonOpts = " q,quiet y,yes"

// parse reads args. boolNames and strNames are space-separated; a name may
// have other names before it, like "a,all": the last is the one to ask for.
func parse(args []string, boolNames, strNames string) (*flags, error) {
	f := &flags{bools: map[string]bool{}, strs: map[string][]string{}}
	isBool := map[string]string{}
	isStr := map[string]string{}
	for spec, m := range map[string]map[string]string{boolNames: isBool, strNames: isStr} {
		for _, field := range strings.Fields(spec) {
			names := strings.Split(field, ",")
			for _, n := range names {
				m[n] = names[len(names)-1]
			}
		}
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.pos = append(f.pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			f.pos = append(f.pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimLeft(a, "-"), "=")
		names := []string{name}
		if isBool[name] == "" && isStr[name] == "" && !strings.HasPrefix(a, "--") && len(name) > 1 {
			names = strings.Split(name, "") // -ltr is -l -t -r
		}
		for j, n := range names {
			last := j == len(names)-1
			switch {
			case isBool[n] != "":
				if hasVal && last {
					return nil, fmt.Errorf("%s takes no value", a)
				}
				f.bools[isBool[n]] = true
			case isStr[n] != "" && last:
				if !hasVal {
					if i+1 >= len(args) {
						return nil, fmt.Errorf("%s needs a value", a)
					}
					i++
					val = args[i]
				}
				n = isStr[n]
				if !listFlags[n] {
					f.strs[n] = append(f.strs[n], val)
					continue
				}
				for _, v := range strings.Split(val, ",") {
					if v != "" {
						f.strs[n] = append(f.strs[n], v)
					}
				}
			case isStr[n] != "":
				return nil, fmt.Errorf("-%s needs a value, so it goes last in %s", n, a)
			default:
				if len(names) > 1 {
					return nil, fmt.Errorf("unknown option -%s in %s (see `alm pv help`)", n, a)
				}
				return nil, fmt.Errorf("unknown option %s (see `alm pv help`)", a)
			}
		}
	}
	return f, nil
}

func (f *flags) str(n string) string {
	if v := f.strs[n]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

func (f *flags) arg(i int) string {
	if i < len(f.pos) {
		return f.pos[i]
	}
	return ""
}

func (f *flags) maxArgs(n int) error {
	if len(f.pos) > n {
		return fmt.Errorf("too many arguments: %s", strings.Join(f.pos[n:], " "))
	}
	return nil
}

func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func confirmer() func(string) bool {
	if !isTerminal(os.Stdin) {
		return nil
	}
	in := bufio.NewReader(os.Stdin)
	return func(q string) bool {
		fmt.Fprintf(os.Stderr, "%s [y/N] ", q)
		line, _ := in.ReadString('\n')
		line = strings.ToLower(strings.TrimSpace(line))
		return line == "y" || line == "yes"
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cli(args []string) error {
	if len(args) == 0 {
		fmt.Println(usage)
		return nil
	}
	cmd, rest := verb(args[0]), args[1:]
	for _, a := range rest {
		if a == "--" {
			break
		}
		if a == "--help" || (a == "-h" && cmd != "ls") {
			if cmd == "ls" {
				fmt.Println(lsHelp)
			} else {
				fmt.Println(usage)
			}
			return nil
		}
	}
	if cmd == "help" {
		fmt.Println(usage)
		return nil
	}
	e, err := preview.NewEnv(os.Stderr, confirmer())
	if err != nil {
		return err
	}
	ctx, cancel := signalContext()
	defer cancel()

	switch cmd {
	case "init":
		f, err := parse(rest, "local force"+commonOpts, "name compose")
		if err != nil {
			return err
		}
		common(e, f)
		if err := f.maxArgs(1); err != nil {
			return err
		}
		path, warnings, err := e.Init(orDot(f.arg(0)), preview.InitOptions{Name: f.str("name"), Compose: f.strs["compose"], Local: f.bools["local"], Force: f.bools["force"]})
		if err != nil {
			return err
		}
		fmt.Println("wrote", path)
		for _, w := range warnings {
			fmt.Println("  warning:", w)
		}
		fmt.Println("Check it, then `alm pv up`.")
		return nil

	case "up":
		f, err := parse(rest, "no-build stop-source live-copy"+commonOpts, "name profile share unshare data-from")
		if err != nil {
			return err
		}
		common(e, f)
		if err := f.maxArgs(1); err != nil {
			return err
		}
		mode, err := sourceMode(f.bools["stop-source"], f.bools["live-copy"], f.str("data-from"))
		if err != nil {
			return err
		}
		var shares []preview.ShareFlag
		for _, v := range f.strs["share"] {
			sf, err := preview.ParseShare(v)
			if err != nil {
				return err
			}
			shares = append(shares, sf)
		}
		res, err := e.Up(ctx, orDot(f.arg(0)), preview.UpOptions{Name: f.str("name"), NoBuild: f.bools["no-build"], Profiles: f.strs["profile"], Share: shares, Unshare: f.strs["unshare"],
			DataFrom: f.str("data-from"), SourceMode: mode})
		if err != nil {
			return err
		}
		printUp(res)
		return nil

	case "ls":
		return lsCmd(func(project string, memory bool) ([]preview.Row, error) { return e.List(ctx, project, memory) }, rest)

	case "status":
		f, err := parse(rest, "json", "")
		if err != nil {
			return err
		}
		s, err := e.Status(ctx, f.arg(0))
		if err != nil {
			return err
		}
		if f.bools["json"] {
			return printJSON(s)
		}
		printStatus(s)
		return nil

	case "use":
		f, err := parse(rest, commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		if len(f.pos) != 1 {
			return errors.New("usage: alm pv use ID")
		}
		msg, err := e.Use(ctx, f.arg(0))
		if err == nil {
			fmt.Println(msg)
		}
		return err

	case "open":
		f, err := parse(rest, "print", "")
		if err != nil {
			return err
		}
		// A path is a page of the dashboard: alm pv open /p/shop/checkout/logs
		if strings.HasPrefix(f.arg(0), "/") {
			return dashboardCmd(ctx, e, rest)
		}
		if f.bools["print"] {
			_, url, err := e.OpenURL(f.arg(0), f.arg(1))
			if err == nil {
				fmt.Println(url)
			}
			return err
		}
		url, err := e.Open(ctx, f.arg(0), f.arg(1))
		if err == nil {
			fmt.Println(url)
		}
		return err

	case "logs":
		f, err := parse(rest, "f,follow", "n,tail")
		if err != nil {
			return err
		}
		tail := 200
		if t := f.str("tail"); t != "" {
			if tail, err = strconv.Atoi(t); err != nil {
				return fmt.Errorf("--tail %s isn't a number", t)
			}
		}
		return e.Logs(ctx, f.arg(0), f.arg(1), f.bools["follow"], tail, os.Stdout)

	case "stop", "start":
		f, err := parse(rest, commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		var msg string
		if cmd == "stop" {
			msg, err = e.Stop(ctx, f.arg(0))
		} else {
			msg, err = e.Start(ctx, f.arg(0))
		}
		if err == nil {
			fmt.Println(msg)
		}
		return err

	case "sleep", "wake":
		f, err := parse(rest, commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		if err := f.maxArgs(1); err != nil {
			return err
		}
		var msg string
		if cmd == "sleep" {
			msg, err = e.Sleep(ctx, f.arg(0))
		} else {
			msg, err = e.Wake(ctx, f.arg(0))
		}
		if err == nil {
			fmt.Println(msg)
		}
		return err

	case "autosleep":
		return autosleepCmd(ctx, e, rest)

	case "down", "rm":
		f, err := parse(rest, "volumes"+commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		res, err := e.Down(ctx, f.arg(0), preview.DownOptions{Volumes: f.bools["volumes"], Yes: f.bools["yes"]})
		if err == nil {
			fmt.Println(res.Message)
		}
		return err

	case "gc":
		f, err := parse(rest, "json"+commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		res, err := e.GC(ctx, preview.DownOptions{Volumes: true, Yes: f.bools["yes"]})
		if err != nil {
			return err
		}
		if f.bools["json"] {
			return printJSON(res)
		}
		fmt.Println(res.Message)
		return nil

	case "doctor":
		f, err := parse(rest, "json", "")
		if err != nil {
			return err
		}
		checks := e.Doctor(ctx, orDot(f.arg(0)))
		if f.bools["json"] {
			return printJSON(checks)
		}
		failed := false
		for _, c := range checks {
			mark := map[string]string{"ok": "✓", "warn": "!", "fail": "✗"}[c.Status]
			fmt.Printf("%s %-15s %s\n", mark, c.Name, c.Detail)
			failed = failed || c.Status == "fail"
		}
		if failed {
			return errors.New("some checks failed")
		}
		return nil

	case "share":
		if len(rest) == 0 || rest[0] != "ls" {
			return errors.New("usage: alm pv share ls [--project P] [--json] (sharing itself is `alm pv up --share SERVICE=PROJECT/SLUG`)")
		}
		f, err := parse(rest[1:], "json", "project")
		if err != nil {
			return err
		}
		rows, err := e.ShareList(ctx, f.str("project"))
		if err != nil {
			return err
		}
		if f.bools["json"] {
			return printJSON(rows)
		}
		printShares(rows)
		return nil

	case "wire":
		id, svc, to, quiet, err := parseWire(rest)
		if err != nil {
			return err
		}
		common(e, &flags{bools: map[string]bool{"quiet": quiet}})
		res, err := e.Wire(ctx, id, svc, to)
		if err != nil {
			return err
		}
		fmt.Printf("%s %s recreated\n", res.ID, res.Service)
		for _, k := range sortedKeys(res.Env) {
			fmt.Printf("  %s=%s\n", k, res.Env[k])
		}
		for _, w := range res.Warnings {
			fmt.Println("  warning:", w)
		}
		return nil

	case "route":
		return routeCmd(ctx, e, rest)

	case "pair":
		return pairCmd(e, rest)

	case "dashboard", "ui":
		return dashboardCmd(ctx, e, rest)

	case "extension", "ext":
		return extensionCmd(e.Home, rest)

	case "trust":
		f, err := parse(rest, commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		if f.bools["yes"] { // approve after showing it; -y elsewhere never trusts
			e.Confirm = func(string) bool { return true }
		}
		msg, err := e.Trust(orDot(f.arg(0)))
		if err == nil {
			fmt.Println(msg)
		}
		return err
	}
	return fmt.Errorf("unknown command %q (see `alm pv help`)", cmd)
}

// verbs are other words for a subcommand, the same as in alm.
var verbs = map[string]string{"list": "ls", "ps": "ls", "remove": "rm", "delete": "rm", "del": "rm", "log": "logs"}

func verb(w string) string {
	if v, ok := verbs[w]; ok {
		return v
	}
	return w
}

// common applies -q (only errors and questions) and -y of commonOpts.
func common(e *preview.Env, f *flags) {
	if !f.bools["quiet"] {
		return
	}
	if null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		os.Stdout = null
	}
	if e != nil {
		e.Ask, e.Out = os.Stderr, io.Discard
	}
}

func orDot(s string) string {
	if s == "" {
		return "."
	}
	return s
}

func autosleepCmd(ctx context.Context, e *preview.Env, rest []string) error {
	f, err := parse(rest, "json"+commonOpts, "project")
	if err != nil {
		return err
	}
	common(e, f)
	if err := f.maxArgs(1); err != nil {
		return err
	}
	if v := f.arg(0); v != "" {
		if err := e.SetSleepAfter(f.str("project"), v); err != nil {
			return err
		}
		where := "every project"
		if f.str("project") != "" {
			where = f.str("project")
		}
		fmt.Printf("autosleep for %s: %s\n", where, v)
	}
	act := preview.DefaultActivity()
	cfg, rows, err := e.AutosleepStatus(ctx, act)
	if err != nil {
		return err
	}
	if f.bools["json"] {
		return printJSON(map[string]any{"config": cfg, "activity": act.Name(), "previews": rows})
	}
	if f.arg(0) != "" {
		return nil
	}
	fmt.Printf("default: %s\n", orOff(cfg.SleepAfter))
	for _, name := range sortedKeys(cfg.Projects) {
		fmt.Printf("%s: %s\n", name, orOff(cfg.Projects[name].SleepAfter))
	}
	fmt.Printf("last-request times: %s\n", act.Name())
	if len(rows) > 0 {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSTATUS\tAFTER\tLAST REQUEST\tVERDICT")
		for _, r := range rows {
			last := "-"
			if !r.LastSeen.IsZero() {
				last = r.LastSeen.Local().Format("2006-01-02 15:04")
			}
			v := r.Verdict
			if r.Detail != "" {
				v += ": " + r.Detail
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.Status, r.SleepAfter, last, v)
		}
		w.Flush()
	}
	return nil
}

func orOff(s string) string {
	if s == "" {
		return "off"
	}
	return s
}

// sourceMode reads --stop-source and --live-copy.
func sourceMode(stop, live bool, from string) (preview.SourceMode, error) {
	switch {
	case stop && live:
		return "", errors.New("give --stop-source or --live-copy, not both")
	case (stop || live) && from == "":
		return "", errors.New("--stop-source and --live-copy go with --data-from")
	case stop:
		return preview.SourceStop, nil
	case live:
		return preview.SourceLive, nil
	}
	return preview.SourceRefuse, nil
}

func printUp(res *preview.UpResult) {
	fmt.Printf("%s is up (%s)\n", res.ID, res.Dir)
	names := make([]string, 0, len(res.URLs))
	for n := range res.URLs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		mark := ""
		if n == res.Public {
			mark = "  (public)"
		}
		fmt.Printf("  %-12s %s%s\n", n, res.URLs[n], mark)
	}
	if sd := res.Seeded; sd != nil {
		fmt.Printf("  data from %s:\n", sd.From)
		for _, v := range sd.Volumes {
			fmt.Printf("    %s: %s → %s\n", v.Key, v.From, v.To)
		}
		fmt.Println("   ", sd.Note)
	}
	for _, w := range res.Warnings {
		fmt.Println("  warning:", w)
	}
	if res.Public != "" && !res.Current {
		fmt.Printf("`alm pv use %s` points the project's fixed address at it.\n", res.ID)
	}
}

// serviceState is a service's state for `pv status`: "done" for a one-shot
// job the latest up ran to the end.
func serviceState(ss preview.ServiceStatus) string {
	if ss.Done {
		return "done"
	}
	if ss.Failed != "" {
		return "failed (" + ss.Failed + ")"
	}
	return ss.State
}

// otherStates is Others with "done" for finished one-shot jobs.
func otherStates(s *preview.Status) []string {
	out := slices.Clone(s.Others)
	for _, n := range s.NetworkOnly {
		if n.Done {
			for i, o := range out {
				if strings.HasPrefix(o, n.Container+" (") {
					out[i] = n.Container + " (done)"
				}
			}
		}
	}
	return out
}

func printStatus(s *preview.Status) {
	fmt.Printf("%s  %s\n  folder   %s\n  branch   %s @ %s\n  compose  %s\n", s.ID, s.State, s.Dir, dash(s.Branch), dash(s.Commit), s.Compose)
	if s.Current {
		fmt.Printf("  current  %s\n", s.CurrentURL)
	}
	if s.Error != "" {
		fmt.Printf("  error    %s\n", s.Error)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "\nSERVICE\tSTATE\tHEALTH\tPORT\tLINK\tURL")
	for _, ss := range s.Services {
		name := ss.Name
		if ss.Public {
			name += " *"
		}
		u := ss.URL
		if u == "" {
			u = "network only (" + ss.Network + ")"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", name, serviceState(ss), dash(ss.Health), dash(ss.HostPort), ss.Link, u)
	}
	w.Flush()
	if len(s.Others) > 0 {
		fmt.Printf("\nother containers: %s\n", strings.Join(otherStates(s), ", "))
	}
	if len(s.Leftovers) > 0 {
		fmt.Printf("%s\n  remove them: %s (or Remove on the dashboard's preview page)\n", preview.LeftoverLine(s.Leftovers), preview.LeftoverCommand(s.Leftovers))
	}
	if len(s.Volumes) > 0 {
		fmt.Printf("volumes: %s\n", strings.Join(s.Volumes, ", "))
	}
	for _, u := range preview.UsedBy(s.Consumers) {
		fmt.Printf("used by: %s\n", u)
	}
	for _, svc := range sortedKeys(s.Wires) {
		for _, up := range sortedKeys(s.Wires[svc]) {
			fmt.Printf("wired: %s %s → %s\n", svc, up, s.Wires[svc][up])
		}
	}
	for _, r := range s.Rules {
		fmt.Printf("rule %s: %s\n", r.ID, describeRule(r))
	}
	for _, g := range s.Groups {
		for _, m := range g.Missing {
			fmt.Printf("missing in alm group %s: %s (`alm pv up` or `alm pv use` puts it back)\n", g.Group, m)
		}
		for _, m := range g.Extra {
			fmt.Printf("unexpected in alm group %s: %s\n", g.Group, m)
		}
	}
}

func dash(s string) string {
	if s == "" || s == "none" {
		return "-"
	}
	return s
}

// parseWire reads ID SERVICE then --UPSTREAM TARGET, --UPSTREAM=TARGET or
// UPSTREAM=TARGET.
func parseWire(args []string) (id, svc string, to map[string]string, quiet bool, err error) {
	to = map[string]string{}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-q" || a == "--quiet":
			quiet = true
		case a == "-y" || a == "--yes" || a == "-qy" || a == "-yq":
			quiet = quiet || strings.Contains(a, "q")
		case strings.HasPrefix(a, "--"):
			name, val, ok := strings.Cut(strings.TrimPrefix(a, "--"), "=")
			if !ok {
				if i+1 >= len(args) {
					return "", "", nil, false, fmt.Errorf("%s needs a target (PROJECT/SLUG, or - for its own)", a)
				}
				i++
				val = args[i]
			}
			to[name] = val
		case len(pos) >= 2 && strings.Contains(a, "="):
			name, val, _ := strings.Cut(a, "=")
			to[name] = val
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 2 {
		return "", "", nil, false, errors.New("usage: alm pv wire ID SERVICE --UPSTREAM PROJECT/SLUG[.SERVICE]  (e.g. wire shop/checkout web --api shop/payments)")
	}
	return pos[0], pos[1], to, quiet, nil
}

func routeCmd(ctx context.Context, e *preview.Env, rest []string) error {
	if len(rest) > 0 && (rest[0] == "ls" || rest[0] == "list") {
		f, err := parse(rest[1:], "json", "")
		if err != nil {
			return err
		}
		rows, err := e.RouteList(ctx, f.arg(0))
		if err != nil {
			return err
		}
		if f.bools["json"] {
			return printJSON(rows)
		}
		printRules(rows)
		return nil
	}
	if len(rest) > 0 && (rest[0] == "rm" || rest[0] == "remove") {
		f, err := parse(rest[1:], commonOpts, "project")
		if err != nil {
			return err
		}
		common(e, f)
		if len(f.pos) == 0 {
			return errors.New("usage: alm pv route rm RULE|ID… (rule IDs from `alm pv route ls`; a preview ID removes every rule on or to it)")
		}
		removed, err := e.RouteRemove(ctx, f.str("project"), f.pos)
		for _, r := range removed {
			fmt.Printf("removed %s %s\n", r.ID, describeRule(r))
		}
		return err
	}
	f, err := parse(rest, "current"+commonOpts, "to path header cookie service")
	if err != nil {
		return err
	}
	common(e, f)
	if err := f.maxArgs(1); err != nil {
		return err
	}
	res, err := e.Route(ctx, preview.RouteOptions{On: f.arg(0), Service: f.str("service"), Current: f.bools["current"],
		Path: f.str("path"), Header: f.str("header"), Cookie: f.str("cookie"), To: f.str("to")})
	if err != nil {
		return err
	}
	verb := "added"
	if res.Replaced {
		verb = "replaced"
	}
	fmt.Printf("%s %s %s\n", verb, res.Rule.ID, describeRule(res.Rule))
	for _, w := range res.Warnings {
		fmt.Println("  warning:", w)
	}
	return nil
}

func describeRule(r state.Rule) string {
	var cond []string
	if r.Path != "" {
		cond = append(cond, r.Path+"*")
	}
	if r.Header != nil {
		cond = append(cond, fmt.Sprintf("header %s: %s", r.Header.Name, r.Header.Value))
	}
	if r.Cookie != nil {
		cond = append(cond, fmt.Sprintf("cookie %s=%s", r.Cookie.Name, r.Cookie.Value))
	}
	return fmt.Sprintf("https://%s %s → %s.%s", r.Host, strings.Join(cond, " + "), r.Target, r.TargetService)
}

func printRules(rows []preview.RuleRow) {
	if len(rows) == 0 {
		fmt.Println("no route rules: `alm pv route ID --to OTHER --header 'X-Preview: b'` adds one")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPROJECT\tRULE\tLIVE")
	for _, r := range rows {
		live := "yes"
		if !r.Live {
			live = "no"
			if r.Waiting != "" {
				live += " (" + r.Waiting + ")"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.ID, r.Project, describeRule(r.Rule), live)
	}
	w.Flush()
}

func printShares(rows []preview.ShareRow) {
	if len(rows) == 0 {
		fmt.Println("no shareable services: mark one `shareable: true` in a manifest and `alm pv up` it")
		return
	}
	for _, r := range rows {
		u := r.URL
		if u == "" {
			u = "network only"
		}
		fmt.Printf("%s %s  %s  (%s)\n  network alias %s\n", r.Provider, r.Service, u, r.State, dash(r.Alias))
		if len(r.Consumers) == 0 {
			fmt.Println("  no consumers")
		}
		for _, c := range r.Consumers {
			hook := "attached"
			if c.HookError != "" {
				hook = "on_attach failed: " + c.HookError
			} else if c.Attached.IsZero() {
				hook = "not attached yet"
			}
			fmt.Printf("  ← %s (%s, %s stub) %s\n", c.Consumer, c.Service, c.Stub, hook)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
