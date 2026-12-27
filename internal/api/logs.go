package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

// LogStreamer is a Backend that can stream a preview's merged logs.
type LogStreamer interface {
	LogStream(ctx context.Context, id string, o preview.LogOptions, fn func(preview.LogLine) error) error
}

// LogTailMax is the most lines a log stream starts with (the page keeps
// 2,000).
const LogTailMax = 2000

// LogEvent is one line of /api/previews/{id}/logs/stream: a log line, or
// k "ping" (every 25 s, so proxies keep it open) or k "end" (the logs ran
// out: every container stopped) or k "error".
type LogEvent struct {
	preview.LogLine
	Kind  string `json:"k,omitempty"`
	Error string `json:"error,omitempty"`
}

// logStream is GET /api/previews/{project}/{slug}/logs/stream: every
// service's lines in one stream, one JSON object per line, for fetch to read
// as they come. tail (default 500, at most 2,000) is per container; since
// (RFC 3339) resumes after a reconnect; follow=0 stops at the end.
func (s *Server) logStream(w http.ResponseWriter, r *http.Request) {
	ls, ok := s.Backend.(LogStreamer)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("log streams aren't available"))
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, fmt.Errorf("streaming not supported"))
		return
	}
	q := r.URL.Query()
	o := preview.LogOptions{Tail: 500, Follow: q.Get("follow") != "0"}
	if t, err := strconv.Atoi(q.Get("tail")); err == nil && t >= 0 {
		o.Tail = min(t, LogTailMax)
		if t == 0 {
			o.Tail = LogTailMax
		}
	}
	if v := q.Get("since"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("since is a time like 2026-01-02T15:04:05Z"))
			return
		}
		o.Since = t
	}
	id := pathID(r)
	if _, err := s.Backend.Status(r.Context(), id); err != nil {
		fail(w, statusOf(err), err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	lines := make(chan preview.LogLine, 256)
	done := make(chan error, 1)
	go func() {
		done <- ls.LogStream(ctx, id, o, func(l preview.LogLine) error {
			select {
			case lines <- l:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		close(lines)
	}()
	enc := json.NewEncoder(w)
	flush := time.NewTicker(100 * time.Millisecond)
	defer flush.Stop()
	ping := time.NewTicker(AppPingEvery)
	defer ping.Stop()
	dirty := false
	for {
		select {
		case <-r.Context().Done():
			return
		case l, ok := <-lines:
			if !ok {
				ev := LogEvent{Kind: "end"}
				if err := <-done; err != nil && r.Context().Err() == nil {
					ev = LogEvent{Kind: "error", Error: err.Error()}
				}
				enc.Encode(ev)
				fl.Flush()
				return
			}
			if err := enc.Encode(LogEvent{LogLine: l}); err != nil {
				return
			}
			dirty = true
		case <-flush.C:
			if dirty {
				fl.Flush()
				dirty = false
			}
		case <-ping.C:
			if err := enc.Encode(LogEvent{Kind: "ping"}); err != nil {
				return
			}
			fl.Flush()
			dirty = false
		}
	}
}
