package main

// TestIntegrationSpeed times the dashboard's reads against a real API service
// and two running previews: the first read after the service starts (cold),
// then the same reads again (warm). With the cache warm every read under
// /api/previews must answer in under WarmLimit. Timings go to the test log;
// docs/handovers/T-01.md quotes them.

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/pairing"
)

// WarmLimit is how long a read may take with the cache warm.
const WarmLimit = 200 * time.Millisecond

func TestIntegrationSpeed(t *testing.T) {
	h, tmp, almBin := setup(t)
	project := uniq("pvspeed")
	repo := filepath.Join(tmp, "main")
	repoFrom(t, h, "examples/hello", repo, "hello", project)
	feat := filepath.Join(tmp, "feat")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "feat", feat)
	cleanupAll(t, h, tmp, almBin, project)
	h.must(repo, "up")
	h.must(feat, "up")

	ps := pairing.Store{Home: h.home}
	login, _, err := ps.NewLogin()
	if err != nil {
		t.Fatal(err)
	}
	session, err := ps.RedeemLogin(login)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := startAPI(t, h)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	read := func(path string) (time.Duration, error) {
		req, _ := http.NewRequest("GET", base+path, nil)
		req.Header.Set("Sec-Fetch-Site", "same-origin") // the web app's own read
		req.AddCookie(&http.Cookie{Name: "pv_session", Value: session})
		start := time.Now()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, err
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		took := time.Since(start)
		if resp.StatusCode != http.StatusOK {
			return took, fmt.Errorf("GET %s: %d %s", path, resp.StatusCode, body)
		}
		return took, nil
	}
	paths := []string{
		"/api/previews",
		"/api/previews?memory=1",
		"/api/previews/" + project + "/main",
		"/api/previews/" + project + "/feat",
		"/api/shared",
	}

	// Cold: the dashboard's first page load asks for several at once.
	cold := map[string]time.Duration{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range paths {
		wg.Go(func() {
			d, err := read(p)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			cold[p] = d
			mu.Unlock()
		})
	}
	wg.Wait()

	// Warm: the same reads, one after another, five times each.
	for _, p := range paths {
		var ds []time.Duration
		for range 5 {
			d, err := read(p)
			if err != nil {
				t.Fatal(err)
			}
			ds = append(ds, d)
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		t.Logf("speed %-40s cold %6dms  warm median %4dms max %4dms", p, cold[p].Milliseconds(), ds[2].Milliseconds(), ds[4].Milliseconds())
		if ds[4] > WarmLimit {
			t.Errorf("%s took %s warm, want under %s", p, ds[4], WarmLimit)
		}
	}
	if out, err := exec.Command("docker", "ps", "-q", "--filter", "label=com.docker.compose.project").Output(); err == nil {
		t.Logf("speed: %d compose containers running on this Docker", len(strings.Fields(string(out))))
	}
}
