package preview

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

// The web app's remove (PLAN.md section 15, W1c): a dry run lists exactly
// what goes, computed by planDown, the same code Down runs; the run passes
// back the plan's hash and is refused when the list has changed since.

// ErrPlanChanged means something a remove listed changed since the list was
// shown: show it again before removing anything.
var ErrPlanChanged = errors.New("what this removes changed since the list was shown; nothing was removed: look at the list again")

// RemovePlan is a dry run of removing one preview.
type RemovePlan struct {
	ID   string `json:"id"`
	Data bool   `json:"data"` // volumes and images go too
	// Items go: containers, links, rules, hooks it runs, and with Data its
	// volumes and images with sizes.
	Items []Item `json:"items"`
	// Kept are its volumes and images that stay (without Data), no sizes.
	Kept []Item `json:"kept"`
	// Bytes is the sum of the sizes of what goes, as far as Docker said.
	Bytes int64 `json:"bytes"`
	// Hash identifies Items (not sizes); the run must pass it back.
	Hash string `json:"hash"`
	// Warnings are what else it affects: previews using its shared
	// services or wired to it.
	Warnings []string `json:"warnings"`
}

// PlanRemove lists what removing key takes, deleting nothing.
func (e *Env) PlanRemove(ctx context.Context, key string, data bool) (*RemovePlan, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return nil, err
	}
	sizes := map[string]string{}
	if data && len(p.Volumes) > 0 {
		sizes = dock.VolumeSizes(ctx)
	}
	d, err := e.planDown(ctx, st, p, data, sizes)
	if err != nil {
		return nil, err
	}
	plan := &RemovePlan{ID: p.ID, Data: data, Items: d.Items, Kept: []Item{}, Hash: Digest([]Deletion{d}), Warnings: []string{}}
	if plan.Items == nil {
		plan.Items = []Item{}
	}
	for i, it := range plan.Items {
		if it.Size != "" {
			b := int64(parseBytes(it.Size))
			plan.Items[i].Bytes = b
			plan.Bytes += b
		}
	}
	if !data {
		for _, v := range dock.Exists(ctx, "volume", p.Volumes) {
			plan.Kept = append(plan.Kept, Item{Kind: "volume", Name: v})
		}
		for _, img := range dock.Exists(ctx, "image", p.Images) {
			plan.Kept = append(plan.Kept, Item{Kind: "image", Name: img})
		}
	}
	plan.Warnings = append(plan.Warnings, useWarnings(st, p.ID)...)
	for _, q := range st.Sorted("") {
		for svc, ups := range q.Wires {
			for up, t := range ups {
				if strings.HasPrefix(t, p.ID+".") {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("%s's %s is wired to it (%s): the wire is dropped and %s keeps its address until its next up", q.ID, svc, up, q.ID))
				}
			}
		}
	}
	return plan, nil
}

// RunRemove removes key exactly as plan hash listed it, data only when
// data is set. Worktree and code are never touched: only what state says
// preview created.
func (e *Env) RunRemove(ctx context.Context, key string, data bool, hash string) (*DownResult, error) {
	if hash == "" {
		return nil, errors.New("a remove needs the hash of the list it shows")
	}
	return e.Down(ctx, key, DownOptions{Volumes: data, Digest: hash})
}

// CheckRemove says whether removing key would still remove exactly what
// hash listed (sizes aside), deleting nothing.
func (e *Env) CheckRemove(ctx context.Context, key string, data bool, hash string) error {
	p, st, err := e.Lookup(key)
	if err != nil {
		return err
	}
	d, err := e.planDown(ctx, st, p, data, map[string]string{})
	if err != nil {
		return err
	}
	if Digest([]Deletion{d}) != hash {
		return ErrPlanChanged
	}
	return nil
}

// useWarnings is one line per running consumer of provider, naming each
// once with every service it takes from it.
func useWarnings(st *state.State, provider string) []string {
	var out []string
	for _, u := range GroupUses(st.Consumers(provider), func(a state.Attachment) bool {
		c := st.Previews[a.Consumer]
		return c != nil && c.Status != "down"
	}) {
		out = append(out, fmt.Sprintf("%s: %s until %s is up again", u.Sentence(), stopsWorking(len(u.Services)), provider))
	}
	return out
}

// stopsWorking is "that stops working" or "those stop working".
func stopsWorking(n int) string {
	if n == 1 {
		return "that stops working"
	}
	return "those stop working"
}
