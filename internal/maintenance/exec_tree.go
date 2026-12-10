package maintenance

import (
	"context"
	"path/filepath"
)

// WithTree runs fn with the absolute path of the workspace's checkout while
// holding the workspace lock. The workspace binding, worktree registration and
// pinned base are validated first, so the caller never supplies a path and
// cannot be redirected outside the assigned checkout.
func (e Engine) WithTree(ctx context.Context, id string, fn func(tree string) error) error {
	return e.withWorkspace(ctx, id, false, func(dir string) error {
		return fn(filepath.Join(dir, "tree"))
	})
}
