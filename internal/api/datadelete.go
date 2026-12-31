package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// DataDeleter is a Backend that deletes a volume from the Data page (T-21).
type DataDeleter interface {
	DeleteData(ctx context.Context, id string) (string, error)
}

// KindDataDelete is the activity kind of a deletion; Target is the volume.
const KindDataDelete = "data-delete"

// deleteData is DELETE /api/data/{id}: a volume nobody owns, or one of a
// stopped or down preview. Refusals (an area in a shared service, a
// running or sleeping owner, a container that mounts it, a volume no
// preview made) are 409 with the reason; nothing is deleted.
func (s *Server) deleteData(w http.ResponseWriter, r *http.Request) {
	dd, ok := s.Backend.(DataDeleter)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("deleting data isn't available"))
		return
	}
	id := r.PathValue("id")
	target := strings.TrimPrefix(id, "volume:")
	s.runAction(w, r, KindDataDelete, target, func(ctx context.Context, e *Entry) (string, error) {
		return dd.DeleteData(ctx, id)
	})
}
