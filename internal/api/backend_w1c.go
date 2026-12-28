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
