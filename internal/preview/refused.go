package preview

import "errors"

// ErrRefused is an action that doesn't apply as things are: starting a
// running service, deleting a volume a container mounts, acting on a
// service another preview provides. Nothing was changed. The API answers
// 409 with its reason.
var ErrRefused = errors.New("refused")
