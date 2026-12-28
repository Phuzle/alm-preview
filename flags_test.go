package main

import "testing"

func TestParse(t *testing.T) {
	f, err := parse([]string{"shop/a", "--volumes", "--profile", "x,y", "--name=n", "web"}, "volumes", "profile name")
	if err != nil {
		t.Fatal(err)
	}
	if !f.bools["volumes"] || f.str("name") != "n" || len(f.strs["profile"]) != 2 || f.arg(0) != "shop/a" || f.arg(1) != "web" {
		t.Errorf("parsed %+v", f)
	}
	if _, err := parse([]string{"--nope"}, "", ""); err == nil {
		t.Error("unknown flag accepted")
	}
	if _, err := parse([]string{"--name"}, "", "name"); err == nil {
		t.Error("missing value accepted")
	}
}

func TestParseLikeAlm(t *testing.T) {
	f, err := parse([]string{"-ltr", "--filter=state=run", "-f", "id=shop/*", "-n", "50", "-qy"}, "l,long t,time r,reverse"+commonOpts, "f,filter n,tail")
	if err != nil {
		t.Fatal(err)
	}
	if !f.bools["long"] || !f.bools["time"] || !f.bools["reverse"] || !f.bools["quiet"] || !f.bools["yes"] {
		t.Errorf("bools %v", f.bools)
	}
	if len(f.strs["filter"]) != 2 || f.str("tail") != "50" {
		t.Errorf("strs %v", f.strs)
	}
	// A letter that takes a value goes last: -fn would leave -f without one.
	if _, err := parse([]string{"-nl", "5"}, "l", "n"); err == nil {
		t.Error("-nl accepted")
	}
	if _, err := parse([]string{"-lx"}, "l", ""); err == nil {
		t.Error("unknown letter in -lx accepted")
	}
	if _, err := parse([]string{"--long=1"}, "l,long", ""); err == nil {
		t.Error("value for a bool accepted")
	}
	// Whole names still win over letters: -json is --json.
	if f, err := parse([]string{"-json"}, "json j s o n", ""); err != nil || !f.bools["json"] || f.bools["j"] {
		t.Errorf("-json: %v %v", f, err)
	}
	if f, _ := parse([]string{"--", "-q"}, commonOpts, ""); f.bools["quiet"] || f.arg(0) != "-q" {
		t.Error("-- didn't end the options")
	}
}
