package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

var _ loopExecutionTerminalObserver = (*loopNativeHookObserver)(nil)
var _ loopExecutionTerminalObserver = (*loopWatchEventsObserver)(nil)
var _ loopExecutionTerminalObserver = (*loopEffectRelay)(nil)
var _ loopExecutionTerminalObserver = (*terminalRunLifecycleObserver)(nil)

func (o *loopNativeHookObserver) OnLoopExecutionTerminal(
	ctx context.Context,
	payload hooks.LoopExecutionTerminalPayload,
) error {
	loopRunID := strings.TrimSpace(payload.LoopRunID)
	if loopRunID == "" {
		return nil
	}
	if payload.Kind == string(execution.KindCoordinator) {
		return o.startLoopCoordinatorBackstop(ctx)
	}
	node := hooks.LoopNodeTerminalPayload{
		PayloadBase: hooks.PayloadBase{
			Event:     hooks.HookLoopNodeTerminal,
			Timestamp: payload.Timestamp,
		},
		LoopContext: hooks.LoopContext{
			ProfileID:   strings.TrimSpace(payload.ProfileID),
			WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
			LoopRunID:   loopRunID,
			LoopName:    strings.TrimSpace(payload.LoopName),
			ExecutionID: strings.TrimSpace(payload.ExecutionID),
			RunID:       strings.TrimSpace(payload.ExecutionID),
			NodeID:      strings.TrimSpace(payload.NodeID),
			RunKind:     strings.TrimSpace(payload.Kind),
			AgentName:   strings.TrimSpace(payload.AgentName),
			SessionID:   strings.TrimSpace(payload.SessionID),
			ActorKind:   strings.TrimSpace(payload.ActorKind),
			ActorID:     strings.TrimSpace(payload.ActorID),
			OriginKind:  strings.TrimSpace(payload.OriginKind),
			OriginRef:   strings.TrimSpace(payload.OriginRef),
		},
		RunStatus:   strings.TrimSpace(payload.Status),
		Disposition: loopNodeHookDisposition(payload.Status),
		Attempt:     int(payload.Attempt),
		Target:      strings.TrimSpace(payload.AgentName),
		Error:       strings.TrimSpace(payload.Error),
	}
	if strings.TrimSpace(payload.Error) != "" {
		node.FailureClass = string(looppkg.FailurePayloadDeclared)
	}
	return o.observeExecutionCellTerminal(ctx, payload.ExecutionID, &node)
}

func (o *loopWatchEventsObserver) OnLoopExecutionTerminal(
	ctx context.Context,
	payload hooks.LoopExecutionTerminalPayload,
) error {
	if payload.Kind == string(execution.KindCoordinator) {
		if strings.TrimSpace(payload.LoopRunID) == "" {
			return nil
		}
		return o.refreshLoopRun(ctx, payload.LoopRunID)
	}
	ledgerKind := looppkg.RunEventExecutionCompleted
	if payload.Event == hooks.HookLoopExecutionFailed ||
		execution.Status(payload.Status).Normalize() == execution.StatusFailed {
		ledgerKind = looppkg.RunEventExecutionFailed
	}
	eventKind := payload.Event
	if strings.TrimSpace(string(eventKind)) == "" {
		eventKind = hooks.HookLoopExecutionCompleted
		if ledgerKind == looppkg.RunEventExecutionFailed {
			eventKind = hooks.HookLoopExecutionFailed
		}
	}
	matchErr := o.matchAndWake(ctx, looppkg.WatchEvent{
		Kind:        string(eventKind),
		Stream:      looppkg.WatchEventsLoopStream,
		At:          watchEventsHookAt(payload.Timestamp, o.now),
		ProfileID:   strings.TrimSpace(payload.ProfileID),
		WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
		ExecutionID: strings.TrimSpace(payload.ExecutionID),
		LoopRunID:   strings.TrimSpace(payload.LoopRunID),
		LoopName:    strings.TrimSpace(payload.LoopName),
		SessionID:   strings.TrimSpace(payload.SessionID),
		LedgerKind:  string(ledgerKind),
		Payload: map[string]any{
			daemonExecutionIDKey:           strings.TrimSpace(payload.ExecutionID),
			daemonLoopRunIDKey:             strings.TrimSpace(payload.LoopRunID),
			"loop_name":                    strings.TrimSpace(payload.LoopName),
			"profile_id":                   strings.TrimSpace(payload.ProfileID),
			daemonWorkspaceIDKey:           strings.TrimSpace(payload.WorkspaceID),
			watchEventsPayloadSessionIDKey: strings.TrimSpace(payload.SessionID),
			watchEventsPayloadNodeIDKey:    strings.TrimSpace(payload.NodeID),
			watchEventsPayloadKindKey:      strings.TrimSpace(payload.Kind),
			watchEventsPayloadAttemptKey:   payload.Attempt,
			daemonStatusField:              strings.TrimSpace(payload.Status),
			"tokens_used":                  payload.TokensUsed,
			watchEventsPayloadAgentNameKey: strings.TrimSpace(payload.AgentName),
			"actor_kind":                   strings.TrimSpace(payload.ActorKind),
			"actor_id":                     strings.TrimSpace(payload.ActorID),
			"origin_kind":                  strings.TrimSpace(payload.OriginKind),
			"origin_ref":                   strings.TrimSpace(payload.OriginRef),
			watchEventsPayloadErrorKey:     strings.TrimSpace(payload.Error),
			"failure_metadata":             watchEventsRawJSONValue(payload.FailureMetadata),
		},
	})
	return errors.Join(matchErr)
}

func (r *loopEffectRelay) OnLoopExecutionTerminal(context.Context, hooks.LoopExecutionTerminalPayload) error {
	r.Nudge()
	return nil
}

func (o *terminalRunLifecycleObserver) OnLoopExecutionTerminal(
	ctx context.Context,
	payload hooks.LoopExecutionTerminalPayload,
) error {
	return o.endExecutionSessionRun(ctx, payload.WorkspaceID, payload.ProfileID, payload.ExecutionID, payload.SessionID)
}
