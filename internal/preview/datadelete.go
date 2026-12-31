package preview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/phuzle/alm-preview/internal/dock"
	"github.com/phuzle/alm-preview/internal/state"
)

// DeleteData deletes one volume from the Data page (T-21): one nobody
// owns, or one of a preview that is stopped or down. It never deletes an
// area in a shared service (the page shows how to drop it), a volume a
// container mounts, a running or sleeping preview's volume, or a volume a
// preview didn't make. id is the store's ID (volume:NAME).
func (e *Env) DeleteData(ctx context.Context, id string) (string, error) {
	name, ok := strings.CutPrefix(id, "volume:")
	if !ok || name == "" {
		return "", fmt.Errorf("%w: only volumes can be deleted here; %s is kept in a shared service: drop it there", ErrRefused, id)
	}
	st, err := e.store().Load()
	if err != nil {
		return "", err
	}
	project, exists, err := dock.VolumeProject(ctx, name)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("%w: Docker has no volume %s", ErrRefused, name)
	}
	users, err := dock.VolumeUsers(ctx, name)
	if err != nil {
		return "", err
	}
	owner, err := deleteCheck(st, name, project, users)
	if err != nil {
		return "", err
	}
	if err := dock.RemoveVolume(ctx, name); err != nil {
		if errors.Is(err, dock.ErrVolumeInUse) {
			// Started since the checks above: Docker kept it.
			return "", fmt.Errorf("%w: %s came into use just now: nothing was deleted", ErrRefused, name)
		}
		return "", err
	}
	if owner != "" {
		// The record of a stopped or down preview no longer lists it.
		_ = e.store().Update(func(st *state.State) error {
			if p := st.Previews[owner]; p != nil {
				p.Volumes = slices.DeleteFunc(p.Volumes, func(v string) bool { return v == name })
			}
			return nil
		})
		return fmt.Sprintf("deleted volume %s of %s", name, owner), nil
	}
	return "deleted volume " + name, nil
}

// deleteCheck is the preview that owns volume name (made by compose
// project), or why it mustn't be deleted.
func deleteCheck(st *state.State, name, project string, users []string) (string, error) {
	var owner *state.Preview
	for _, p := range st.Sorted("") {
		if slices.Contains(p.Volumes, name) || (project != "" && p.ComposeProject == project) {
			owner = p
			break
		}
	}
	if owner == nil && !strings.HasPrefix(project, "pv-") {
		return "", fmt.Errorf("%w: %s isn't a preview's volume; only those are deleted here", ErrRefused, name)
	}
	if owner != nil {
		switch owner.Status {
		case "stopped", "down":
		case Sleeping:
			return "", fmt.Errorf("%w: %s is asleep and wakes on the next request: stop it first", ErrRefused, owner.ID)
		case "up":
			return "", fmt.Errorf("%w: %s is running: stop it first", ErrRefused, owner.ID)
		default:
			return "", fmt.Errorf("%w: %s isn't stopped (%s): stop it first", ErrRefused, owner.ID, owner.Status)
		}
	}
	if len(users) > 0 {
		return "", fmt.Errorf("%w: %s is mounted by %s: remove %s first", ErrRefused, name, strings.Join(users, ", "), them(len(users)))
	}
	if owner != nil {
		return owner.ID, nil
	}
	return "", nil
}

func them(n int) string {
	if n == 1 {
		return "that container"
	}
	return "those containers"
}
