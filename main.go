// alm-preview is an alm plugin: one copy of a project's stack per worktree,
// with readable .localhost addresses. See PLAN.md.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/phuzle/alm-preview/internal/preview"
)

var version = "dev"

const usage = `usage: alm preview COMMAND (or alm pv COMMAND)

  init [DIR] [--local] [--name N] [--compose F]   draft a manifest from the compose files
  up [DIR] [--name S] [--no-build] [--profile P]  start this checkout's preview
  ls [--project P] [--json]                       previews: folder, branch, state, URLs, memory
  status [ID] [--json]                            services, health, links, ports
  use ID                                          point PROJECT.localhost at ID
  open [ID [SERVICE]] [--print]                   open a service in the browser
  logs [ID [SERVICE]] [-f] [--tail N]
  stop [ID] | start [ID]                          keep containers and data
  down [ID] [--volumes] [--yes]                   remove containers and links; --volumes also data
  gc [--yes]                                      previews whose folder or branch is gone
  doctor [DIR] [--json]                           Docker, alm proxy, CA, manifest checks
  trust [DIR]                                     review and approve this checkout's manifest

ID is PROJECT/SLUG, or just SLUG when it's unique. Left out, it's the preview
of the current folder.`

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

// flags is a small parser that lets flags go anywhere.
type flags struct {
	pos   []string
	bools map[string]bool
	strs  map[string][]string
}

func parse(args []string, boolNames, strNames string) (*flags, error) {
	f := &flags{bools: map[string]bool{}, strs: map[string][]string{}}
	isBool := map[string]bool{}
	isStr := map[string]bool{}
	for _, n := range strings.Fields(boolNames) {
		isBool[n] = true
	}
	for _, n := range strings.Fields(strNames) {
		isStr[n] = true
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
		switch {
		case isBool[name]:
			f.bools[name] = true
		case isStr[name]:
			if !hasVal {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("%s needs a value", a)
				}
				i++
				val = args[i]
			}
			for _, v := range strings.Split(val, ",") {
				if v != "" {
					f.strs[name] = append(f.strs[name], v)
				}
			}
		default:
			return nil, fmt.Errorf("unknown option %s (see `alm pv help`)", a)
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
	cmd, rest := args[0], args[1:]
	for _, a := range rest {
		if a == "-h" || a == "--help" {
			fmt.Println(usage)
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
		f, err := parse(rest, "local force", "name compose")
		if err != nil {
			return err
		}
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
		f, err := parse(rest, "no-build", "name profile")
		if err != nil {
			return err
		}
		if err := f.maxArgs(1); err != nil {
			return err
		}
		res, err := e.Up(ctx, orDot(f.arg(0)), preview.UpOptions{Name: f.str("name"), NoBuild: f.bools["no-build"], Profiles: f.strs["profile"]})
		if err != nil {
			return err
		}
		printUp(res)
		return nil

	case "ls", "list":
		f, err := parse(rest, "json no-memory", "project")
		if err != nil {
			return err
		}
		rows, err := e.List(ctx, f.str("project"), !f.bools["no-memory"])
		if err != nil {
			return err
		}
		if f.bools["json"] {
			return printJSON(rows)
		}
		printRows(rows)
		return nil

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
		f, err := parse(rest, "", "")
		if err != nil {
			return err
		}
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
		f, err := parse(rest, "f follow", "tail")
		if err != nil {
			return err
		}
		tail := 200
		if t := f.str("tail"); t != "" {
			if tail, err = strconv.Atoi(t); err != nil {
				return fmt.Errorf("--tail %s isn't a number", t)
			}
		}
		return e.Logs(ctx, f.arg(0), f.arg(1), f.bools["f"] || f.bools["follow"], tail, os.Stdout)

	case "stop", "start":
		f, err := parse(rest, "", "")
		if err != nil {
			return err
		}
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

	case "down", "rm":
		f, err := parse(rest, "volumes yes y", "")
		if err != nil {
			return err
		}
		res, err := e.Down(ctx, f.arg(0), preview.DownOptions{Volumes: f.bools["volumes"], Yes: f.bools["yes"] || f.bools["y"]})
		if err == nil {
			fmt.Println(res.Message)
		}
		return err

	case "gc":
		f, err := parse(rest, "yes y json", "")
		if err != nil {
			return err
		}
		res, err := e.GC(ctx, preview.DownOptions{Volumes: true, Yes: f.bools["yes"] || f.bools["y"]})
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

	case "trust":
		f, err := parse(rest, "", "")
		if err != nil {
			return err
		}
		msg, err := e.Trust(orDot(f.arg(0)))
		if err == nil {
			fmt.Println(msg)
		}
		return err
	}
	return fmt.Errorf("unknown command %q (see `alm pv help`)", cmd)
}

func orDot(s string) string {
	if s == "" {
		return "."
	}
	return s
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
	for _, w := range res.Warnings {
		fmt.Println("  warning:", w)
	}
	if res.Public != "" && !res.Current {
		fmt.Printf("`alm pv use %s` points the project's fixed address at it.\n", res.ID)
	}
}

func printRows(rows []preview.Row) {
	if len(rows) == 0 {
		fmt.Println("no previews yet: `alm pv up` in a checkout with a manifest")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSTATE\tBRANCH\tCOMMIT\tMEMORY\tURL\tFOLDER")
	for _, r := range rows {
		id := r.ID
		if r.Current {
			id += " *"
		}
		url := ""
		for _, u := range r.URLs {
			if url == "" || len(u) < len(url) {
				url = u // the public URL is the shortest
			}
		}
		dir := r.Dir
		if r.Missing {
			dir += " (gone)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", id, r.State, dash(r.Branch), dash(r.Commit), dash(r.Memory), url, dir)
	}
	w.Flush()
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
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", name, ss.State, dash(ss.Health), dash(ss.HostPort), ss.Link, ss.URL)
	}
	w.Flush()
	if len(s.Others) > 0 {
		fmt.Printf("\nother containers: %s\n", strings.Join(s.Others, ", "))
	}
	if len(s.Volumes) > 0 {
		fmt.Printf("volumes: %s\n", strings.Join(s.Volumes, ", "))
	}
}

func dash(s string) string {
	if s == "" || s == "none" {
		return "-"
	}
	return s
}
