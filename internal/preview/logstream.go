package preview

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/phuzle/alm-preview/internal/dock"
)

// LogLine is one line of a preview's merged logs.
type LogLine struct {
	Service string `json:"s,omitempty"` // the manifest's service name
	Time    string `json:"t,omitempty"` // RFC 3339 with nanoseconds, from Docker
	Text    string `json:"m,omitempty"`
}

// LogOptions pick the lines of LogStream.
type LogOptions struct {
	Tail   int       // lines per container to start with; 0 means all
	Since  time.Time // only lines from this time on; zero means no limit
	Follow bool      // keep going as lines come
}

// LogStream sends the logs of every service of a preview, in the order
// Docker writes them, until ctx ends (with Follow) or they run out.
func (e *Env) LogStream(ctx context.Context, key string, o LogOptions, fn func(LogLine) error) error {
	p, _, err := e.Lookup(key)
	if err != nil {
		return err
	}
	names := map[string]string{} // compose service → manifest name
	for n, svc := range p.Services {
		names[svc.ComposeService] = n
	}
	args := append(projectArgs(p), "logs", "--no-color", "--timestamps")
	if o.Tail > 0 {
		args = append(args, "--tail", fmt.Sprint(o.Tail))
	}
	if !o.Since.IsZero() {
		args = append(args, "--since", o.Since.UTC().Format(time.RFC3339Nano))
	}
	if o.Follow {
		args = append(args, "-f")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := dock.Compose(ctx, composeDir(p), os.Environ(), pw, io.Discard, args...)
		pw.CloseWithError(err)
		done <- err
	}()
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var ferr error
	for sc.Scan() {
		l, ok := ParseLogLine(sc.Text(), names)
		if !ok {
			continue
		}
		if ferr = fn(l); ferr != nil {
			cancel()
			break
		}
	}
	pr.Close()
	err = <-done
	if ferr != nil {
		return ferr
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// "web-1  | 2026-12-27T10:00:00.123456789Z text": compose's prefix is the
// container's service and number, padded, then " | ".
var containerNum = regexp.MustCompile(`-\d+$`)

// ParseLogLine reads one line of `docker compose logs --timestamps`. names
// maps compose services to the manifest's names; others keep their own.
func ParseLogLine(raw string, names map[string]string) (LogLine, bool) {
	prefix, rest, ok := strings.Cut(raw, " | ")
	if !ok {
		return LogLine{}, false
	}
	svc := containerNum.ReplaceAllString(strings.TrimSpace(prefix), "")
	if n, ok := names[svc]; ok {
		svc = n
	}
	ts, text, _ := strings.Cut(rest, " ")
	if _, err := time.Parse(time.RFC3339Nano, ts); err != nil {
		// No timestamp (Docker always sends one with --timestamps): keep the text.
		return LogLine{Service: svc, Text: rest}, true
	}
	return LogLine{Service: svc, Time: ts, Text: strings.TrimRight(text, "\r")}, true
}
