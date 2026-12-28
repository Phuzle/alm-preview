// Package tmpl expands the manifest's {{…}} templates: {{url.SERVICE}},
// {{host.SERVICE}}, {{preview.slug}}, {{preview.key}}, {{preview.id}} and
// {{project}}.
package tmpl

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var ref = regexp.MustCompile(`\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}`)

// Vars are the values a template can name.
type Vars map[string]string

// New builds the variables for one preview. hosts maps each service to its
// hostname.
func New(project, slug string, hosts map[string]string) Vars {
	v := Vars{
		"project":      project,
		"preview.slug": slug,
		"preview.id":   project + "/" + slug,
		// The slug with _ for -, for names in databases.
		"preview.key": strings.ReplaceAll(slug, "-", "_"),
	}
	for svc, h := range hosts {
		v["host."+svc] = h
		v["url."+svc] = "https://" + h
	}
	return v
}

// Expand replaces every {{name}} in s. A name it doesn't know is an error that
// lists the names it does.
func (v Vars) Expand(s string) (string, error) {
	var bad []string
	out := ref.ReplaceAllStringFunc(s, func(m string) string {
		name := ref.FindStringSubmatch(m)[1]
		if val, ok := v[name]; ok {
			return val
		}
		bad = append(bad, name)
		return m
	})
	if len(bad) > 0 {
		return s, fmt.Errorf("unknown template %s (known: %s)", strings.Join(quote(bad), ", "), strings.Join(v.names(), ", "))
	}
	return out, nil
}

// ExpandAll expands every value of env, keeping the keys.
func (v Vars) ExpandAll(env map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(env))
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		val, err := v.Expand(env[k])
		if err != nil {
			return nil, fmt.Errorf("env %s: %w", k, err)
		}
		out[k] = val
	}
	return out, nil
}

func (v Vars) names() []string {
	n := make([]string, 0, len(v))
	for k := range v {
		n = append(n, "{{"+k+"}}")
	}
	sort.Strings(n)
	return n
}

func quote(s []string) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = "{{" + x + "}}"
	}
	return out
}
