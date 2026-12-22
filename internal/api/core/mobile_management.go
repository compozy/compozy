package core

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/projectfiles"
	"github.com/compozy/compozy/internal/projectfiles/changes"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/gin-gonic/gin"
)

// mobileManagement reports whether a phone calls an operation of Decision D9. Those operations
// reach the sessions of the default profile only.
func mobileManagement(c *gin.Context) bool {
	if !MobileRequest(c.Request.Context()) {
		return false
	}
	operation, admitted := remotehost.MobileOperationFor(c.Request.Method, c.FullPath())
	return admitted && operation.Managed
}

// requireListedChanges keeps a phone inside the changed files. A patch target can name any file of
// the project, so an unlisted one would return the content of a file that did not change.
func (h *BaseHandlers) requireListedChanges(
	ctx context.Context,
	root projectfiles.Root,
	req changes.Request,
	targets []changes.PatchTarget,
) error {
	summary, err := h.SessionChanges.Summary(ctx, root, req)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if !slices.ContainsFunc(summary.Files, func(file changes.FileChange) bool {
			return file.Path == target.Path && (target.OldPath == "" || file.OldPath == target.OldPath)
		}) {
			return changes.ErrStale
		}
	}
	return nil
}
