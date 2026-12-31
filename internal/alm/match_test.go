package alm

import "testing"

func TestAtLeast(t *testing.T) {
	for line, want := range map[string]bool{
		"alm 0.16.0":       true,
		"alm 0.16.1":       true,
		"alm v0.17.0-dev":  true,
		"alm 1.0.0":        true,
		"alm 0.15.9":       false,
		"alm 0.9.99":       false,
		"0.16.0":           true,
		"alm dev":          false,
		"":                 false,
		"alm 0.16":         false,
		"alm 0.16.0+abc\n": true,
	} {
		if got := AtLeast(line, MatchVersion); got != want {
			t.Errorf("AtLeast(%q) = %v, want %v", line, got, want)
		}
	}
}
