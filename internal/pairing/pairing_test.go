package pairing

import (
	"errors"
	"strings"
	"testing"
)

const origin = "chrome-extension://abc"

func TestPairOnce(t *testing.T) {
	s := Store{Home: t.TempDir()}
	code, _, err := s.NewCode("laptop")
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("code %q isn't XXXX-XXXX", code)
	}
	// Typed in lower case without the dash still works.
	tok, secret, err := s.Redeem(strings.ToLower(strings.ReplaceAll(code, "-", "")), origin, "")
	if err != nil {
		t.Fatal(err)
	}
	if tok.Name != "laptop" || !strings.HasPrefix(secret, "pvt_") {
		t.Fatalf("token %+v secret %q", tok, secret)
	}
	if _, _, err := s.Redeem(code, origin, ""); !errors.Is(err, ErrBadCode) {
		t.Fatalf("second use: %v", err)
	}
	if _, err := s.Check(secret, origin); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, err := s.Check(secret, "chrome-extension://other"); !errors.Is(err, ErrBadToken) {
		t.Fatalf("other origin: %v", err)
	}
	if _, err := s.Check("pvt_nope", origin); !errors.Is(err, ErrBadToken) {
		t.Fatalf("wrong secret: %v", err)
	}
	// Only the hash is on disk.
	toks, _ := s.List()
	if len(toks) != 1 || toks[0].Hash == secret || strings.Contains(toks[0].Hash, secret) {
		t.Fatalf("stored %+v", toks)
	}
	if _, err := s.Remove([]string{tok.ID}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check(secret, origin); !errors.Is(err, ErrBadToken) {
		t.Fatalf("after rm: %v", err)
	}
	if _, err := s.Remove([]string{"zzz"}, false); err == nil {
		t.Fatal("removing an unknown ID should say so")
	}
}

func TestWrongCodesVoidPending(t *testing.T) {
	s := Store{Home: t.TempDir()}
	code, _, _ := s.NewCode("")
	for i := 0; i < MaxFailures; i++ {
		if _, _, err := s.Redeem("AAAA-AAAA", origin, ""); !errors.Is(err, ErrBadCode) {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if n, _ := s.Pending(); n != 0 {
		t.Fatalf("%d codes still pending after %d misses", n, MaxFailures)
	}
	if _, _, err := s.Redeem(code, origin, ""); !errors.Is(err, ErrBadCode) {
		t.Fatalf("the real code should be void now: %v", err)
	}
}

func TestRemoveAll(t *testing.T) {
	s := Store{Home: t.TempDir()}
	for i := 0; i < 2; i++ {
		c, _, _ := s.NewCode("")
		if _, _, err := s.Redeem(c, origin, ""); err != nil {
			t.Fatal(err)
		}
	}
	s.NewCode("")
	got, err := s.Remove(nil, true)
	if err != nil || len(got) != 2 {
		t.Fatalf("removed %d, %v", len(got), err)
	}
	if n, _ := s.Pending(); n != 0 {
		t.Fatal("--all should void pending codes too")
	}
}
