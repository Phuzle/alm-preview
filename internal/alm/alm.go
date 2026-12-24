// Package alm runs alm's own commands. Preview never edits alm's files
// (PLAN.md section 2); it asks alm to link and unlink hostnames.
package alm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Bin is the alm to run: $ALM_BIN when alm started us, else alm on PATH.
func Bin() (string, error) {
	if b := os.Getenv("ALM_BIN"); b != "" {
		return b, nil
	}
	b, err := exec.LookPath("alm")
	if err != nil {
		return "", errors.New("can't find alm: run this through alm, or put alm on PATH")
	}
	return b, nil
}

func run(ctx context.Context, args ...string) (string, error) {
	bin, err := Bin()
	if err != nil {
		return "", err
	}
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), fmt.Errorf("alm %s: %s", strings.Join(args, " "), msg)
	}
	return out.String(), nil
}

// Route is one link as `alm proxy ls --json` prints it.
type Route struct {
	Host   string `json:"host"`
	Source string `json:"source"`
	Target string `json:"target"`
	URL    string `json:"url"`
	Status string `json:"status"`
	Addr   string `json:"addr"`
}

// Routes lists alm's proxy links, by hostname.
func Routes(ctx context.Context) (map[string]Route, error) {
	s, err := run(ctx, "proxy", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var rs []Route
	if err := json.Unmarshal([]byte(s), &rs); err != nil {
		return nil, fmt.Errorf("reading `alm proxy ls --json`: %w", err)
	}
	m := make(map[string]Route, len(rs))
	for _, r := range rs {
		m[r.Host] = r
	}
	return m, nil
}

// LinkContainer points host at a container's port. alm finds the published
// port again each time, so a recreated container keeps working.
func LinkContainer(ctx context.Context, host, container string, cport int) error {
	_, err := run(ctx, "proxy", "-q", "--source=docker", fmt.Sprintf("%s:%d", container, cport), host)
	return err
}

// Unlink removes a link.
func Unlink(ctx context.Context, host string) error {
	_, err := run(ctx, "proxy", "rm", "-q", host)
	return err
}

// Open opens a hostname in the browser.
func Open(ctx context.Context, host string) error {
	_, err := run(ctx, "proxy", "open", host)
	return err
}

// ProxyStatus is `alm proxy status`, as text.
func ProxyStatus(ctx context.Context) (string, error) {
	return run(ctx, "proxy", "status")
}
