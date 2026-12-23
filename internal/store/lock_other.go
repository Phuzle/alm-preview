//go:build !unix

package store

// Windows isn't supported yet (PLAN.md section 11); writes there aren't locked.
func lock(string) (func(), error) { return func() {}, nil }
