package dock

import (
	"reflect"
	"testing"
)

func TestExitCode(t *testing.T) {
	for status, want := range map[string]int{
		"Exited (0) 9 minutes ago":   0,
		"Exited (137) 2 seconds ago": 137,
		"Up 3 hours (healthy)":       -1, // not an exit code: "healthy"
		"Created":                    -1,
	} {
		if got := exitCode(status); got != want {
			t.Errorf("exitCode(%q) = %d, want %d", status, got, want)
		}
	}
}

func TestParsePorts(t *testing.T) {
	got := parsePorts("0.0.0.0:32768->80/tcp, [::]:32768->80/tcp, 127.0.0.1:41022->8080/tcp, 5432/tcp, 0.0.0.0:9000-9001->7000-7001/tcp, 0.0.0.0:5353->53/udp, [fe80::1]:6000->6000/tcp, [::]:7777->7777/tcp, 127.0.0.2:5000->5000/tcp")
	want := map[int]string{
		80:   "127.0.0.1:32768",
		8080: "127.0.0.1:41022",
		7000: "127.0.0.1:9000",
		7001: "127.0.0.1:9001",
		7777: "127.0.0.1:7777", // every address, IPv6 included, is fine
		5000: "127.0.0.2:5000", // bound to one address: dial that one
	}
	if len(got) != len(want) {
		t.Fatalf("parsePorts = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("port %d: %q, want %q", k, got[k], v)
		}
	}
	if len(parsePorts("")) != 0 {
		t.Error("no ports should be an empty map")
	}
}

func TestParseAll(t *testing.T) {
	out := "pv-shop-main-web-1\tpv-shop-main\tweb\t1\trunning\thealthy\tUp 3 hours (healthy)\t127.0.0.1:41022->8080/tcp\n" +
		"pv-shop-main-db-1\tpv-shop-main\tdb\t1\trunning\tnone\tUp 3 hours\t5432/tcp\n" +
		"pv-shop-main-init-1\tpv-shop-main\tinit\t1\texited\tnone\tExited (0) 3 hours ago\t\n" +
		"pv-hello-feat-web-1\tpv-hello-feat\tweb\t1\texited\tnone\tExited (137) 2 seconds ago\t\n" +
		"loose\t\tx\t1\trunning\tnone\tUp\t\n"
	all := parseAll(out)
	if len(all) != 2 {
		t.Fatalf("projects: %v", all)
	}
	shop := all["pv-shop-main"]
	if len(shop) != 3 || shop[0].Service != "db" || shop[2].Service != "web" {
		t.Fatalf("pv-shop-main sorted by service: %+v", shop)
	}
	if shop[2].Ports[8080] != "127.0.0.1:41022" || shop[2].Health != "healthy" {
		t.Errorf("web: %+v", shop[2])
	}
	if !shop[1].Finished() {
		t.Errorf("init exited 0 should be finished: %+v", shop[1])
	}
	if feat := all["pv-hello-feat"]; feat[0].Done || feat[0].Ports == nil {
		t.Errorf("feat: %+v", feat[0])
	}
}

func TestParseVolumeList(t *testing.T) {
	out := `[{"Driver":"local","Labels":"com.docker.compose.config-hash=ab,com.docker.compose.project=pv-shop-main,com.docker.compose.volume=pg","Links":"1","Name":"pv-shop-main_pg","Size":"2.04GB"},` +
		`{"Labels":"com.docker.volume.anonymous=","Name":"3b9b03bafd57","Size":"N/A"},{"Name":"mail_data","Size":"0B"}]`
	got, err := parseVolumeList(out)
	if err != nil {
		t.Fatal(err)
	}
	want := []VolumeInfo{
		{Name: "pv-shop-main_pg", Size: "2.04GB", Project: "pv-shop-main", Key: "pg"},
		{Name: "3b9b03bafd57"},
		{Name: "mail_data", Size: "0B"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if _, err := parseVolumeList("not json"); err == nil {
		t.Error("bad output gave no error")
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"0B": 0, "512B": 512, "12.3kB": 12300, "340MB": 340_000_000, "2.04GB": 2_040_000_000, "1TB": 1e12} {
		if n, ok := ParseSize(in); !ok || n != want {
			t.Errorf("ParseSize(%q) = %d %v, want %d", in, n, ok, want)
		}
	}
	for _, in := range []string{"", "N/A", "GB", "12XB", "-1B"} {
		if _, ok := ParseSize(in); ok {
			t.Errorf("ParseSize(%q) ok", in)
		}
	}
}

func TestParseInspect(t *testing.T) {
	out := "/pv-a-init-1\t2026-12-31T11:00:00.5Z\t2026-12-31T11:39:05.123456789Z\t2026-12-31T11:39:09Z\t0\tabc123\n" +
		"/pv-a-tool-1\t2026-12-31T10:00:00Z\t0001-01-01T00:00:00Z\t0001-01-01T00:00:00Z\t0\n"
	got := parseInspect(out)
	if got["pv-a-init-1"].Finished.IsZero() || got["pv-a-init-1"].Exit != 0 || got["pv-a-init-1"].ID != "abc123" {
		t.Fatalf("init: %+v", got["pv-a-init-1"])
	}
	if !got["pv-a-tool-1"].Started.IsZero() || got["pv-a-tool-1"].Created.IsZero() {
		t.Fatalf("tool: %+v", got["pv-a-tool-1"])
	}
}
