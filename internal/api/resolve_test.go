package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/phuzle/alm-preview/internal/preview"
)

// resolveFake answers Resolve with the query it got, so the test sees how
// the handler read it.
type resolveFake struct{ *w1cFake }

func (f resolveFake) Resolve(ctx context.Context, q preview.ResolveQuery) (*preview.Resolved, error) {
	if q.URL == "bad" {
		return nil, fmt.Errorf("%q: %w", q.URL, preview.ErrBadAddress)
	}
	why := q.URL
	for _, h := range q.Headers {
		why += " h " + h.Name + "=" + h.Value
	}
	for _, c := range q.Cookies {
		why += " c " + c.Name + "=" + c.Value
	}
	return &preview.Resolved{Host: q.URL, Why: why, Skipped: []preview.ResolvedRule{}}, nil
}

func TestResolveEndpoint(t *testing.T) {
	s, f, ts, ck := setupW1c(t)
	s.Backend = resolveFake{f}
	tok := pair(t, s, ts)
	read := map[string]string{"Cookie": ck, "Sec-Fetch-Site": "same-origin"}
	q := url.Values{"url": {"hello.localhost/api"}, "header": {"X-Preview: b", "X-Other:1"}, "cookie": {"p=b"}}
	resp, body := send(t, ts, hreq{path: "/api/routes/resolve?" + q.Encode(), h: read})
	var r preview.Resolved
	if json.Unmarshal([]byte(body), &r); resp.StatusCode != 200 || r.Why != "hello.localhost/api h X-Preview=b h X-Other=1 c p=b" {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	for name, c := range map[string]struct {
		path string
		h    map[string]string
		want int
	}{
		"bad address":     {"/api/routes/resolve?url=bad", read, 400},
		"bad header":      {"/api/routes/resolve?url=x.localhost&header=nocolon", read, 400},
		"bad cookie":      {"/api/routes/resolve?url=x.localhost&cookie=novalue", read, 400},
		"extension token": {"/api/routes/resolve?url=x.localhost", map[string]string{"Origin": ext, "Authorization": "Bearer " + tok}, 403},
		"signed out":      {"/api/routes/resolve?url=x.localhost", map[string]string{"Sec-Fetch-Site": "same-origin"}, 401},
	} {
		if resp, body := send(t, ts, hreq{path: c.path, h: c.h}); resp.StatusCode != c.want {
			t.Errorf("%s: %d, want %d: %s", name, resp.StatusCode, c.want, body)
		}
	}
	// A backend that can't resolve says so.
	s.Backend = f
	if resp, _ := send(t, ts, hreq{path: "/api/routes/resolve?url=x.localhost", h: read}); resp.StatusCode != 404 {
		t.Errorf("no resolver: %d", resp.StatusCode)
	}
}
