package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/phuzle/alm-preview/internal/preview"
)

// toolArgs are every MCP tool's possible arguments.
type toolArgs struct {
	ID       string   `json:"id"`
	Dir      string   `json:"dir"`
	Project  string   `json:"project"`
	Service  string   `json:"service"`
	Name     string   `json:"name"`
	Tail     int      `json:"tail"`
	NoBuild  bool     `json:"no_build"`
	Profiles []string `json:"profiles"`
	Volumes  bool     `json:"volumes"`
	Token    string   `json:"token"`
	Memory   *bool    `json:"memory"`

	Share     []string          `json:"share"`     // SERVICE=PROJECT/SLUG[.SERVICE]
	Unshare   []string          `json:"unshare"`   // services to run again
	Upstreams map[string]string `json:"upstreams"` // wire: upstream → TARGET[.SERVICE], "" resets
	To        string            `json:"to"`
	Path      string            `json:"path"`
	Header    string            `json:"header"`
	Cookie    string            `json:"cookie"`
	Current   bool              `json:"current"`
	Rules     []string          `json:"rules"`

	DataFrom   string `json:"data_from"`   // up: seed copyable volumes from this preview
	StopSource bool   `json:"stop_source"` // up: stop a running data_from for the copy
	LiveCopy   bool   `json:"live_copy"`   // up: copy from a running data_from anyway
}

// tool answers `alm-preview __tool TOOL` with JSON arguments on stdin.
func tool(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: alm-preview __tool TOOL")
		return 2
	}
	var a toolArgs
	in, _ := io.ReadAll(os.Stdin)
	if len(bytes.TrimSpace(in)) > 0 {
		if err := json.Unmarshal(in, &a); err != nil {
			fmt.Fprintln(os.Stderr, "bad arguments:", err)
			return 2
		}
	}
	out, err := runTool(args[0], a)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Print(out)
	if !strings.HasSuffix(out, "\n") {
		fmt.Println()
	}
	return 0
}

func runTool(name string, a toolArgs) (string, error) {
	var progress bytes.Buffer
	// No one can answer a prompt over MCP: Confirm is nil.
	e, err := preview.NewEnv(&progress, nil)
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	needID := func() error {
		if a.ID == "" {
			return errors.New("id is required (PROJECT/SLUG; see the ls tool)")
		}
		return nil
	}
	asJSON := func(v any, err error) (string, error) {
		if err != nil {
			return "", err
		}
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	}

	switch name {
	case "ls":
		mem := a.Memory == nil || *a.Memory
		return asJSON(e.List(ctx, a.Project, mem))
	case "status":
		if err := needID(); err != nil {
			return "", err
		}
		return asJSON(e.Status(ctx, a.ID))
	case "logs":
		if err := needID(); err != nil {
			return "", err
		}
		tail := a.Tail
		if tail <= 0 || tail > 2000 {
			tail = 200
		}
		var b bytes.Buffer
		err := e.Logs(ctx, a.ID, a.Service, false, tail, &b)
		return b.String(), err
	case "doctor":
		return asJSON(e.Doctor(ctx, orDot(a.Dir)), nil)
	case "use":
		if err := needID(); err != nil {
			return "", err
		}
		return e.Use(ctx, a.ID)
	case "up":
		if a.Dir == "" {
			return "", errors.New("dir is required: the checkout to start")
		}
		var shares []preview.ShareFlag
		for _, v := range a.Share {
			sf, err := preview.ParseShare(v)
			if err != nil {
				return "", err
			}
			shares = append(shares, sf)
		}
		mode, err := sourceMode(a.StopSource, a.LiveCopy, a.DataFrom)
		if err != nil {
			return "", err
		}
		res, err := e.Up(ctx, a.Dir, preview.UpOptions{Name: a.Name, NoBuild: a.NoBuild, Profiles: a.Profiles, Share: shares, Unshare: a.Unshare, DataFrom: a.DataFrom, SourceMode: mode})
		return asJSON(res, err)
	case "share_ls":
		return asJSON(e.ShareList(ctx, a.Project))
	case "routes":
		return asJSON(e.RouteList(ctx, a.Project))
	case "route":
		if err := needID(); err != nil {
			return "", err
		}
		return asJSON(e.Route(ctx, preview.RouteOptions{On: a.ID, Service: a.Service, Current: a.Current, Path: a.Path, Header: a.Header, Cookie: a.Cookie, To: a.To}))
	case "unroute":
		if len(a.Rules) == 0 {
			return "", errors.New("rules is required: rule IDs from the routes tool, or a preview ID for every rule on or to it")
		}
		return asJSON(e.RouteRemove(ctx, a.Project, a.Rules))
	case "wire":
		if err := needID(); err != nil {
			return "", err
		}
		if a.Service == "" {
			return "", errors.New("service is required: the service whose upstreams change")
		}
		return asJSON(e.Wire(ctx, a.ID, a.Service, a.Upstreams))
	case "stop":
		if err := needID(); err != nil {
			return "", err
		}
		return e.Stop(ctx, a.ID)
	case "start":
		if err := needID(); err != nil {
			return "", err
		}
		return e.Start(ctx, a.ID)
	case "sleep", "wake":
		if err := needID(); err != nil {
			return "", err
		}
		if name == "sleep" {
			return e.Sleep(ctx, a.ID)
		}
		return e.Wake(ctx, a.ID)
	case "autosleep":
		act := preview.DefaultActivity()
		cfg, rows, err := e.AutosleepStatus(ctx, act)
		return asJSON(map[string]any{"config": cfg, "activity": act.Name(), "previews": rows}, err)
	case "down":
		if err := needID(); err != nil {
			return "", err
		}
		res, err := e.Down(ctx, a.ID, preview.DownOptions{Volumes: a.Volumes, Token: a.Token, MCP: true})
		return toolDeletion(res, err)
	case "gc":
		res, err := e.GC(ctx, preview.DownOptions{Volumes: true, Token: a.Token, MCP: true})
		return toolDeletion(res, err)
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func toolDeletion(res *preview.DownResult, err error) (string, error) {
	if err != nil {
		return "", err
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	return res.Message + "\n\n" + string(b), nil
}
