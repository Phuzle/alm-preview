package trust

import (
	"reflect"
	"testing"
)

func TestDiff(t *testing.T) {
	old := "start:\n  compose: [compose.yml]\nhooks:\n  on_create: ./seed.sh\n"
	now := "start:\n  compose: [compose.yml]\nhooks:\n  on_create: ./seed.sh --fresh\n  on_purge: ./drop.sh\n"
	want := []Line{
		{" ", "start:"}, {" ", "  compose: [compose.yml]"}, {" ", "hooks:"},
		{"-", "  on_create: ./seed.sh"}, {"+", "  on_create: ./seed.sh --fresh"}, {"+", "  on_purge: ./drop.sh"},
	}
	if got := Diff(old, now); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	// Nothing earlier: all of it is new.
	if got := Diff("", "a\nb\n"); !reflect.DeepEqual(got, []Line{{"+", "a"}, {"+", "b"}}) {
		t.Fatalf("all new: %v", got)
	}
	if got := Diff("a\n", ""); !reflect.DeepEqual(got, []Line{{"-", "a"}}) {
		t.Fatalf("all gone: %v", got)
	}
}

func TestLastApproved(t *testing.T) {
	home := t.TempDir()
	if s, _ := LastApproved(home, "/m.yml"); s != "" {
		t.Fatalf("none: %q", s)
	}
	Approve(home, "h0", "p", "/m.yml") // from before texts were kept
	ApproveText(home, "h1", "p", "/m.yml", "one\n")
	ApproveText(home, "h2", "p", "/other.yml", "other\n")
	if s, _ := LastApproved(home, "/m.yml"); s != "one\n" {
		t.Fatalf("got %q", s)
	}
	if ok, _ := IsTrusted(home, "h1"); !ok {
		t.Fatal("h1 not trusted")
	}
}
