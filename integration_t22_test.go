package main

// T-22's integration test: gc from the dashboard's two calls. A preview of
// testdata/leftovers whose folder is deleted is listed with its containers
// and volume; a stale hash removes nothing; the plan's hash removes it all.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phuzle/alm-preview/internal/preview"
)

func TestIntegrationGCPlan(t *testing.T) {
	h, tmp, almBin := setup(t)
	project := uniq("pvigc")
	repo := filepath.Join(tmp, "main")
	repoFrom(t, h, "testdata/leftovers", repo, "leftovers", project)
	cleanupAll(t, h, tmp, almBin, project)
	id := project + "/main"
	h.must(repo, "up")

	env := &preview.Env{Home: h.home}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	plan, err := env.PlanGC(ctx)
	if err != nil || len(plan.Previews) != 0 {
		t.Fatalf("nothing gone yet: %+v %v", plan, err)
	}
	if err := os.RemoveAll(repo); err != nil {
		t.Fatal(err)
	}
	plan, err = env.PlanGC(ctx)
	if err != nil || len(plan.Previews) != 1 || plan.Previews[0].ID != id || plan.Previews[0].Reason != "folder is gone" {
		t.Fatalf("plan: %+v %v", plan, err)
	}
	kinds := map[string]int{}
	for _, it := range plan.Previews[0].Items {
		kinds[it.Kind]++
	}
	if kinds["container"] < 3 || kinds["link"] < 1 {
		t.Fatalf("items: %+v", plan.Previews[0].Items)
	}
	// Its containers run: the plan says so (they're stopped first).
	if !plan.Previews[0].Running {
		t.Fatalf("running not flagged: %+v", plan.Previews[0])
	}
	if _, err := env.CheckGC(ctx, "stale"); !errors.Is(err, preview.ErrPlanChanged) {
		t.Fatalf("stale hash: %v", err)
	}
	if _, err := env.RunGC(ctx, "stale"); !errors.Is(err, preview.ErrPlanChanged) {
		t.Fatalf("run with a stale hash: %v", err)
	}
	if out, _ := exec.Command("docker", "ps", "-a", "-q", "--filter", "label=com.docker.compose.project=pv-"+project+"-main").Output(); len(strings.TrimSpace(string(out))) == 0 {
		t.Fatal("a stale hash removed containers")
	}
	if ids, err := env.CheckGC(ctx, plan.Hash); err != nil || len(ids) != 1 || ids[0] != id {
		t.Fatalf("check: %v %v", ids, err)
	}
	res, err := env.RunGC(ctx, plan.Hash)
	if err != nil || !res.Done {
		t.Fatalf("run: %+v %v", res, err)
	}
	if out, _ := exec.Command("docker", "ps", "-a", "-q", "--filter", "label=com.docker.compose.project=pv-"+project+"-main").Output(); len(strings.TrimSpace(string(out))) != 0 {
		t.Fatalf("containers left: %s", out)
	}
}
