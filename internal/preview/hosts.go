package preview

import (
	"sort"

	"github.com/phuzle/alm-preview/internal/naming"
)

// HostInfo says which preview a hostname shows: the extension's badge and
// banner work it out from the tab's hostname.
type HostInfo struct {
	Host    string `json:"host"`
	ID      string `json:"id"`
	Project string `json:"project"`
	Slug    string `json:"slug"`
	Service string `json:"service"`
	Public  bool   `json:"public,omitempty"`
	Current bool   `json:"current,omitempty"` // the project's fixed address
	Shared  bool   `json:"shared,omitempty"`  // another preview's service, used by this one
	// Fixed: a fixed address, the same whichever preview holds it: the
	// project's (Current), or a service's host: in its manifest.
	Fixed bool `json:"fixed,omitempty"`
	// NoHTTP: the service doesn't speak HTTP, so nothing a browser can open
	// answers here (state.Service.Addressed). Still listed, so the extension
	// knows the host.
	NoHTTP bool `json:"no_http,omitempty"`
}

// Hosts lists every hostname state knows, with the preview behind it. A
// shared service's hostname is listed under its provider only.
func (e *Env) Hosts() ([]HostInfo, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	out := []HostInfo{}
	for _, p := range st.Sorted("") {
		if p.Status == "down" {
			continue
		}
		for _, n := range p.ServiceNames() {
			if _, shared := p.Shares[n]; shared {
				continue
			}
			s := p.Services[n]
			fixed := s.Host != naming.Host(p.Project, p.Slug, n, s.Public)
			out = append(out, HostInfo{Host: s.Host, ID: p.ID, Project: p.Project, Slug: p.Slug, Service: n, Public: s.Public, Fixed: fixed, NoHTTP: !s.Addressed()})
		}
	}
	for name, pr := range st.Projects {
		if pr.Current == "" || pr.CurrentLink == "" {
			continue
		}
		p := st.Previews[pr.Current]
		if p == nil {
			continue
		}
		out = append(out, HostInfo{Host: pr.CurrentLink, ID: p.ID, Project: name, Slug: p.Slug, Service: p.PublicService(), Public: true, Current: true, Fixed: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out, nil
}
