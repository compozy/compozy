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
	ctx = session.WithToolActor(ctx, scope)
	detail := "native session_stop requested by " + strings.TrimSpace(scope.SessionID)
	if remote := scope.RemoteCaller; remote != nil {
		detail = "native session_stop requested by remote session " + remote.SessionID
	}
	if input.Wait == nil {
		return toolspkg.ToolResult{}, nativeCommandInvalidInputError(req.ToolID, "set wait to true or false")
	}
	children, err := n.nativeStopDescendants(ctx, scope, req.ToolID, target, input.IncludeChildren)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if info.State == session.StateStopped {
		if result, handled, err := n.handleAlreadyStoppedNativeSession(
			ctx, req.ToolID, target, info, input.Processes, children,
		); handled {
			return result, err
		}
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
	return n.awaitSessionStop(ctx, manager, req.ToolID, target, info, input.Processes)
}

// handleAlreadyStoppedNativeSession cancels pending quota waits for a stopped session. If a quota
// reopen or another resume is already active (or the session became live), it returns handled=false
// so sessionStop continues through RequestStopWithCause with the caller's actor.
func (n *daemonNativeTools) handleAlreadyStoppedNativeSession(
	ctx context.Context,
	toolID toolspkg.ToolID,
	target string,
	info *session.Info,
	processes contract.SessionProcessPolicy,
	children core.SessionDescendantStopper,
) (toolspkg.ToolResult, bool, error) {
	if canceler, ok := n.deps.Sessions.(interface {
		CancelStoppedSessionQuotaWaits(context.Context, string) error
	}); ok {
		if err := canceler.CancelStoppedSessionQuotaWaits(ctx, target); err != nil {
			return toolspkg.ToolResult{}, true, nativeSessionOrchestrationError(toolID, err)
		}
	}
	if checker, ok := n.deps.Sessions.(interface{ HasActiveResumeOrLive(string) bool }); ok &&
		checker.HasActiveResumeOrLive(target) {
		return toolspkg.ToolResult{}, false, nil
	}
	if children != nil {
		children.RequestStopDescendants(ctx, info.WorkspaceID, target)
	}
	if err := n.finishSessionProcessPolicy(ctx, processes, info); err != nil {
		return toolspkg.ToolResult{}, true, err
	}
	res, err := structuredResult(contract.SessionStopPayload{
		SessionID: target, Status: "already-stopped", State: info.State,
		Verified: true, Escalated: info.StopEscalated,
	}, "already-stopped")
	return res, true, err
}

func (n *daemonNativeTools) awaitSessionStop(
	ctx context.Context, manager nativeSessionStopper, id toolspkg.ToolID, target string,
	info *session.Info, processes contract.SessionProcessPolicy,
) (toolspkg.ToolResult, error) {
	// Accepted stop and explicit cleanup outlive cancellation of the calling turn.
	if processes == contract.SessionProcessesTerminate {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()
	}
	outcome, err := manager.AwaitStopped(ctx, target)
	if err != nil && !errors.Is(err, session.ErrStopVerificationFailed) {
		n.continueSessionProcessCleanup(target, processes, err)
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(id, err)
	}
	if outcome.Verified {
		if err := n.finishSessionProcessPolicy(ctx, processes, info); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	payload := core.SessionStopOutcomePayload(target, outcome)
	return structuredResult(payload, payload.Status)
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
