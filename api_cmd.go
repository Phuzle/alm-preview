package main

import (
	"errors"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/phuzle/alm-preview/internal/api"
	"github.com/phuzle/alm-preview/internal/pairing"
	"github.com/phuzle/alm-preview/internal/preview"
)

// serveAPI is the plugin's background service: the extension's local API.
func serveAPI(args []string) error {
	f, err := parse(args, "no-link", "addr")
	if err != nil {
		return err
	}
	e, err := preview.NewEnv(os.Stderr, nil)
	if err != nil {
		return err
	}
	ctx, cancel := signalContext()
	defer cancel()
	return api.Serve(ctx, e.Home, version, api.ServeOptions{Addr: f.str("addr"), NoLink: f.bools["no-link"], Log: os.Stderr})
}

func pairCmd(e *preview.Env, rest []string) error {
	ps := pairing.Store{Home: e.Home}
	if len(rest) > 0 && (rest[0] == "ls" || rest[0] == "list") {
		f, err := parse(rest[1:], "json", "")
		if err != nil {
			return err
		}
		toks, err := ps.List()
		if err != nil {
			return err
		}
		type row struct {
			ID       string    `json:"id"`
			Name     string    `json:"name"`
			Origin   string    `json:"origin"`
			Created  time.Time `json:"created"`
			LastUsed time.Time `json:"last_used,omitzero"`
		}
		rows := []row{}
		for _, t := range toks {
			rows = append(rows, row{t.ID, t.Name, t.Origin, t.Created, t.LastUsed})
		}
		if f.bools["json"] {
			return printJSON(rows)
		}
		if len(rows) == 0 {
			fmt.Println("no paired browsers: `alm pv pair` prints a code for the extension")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tPAIRED\tLAST USED\tORIGIN")
		for _, r := range rows {
			used := "-"
			if !r.LastUsed.IsZero() {
				used = r.LastUsed.Local().Format("2006-01-02 15:04")
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", r.ID, r.Name, r.Created.Local().Format("2006-01-02 15:04"), used, r.Origin)
		}
		return w.Flush()
	}
	if len(rest) > 0 && (rest[0] == "rm" || rest[0] == "remove") {
		f, err := parse(rest[1:], "all"+commonOpts, "")
		if err != nil {
			return err
		}
		common(e, f)
		if len(f.pos) == 0 && !f.bools["all"] {
			return errors.New("usage: alm pv pair rm ID… | --all (IDs from `alm pv pair ls`)")
		}
		removed, err := ps.Remove(f.pos, f.bools["all"])
		for _, t := range removed {
			fmt.Printf("revoked %s (%s)\n", t.ID, t.Name)
		}
		if err == nil && len(removed) == 0 {
			fmt.Println("nothing to revoke")
		}
		return err
	}
	f, err := parse(rest, "", "name")
	if err != nil {
		return err
	}
	if err := f.maxArgs(0); err != nil {
		return err
	}
	code, exp, err := ps.NewCode(f.str("name"))
	if err != nil {
		return err
	}
	fmt.Printf("Pairing code: %s\n", code)
	fmt.Printf("Enter it in the alm-preview extension's popup before %s. It works once.\n", exp.Local().Format("15:04"))
	info, _ := api.ReadInfo(e.Home)
	switch {
	case info == nil || !info.Reachable():
		fmt.Println("  warning: the API service isn't running. `alm plugins ls` shows the plugin; its log is logs/api.log in the plugin's folder.")
	case !info.Linked:
		fmt.Printf("  warning: the API runs on 127.0.0.1:%d but https://%s isn't linked; see its log.\n", info.Port, api.Hostname)
	}
	return nil
}
