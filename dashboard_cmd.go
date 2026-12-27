package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"strings"

	"github.com/phuzle/alm-preview/internal/api"
	"github.com/phuzle/alm-preview/internal/pairing"
	"github.com/phuzle/alm-preview/internal/preview"
)

// dashboardCmd is `alm pv dashboard [PATH] [--print]`: a one-time sign-in
// link to the web app at https://preview.localhost, opened in the browser.
// PATH is a page of the app, like /p/shop/checkout/logs.
func dashboardCmd(ctx context.Context, e *preview.Env, rest []string) error {
	f, err := parse(rest, "print", "")
	if err != nil {
		return err
	}
	if err := f.maxArgs(1); err != nil {
		return err
	}
	link, err := dashboardLink(e.Home, f.arg(0))
	if err != nil {
		return err
	}
	info, _ := api.ReadInfo(e.Home)
	switch {
	case info == nil || !info.Reachable():
		fmt.Println("warning: the API service isn't running, so the link won't open yet. `alm plugins ls` shows the plugin; its log is logs/api.log in the plugin's folder.")
	case !info.Linked:
		fmt.Printf("warning: the API runs on 127.0.0.1:%d but https://%s isn't linked; see its log.\n", info.Port, api.Hostname)
	}
	fmt.Println(link)
	fmt.Println("The link signs this browser in once, within 2 minutes.")
	if f.bools["print"] {
		return nil
	}
	return openURL(ctx, link)
}

// dashboardLink makes a sign-in link that lands on path.
func dashboardLink(home, path string) (string, error) {
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if path != "" && strings.HasPrefix(path, "//") {
		return "", errors.New("the page is a path of the dashboard, like /p/shop/checkout/logs")
	}
	sec, _, err := (pairing.Store{Home: home}).NewLogin()
	if err != nil {
		return "", err
	}
	q := url.Values{"t": {sec}}
	if path != "" && path != "/" {
		q.Set("next", path)
	}
	return api.AppOrigin + "/login?" + q.Encode(), nil
}

func openURL(ctx context.Context, link string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	if err := exec.CommandContext(ctx, name, link).Run(); err != nil {
		return fmt.Errorf("couldn't open a browser (%v): open the link above yourself", err)
	}
	return nil
}
