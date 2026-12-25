package preview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/naming"
	"github.com/phuzle/alm-preview/internal/state"
)

// Seeding (`pv up --data-from ID`) copies another preview's volumes into a
// new preview's volumes before its services start. Only volumes the manifest
// marks `copy: true` are copied, only into volumes this up creates, and only
// from a source that isn't running unless the caller says how to handle that.

// SourceMode says what to do when the source preview is running.
type SourceMode string

const (
	// SourceRefuse refuses to copy from a running source (the default).
	SourceRefuse SourceMode = ""
	// SourceStop stops the source's containers for the copy and starts them
	// again afterwards: a consistent copy, a short outage of the source.
	SourceStop SourceMode = "stop"
	// SourceLive copies while the source runs: no outage, but a database
	// writing at the time may leave a copy it has to recover or can't read.
	SourceLive SourceMode = "live"
)

// Copied is one volume a seed copied.
type Copied struct {
	Key  string `json:"key"`  // the compose volume key
	From string `json:"from"` // the source's volume
	To   string `json:"to"`   // the new preview's volume
}

// SeedResult says what a seed did.
type SeedResult struct {
	From    string   `json:"from"`
	Mode    string   `json:"mode"` // stopped (source was not running), stop-source, live
	Volumes []Copied `json:"volumes"`
	Note    string   `json:"note"`
}

// seedPlan is what was checked before anything starts.
type seedPlan struct {
	src     *state.Preview
	keys    []string          // copyable keys the source has
	from    map[string]string // key → source volume
	running bool              // the source had running containers
	mode    SourceMode
	skipped []string // copyable keys the source has no volume for
}

// planSeed checks a --data-from before anything starts.
func (e *Env) planSeed(ctx context.Context, st *state.State, plan *Plan, from string, mode SourceMode) (*seedPlan, error) {
	m := plan.Manifest
	key := from
	if _, _, ok := naming.SplitID(from); !ok {
		key = naming.ID(m.Name, from) // a bare slug means this project
	}
	src, err := st.Get(key)
	if err != nil {
		return nil, fmt.Errorf("--data-from: %w", err)
	}
	if src.Project != m.Name {
		return nil, fmt.Errorf("--data-from %s: it's a preview of %s, not %s; data is only copied between previews of one project", src.ID, src.Project, m.Name)
	}
	if src.ID == plan.ID {
		return nil, errors.New("--data-from names this preview itself")
	}
	if m.Start.Command != "" {
		return nil, errors.New("--data-from needs start.compose: preview creates the volumes with `docker compose up --no-start` before the copy, which it can't do around start.command")
	}
	keys := m.CopyableVolumes()
	if len(keys) == 0 {
		return nil, fmt.Errorf("--data-from: %s marks no volume as copyable; add `volumes: {NAME: {copy: true}}` with the compose volume's key", m.Path)
	}
	if mode != SourceRefuse && mode != SourceStop && mode != SourceLive {
		return nil, fmt.Errorf("unknown source mode %q", mode)
	}
	have, err := dock.VolumesByKey(ctx, plan.Compose)
	if err != nil {
		return nil, err
	}
	var exists []string
	for _, k := range keys {
		if v, ok := have[k]; ok {
			exists = append(exists, v)
		}
	}
	if len(exists) > 0 {
		return nil, fmt.Errorf("--data-from only fills new volumes, and %s already has %s; `alm pv down %s --volumes` first if that data can go", plan.ID, strings.Join(exists, ", "), plan.ID)
	}
	srcVols, err := dock.VolumesByKey(ctx, src.ComposeProject)
	if err != nil {
		return nil, err
	}
	sp := &seedPlan{src: src, from: map[string]string{}, mode: mode}
	for _, k := range keys {
		if v, ok := srcVols[k]; ok {
			sp.keys = append(sp.keys, k)
			sp.from[k] = v
		} else {
			sp.skipped = append(sp.skipped, k)
		}
	}
	if len(sp.keys) == 0 {
		return nil, fmt.Errorf("--data-from %s: it has none of the copyable volumes (%s)", src.ID, strings.Join(keys, ", "))
	}
	cs, err := dock.Containers(ctx, src.ComposeProject)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.State == "running" || c.State == "restarting" || c.State == "paused" {
			sp.running = true
		}
	}
	if sp.running && mode == SourceRefuse {
		return nil, fmt.Errorf("%s is running, and copying a database's files while it writes can give a broken copy. Choose one:\n"+
			"  --stop-source   stop %s for the copy and start it again afterwards (consistent; a short outage)\n"+
			"  --live-copy     copy while it runs (no outage; the copy may be inconsistent)\n"+
			"or stop it first with `alm pv stop %s` (or `alm pv sleep %s`)", src.ID, src.ID, src.ID, src.ID)
	}
	return sp, nil
}

// seed copies the volumes once compose has created them (`up --no-start`).
func (e *Env) seed(ctx context.Context, plan *Plan, sp *seedPlan) (*SeedResult, error) {
	to, err := dock.VolumesByKey(ctx, plan.Compose)
	if err != nil {
		return nil, err
	}
	res := &SeedResult{From: sp.src.ID, Mode: "stopped"}
	for _, k := range sp.keys {
		if _, ok := to[k]; !ok {
			return nil, fmt.Errorf("--data-from: compose created no volume %q for %s; is the key under the compose file's top-level volumes:, used by a service, and not external?", k, plan.ID)
		}
	}
	if sp.running {
		switch sp.mode {
		case SourceStop:
			res.Mode = "stop-source"
			e.printf("stopping %s for the copy…\n", sp.src.ID)
			if err := dock.Compose(ctx, composeDir(sp.src), os.Environ(), e.out(), e.out(), append(projectArgs(sp.src), "stop")...); err != nil {
				return nil, fmt.Errorf("stopping %s: %w", sp.src.ID, err)
			}
			defer func() {
				e.printf("starting %s again…\n", sp.src.ID)
				if err := dock.Compose(context.WithoutCancel(ctx), composeDir(sp.src), os.Environ(), e.out(), e.out(), append(projectArgs(sp.src), "start")...); err != nil {
					res.Note += fmt.Sprintf(" Starting %s again failed: %v; `alm pv start %s`.", sp.src.ID, err, sp.src.ID)
				}
			}()
		case SourceLive:
			res.Mode = "live"
		}
	}
	label := dock.PreviewLabel + ".copy=" + plan.ID
	for _, k := range sp.keys {
		e.printf("copying volume %s → %s\n", sp.from[k], to[k])
		if err := dock.CopyVolume(ctx, sp.from[k], to[k], label); err != nil {
			return res, fmt.Errorf("copying %s: %w", k, err)
		}
		res.Volumes = append(res.Volumes, Copied{Key: k, From: sp.from[k], To: to[k]})
	}
	switch res.Mode {
	case "stopped":
		res.Note = sp.src.ID + " wasn't running, so the copy is consistent." + res.Note
	case "stop-source":
		res.Note = sp.src.ID + " was stopped during the copy and started again, so the copy is consistent." + res.Note
	case "live":
		res.Note = sp.src.ID + " was running during the copy (--live-copy): a database writing at the time may need recovery, or the copy may be unusable." + res.Note
	}
	if len(sp.skipped) > 0 {
		res.Note += fmt.Sprintf(" %s has no volume for %s, so those start empty.", sp.src.ID, strings.Join(sp.skipped, ", "))
	}
	return res, nil
}
