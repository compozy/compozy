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
	operation, admitted := mobileOperation(c)
	return admitted && operation.Managed
}

func mobileOperation(c *gin.Context) (remotehost.MobileOperation, bool) {
	if !MobileRequest(c.Request.Context()) {
		return remotehost.MobileOperation{}, false
	}
	return remotehost.MobileOperationFor(c.Request.Method, c.FullPath())
}

// listedChangeTargets keeps a phone inside the changed files. A patch target can name any file of
// the project, so an unlisted one would return the content of a file that did not change. Each
// result has both paths of the listed file. The sensitive file check needs the old path of a
// rename, so the phone cannot leave it out.
func (h *BaseHandlers) listedChangeTargets(
	ctx context.Context,
	root projectfiles.Root,
	req changes.Request,
	targets []changes.PatchTarget,
) ([]changes.PatchTarget, error) {
	summary, err := h.SessionChanges.Summary(ctx, root, req)
	if err != nil {
		return nil, err
	}
	listed := make([]changes.PatchTarget, 0, len(targets))
	for _, target := range targets {
		index := slices.IndexFunc(summary.Files, func(file changes.FileChange) bool {
			return file.Path == target.Path && (target.OldPath == "" || file.OldPath == target.OldPath)
		})
		if index < 0 {
			return nil, changes.ErrStale
		}
		file := summary.Files[index]
		listed = append(listed, changes.PatchTarget{Path: file.Path, OldPath: file.OldPath})
	}
	return listed, nil
}
