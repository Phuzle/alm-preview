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
		res, err := e.Up(ctx, a.Dir, preview.UpOptions{Name: a.Name, NoBuild: a.NoBuild, Profiles: a.Profiles})
		return asJSON(res, err)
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
