package preview

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/phuzle/alm-preview/internal/state"
)

// A hook run keeps the last hookTailLines lines of its output, and at most
// hookTailBytes of them.
const (
	hookTailLines = 40
	hookTailBytes = 8 << 10
)

// lineTail keeps the last lines written to it.
type lineTail struct {
	mu    sync.Mutex
	buf   []byte
	lines int
	bytes int
}

func (t *lineTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	// Drop whole lines from the front past the limits; a line longer than
	// the byte limit keeps its end.
	for bytes.Count(t.buf, []byte("\n")) > t.lines || len(t.buf) > t.bytes {
		i := bytes.IndexByte(t.buf, '\n')
		if i < 0 || i >= len(t.buf)-1 {
			if len(t.buf) > t.bytes {
				t.buf = t.buf[len(t.buf)-t.bytes:]
			}
			break
		}
		t.buf = t.buf[i+1:]
	}
	return len(p), nil
}

func (t *lineTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimRight(string(t.buf), "\n")
}

// execHook runs cmdline with sh in dir, printing its output as before. It
// returns the run's record (no hook, consumer or service filled in) and,
// when it failed, an error naming hook and owner with the end of stderr.
func (e *Env) execHook(ctx context.Context, hook, owner, cmdline, dir string, env []string) (state.HookRun, error) {
	ctx, cancel := context.WithTimeout(ctx, HookTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdline)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr strings.Builder
	out := &lineTail{lines: hookTailLines, bytes: hookTailBytes}
	cmd.Stdout = io.MultiWriter(e.out(), out)
	cmd.Stderr = &teeTail{w: io.MultiWriter(e.out(), out), b: &stderr}

	started := time.Now()
	err := cmd.Run()
	run := state.HookRun{
		ID:      strconv.FormatInt(started.UnixNano(), 36),
		Hook:    hook,
		Started: started.UTC().Truncate(time.Millisecond),
		Millis:  time.Since(started).Milliseconds(),
		Output:  out.String(),
	}
	if err == nil {
		return run, nil
	}
	run.Exit = -1
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		run.Error = fmt.Sprintf("ran out of time after %s", HookTimeout)
	case errors.As(err, &ee) && ee.ExitCode() >= 0:
		run.Exit = ee.ExitCode()
		run.Error = err.Error()
	default:
		run.Error = err.Error()
	}
	msg := strings.TrimSpace(stderr.String())
	if len(msg) > 400 {
		msg = "…" + msg[len(msg)-400:]
	}
	if msg != "" {
		return run, fmt.Errorf("%s of %s failed: %v: %s", hook, owner, err, msg)
	}
	return run, fmt.Errorf("%s of %s failed: %v", hook, owner, err)
}

// recordHookRun keeps run on preview id (the one whose manifest has the
// hook). A preview that's gone (on_purge before removal) keeps nothing.
func (e *Env) recordHookRun(id string, run state.HookRun) {
	_ = e.store().Update(func(st *state.State) error {
		if p := st.Previews[id]; p != nil {
			p.AddHookRun(run)
		}
		return nil
	})
}
