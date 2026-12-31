package preview

import (
	"context"
	"errors"
)

// GCPlan is what `alm pv gc` removes, for the dashboard to show before it
// runs: each preview whose folder or branch is gone, with its containers,
// links and data.
type GCPlan struct {
	Previews []Deletion `json:"previews"` // Reason says why each goes
	Bytes    int64      `json:"bytes"`    // the sizes of the volumes that go, as far as Docker said
	Hash     string     `json:"hash"`     // the run must pass it back
}

// PlanGC lists what gc would remove, removing nothing.
func (e *Env) PlanGC(ctx context.Context) (*GCPlan, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	_, ds, err := e.planGC(ctx, st, true)
	if err != nil {
		return nil, err
	}
	plan := &GCPlan{Previews: ds, Hash: Digest(ds)}
	if plan.Previews == nil {
		plan.Previews = []Deletion{}
	}
	for i := range plan.Previews {
		for j, it := range plan.Previews[i].Items {
			if it.Size != "" {
				b := int64(parseBytes(it.Size))
				plan.Previews[i].Items[j].Bytes = b
				plan.Bytes += b
			}
		}
	}
	return plan, nil
}

// CheckGC says whether gc would still remove exactly what hash listed,
// removing nothing; it returns the previews it would remove.
func (e *Env) CheckGC(ctx context.Context, hash string) ([]string, error) {
	st, err := e.store().Load()
	if err != nil {
		return nil, err
	}
	_, ds, err := e.planGC(ctx, st, false)
	if err != nil {
		return nil, err
	}
	if len(ds) == 0 {
		return nil, errors.Join(ErrPlanChanged, errors.New("nothing is left to clean up"))
	}
	if Digest(ds) != hash {
		return nil, ErrPlanChanged
	}
	ids := make([]string, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	return ids, nil
}

// RunGC runs gc if it still removes exactly what hash listed.
func (e *Env) RunGC(ctx context.Context, hash string) (*DownResult, error) {
	if hash == "" {
		return nil, errors.New("gc needs the hash of the list it shows")
	}
	return e.GC(ctx, DownOptions{Volumes: true, Digest: hash})
}
