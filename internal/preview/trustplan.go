package preview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/phuzle/alm-preview/internal/gitx"
	"github.com/phuzle/alm-preview/internal/manifest"
	"github.com/phuzle/alm-preview/internal/trust"
)

// TrustPlan is what approving a preview's changed manifest approves: the
// same text `alm pv trust` shows, as a diff against the copy approved
// before when one is known.
type TrustPlan struct {
	ID       string `json:"id"`
	Manifest string `json:"manifest"` // its path
	Hash     string `json:"hash"`     // what Approve must pass back
	Trusted  bool   `json:"trusted"`  // already approved: nothing to do
	// Base says what Lines compare with: "the last approved copy", "the
	// manifest at its last up (commit abc1234)", or "" when nothing earlier
	// is known (Lines are all new then).
	Base  string       `json:"base"`
	Lines []trust.Line `json:"lines"`
	// Overrides: it names override files, which appear only as checksums.
	Overrides bool `json:"overrides,omitempty"`
}

// PlanTrust is the approval of key's manifest (the one Doctor checks: the
// one it came up with), shown first; it approves nothing.
func (e *Env) PlanTrust(ctx context.Context, key string) (*TrustPlan, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return nil, err
	}
	m, err := manifestOf(p)
	if err != nil {
		return nil, err
	}
	hash, now := m.TrustSnapshot() // Hash and Lines from one reading
	plan := &TrustPlan{ID: p.ID, Manifest: m.Path, Hash: hash, Overrides: len(m.Start.Overrides) > 0}
	plan.Trusted, _ = trust.IsTrusted(e.Home, plan.Hash)
	old, base := "", ""
	if t, _ := trust.LastApproved(e.Home, m.Path); t != "" {
		old, base = t, "the last approved copy"
	} else if t := committedTrusted(p.Dir, p.Commit, m); t != "" {
		old, base = t, fmt.Sprintf("the manifest at its last up (commit %s)", p.Commit)
	}
	plan.Base = base
	plan.Lines = trust.Diff(old, now)
	return plan, nil
}

// committedTrusted is the TrustedYAML of m as it was at commit, when m is
// a file of the checkout dir; "" when git doesn't have it.
func committedTrusted(dir, commit string, m *manifest.Manifest) string {
	if commit == "" || !strings.HasPrefix(m.Path, dir+string(filepath.Separator)) {
		return ""
	}
	rel, err := filepath.Rel(dir, m.Path)
	if err != nil {
		return ""
	}
	b, err := gitx.Show(dir, commit, rel)
	if err != nil {
		return ""
	}
	old, err := manifest.Earlier(b, m.Path, m.Root, m.Source)
	if err != nil {
		return ""
	}
	// Override files as they were at commit, from git; one outside the
	// checkout can't be known, so it always reads as changed.
	return old.TrustedYAMLFrom(func(abs string) string {
		r, err := filepath.Rel(dir, abs)
		if err != nil || strings.HasPrefix(r, "..") {
			return "not known at commit " + commit
		}
		b, err := gitx.Show(dir, commit, r)
		if err != nil {
			return "missing at commit " + commit
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	})
}

// ApproveTrust approves key's manifest, as `alm pv trust` does after its
// question, if its hash is still hash: what the dashboard showed. A
// manifest that changed again since is refused, approving nothing.
func (e *Env) ApproveTrust(ctx context.Context, key, hash string) (string, error) {
	p, _, err := e.Lookup(key)
	if err != nil {
		return "", err
	}
	m, err := manifestOf(p)
	if err != nil {
		return "", err
	}
	// One reading of the manifest and its override files: the hash
	// compared is the hash recorded, with the text it was made from.
	now, text := m.TrustSnapshot()
	if hash == "" || now != hash {
		return "", fmt.Errorf("%w: %s changed again since it was shown; nothing was approved: look at it again", ErrRefused, m.Path)
	}
	if ok, _ := trust.IsTrusted(e.Home, hash); ok {
		return fmt.Sprintf("%s is already trusted", m.Path), nil
	}
	if err := approveExact(e.Home, m, hash, text); err != nil {
		return "", err
	}
	if e.Cache != nil {
		e.Cache.Invalidate()
	}
	return fmt.Sprintf("trusted %s; %s can come up again", m.Path, p.ID), nil
}
