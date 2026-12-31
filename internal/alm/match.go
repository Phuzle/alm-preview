package alm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// MatchVersion is the first alm with `alm proxy match`.
var MatchVersion = [3]int{0, 16, 0}

// Matched is `alm proxy match URL --json`: where alm's proxy sends a
// request, from the proxy's own matching code.
type Matched struct {
	URL  string `json:"url"`
	Host string `json:"host"`
	// Link is the host's link without its rules; nil when there is none.
	Link *Route `json:"link"`
	// Rule is the rule that takes the request; nil for the link's default.
	Rule *Rule `json:"rule"`
	// Skipped are the host's other rules, in `alm proxy ls` order.
	Skipped  []SkippedRule `json:"skipped"`
	Upstream *Upstream     `json:"upstream"`
	// Redirect: the https address an http:// request is sent to first.
	Redirect string `json:"redirect,omitempty"`
	// Reason (no-link, gone, down) and Error: only when nothing serves it.
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// SkippedRule is a rule that doesn't take the request. Reason is path,
// header, cookie (the first condition not met) or outranked; Why says it in
// words.
type SkippedRule struct {
	Rule
	Reason string `json:"reason"`
	Why    string `json:"why"`
}

// Upstream is where the request ends up.
type Upstream struct {
	Source    string `json:"source"`
	Target    string `json:"target"`
	Container string `json:"container,omitempty"`
	Addr      string `json:"addr,omitempty"`
}

// ProxyMatch asks alm's proxy where a request to url, with these headers and
// cookies, goes. alm exits 1 when nothing serves it but still prints the
// answer; that is an answer, not an error.
func ProxyMatch(ctx context.Context, url string, headers, cookies []Match) (*Matched, error) {
	args := []string{"proxy", "match", url}
	for _, h := range headers {
		args = append(args, "-H", h.Name+": "+h.Value)
	}
	for _, c := range cookies {
		args = append(args, "--cookie", c.Name+"="+c.Value)
	}
	args = append(args, "--json")
	out, runErr := run(ctx, args...)
	var m Matched
	if err := json.Unmarshal([]byte(out), &m); err != nil || m.Host == "" {
		if runErr != nil {
			return nil, runErr
		}
		return nil, fmt.Errorf("reading `alm proxy match --json`: %v", err)
	}
	if runErr != nil && m.Reason == "" {
		return nil, runErr
	}
	return &m, nil
}

var (
	canMatchMu sync.Mutex
	canMatch   = map[string]bool{} // by alm binary
)

// CanMatch tells whether the alm we run has `alm proxy match`, from
// `alm version` (asked once per binary).
func CanMatch(ctx context.Context) bool {
	bin, err := Bin()
	if err != nil {
		return false
	}
	canMatchMu.Lock()
	defer canMatchMu.Unlock()
	if ok, seen := canMatch[bin]; seen {
		return ok
	}
	out, err := run(ctx, "version")
	if err != nil {
		return false // not cached: a passing failure shouldn't stick
	}
	ok := AtLeast(out, MatchVersion)
	canMatch[bin] = ok
	return ok
}

// AtLeast tells whether a version line such as "alm 0.16.0" (or "v0.16.0",
// "0.16.0-dev") is at least min.
func AtLeast(line string, min [3]int) bool {
	f := strings.Fields(line)
	if len(f) == 0 {
		return false
	}
	v := strings.TrimPrefix(f[len(f)-1], "v")
	if len(f) >= 2 && f[0] == "alm" {
		v = strings.TrimPrefix(f[1], "v")
	}
	v, _, _ = strings.Cut(v, "-")
	v, _, _ = strings.Cut(v, "+")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		if n != min[i] {
			return n > min[i]
		}
	}
	return true
}
