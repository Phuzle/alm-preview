package naming

import "testing"

func TestSpeaksHTTP(t *testing.T) {
	for _, c := range []struct {
		port  int
		check bool
		want  bool
	}{
		{8080, false, true},
		{3000, false, true},
		{9000, false, true}, // MinIO's S3 API is HTTP
		{5432, false, false},
		{27017, false, false},
		{6379, false, false},
		{1025, false, false},
		{5432, true, true}, // http_check wins
	} {
		if got := SpeaksHTTP(c.port, c.check); got != c.want {
			t.Errorf("SpeaksHTTP(%d, %v) = %v, want %v", c.port, c.check, got, c.want)
		}
	}
}
