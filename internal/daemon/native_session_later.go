package daemon

import (
	"context"
	"errors"
	"strings"
	"time"

	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type sessionLaterInput struct {
	Workspace    string     `json:"workspace,omitempty"`
	SessionID    string     `json:"session_id"`
	Reason       string     `json:"reason,omitempty"`
	ReturnAt     *time.Time `json:"return_at,omitempty"`
	WithChildren bool       `json:"with_children,omitempty"`
}

// nativeLaterOperationTimeout keeps an accepted park running when the calling
// turn ends; stopping a session tree outlives one tool call.
const nativeLaterOperationTimeout = 3 * time.Minute

func (n *daemonNativeTools) sessionLaterToolBindings(
	catalogAvailability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionLater:         {call: n.sessionLater, availability: catalogAvailability},
		toolspkg.ToolIDSessionResumeLater:   {call: n.sessionResumeLater, availability: catalogAvailability},
		toolspkg.ToolIDSessionPin:           {call: n.sessionPin, availability: catalogAvailability},
		toolspkg.ToolIDSessionUnpin:         {call: n.sessionPin, availability: catalogAvailability},
		toolspkg.ToolIDSessionMarkSeenBatch: {call: n.sessionMarkSeenBatch, availability: catalogAvailability},
		toolspkg.ToolIDSessionMarkSeen:      {call: n.sessionMarkSeen, availability: catalogAvailability},
	}
}

func (n *daemonNativeTools) sessionLater(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return n.changeSessionLater(ctx, scope, req, true)
}

func (n *daemonNativeTools) sessionResumeLater(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	return n.changeSessionLater(ctx, scope, req, false)
}

func (n *daemonNativeTools) changeSessionLater(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	park bool,
) (toolspkg.ToolResult, error) {
	var input sessionLaterInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if park {
		// Parking the caller or one of its ancestors would stop the turn running this call.
		within, err := n.nativeCallerWithinHierarchy(ctx, scope.SessionID, input.SessionID)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		if within {
			return toolspkg.ToolResult{}, nativeSelfTargetError(req.ToolID)
		}
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, input.SessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.SessionLaterManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: session later manager is required")
	}
	var info *session.Info
	if park {
		if err := ctx.Err(); err != nil {
			return toolspkg.ToolResult{}, err
		}
		parkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), nativeLaterOperationTimeout)
		defer cancel()
		info, err = manager.MoveToLater(parkCtx, workspaceID, input.SessionID, session.LaterRequest{
			Reason: input.Reason, ReturnAt: input.ReturnAt,
		})
	} else {
		if err := ctx.Err(); err != nil {
			return toolspkg.ToolResult{}, err
		}
		resumeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), nativeLaterOperationTimeout)
		defer cancel()
		info, err = manager.ResumeFromLater(resumeCtx, workspaceID, input.SessionID, input.WithChildren)
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeLaterToolError(req.ToolID, err)
	}
	payload := core.SessionPayloadFromInfo(info, n.deps.Config.Session.Spawn.MaxChildren)
	return sessionRecordViews.result(req.View, payload)
}

// nativeCallerWithinHierarchy reports whether a tree operation on target would
// reach the calling session: the caller is target or one of its hierarchy descendants.
// Continue and fork links name a source session without being its child.
func (n *daemonNativeTools) nativeCallerWithinHierarchy(
	ctx context.Context,
	callerID string,
	target string,
) (bool, error) {
	target = strings.TrimSpace(target)
	current := strings.TrimSpace(callerID)
	visited := make(map[string]struct{})
	for current != "" {
		if _, seen := visited[current]; seen {
			return false, nil
		}
		visited[current] = struct{}{}
		if current == target {
			return true, nil
		}
		info, err := n.deps.Sessions.Status(ctx, current)
		if errors.Is(err, session.ErrSessionNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if info == nil {
			return false, nil
		}
		current = strings.TrimSpace(store.HierarchyParentSessionID(info.Lineage))
	}
	return false, nil
}

// nativeLaterToolError keeps the Later refusal codes agents branch on.
func nativeLaterToolError(id toolspkg.ToolID, err error) error {
	var code toolspkg.ErrorCode
	switch {
	case errors.Is(err, session.ErrSessionLaterInvalid):
		return toolspkg.NewToolError(toolspkg.ErrorCodeInvalidInput, id, err.Error(), err)
	case errors.Is(err, store.ErrSessionLaterInstanceMain):
		code = toolspkg.ErrorCodeSessionLaterInstanceMain
	case errors.Is(err, session.ErrSessionLaterStopFailed), errors.Is(err, store.ErrSessionLaterRequiresStopped):
		code = toolspkg.ErrorCodeSessionLaterStopFailed
	case errors.Is(err, session.ErrSubagentLaterFollowsParent):
		code = toolspkg.ErrorCodeSubagentLaterFollowsParent
	case errors.Is(err, session.ErrSessionInLater), errors.Is(err, store.ErrSessionInLater):
		code = toolspkg.ErrorCodeSessionInLater
	default:
		return err
	}
	return toolspkg.NewToolError(code, id, err.Error(), err)
}
