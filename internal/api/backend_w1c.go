package api

import (
	"context"

	"github.com/phuzle/alm-preview/internal/preview"
)

func (b Envs) PlanRemove(ctx context.Context, id string, data bool) (*preview.RemovePlan, error) {
	return b.env().PlanRemove(ctx, id, data)
}
func (b Envs) CheckRemove(ctx context.Context, id string, data bool, hash string) error {
	return b.env().CheckRemove(ctx, id, data, hash)
}
func (b Envs) RunRemove(ctx context.Context, id string, data bool, hash string) (*preview.DownResult, error) {
	return b.env().RunRemove(ctx, id, data, hash)
}
func (b Envs) SharedServices(ctx context.Context) ([]preview.SharedService, error) {
	return b.readEnv().SharedServices(ctx)
}
func (b Envs) RestartShared(ctx context.Context, provider, service string) (string, error) {
	return b.env().RestartShared(ctx, provider, service)
}

// Doctor's fixes (T-22).
func (b Envs) PlanTrust(ctx context.Context, id string) (*preview.TrustPlan, error) {
	return b.env().PlanTrust(ctx, id)
}
func (b Envs) ApproveTrust(ctx context.Context, id, hash string) (string, error) {
	return b.envFor(ctx).ApproveTrust(ctx, id, hash)
}
func (b Envs) PlanGC(ctx context.Context) (*preview.GCPlan, error) { return b.env().PlanGC(ctx) }
func (b Envs) CheckGC(ctx context.Context, hash string) ([]string, error) {
	return b.env().CheckGC(ctx, hash)
}
func (b Envs) RunGC(ctx context.Context, hash string) (*preview.DownResult, error) {
	return b.envFor(ctx).RunGC(ctx, hash)
}
func (b Envs) CheckRerun(ctx context.Context, id, run string) (preview.Rerun, error) {
	return b.env().CheckRerun(ctx, id, run)
}
func (b Envs) RerunHook(ctx context.Context, id, run string) (string, error) {
	return b.envFor(ctx).RerunHook(ctx, id, run)
}
