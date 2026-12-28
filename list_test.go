package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

func lsRows() []preview.Row {
	now := time.Now()
	return []preview.Row{
		{ID: "shop/main", Project: "shop", State: "running", Branch: "main", Dir: "/w/shop", URLs: map[string]string{"web": "https://main.shop.localhost"}, Updated: now.Add(-3 * time.Hour), Current: true},
		{ID: "shop/feat", Project: "shop", State: "sleeping", Branch: "feat", Dir: "/w/feat", Updated: now.Add(-time.Hour)},
		{ID: "shop/old", Project: "shop", State: "stopped", Branch: "old", Dir: "/w/old", Updated: now.Add(-48 * time.Hour)},
		{ID: "docs/site", Project: "docs", State: "down (data kept)", Branch: "main", Dir: "/w/docs", Updated: now.Add(-2 * time.Hour)},
		{ID: "docs/new", Project: "docs", State: "failed, stopped", Branch: "new", Dir: "/w/new", Updated: now},
	}
}

func ls(t *testing.T, args ...string) (string, string) {
	t.Helper()
	f, err := parse(args, lsBools, lsStrs)
	if err != nil {
		t.Fatal(err)
	}
	o, err := parseLs(f)
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runLs(lsRows(), o, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	return out.String(), errOut.String()
}

func TestRowActive(t *testing.T) {
	for state, want := range map[string]bool{"running": true, "sleeping": true, "sleeping (waking)": true, "starting": true, "failed, stopped": true,
		"unhealthy (1)": true, "partial (1/2 running)": true, "stopped": false, "down (data kept)": false, "no containers": false} {
		if got := (preview.Row{State: state}).Active(); got != want {
			t.Errorf("%q active = %v", state, got)
		}
	}
}

func TestLsActiveByDefault(t *testing.T) {
	out, note := ls(t, "-q")
	if out != "shop/main\nshop/feat\ndocs/new\n" {
		t.Errorf("ls -q:\n%s", out)
	}
	if note != "" {
		t.Errorf("-q noted %q", note)
	}
	out, note = ls(t)
	if !strings.Contains(out, "shop/main *") || strings.Contains(out, "shop/old") || note != "+2 stopped or down (alm pv ls -a)\n" {
		t.Errorf("ls:\n%s%s", out, note)
	}
	if out, _ := ls(t, "-aq"); strings.Count(out, "\n") != 5 {
		t.Errorf("ls -a:\n%s", out)
	}
	if out, _ := ls(t, "-dq"); out != "shop/old\ndocs/site\n" {
		t.Errorf("ls -d:\n%s", out)
	}
}

func TestLsFilterAndOrder(t *testing.T) {
	// a state filter looks at everything, as with -a
	if out, _ := ls(t, "-q", "-f", "state=stop"); out != "shop/old\ndocs/new\n" {
		t.Errorf("state=stop:\n%s", out)
	}
	if out, _ := ls(t, "-q", "-f", "id=shop/*", "-f", "branch=feat"); out != "shop/feat\n" {
		t.Errorf("glob and branch:\n%s", out)
	}
	if out, _ := ls(t, "-aqt"); !strings.HasPrefix(out, "docs/new\nshop/feat\ndocs/site\n") {
		t.Errorf("-t:\n%s", out)
	}
	if out, _ := ls(t, "-aqtr"); !strings.HasPrefix(out, "shop/old\n") {
		t.Errorf("-tr:\n%s", out)
	}
	_, note := ls(t, "-f", "project=nothing")
	if note != "nothing matches the filter\n" {
		t.Errorf("no match: %q", note)
	}
}

func TestLsFormats(t *testing.T) {
	out, _ := ls(t, "--format", "{{.ID}} {{.URL}}", "-f", "shop/main")
	if out != "shop/main https://main.shop.localhost\n" {
		t.Errorf("template: %q", out)
	}
	out, _ = ls(t, "--format", `table {{.ID}}\t{{.State}}`, "-f", "state=sleep")
	if !strings.HasPrefix(out, "ID          STATE\nshop/feat   sleeping") {
		t.Errorf("table: %q", out)
	}
	out, _ = ls(t, "--format", "json", "-f", "shop/feat")
	var m map[string]string
	if err := json.Unmarshal([]byte(out), &m); err != nil || m["ID"] != "shop/feat" || m["State"] != "sleeping" {
		t.Errorf("json line %q: %v", out, err)
	}
	out, _ = ls(t, "--json", "-d")
	var rows []preview.Row
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Errorf("--json -d: %v %s", err, out)
	}
	if out, _ := ls(t, "--json", "-f", "nothing"); strings.TrimSpace(out) != "[]" {
		t.Errorf("empty --json: %q", out)
	}
	if out, _ := ls(t, "-lh", "-f", "shop/old", "-a"); !strings.Contains(out, "UPDATED") || !strings.Contains(out, "2d ago") {
		t.Errorf("-lh:\n%s", out)
	}
}

func TestLsErrors(t *testing.T) {
	for _, args := range [][]string{{"docs"}, {"-f", "memory=1"}, {"--format", "{{.Nope}}"}, {"-x"}} {
		f, err := parse(args, lsBools, lsStrs)
		if err == nil {
			var o *lsOpts
			if o, err = parseLs(f); err == nil {
				err = runLs(nil, o, &bytes.Buffer{}, &bytes.Buffer{})
			}
		}
		if err == nil {
			t.Errorf("%v: no error", args)
		}
	}
}
