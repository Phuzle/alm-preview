package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"text/tabwriter"
	"text/template"
	"time"
	"unicode/utf8"

	"github.com/phuzle/alm-preview/internal/preview"
)

// `alm pv ls` takes the options every alm ls takes: only active previews
// unless -a, -d for the rest, -f to filter, --format, --json, -q for IDs.
// Active is Row.Active: everything but stopped, down and no containers.

const lsBools = "a,all d,inactive json q,1,quiet,names no-trunc l,long t,time r,reverse h,human no-memory"
const lsStrs = "f,filter format project"

const lsHelp = `usage: alm pv ls [options]

Lists the active previews: running, starting, sleeping or failing. Stopped
previews, ones taken down with their data kept, and ones without containers
are left out; -a shows them too.

  -a, --all               every preview
  -d, --inactive          only the ones left out: stopped, down, no containers
  -f, --filter KEY=VALUE  only what matches (repeat; a word alone matches the ID)
      --project P         only this project
      --format FORMAT     table, json or a Go template, like '{{.ID}} {{.URL}}'
      --json              one JSON array, with every detail
  -q, --quiet             IDs only (also -1)
      --no-trunc          don't shorten long values
  -l, --long              also the project and the last change
  -t                      newest first (last up, stop, sleep or wake)
  -r                      reverse the order
  -h                      times as "3d ago"
      --no-memory         skip docker's memory figures (faster)

Filters: id, project, state, branch, commit, url, folder. Values match
substrings, or globs with * ? [, ignoring case; repeat a key for any of its
values. A state filter looks at every preview, as if with -a.
Fields for --format: .ID .Project .State .Branch .Commit .Memory .URL .Folder .Updated .Current`

// lsFields are the filter keys and --format fields, in table order.
var lsFields = []string{"ID", "Project", "State", "Branch", "Commit", "Memory", "URL", "Folder", "Updated", "Current"}

type lsOpts struct {
	all, off, json, quiet, trunc, long, byTime, reverse, human bool
	format                                                     string
	filter                                                     map[string][]string
}

func parseLs(f *flags) (*lsOpts, error) {
	if len(f.pos) > 0 {
		return nil, fmt.Errorf("ls takes no arguments (got %q); to search, use --filter id=%s", f.pos[0], f.pos[0])
	}
	o := &lsOpts{all: f.bools["all"], off: f.bools["inactive"], json: f.bools["json"], quiet: f.bools["names"], trunc: !f.bools["no-trunc"],
		long: f.bools["long"], byTime: f.bools["time"], reverse: f.bools["reverse"], human: f.bools["human"], format: f.str("format"),
		filter: map[string][]string{}}
	for _, t := range f.strs["filter"] {
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			k, v = "id", t
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if k == "name" || k == "slug" {
			k = "id"
		}
		if k == "status" {
			k = "state"
		}
		if k == "dir" {
			k = "folder"
		}
		i := slices.IndexFunc(lsFields, func(x string) bool { return strings.ToLower(x) == k })
		if i < 0 || k == "memory" || k == "updated" || k == "current" {
			return nil, fmt.Errorf("unknown filter %q (use id, project, state, branch, commit, url, folder)", k)
		}
		o.filter[lsFields[i]] = append(o.filter[lsFields[i]], strings.TrimSpace(v))
	}
	o.all = o.all || len(o.filter["State"]) > 0
	return o, nil
}

// lsValues is a row as the fields of --format and the filters.
func lsValues(r preview.Row, human bool) map[string]string {
	url := r.URL
	for _, u := range r.URLs {
		if r.URL == "" && (url == "" || len(u) < len(url)) {
			url = u // no public service: the shortest
		}
	}
	dir := r.Dir
	if r.Missing {
		dir += " (gone)"
	}
	return map[string]string{"ID": r.ID, "Project": r.Project, "State": r.State, "Branch": r.Branch, "Commit": r.Commit, "Memory": r.Memory,
		"URL": url, "Folder": dir, "Updated": lsTime(r.Updated, human), "Current": fmt.Sprint(r.Current)}
}

