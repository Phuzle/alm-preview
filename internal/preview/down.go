package preview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/phuzle/alm-preview/internal/alm"
	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/trust"
)

func (e *Env) trustedByHash(p *state.Preview) error {
	ok, err := trust.IsTrusted(e.Home, p.ManifestHash)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: %s's manifest is no longer approved; run `alm pv up %s` in a terminal", ErrUntrusted, p.ID, p.Dir)
	}
	return nil
}

// Item is one thing a deletion removes.
type Item struct {
	Kind string `json:"kind"` // container, volume, image, link
	Name string `json:"name"`
	Size string `json:"size,omitempty"`
	// Bytes is Size as a number, when Docker gave one (the web app's plan).
	Bytes int64 `json:"bytes,omitempty"`
}

// Deletion is what `pv down` or `pv gc` will remove, per preview.
type Deletion struct {
	ID      string `json:"id"`
	Reason  string `json:"reason,omitempty"` // for gc
	Volumes bool   `json:"volumes"`          // data goes too
	Items   []Item `json:"items"`
	// Running: some of its containers run; removing it stops them first.
	Running bool `json:"running,omitempty"`
}

// plan lists exactly what removing p takes: its containers, the links state
// says it made, and with data its recorded volumes and images.
func (e *Env) planDown(ctx context.Context, st *state.State, p *state.Preview, volumes bool, sizes map[string]string) (Deletion, error) {
	d := Deletion{ID: p.ID, Volumes: volumes}
	cs, err := dock.Containers(ctx, p.ComposeProject)
	if err != nil {
		return d, err
	}
	for _, c := range cs {
		d.Items = append(d.Items, Item{Kind: "container", Name: c.Name})
		if c.State == "running" || c.State == "restarting" {
			d.Running = true
		}
	}
	links := slices.Clone(p.Links)
	if pr := st.Projects[p.Project]; pr != nil && pr.Current == p.ID && pr.CurrentLink != "" {
		links = append(links, pr.CurrentLink)
	}
	sort.Strings(links)
	for _, l := range links {
		d.Items = append(d.Items, Item{Kind: "link", Name: "https://" + l})
	}
	if pr := st.Projects[p.Project]; pr != nil {
		for _, r := range pr.Rules {
			if r.HostOf == p.ID || r.Target == p.ID {
				d.Items = append(d.Items, Item{Kind: "rule", Name: r.ID + " " + ruleKey(r) + " → " + r.Target})
			}
		}
	}
	d.Items = append(d.Items, detachItems(p.Shares)...)
	if volumes {
		if m, _ := e.purgeManifest(p); m != nil {
			d.Items = append(d.Items, Item{Kind: "hook", Name: "on_purge of " + p.ID + " (its data outside its volumes)"})
		}
		for _, v := range dock.Exists(ctx, "volume", p.Volumes) {
			d.Items = append(d.Items, Item{Kind: "volume", Name: v, Size: sizes[v]})
		}
		for _, img := range dock.Exists(ctx, "image", p.Images) {
			d.Items = append(d.Items, Item{Kind: "image", Name: img, Size: dock.ImageSize(ctx, img)})
		}
	}
	return d, nil
}

