package preview

import "testing"

func TestParseLogLine(t *testing.T) {
	names := map[string]string{"api-server": "api"}
	cases := []struct {
		raw  string
		want LogLine
		ok   bool
	}{
		{"api-server-1  | 2026-12-27T10:00:00.123456789Z listening on :8080", LogLine{"api", "2026-12-27T10:00:00.123456789Z", "listening on :8080"}, true},
		{"db-12 | 2026-12-27T10:00:01Z ERROR:  a | b", LogLine{"db", "2026-12-27T10:00:01Z", "ERROR:  a | b"}, true},
		{"web-1  | 2026-12-27T10:00:02Z ", LogLine{"web", "2026-12-27T10:00:02Z", ""}, true},
		{"web-1  | no time here", LogLine{Service: "web", Text: "no time here"}, true},
		{"Attaching to web-1", LogLine{}, false},
	}
	for _, c := range cases {
		got, ok := ParseLogLine(c.raw, names)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseLogLine(%q) = %+v %v, want %+v", c.raw, got, ok, c.want)
		}
	}
}
