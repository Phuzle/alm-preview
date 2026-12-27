package api

import (
	"bytes"
	"context"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
	"github.com/phuzle/alm-preview/internal/state"
)

// Envs is the Backend that runs the CLI's code. Each call gets a fresh Env
// with no one to confirm: anything that would ask is refused or two-step.
type Envs struct {
	Home     string
	WakePort int              // this service's port: sleeping previews link to it
	Activity preview.Activity // last-request times for autosleep; nil knows nothing
}

func (b Envs) env() *preview.Env {
	return &preview.Env{Home: b.Home, Out: &bytes.Buffer{}, WakePort: b.WakePort}
}

// envFor is env for an action: what its commands print becomes the
// activity's progress line (WithProgress), when ctx has one.
func (b Envs) envFor(ctx context.Context) *preview.Env {
	e := b.env()
	if w := ProgressWriter(ctx); w != nil {
		e.Out = w
	}
	return e
}

func (b Envs) List(ctx context.Context, memory bool) ([]preview.Row, error) {
	return b.env().List(ctx, "", memory)
}
func (b Envs) Hosts() ([]preview.HostInfo, error) { return b.env().Hosts() }
func (b Envs) Status(ctx context.Context, id string) (*preview.Status, error) {
	return b.env().Status(ctx, id)
}
func (b Envs) Logs(ctx context.Context, id, service string, tail int) (string, error) {
	var out bytes.Buffer
	err := b.env().Logs(ctx, id, service, false, tail, &out)
	return out.String(), err
}
func (b Envs) Start(ctx context.Context, id string) (string, error) {
	return b.envFor(ctx).Start(ctx, id)
}
func (b Envs) Stop(ctx context.Context, id string) (string, error) {
	return b.envFor(ctx).Stop(ctx, id)
}
func (b Envs) Use(ctx context.Context, id string) (string, error) { return b.envFor(ctx).Use(ctx, id) }

// Down always takes two calls, data or not: the popup shows the list first.
func (b Envs) Down(ctx context.Context, id string, volumes bool, token string) (*preview.DownResult, error) {
	return b.env().Down(ctx, id, preview.DownOptions{Volumes: volumes, Token: token, MCP: true, TwoStep: true})
}
func (b Envs) Routes(ctx context.Context) ([]preview.RuleRow, error) {
	return b.env().RouteList(ctx, "")
}
func (b Envs) Route(ctx context.Context, o preview.RouteOptions) (*preview.RouteResult, error) {
	return b.env().Route(ctx, o)
}
func (b Envs) Unroute(ctx context.Context, rules []string) ([]state.Rule, error) {
	return b.env().RouteRemove(ctx, "", rules)
}

func (b Envs) Sleep(ctx context.Context, id string) (string, error) {
	return b.envFor(ctx).Sleep(ctx, id)
}
func (b Envs) Wake(ctx context.Context, id string) (string, error) {
	return b.envFor(ctx).Wake(ctx, id)
}
func (b Envs) Rewake(ctx context.Context) []string { return b.env().Rewake(ctx) }

func (b Envs) WakeTarget(host, path string, header, cookie func(string) string) (string, string) {
	st, err := (state.Store{Home: b.Home}).Load()
	if err != nil {
		return "", ""
	}
	id := preview.WakeTarget(st, host, path, header, cookie)
	if p := st.Previews[id]; p != nil {
		return id, p.Status
	}
	return "", ""
}

func (b Envs) SleepIdle(ctx context.Context, now time.Time) ([]preview.IdleRow, error) {
	act := b.Activity
	if act == nil {
		act = preview.NoActivity{}
	}
	return b.env().SleepIdle(ctx, act, now)
}

func (b Envs) LogStream(ctx context.Context, id string, o preview.LogOptions, fn func(preview.LogLine) error) error {
	return b.env().LogStream(ctx, id, o, fn)
}