// Digest identifies a list of deletions, without sizes (they move).
func Digest(ds []Deletion) string {
	h := sha256.New()
	for _, d := range ds {
		fmt.Fprintf(h, "%s %v\n", d.ID, d.Volumes)
		if d.Running { // one that started since the list was shown changes it
			fmt.Fprintln(h, "  running")
		}
		for _, it := range d.Items {
			fmt.Fprintf(h, "  %s %s\n", it.Kind, it.Name)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Describe renders deletions for a prompt or an MCP answer.
func Describe(ds []Deletion) string {
	var b strings.Builder
	for _, d := range ds {
		fmt.Fprintf(&b, "%s", d.ID)
		if d.Reason != "" {
			fmt.Fprintf(&b, " (%s)", d.Reason)
		}
		b.WriteString(":\n")
		if len(d.Items) == 0 {
			b.WriteString("  nothing left in Docker or alm; only its record goes\n")
		}
		for _, it := range d.Items {
			fmt.Fprintf(&b, "  %-9s %s", it.Kind, it.Name)
			if it.Size != "" {
				fmt.Fprintf(&b, "  (%s)", it.Size)
			}
			b.WriteString("\n")
		}
		if !d.Volumes {
			b.WriteString("  volumes and images are kept (--volumes removes them)\n")
		}
	}
	return b.String()
}

// DownResult is the answer of a down or gc.
type DownResult struct {
	Done      bool       `json:"done"`
	Deletions []Deletion `json:"deletions"`
	Token     string     `json:"token,omitempty"` // MCP: pass it back to delete
	Message   string     `json:"message"`
}

// DownOptions say how a deletion is confirmed.
type DownOptions struct {
	Volumes bool
	Yes     bool   // the user already said yes (--yes)
	Token   string // MCP's second call
	MCP     bool   // two-step: without a token, only list
	// TwoStep asks (two steps over MCP) even when no data goes: the
	// browser extension confirms every removal with its list.
	TwoStep bool
	// Digest is the web app's: the hash of the list it showed. The removal
	// goes ahead only if the list is still the same (ErrPlanChanged).
	Digest string
}

// asks says whether a down needs a yes (or two steps): data goes, or the
// caller wants it for every removal.
func (o DownOptions) asks() bool { return o.Volumes || o.TwoStep }

// Down removes a preview: containers and links; with Volumes also its data.
func (e *Env) Down(ctx context.Context, key string, o DownOptions) (*DownResult, error) {
	p, st, err := e.Lookup(key)
	if err != nil {
		return nil, err
	}
	sizes := map[string]string{}
	if o.Volumes && len(p.Volumes) > 0 && o.Token == "" && o.Digest == "" {
		sizes = dock.VolumeSizes(ctx)
	}
	d, err := e.planDown(ctx, st, p, o.Volumes, sizes)
	if err != nil {
		return nil, err
	}
	ds := []Deletion{d}
	if ok, res, err := e.confirmDeletion(ds, "down:"+p.ID, o, o.asks()); !ok {
		return res, err
	}
	consumers := st.Consumers(p.ID)
	if err := e.remove(ctx, p, o.Volumes); err != nil {
		return nil, err
	}
	msg := "removed " + p.ID
	if len(consumers) > 0 {
		msg += fmt.Sprintf("\n  still attached, until it's up again: %s", strings.Join(UsedBy(consumers), ", "))
	}
	return &DownResult{Done: true, Deletions: ds, Message: msg}, nil
}

// detachItems is one on_detach line per provider, naming its services:
// "on_detach of sso/main for keycloak, vault".
func detachItems(shares map[string]*state.Share) []Item {
	byProvider := map[string][]string{}
	var providers []string
	for _, svc := range sortedKeys(shares) {
		pr := shares[svc].Provider
		if _, ok := byProvider[pr]; !ok {
			providers = append(providers, pr)
		}
		byProvider[pr] = append(byProvider[pr], svc)
	}
	var out []Item
	for _, pr := range providers {
		out = append(out, Item{Kind: "hook", Name: "on_detach of " + pr + " for " + strings.Join(byProvider[pr], ", ")})
	}
	return out
}

// confirmDeletion asks, checks --yes, or runs the two-step token. ok means go
// ahead; otherwise res (and err) are the answer to return.
func (e *Env) confirmDeletion(ds []Deletion, action string, o DownOptions, ask bool) (bool, *DownResult, error) {
	text := Describe(ds)
	digest := Digest(ds)
	switch {
	case o.Digest != "":
		if o.Digest != digest {
			return false, nil, ErrPlanChanged
		}
		return true, nil, nil
	case o.MCP && !ask:
		return true, nil, nil
	case o.MCP && o.Token == "":
		tok, err := e.store().IssueToken(action, digest)
		if err != nil {
			return false, nil, err
		}
		return false, &DownResult{Deletions: ds, Token: tok,
			Message: "Nothing was deleted. This would delete:\n" + text + "\nTo delete exactly this, call again with token " + tok + " (valid for 10 minutes)."}, nil
	case o.MCP:
		if err := e.store().UseToken(o.Token, action, digest); err != nil {
			return false, nil, err
		}
		return true, nil, nil
	case !ask || o.Yes:
		e.printf("%s", text)
		return true, nil, nil
	case e.Confirm == nil:
		return false, nil, errors.New("this deletes data and there's no terminal to ask in; check the list with a terminal, or pass --yes:\n" + text)
	}
	e.askf("This deletes:\n%s", text)
	if !e.Confirm("Delete all of it?") {
		return false, &DownResult{Deletions: ds, Message: "nothing deleted"}, nil
	}
	return true, nil, nil
}

// remove takes down p. Only what state recorded is touched.
func (e *Env) remove(ctx context.Context, p *state.Preview, volumes bool) error {
	var errs []string
	args := append(projectArgs(p), "down", "--remove-orphans")
	if volumes {
		args = append(args, "--volumes")
	}
	if err := dock.Compose(ctx, composeDir(p), os.Environ(), e.out(), e.out(), args...); err != nil {
		errs = append(errs, err.Error())
	}
	// The project's group first: its rules on p's hostnames or pointing at
	// p go, and so does the fixed address if p is current.
	err := e.store().Update(func(st *state.State) error {
		pr := st.Projects[p.Project]
		if pr == nil {
			return nil
		}
		if pr.Current == p.ID {
			pr.Current = ""
		}
		kept := pr.Rules[:0]
		for _, r := range pr.Rules {
			if r.HostOf != p.ID && r.Target != p.ID && !(r.HostOf == "current" && pr.Current == "") {
				kept = append(kept, r)
			}
		}
		pr.Rules = kept
		return nil
	})
	if err != nil {
		return err
	}
	st, err := e.store().Load()
	if err != nil {
		return err
	}
	if pr := st.Projects[p.Project]; pr != nil {
		if pr.Group != "" {
			if _, err := e.applyProject(ctx, p.Project); err != nil {
				errs = append(errs, err.Error())
			}
		} else if pr.Current == "" && pr.CurrentLink != "" && st.HostOwner(pr.CurrentLink) == p.Project+" (current)" {
			// A fixed address from before groups: remove it the old way.
			if err := alm.Unlink(ctx, pr.CurrentLink); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	if p.Group != "" {
		if err := alm.RemoveGroup(ctx, p.Group); err != nil {
			errs = append(errs, err.Error())
		}
	} else {
		for _, l := range p.Links { // links from before groups
			if err := alm.Unlink(ctx, l); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	if len(p.Shares) > 0 {
		for _, w := range e.detach(ctx, p, p.Shares) {
			e.printf("warning: %s\n", w)
		}
	}
	var keptVols, keptImgs []string
	if volumes {
		switch m, err := e.purgeManifest(p); {
		case err != nil:
			errs = append(errs, "on_purge didn't run: "+err.Error())
		case m != nil:
			if err := e.runOwnHook(ctx, "on_purge", p, m); err != nil {
				errs = append(errs, err.Error())
			}
		}
		for _, v := range dock.Exists(ctx, "volume", p.Volumes) {
			if err := dock.RemoveVolume(ctx, v); err != nil {
				errs = append(errs, err.Error())
				keptVols = append(keptVols, v)
			}
		}
		for _, img := range dock.Exists(ctx, "image", p.Images) {
			if err := dock.RemoveImage(ctx, img); err != nil {
				errs = append(errs, err.Error())
				keptImgs = append(keptImgs, img)
			}
		}
	} else {
		keptVols = dock.Exists(ctx, "volume", p.Volumes)
		keptImgs = dock.Exists(ctx, "image", p.Images)
	}
	_ = os.Remove(overridePath(e.Home, p.ComposeProject))
	err = e.store().Update(func(st *state.State) error {
		q := st.Previews[p.ID]
		if q == nil {
			return nil
		}
		if pr := st.Projects[p.Project]; pr != nil && pr.Current == "" && len(pr.Rules) == 0 && pr.Group == "" {
			delete(st.Projects, p.Project)
		}
		// Wires that point at p go; the frontends keep their current env
		// until their next up.
		for _, other := range st.Previews {
			for svc, ups := range other.Wires {
				for up, t := range ups {
					if strings.HasPrefix(t, p.ID+".") {
						delete(ups, up)
					}
				}
				if len(ups) == 0 {
					delete(other.Wires, svc)
				}
			}
		}
		if volumes {
			// on_purge ran for what it keeps in shared services; whether it
			// dropped them isn't known, and nothing else could.
			q.Areas = nil
		}
		if len(keptVols) == 0 && len(keptImgs) == 0 && len(q.Areas) == 0 {
			delete(st.Previews, p.ID)
			return nil
		}
		// Keep the record so the data can be removed later, and only by us.
		q.Status, q.Links, q.Volumes, q.Images = "down", nil, keptVols, keptImgs
		q.Group, q.Joined, q.Wires = "", nil, nil
		for n, s := range q.Services {
			s.Container = ""
			q.Services[n] = s
		}
		return nil
	})
	if err != nil {
		errs = append(errs, err.Error())
	}
	e.dropNetwork(ctx)
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	return nil
}

// GCReason says why a preview is stale, or "".
func GCReason(p *state.Preview) string {
	if _, err := os.Stat(p.Dir); err != nil {
		return "folder is gone"
	}
	// A preview of a plain folder (no commit at its up) stays.
	if p.Commit != "" && gitx.Toplevel(p.Dir) == "" {
		return "folder is no longer a git checkout"
	}
	if p.Branch != "" && !gitx.BranchExists(p.Dir, p.Branch) {
		return "branch " + p.Branch + " is gone"
	}
	return ""
}

// planGC is what gc removes: each preview whose folder or branch is gone,
// with its data. sized reads volume sizes (for showing; digests leave them
// out).
func (e *Env) planGC(ctx context.Context, st *state.State, sized bool) ([]*state.Preview, []Deletion, error) {
	var stale []*state.Preview
	var ds []Deletion
	var sizes map[string]string
	for _, p := range st.Sorted("") {
		why := GCReason(p)
		if why == "" {
			continue
		}
		if sizes == nil {
			sizes = map[string]string{}
			if sized {
				sizes = dock.VolumeSizes(ctx)
			}
		}
		d, err := e.planDown(ctx, st, p, true, sizes)
		if err != nil {
			return nil, nil, err
		}
		d.Reason = why
		stale = append(stale, p)
		ds = append(ds, d)
	}
	return stale, ds, nil
}

// GC removes previews whose folder or branch is gone, data included.
func (e *Env) GC(ctx context.Context, o DownOptions) (*DownResult, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	stale, ds, err := e.planGC(ctx, st, o.Token == "" && o.Digest == "")
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return &DownResult{Done: true, Deletions: []Deletion{}, Message: "nothing to clean up"}, nil
	}
	if ok, res, err := e.confirmDeletion(ds, "gc", o, true); !ok {
		return res, err
	}
	var errs []string
	for _, p := range stale {
		if err := e.remove(ctx, p, true); err != nil {
			errs = append(errs, p.ID+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "\n"))
	}
	return &DownResult{Done: true, Deletions: ds, Message: fmt.Sprintf("removed %d stale preview(s)", len(stale))}, nil
}
