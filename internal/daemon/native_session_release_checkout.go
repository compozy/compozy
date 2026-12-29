package daemon

import (
	"context"
	stdjson "encoding/json"
	"net/http"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/sessionmove"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func releaseToolOperator(ctx context.Context, scope toolspkg.Scope) bool {
	_, app := core.AppTokenFromContext(ctx)
	return !app && scope.HumanOperator() && scope.SessionID == ""
}

func releaseToolOperatorError(id toolspkg.ToolID) error {
	return nativeComputerToolError(
		id,
		"move_operator_only",
		"Only the operator can release a moved worktree.",
		http.StatusForbidden,
		nil,
	)
}

func (n *daemonNativeTools) releaseComputerMoveCheckout(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	if !releaseToolOperator(ctx, scope) {
		return toolspkg.ToolResult{}, releaseToolOperatorError(req.ToolID)
	}
	if principal, remote := remotehost.PrincipalFromContext(ctx); remote {
		if principal.Browser {
			err := remotehost.OperatorRouteRejection("/c/local/api/tools/"+req.ToolID.String()+"/invoke", true)
			return toolspkg.ToolResult{}, asComputerToolError(req.ToolID, err)
		}
		for _, required := range []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeFilesW} {
			if err := remotehost.CheckScope(principal, required); err != nil {
				return toolspkg.ToolResult{}, asComputerToolError(req.ToolID, err)
			}
		}
	}
	coordinator, err := n.moveToolCoordinator(ctx, scope, req, false)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var input struct {
		SessionID     string `json:"session_id"`
		PreviewDigest string `json:"preview_digest"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.SessionID == "" {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "session_id")
	}
	var result any
	if input.PreviewDigest == "" {
		result, err = coordinator.PreviewLocalCheckout(ctx, input.SessionID)
	} else {
		result, err = coordinator.ReleaseLocalCheckout(ctx, input.SessionID, input.PreviewDigest)
	}
	if err != nil {
		failure := sessionmove.Failure(err)
		reply := nativeComputerToolError(
			req.ToolID,
			toolspkg.ErrorCode(failure.Code),
			failure.Message,
			failure.Status,
			err,
		)
		if failure.Preview != nil {
			data, marshalErr := stdjson.Marshal(failure.Preview)
			if marshalErr != nil {
				return toolspkg.ToolResult{}, marshalErr
			}
			reply.RemoteDetails = map[string]stdjson.RawMessage{"preview": data}
		}
		return toolspkg.ToolResult{}, reply
	}
	return structuredResult(result, "Read retained worktree release result")
}
