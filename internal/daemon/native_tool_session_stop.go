package daemon

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeSessionStopInput struct {
	IncludeChildren bool                          `json:"include_children,omitempty"`
	Processes       contract.SessionProcessPolicy `json:"processes"`
	SessionID       string                        `json:"session_id"`
	Wait            *bool                         `json:"wait,omitzero"`
}

type nativeSessionStopper interface {
	RequestStopWithCause(context.Context, string, session.StopCause, string) error
	AwaitStopped(context.Context, string) (session.StopOutcome, error)
}

// nativeStopDescendants returns nil when the caller stops only the target.
func (n *daemonNativeTools) nativeStopDescendants(
	ctx context.Context, scope toolspkg.Scope, toolID toolspkg.ToolID, target string, include bool,
) (core.SessionDescendantStopper, error) {
	if !include {
		return nil, nil
	}
	within, err := n.nativeCallerWithinHierarchy(ctx, scope.SessionID, target)
	if err != nil {
		return nil, err
	}
	if within {
		return nil, nativeSelfTargetError(toolID)
	}
	children, ok := n.deps.Sessions.(core.SessionDescendantStopper)
	if !ok {
		return nil, errors.New("native session tree stop is unavailable")
	}
	return children, nil
}

func (n *daemonNativeTools) sessionStop(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeSessionStopInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, info, err := n.nativeOrchestrationTarget(ctx, scope, req.ToolID, input.SessionID, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := authorizeNativeSubagentChildMutation(scope, req.ToolID, info); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := n.prepareSessionProcessPolicy(ctx, req.ToolID, input.Processes); err != nil {
		return toolspkg.ToolResult{}, err
	}
	ctx = session.WithActingSession(ctx, scope.SessionID)
	detail := "native session_stop requested by " + strings.TrimSpace(scope.SessionID)
	if input.Wait == nil {
		return toolspkg.ToolResult{}, nativeCommandInvalidInputError(req.ToolID, "set wait to true or false")
	}
	children, err := n.nativeStopDescendants(ctx, scope, req.ToolID, target, input.IncludeChildren)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if session.IsTerminalState(info.State) {
		if children != nil {
			children.RequestStopDescendants(ctx, info.WorkspaceID, target)
		}
		if err := n.finishSessionProcessPolicy(ctx, input.Processes, info); err != nil {
			return toolspkg.ToolResult{}, err
		}
		return structuredResult(contract.SessionStopPayload{
			SessionID: target, Status: "already-stopped", State: info.State,
			Verified: info.State == session.StateStopped, Escalated: info.StopEscalated,
		}, "already-stopped")
	}
	manager, ok := n.deps.Sessions.(nativeSessionStopper)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("native session stop manager is unavailable")
	}
	if err := manager.RequestStopWithCause(ctx, target, session.CauseUserRequested, detail); err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	if children != nil {
		children.RequestStopDescendants(ctx, info.WorkspaceID, target)
	}
	if !*input.Wait {
		if input.Processes == contract.SessionProcessesTerminate {
			n.sessionProcesses().
				AfterStop(target, func(ctx context.Context) error { _, err := manager.AwaitStopped(ctx, target); return err })
		}
		return structuredResult(contract.SessionStopPayload{
			SessionID: target, Status: "stopping", State: session.StateStopping,
			StopCause: session.CauseUserRequested.String(), Escalated: info.StopEscalated,
		}, "stopping")
	}
	// Accepted stop and explicit cleanup outlive cancellation of the calling turn.
	if input.Processes == contract.SessionProcessesTerminate {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	outcome, err := manager.AwaitStopped(ctx, target)
	if err != nil && !errors.Is(err, session.ErrStopVerificationFailed) {
		n.continueSessionProcessCleanup(target, input.Processes, err)
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	if outcome.Verified {
		if err := n.finishSessionProcessPolicy(ctx, input.Processes, info); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	payload := core.SessionStopOutcomePayload(target, outcome)
	return structuredResult(payload, payload.Status)
}

func (n *daemonNativeTools) legacySessionStop(
	ctx context.Context, toolID toolspkg.ToolID, target string, info *session.Info, detail string,
) (toolspkg.ToolResult, error) {
	payload := map[string]any{
		watchEventsPayloadSessionIDKey: target, nativePayloadStateKey: session.StateStopped,
		"deprecation": "Specify wait:false or wait:true; implicit synchronous stop is removed in v0.5.0",
	}
	if session.IsTerminalState(info.State) {
		// A terminal row keeps its own state: an orphaned session reads as
		// "orphaned", not as the "stopped" of a session this call stopped.
		payload[nativePayloadStateKey] = info.State
		payload[nativePayloadOutcomeKey] = "already-stopped"
		return structuredResult(payload, "already-stopped")
	}
	if err := n.deps.Sessions.StopWithCause(ctx, target, session.CauseUserRequested, detail); err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(toolID, err)
	}
	return structuredResult(payload, "stopped")
}
func (n *daemonNativeTools) continueSessionProcessCleanup(id string, policy contract.SessionProcessPolicy, err error) {
	if policy != contract.SessionProcessesTerminate ||
		(!errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)) {
		return
	}
	if manager, ok := n.deps.Sessions.(nativeSessionStopper); ok {
		n.sessionProcesses().AfterStop(id, func(ctx context.Context) error {
			_, err := manager.AwaitStopped(ctx, id)
			return err
		})
	}
}
