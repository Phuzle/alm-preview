// Package trust remembers which manifests the user approved, by hash, in
// ALM_PLUGIN_HOME/trust.json (PLAN.md section 4).
package trust

import (
	"path/filepath"
	"time"

	"github.com/phuzle/alm-preview/internal/store"
)

// Approval is one approved manifest hash.
type Approval struct {
	Project  string    `json:"project"`
	Manifest string    `json:"manifest"`
	Approved time.Time `json:"approved"`
	// Trusted is the manifest's TrustedYAML as approved, so a later change
	// can be shown as a diff. Empty for approvals from before it was kept.
	Trusted string `json:"trusted,omitempty"`
}

// File is trust.json.
type File struct {
	Approved map[string]Approval `json:"approved"`
}

func path(home string) string { return filepath.Join(home, "trust.json") }

// IsTrusted reports whether hash was approved.
func IsTrusted(home, hash string) (bool, error) {
	var f File
	if err := store.Read(path(home), &f); err != nil {
		return false, err
	}
	_, ok := f.Approved[hash]
	return ok, nil
}

// Approve records hash as approved.
func Approve(home, hash, project, manifest string) error {
	return ApproveText(home, hash, project, manifest, "")
}

// ApproveText records hash as approved, with the text that was approved.
func ApproveText(home, hash, project, manifest, text string) error {
	var f File
	return store.Update(path(home), &f, func() error {
		if f.Approved == nil {
			f.Approved = map[string]Approval{}
		}
		f.Approved[hash] = Approval{Project: project, Manifest: manifest, Approved: time.Now().UTC().Truncate(time.Second), Trusted: text}
		return nil
	})
}

// LastApproved is the text of manifest's newest approval that kept it, or
// "".
func LastApproved(home, manifest string) (string, error) {
	var f File
	if err := store.Read(path(home), &f); err != nil {
		return "", err
	}
	var best Approval
	for _, a := range f.Approved {
		if a.Manifest == manifest && a.Trusted != "" && !a.Approved.Before(best.Approved) {
			best = a
		}
	}
	return best.Trusted, nil
}

// Revoke forgets every approval of a manifest file, so its next run asks again.
func Revoke(home, manifest string) (int, error) {
	var f File
	n := 0
	err := store.Update(path(home), &f, func() error {
		for h, a := range f.Approved {
			if a.Manifest == manifest {
				delete(f.Approved, h)
				n++
			}
		}
		return nil
	})
	return n, err
}
