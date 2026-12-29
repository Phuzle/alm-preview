package preview

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/state"
	"github.com/phuzle/alm-preview/internal/tmpl"
)

// planAreas finds what a preview keeps inside the shared services it uses:
// each service's data: names, expanded; without them, a guess from the
// database URLs among its expanded consume_env.
func planAreas(m *manifest.Manifest, vars tmpl.Vars, shares map[string]*state.Share, consumeEnv map[string]map[string]string) ([]state.Area, error) {
	var out []state.Area
	for _, name := range sortedKeys(shares) {
		sh, svc := shares[name], m.Services[name]
		if svc == nil {
			continue
		}
		at := func(kind, area string, guessed bool) state.Area {
			return state.Area{Kind: kind, Name: area, Provider: sh.Provider, Service: sh.ProviderService, Guessed: guessed}
		}
		if len(svc.Data) > 0 {
			v := sharedVars(vars, sh)
			for i, d := range svc.Data {
				n, err := v.Expand(d.Name)
				if err != nil {
					return nil, fmt.Errorf("services.%s.data[%d].name: %w", name, i, err)
				}
				out = appendArea(out, at(d.Kind, n, false))
			}
			continue
		}
		env := consumeEnv[name]
		for _, k := range sortedKeys(env) {
			if kind, n, ok := guessArea(env[k]); ok {
				out = appendArea(out, at(kind, n, true))
			}
		}
	}
	return out, nil
}

// urlKinds are the URL schemes that name a database, by area kind.
var urlKinds = map[string]string{
	"postgres": "postgres", "postgresql": "postgres",
	"mysql": "mysql", "mariadb": "mysql",
	"mongodb": "mongo", "mongodb+srv": "mongo",
	"clickhouse": "clickhouse",
	"redis":      "redis", "rediss": "redis",
}

// guessArea reads a database URL's database: the first segment of its
// path (postgres://u:p@pg:5432/shop_a?sslmode=disable is shop_a).
// Redis's default database 0 is nobody's own, so it isn't one.
func guessArea(v string) (kind, name string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil || u.Host == "" {
		return "", "", false
	}
	kind = urlKinds[strings.ToLower(u.Scheme)]
	if kind == "" {
		return "", "", false
	}
	name, _, _ = strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	if name == "" || kind == "redis" && name == "0" {
		return "", "", false
	}
	return kind, name, true
}

func appendArea(as []state.Area, a state.Area) []state.Area {
	for _, b := range as {
		if b.Same(a) {
			return as
		}
	}
	return append(as, a)
}

// unionAreas adds found to had: a place already recorded keeps its Since,
// and stops being a guess once data: names it.
func unionAreas(had, found []state.Area, now time.Time) []state.Area {
	out := append([]state.Area(nil), had...)
next:
	for _, a := range found {
		for i, b := range out {
			if b.Same(a) {
				out[i].Guessed = b.Guessed && a.Guessed
				continue next
			}
		}
		a.Since = now
		out = append(out, a)
	}
	return out
}
