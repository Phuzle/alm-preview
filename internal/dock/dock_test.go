package dock

import "testing"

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
