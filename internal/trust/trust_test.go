package trust

import "testing"

func TestTrust(t *testing.T) {
	home := t.TempDir()
	if ok, err := IsTrusted(home, "abc"); ok || err != nil {
		t.Fatalf("fresh home trusts: %v %v", ok, err)
	}
	if err := Approve(home, "abc", "shop", "/r/.alm/preview.yml"); err != nil {
		t.Fatal(err)
	}
	if err := Approve(home, "def", "shop", "/r/.alm/preview.yml"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := IsTrusted(home, "abc"); !ok {
		t.Fatal("approved hash not trusted")
	}
	if ok, _ := IsTrusted(home, "xyz"); ok {
		t.Fatal("other hash trusted")
	}
	n, err := Revoke(home, "/r/.alm/preview.yml")
	if err != nil || n != 2 {
		t.Fatalf("Revoke = %d, %v", n, err)
	}
	if ok, _ := IsTrusted(home, "abc"); ok {
		t.Fatal("revoked hash still trusted")
	}
}