func lsTime(t time.Time, human bool) string {
	switch {
	case t.IsZero():
		return ""
	case !human:
		return t.Local().Format("2006-01-02 15:04")
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func lsMatch(pattern, s string) bool {
	pattern, s = strings.ToLower(pattern), strings.ToLower(s)
	if strings.ContainsAny(pattern, "*?[") {
		ok, err := path.Match(pattern, s)
		return err == nil && ok
	}
	return strings.Contains(s, pattern)
}

// runLs prints rows as o asks. Notes go to errOut.
func runLs(rows []preview.Row, o *lsOpts, out, errOut io.Writer) error {
	var kept []preview.Row
	hidden := 0
	for _, r := range rows {
		v := lsValues(r, false)
		if !func() bool {
			for k, want := range o.filter {
				if !slices.ContainsFunc(want, func(p string) bool { return lsMatch(p, v[k]) }) {
					return false
				}
			}
			return true
		}() {
			continue
		}
		switch {
		case o.off && r.Active():
		case !o.off && !o.all && !r.Active():
			hidden++
		default:
			kept = append(kept, r)
		}
	}
	if o.byTime {
		slices.SortStableFunc(kept, func(a, b preview.Row) int { return b.Updated.Compare(a.Updated) })
	}
	if o.reverse {
		slices.Reverse(kept)
	}
	switch {
	case o.format != "" && o.format != "table":
		return lsFormat(kept, o, out)
	case o.json:
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if kept == nil {
			kept = []preview.Row{}
		}
		return enc.Encode(kept)
	case o.quiet:
		for _, r := range kept {
			fmt.Fprintln(out, r.ID)
		}
		return nil
	}
	switch {
	case len(kept) > 0:
		lsTable(kept, o, out)
		if hidden > 0 {
			fmt.Fprintf(errOut, "+%d stopped or down (alm pv ls -a)\n", hidden)
		}
	case len(rows) == 0:
		fmt.Fprintln(errOut, "no previews yet: `alm pv up` in a checkout with a manifest")
	case hidden > 0:
		fmt.Fprintf(errOut, "nothing active (%d stopped or down; use `alm pv ls -a`)\n", hidden)
	case len(o.filter) > 0:
		fmt.Fprintln(errOut, "nothing matches the filter")
	default:
		fmt.Fprintln(errOut, "nothing to show")
	}
	return nil
}

func lsTable(rows []preview.Row, o *lsOpts, out io.Writer) {
	cols := []string{"ID", "State", "Branch", "Commit", "Memory", "URL", "Folder"}
	if o.long {
		cols = []string{"ID", "Project", "State", "Branch", "Commit", "Memory", "Updated", "URL", "Folder"}
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.ToUpper(strings.Join(cols, "\t")))
	for _, r := range rows {
		v := lsValues(r, o.human)
		if r.Current {
			v["ID"] += " *"
		}
		if o.trunc {
			v["Branch"] = cut(v["Branch"], 32, false)
			v["Folder"] = cut(v["Folder"], 48, true)
		}
		cells := make([]string, len(cols))
		for i, c := range cols {
			cells[i] = dash(v[c])
		}
		fmt.Fprintln(w, strings.Join(cells, "\t"))
	}
	w.Flush()
}

// cut shortens s to n characters, from the left for paths.
func cut(s string, n int, left bool) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	if left {
		return "…" + string(r[len(r)-n+1:])
	}
	return string(r[:n-1]) + "…"
}

// lsFormat is docker's --format: json for one object a line, "table …" for
// a header and aligned columns, or a Go template a row.
func lsFormat(rows []preview.Row, o *lsOpts, out io.Writer) error {
	if o.format == "json" {
		for _, r := range rows {
			v := lsValues(r, o.human)
			var b strings.Builder
			for i, k := range lsFields {
				key, _ := json.Marshal(k)
				val, _ := json.Marshal(v[k])
				b.WriteString(map[bool]string{true: "{", false: ","}[i == 0] + string(key) + ":" + string(val))
			}
			fmt.Fprintln(out, b.String()+"}")
		}
		return nil
	}
	format := strings.NewReplacer(`\t`, "\t", `\n`, "\n").Replace(o.format)
	table := false
	if rest, ok := strings.CutPrefix(format, "table"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
		table, format = true, strings.TrimLeft(rest, " ")
	}
	fail := func(err error) error {
		return fmt.Errorf("--format: %v (fields: .%s)", err, strings.Join(lsFields, " ."))
	}
	tmpl, err := template.New("format").Option("missingkey=error").Funcs(template.FuncMap{
		"upper": strings.ToUpper, "lower": strings.ToLower, "trunc": func(n int, s string) string { return cut(s, n, false) },
		"json": func(v any) string { b, _ := json.Marshal(v); return string(b) },
	}).Parse(format)
	if err != nil {
		return fail(err)
	}
	heads := map[string]string{}
	for _, k := range lsFields {
		heads[k] = strings.ToUpper(k)
	}
	if err := tmpl.Execute(io.Discard, heads); err != nil { // a wrong field fails even with no rows
		return fail(err)
	}
	maps := []map[string]string{}
	if table {
		maps = append(maps, heads)
	}
	for _, r := range rows {
		maps = append(maps, lsValues(r, o.human))
	}
	w := out
	var tw *tabwriter.Writer
	if table {
		tw = tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
		w = tw
	}
	for _, m := range maps {
		if err := tmpl.Execute(w, m); err != nil {
			return fail(err)
		}
		fmt.Fprintln(w)
	}
	if tw != nil {
		return tw.Flush()
	}
	return nil
}

// lsCmd is `alm pv ls`.
func lsCmd(rows func(project string, memory bool) ([]preview.Row, error), args []string) error {
	f, err := parse(args, lsBools, lsStrs)
	if err != nil {
		return err
	}
	o, err := parseLs(f)
	if err != nil {
		return err
	}
	// Memory is only shown in the table, the long table and --json.
	memory := !f.bools["no-memory"] && !o.quiet && (o.format == "" || o.format == "table" || strings.Contains(o.format, ".Memory") || o.format == "json")
	all, err := rows(f.str("project"), memory)
	if err != nil {
		return err
	}
	return runLs(all, o, os.Stdout, os.Stderr)
}
