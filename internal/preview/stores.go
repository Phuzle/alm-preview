package preview

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

// Store is one place where data stays: a Docker volume, or an area a
// preview keeps inside another preview's shared service.
type Store struct {
	ID   string `json:"id"`   // volume:NAME, or KIND:PROVIDER:SERVICE:NAME
	Name string `json:"name"` // the volume, database or path
	Kind string `json:"kind"` // volume, or one of manifest.DataKinds
	// Owner is the preview that keeps it; "" when nobody does (a volume
	// left by a preview that is gone).
	Owner string `json:"owner,omitempty"`
	// OwnerDown: the owner was removed without its data, which stays.
	OwnerDown bool `json:"owner_down,omitempty"`
	// OwnerGone is, for a volume nobody owns, the compose project that
	// made it (pv-PROJECT-SLUG).
	OwnerGone string `json:"owner_gone,omitempty"`
	// Provider and Service hold an area: the preview and its service.
	Provider     string `json:"provider,omitempty"`
	Service      string `json:"service,omitempty"`
	ProviderGone bool   `json:"provider_gone,omitempty"` // the provider isn't a preview any more
	Guessed      bool   `json:"guessed,omitempty"`       // an area guessed from consume_env
	Key          string `json:"key,omitempty"`           // a volume's compose key
	// Size is in bytes: volumes only, once Docker has been asked.
	Size *int64 `json:"size,omitempty"`
	// Removal is what removing its owner with data does to it: deleted
	// (its volumes), on_purge (the owner's on_purge hook runs; what it
	// drops isn't known), kept (nothing touches it), or none (nobody owns
	// it).
	Removal string    `json:"removal"`
	Purge   string    `json:"purge,omitempty"` // the on_purge command, with Removal on_purge
	Since   time.Time `json:"since,omitzero"`  // an area: when an up first found it
}

// StoreList is every store, for the Data page.
type StoreList struct {
	Stores []Store `json:"stores"`
	// SizedAt is when Docker's volumes and sizes were read; zero until the
	// first read ends (then only volumes in state show, without sizes).
	SizedAt time.Time `json:"sized_at,omitzero"`
}

// VolumeID and AreaID are a store's ID.
func VolumeID(name string) string { return "volume:" + name }
func AreaID(a state.Area) string {
	return a.Kind + ":" + a.Provider + ":" + a.Service + ":" + a.Name
}

// Stores lists every volume a preview owns or left behind, and every area
// previews keep in shared services. With a cache it doesn't wait for
// Docker.
func (e *Env) Stores(ctx context.Context) (*StoreList, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	vols, at := e.volumeList(ctx)
	return buildStores(st, vols, at, purgeOf), nil
}

// purgeOf is p's on_purge command, from its manifest.
func purgeOf(p *state.Preview) string {
	for _, h := range hooksOf(p) {
		if h.Name == "on_purge" {
			return h.Run
		}
	}
	return ""
}

func buildStores(st *state.State, vols []dock.VolumeInfo, at time.Time, purge func(*state.Preview) string) *StoreList {
	out := &StoreList{Stores: []Store{}, SizedAt: at}
	byVol := map[string]dock.VolumeInfo{}
	for _, v := range vols {
		byVol[v.Name] = v
	}
	owned := map[string]bool{}
	byCompose := map[string]*state.Preview{}
	for _, p := range st.Sorted("") {
		byCompose[p.ComposeProject] = p
		down := p.Status == "down"
		for _, name := range p.Volumes {
			owned[name] = true
			v, seen := byVol[name]
			if !seen && !at.IsZero() {
				continue // Docker no longer has it
			}
			out.Stores = append(out.Stores, volumeStore(v, name, p.ID, down))
		}
		if len(p.Areas) == 0 {
			continue
		}
		cmd := purge(p)
		for _, a := range p.Areas {
			s := Store{ID: AreaID(a), Name: a.Name, Kind: a.Kind, Owner: p.ID, OwnerDown: down,
				Provider: a.Provider, Service: a.Service, ProviderGone: st.Previews[a.Provider] == nil,
				Guessed: a.Guessed, Removal: "kept", Since: a.Since}
			if cmd != "" {
				s.Removal, s.Purge = "on_purge", cmd
			}
			out.Stores = append(out.Stores, s)
		}
	}
	for _, v := range vols {
		if owned[v.Name] || !strings.HasPrefix(v.Project, "pv-") {
			continue
		}
		if p := byCompose[v.Project]; p != nil {
			// Made after its last up: compose down --volumes takes it too.
			out.Stores = append(out.Stores, volumeStore(v, v.Name, p.ID, p.Status == "down"))
			continue
		}
		s := volumeStore(v, v.Name, "", false)
		s.OwnerGone, s.Removal = v.Project, "none"
		out.Stores = append(out.Stores, s)
	}
	sort.SliceStable(out.Stores, func(i, j int) bool {
		a, b := out.Stores[i], out.Stores[j]
		if a.Owner != b.Owner {
			return a.Owner < b.Owner
		}
		if (a.Kind == "volume") != (b.Kind == "volume") {
			return a.Kind == "volume"
		}
		return a.Name < b.Name
	})
	return out
}

func volumeStore(v dock.VolumeInfo, name, owner string, down bool) Store {
	s := Store{ID: VolumeID(name), Name: name, Kind: "volume", Owner: owner, OwnerDown: down, Key: v.Key, Removal: "deleted"}
	if n, ok := dock.ParseSize(v.Size); ok {
		s.Size = &n
	}
	return s
}
