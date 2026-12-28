package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/store"
	"github.com/phuzle/alm-preview/web"
)

// Info is ALM_PLUGIN_HOME/api.json, written while the service runs.
type Info struct {
	Port    int       `json:"port"`
	URL     string    `json:"url"`
	PID     int       `json:"pid"`
	Linked  bool      `json:"linked"`
	Started time.Time `json:"started"`
}

// InfoPath is where Info is kept.
func InfoPath(home string) string { return filepath.Join(home, "api.json") }

// ReadInfo reads api.json; nil when the service hasn't run.
func ReadInfo(home string) (*Info, error) {
	var i Info
	if err := store.Read(InfoPath(home), &i); err != nil {
		return nil, err
	}
	if i.Port == 0 {
		return nil, nil
	}
	return &i, nil
}

// Reachable says whether something listens on the recorded port.
func (i *Info) Reachable() bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(i.Port), time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// ServeOptions are for `alm-preview serve-api`.
type ServeOptions struct {
	Addr   string // default 127.0.0.1:0, a free port
	NoLink bool   // don't link preview.localhost (tests)
	Log    io.Writer
	// Activity gives last-request times for autosleep; nil means alm's
	// proxy (preview.DefaultActivity).
	Activity preview.Activity
}

// Origins are the allowed origins: the unpacked and store extensions', plus any in
// ALM_PREVIEW_ORIGINS (comma-separated), for another build of it.
func Origins() []string {
	out := []string{ExtensionOrigin, StoreExtensionOrigin}
	for _, o := range strings.Split(os.Getenv("ALM_PREVIEW_ORIGINS"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// Serve runs the API until ctx ends: listens on loopback only, records the
// port, and links https://preview.localhost to it in its own alm group,
// which it removes again on the way out.
func Serve(ctx context.Context, home, version string, o ServeOptions) error {
	addr := o.Addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("the API listens on loopback only, not %s", host)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	act := o.Activity
	if act == nil {
		act = preview.DefaultActivity()
	}
	cache := preview.NewCache()
	cache.WarmAll(home) // the first page after a start needn't wait
	s := New(Envs{Home: home, WakePort: port, Activity: act, Cache: cache}, home, Origins(), version)
	s.Port = port
	s.App = web.App()
	defer s.Close()
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}

	logf := func(f string, a ...any) {
		if o.Log != nil {
			fmt.Fprintf(o.Log, time.Now().Format(time.RFC3339)+" "+f+"\n", a...)
		}
	}
	info := Info{Port: port, URL: "http://127.0.0.1:" + strconv.Itoa(port), PID: os.Getpid(), Started: time.Now().UTC().Truncate(time.Second)}
	if !o.NoLink {
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := alm.Apply(lctx, Group, []alm.Entry{{Host: Hostname, Source: "port", Target: strconv.Itoa(port)}}, nil)
		cancel()
		if err != nil {
			logf("couldn't link https://%s: %v", Hostname, err)
		} else {
			info.Linked, info.URL = true, "https://"+Hostname
		}
	}
	if err := store.Write(InfoPath(home), info); err != nil {
		ln.Close()
		return err
	}
	logf("alm-preview API %s on 127.0.0.1:%d (%s)", version, port, info.URL)

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	// Sleeping previews' links name the port of the last run: move them here.
	go func() {
		rctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		for _, w := range (Envs{Home: home, WakePort: port}).Rewake(rctx) {
			logf("relinking a sleeping preview: %s", w)
		}
	}()
	// ALM_PREVIEW_SLEEP_EVERY shortens the idle check's interval, for tests.
	if d, err := time.ParseDuration(os.Getenv("ALM_PREVIEW_SLEEP_EVERY")); err == nil && d > 0 {
		SleepEvery = d
	}
	go s.sleepLoop(ctx, logf)
	logf("autosleep: last-request times from %s", act.Name())
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	if info.Linked {
		if err := alm.RemoveGroup(sctx, Group); err != nil {
			logf("couldn't remove the alm group %s: %v", Group, err)
		}
	}
	_ = os.Remove(InfoPath(home))
	logf("stopped")
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
