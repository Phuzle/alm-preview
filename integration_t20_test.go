package main

// T-20's integration test: testdata/leftovers in Docker. A one-shot job the
// latest up ran reads done; a failed one, and one the latest up didn't
// start (its profile left out), are leftovers; Doctor names them; removing
// them refuses a container that isn't one and keeps volumes.

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

func TestIntegrationLeftovers(t *testing.T) {
	h, tmp, almBin := setup(t)
	project := uniq("pvilo")
	repo := filepath.Join(tmp, "main")
	repoFrom(t, h, "testdata/leftovers", repo, "leftovers", project)
	cleanupAll(t, h, tmp, almBin, project)
	id := project + "/main"

	status := func() preview.Status {
		var st preview.Status
		if err := json.Unmarshal([]byte(h.must(repo, "status", id, "--json")), &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	// waitFor polls status until want says yes (jobs take a moment to exit).
	waitFor := func(what string, want func(preview.Status) bool) preview.Status {
		t.Helper()
		deadline := time.Now().Add(90 * time.Second)
		for {
			st := status()
			if want(st) {
				return st
			}
			if time.Now().After(deadline) {
				b, _ := json.MarshalIndent(st, "", " ")
				t.Fatalf("%s: never\n%s", what, b)
			}
			time.Sleep(2 * time.Second)
		}
	}
	svc := func(st preview.Status, name string) preview.ServiceStatus {
		for _, s := range append(st.Services, st.NetworkOnly...) {
			if s.Name == name {
				return s
			}
		}
		return preview.ServiceStatus{}
	}
	whyOf := func(st preview.Status) map[string]string {
		m := map[string]string{}
		for _, l := range st.Leftovers {
			m[l.Service] = l.Why
		}
		return m
	}

	h.must(repo, "up", "--profile", "extra")
	st := waitFor("jobs exit after the first up", func(st preview.Status) bool {
		return svc(st, "init-ok").Done && svc(st, "extra").Done && whyOf(st)["init-bad"] != ""
	})
	if w := whyOf(st); len(w) != 1 || w["init-bad"] != "exited 3" {
		t.Fatalf("after the first up: %v", w)
	}
	// A manifest service that crashed is failed, not a leftover.
	st = waitFor("crash exits", func(st preview.Status) bool { return svc(st, "crash").Failed != "" })
	if f := svc(st, "crash").Failed; f != "exited 1" || whyOf(st)["crash"] != "" {
		t.Fatalf("crash: failed %q, leftovers %v", f, whyOf(st))
	}

	// Past the minute's slack, an up without the profile leaves extra as it
	// was: older than this up.
	time.Sleep(62 * time.Second)
	h.must(repo, "up")
	st = waitFor("extra is left over after the second up", func(st preview.Status) bool {
		return whyOf(st)["extra"] != ""
	})
	if w := whyOf(st); len(w) != 2 || w["init-bad"] != "exited 3" || w["extra"] != "not started by the latest up" {
		t.Fatalf("after the second up: %v", w)
	}
	if !svc(st, "init-ok").Done || svc(st, "extra").Done || svc(st, "crash").Failed != "exited 1" {
		t.Fatalf("done: init-ok %v, extra %v", svc(st, "init-ok").Done, svc(st, "extra").Done)
	}
	text := h.must(repo, "status", id)
	if !strings.Contains(text, "2 leftover containers") || !strings.Contains(text, "docker rm ") || !strings.Contains(text, "failed (exited 1)") {
		t.Fatalf("status text:\n%s", text)
	}

	env := &preview.Env{Home: h.home}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	rep, err := env.DoctorReport(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range rep.Findings {
		for _, p := range f.Previews {
			if f.Cause == "leftovers" && p.ID == id && len(p.Leftovers) == 2 {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("Doctor: %+v", rep.Findings)
	}

	// web runs: not a leftover, so nothing is removed.
	names := []string{st.Leftovers[0].Container, svc(st, "web").Container}
	if _, err := env.RemoveLeftovers(ctx, id, names); !errors.Is(err, preview.ErrRefused) {
		t.Fatalf("a running container: %v", err)
	}
	if out, _ := exec.Command("docker", "ps", "-a", "-q", "--filter", "name="+st.Leftovers[0].Container).Output(); len(strings.TrimSpace(string(out))) == 0 {
		t.Fatal("refused, yet the leftover is gone")
	}
	all := []string{st.Leftovers[0].Container, st.Leftovers[1].Container}
	msg, err := env.RemoveLeftovers(ctx, id, all)
	if err != nil || !strings.Contains(msg, "removed 2 leftover containers") {
		t.Fatalf("remove: %q %v", msg, err)
	}
	st = status()
	if len(st.Leftovers) != 0 || !svc(st, "init-ok").Done || svc(st, "web").State != "running" {
		t.Fatalf("after removing: %+v", st)
	}
	// Removed twice: refused, not a Docker error.
	if _, err := env.RemoveLeftovers(ctx, id, all[:1]); !errors.Is(err, preview.ErrRefused) {
		t.Fatalf("again: %v", err)
	}
}
