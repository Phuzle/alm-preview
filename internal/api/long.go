package api

import "context"

// LongRunner runs an action in the service, after the request that started
// it has been answered, and returns its id. The remove and the shared
// services' actions go through it (W1c).
//
// The activity log (activity.go) implements it, and New sets Server.Long to
// it, so these actions show on the Activity page and at GET /api/activity/{id}.
type LongRunner interface {
	Run(kind, target, title string, fn func(ctx context.Context) (string, error)) string
}
