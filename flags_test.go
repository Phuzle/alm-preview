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
