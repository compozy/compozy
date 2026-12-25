package daemon

import (
	"context"
	"errors"
	"fmt"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type nativeToolArtifactReadInput struct {
	ArtifactURI string `json:"artifact_uri"`
	Offset      int64  `json:"offset,omitzero"`
	Limit       int64  `json:"limit,omitzero"`
	Encoding    string `json:"encoding,omitempty"`
}

func (n *daemonNativeTools) toolArtifactBindings(
	availability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDToolArtifactRead: {
			call:         n.toolArtifactRead,
			availability: availability,
		},
	}
}

func (n *daemonNativeTools) toolArtifactRead(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeToolArtifactReadInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if n == nil || n.deps == nil || n.deps.ToolArtifacts == nil {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable,
			req.ToolID,
			"tool artifact store is unavailable",
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonDependencyMissing,
		)
	}
	if _, err := toolspkg.ParseToolArtifactURI(input.ArtifactURI); err != nil ||
		input.Offset < 0 || input.Limit < 0 || input.Limit > toolspkg.MaxToolArtifactPageBytes {
		if err == nil {
			err = errors.New("artifact offset or limit is outside supported bounds")
		}
		return toolspkg.ToolResult{}, nativeToolArtifactValidationError(req.ToolID, err)
	}
	asText, err := nativeTextPageRequested(req.ToolID, input.Encoding)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	limit := input.Limit
	if asText {
		limit = nativeTextPageLimit(limit, toolspkg.DefaultToolArtifactPageBytes)
	}
	page, err := n.deps.ToolArtifacts.ReadPage(
		ctx,
		workspaceaccess.ScopeTarget(scope.WorkspaceID, scope.ProfileID),
		input.ArtifactURI,
		input.Offset,
		limit,
	)
	if err != nil {
		return toolspkg.ToolResult{}, nativeToolArtifactReadError(req.ToolID, err)
	}
	if asText {
		return nativeToolArtifactTextResult(req.ToolID, page, limit)
	}
	return structuredResult(page, nativeToolArtifactPreview(page.Bytes, page.TotalBytes))
}

func nativeToolArtifactPreview(pageBytes int64, totalBytes int64) string {
	return fmt.Sprintf("read %d of %d artifact bytes", pageBytes, totalBytes)
}

func nativeToolArtifactReadError(id toolspkg.ToolID, err error) error {
	switch {
	case errors.Is(err, toolspkg.ErrToolArtifactInvalidRange):
		return nativeToolArtifactValidationError(id, err)
	case errors.Is(err, toolspkg.ErrToolArtifactNotFound):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeNotFound,
			id,
			"tool artifact not found",
			errors.Join(toolspkg.ErrToolNotFound, err),
			toolspkg.ReasonToolArtifactNotFound,
		)
	case errors.Is(err, toolspkg.ErrToolArtifactCorrupt):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeBackendFailed,
			id,
			"tool artifact is corrupt",
			errors.Join(toolspkg.ErrToolBackendFailed, err),
			toolspkg.ReasonToolArtifactCorrupt,
		)
	default:
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeBackendFailed,
			id,
			"tool artifact read failed",
			errors.Join(toolspkg.ErrToolBackendFailed, err),
			toolspkg.ReasonBackendUnhealthy,
		)
	}
}

func nativeToolArtifactValidationError(id toolspkg.ToolID, err error) error {
	return toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		"invalid tool artifact read",
		errors.Join(toolspkg.ErrToolInvalidInput, err),
		toolspkg.ReasonSchemaInvalid,
	)
}
