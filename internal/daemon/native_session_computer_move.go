package daemon

import (
	"context"
	stdjson "encoding/json"
	"encoding/json/v2"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/sessionmove"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) moveToolCoordinator(ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest, mutation bool) (*sessionmove.Coordinator, error) {
	if mutation {
		_, remote := remotehost.PrincipalFromContext(ctx)
		_, app := core.AppTokenFromContext(ctx)
		if remote || app || !scope.Operator || scope.SessionID != "" {
			return nil, nativeComputerToolError(req.ToolID, "move_operator_only", "Only the local operator can move a session.", http.StatusForbidden, nil)
		}
	}
	if n.deps.MoveCoordinator == nil {
		return nil, nativeComputerToolError(req.ToolID, "move_target_not_admitting", "Session moves are unavailable.", http.StatusServiceUnavailable, nil)
	}
	return n.deps.MoveCoordinator, nil
}

func (n *daemonNativeTools) startComputerMove(ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
	coordinator, err := n.moveToolCoordinator(ctx, scope, req, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var input struct {
		contract.StartComputerMoveRequest
		Wait bool `json:"wait"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	accepted, err := coordinator.Start(ctx, input.StartComputerMoveRequest)
	if err != nil {
		return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
	}
	var result contract.ComputerMoveStatusResponse
	if input.Wait {
		result, err = coordinator.Wait(ctx, accepted.MoveID)
	} else {
		result, err = coordinator.Status(ctx, accepted.MoveID, false)
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
	}
	return structuredResult(result, "Started session move")
}

func (n *daemonNativeTools) statusComputerMove(ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
	coordinator, err := n.moveToolCoordinator(ctx, scope, req, false)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var input struct {
		MoveID string `json:"move_id"`
		State  string `json:"state"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	_, remote := remotehost.PrincipalFromContext(ctx)
	_, app := core.AppTokenFromContext(ctx)
	localOnly := remote || app || !scope.Operator
	if input.State == "open" && input.MoveID == "" {
		result, err := coordinator.List(ctx, true, localOnly)
		if err != nil {
			return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
		}
		return structuredResult(result, "Listed open session moves")
	}
	if input.MoveID == "" || input.State != "" {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "move_id or state=open")
	}
	result, err := coordinator.Status(ctx, input.MoveID, localOnly)
	if err != nil {
		return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
	}
	return structuredResult(result, "Read session move")
}

func (n *daemonNativeTools) cancelComputerMove(ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest) (toolspkg.ToolResult, error) {
	coordinator, err := n.moveToolCoordinator(ctx, scope, req, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var input struct {
		MoveID    string `json:"move_id"`
		RequestID string `json:"request_id"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if (input.MoveID == "") == (input.RequestID == "") {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, "move_id or request_id")
	}
	if input.RequestID != "" {
		result, err := coordinator.Dismiss(ctx, input.RequestID, contract.DismissComputerMoveRequest{})
		if err != nil {
			return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
		}
		return structuredResult(result, "Dismissed move request")
	}
	result, err := coordinator.Cancel(ctx, input.MoveID)
	if err != nil {
		return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
	}
	return structuredResult(result, "Cancelled session move")
}

func nativeComputerMoveError(id toolspkg.ToolID, err error) error {
	failure := sessionmove.Failure(err)
	result := nativeComputerToolError(id, toolspkg.ErrorCode(failure.Code), failure.Message, failure.Status, err)
	switch failure.Code {
	case "computer_not_found":
		if failure.Computers != nil {
			computers, _ := json.Marshal(failure.Computers)
			result.RemoteDetails = map[string]stdjson.RawMessage{"computers": computers}
		}
	case "move_writers_changed":
		writers, _ := json.Marshal(failure.Writers)
		revision, _ := json.Marshal(failure.WritersRevision)
		result.RemoteDetails = map[string]stdjson.RawMessage{"writers": writers, "writers_revision": revision}
	case "move_request_closed":
		status, _ := json.Marshal(failure.ComputerMoveRefusal.Status)
		superseded, _ := json.Marshal(failure.SupersededBy)
		result.RemoteDetails = map[string]stdjson.RawMessage{"status": status, "superseded_by": superseded}
	}
	return result
}
