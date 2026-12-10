package daemon

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	loopEventIdentity                 = "event"
	watchEventsPayloadAttemptKey      = "attempt"
	watchEventsPayloadAgentNameKey    = "agent_name"
	watchEventsPayloadCausationIDKey  = "causation_id"
	watchEventsPayloadChannelKey      = "channel"
	watchEventsPayloadDetailsKey      = "details"
	watchEventsPayloadDirectIDKey     = "direct_id"
	watchEventsPayloadDirectionKey    = "direction"
	watchEventsPayloadDurationMSKey   = "duration_ms"
	watchEventsPayloadErrorKey        = "error"
	watchEventsPayloadGenerationKey   = "generation"
	watchEventsPayloadKindKey         = "kind"
	watchEventsPayloadMessageIDKey    = "message_id"
	watchEventsPayloadNodeIDKey       = "node_id"
	watchEventsPayloadPeerFromKey     = "peer_from"
	watchEventsPayloadPeerToKey       = "peer_to"
	watchEventsPayloadReasonKey       = "reason"
	watchEventsPayloadRecordTypeKey   = "record_type"
	watchEventsPayloadSequenceKey     = "sequence"
	watchEventsPayloadSessionIDKey    = "session_id"
	watchEventsPayloadSurfaceKey      = "surface"
	watchEventsPayloadThreadIDKey     = "thread_id"
	watchEventsPayloadTraceIDKey      = "trace_id"
	watchEventsPayloadTurnIDKey       = "turn_id"
	watchEventsPayloadWillRetryKey    = "will_retry"
	watchEventsPayloadWorkIDKey       = "work_id"
	watchEventsPayloadWorkStateKey    = "work_state"
	watchEventsPayloadDecisionKey     = "decision"
	watchEventsPayloadDecisionKindKey = "decision_kind"
	watchEventsPayloadModelKey        = "model"
	watchEventsPayloadProviderKey     = "provider"
	watchEventsPayloadStopReasonKey   = "stop_reason"
	watchEventsPayloadWorkflowIDKey   = "workflow_id"
)

func watchEventsAutomationRunCompletedEvent(
	payload *hookspkg.AutomationRunCompletedPayload,
	now func() time.Time,
) looppkg.WatchEvent {
	return looppkg.WatchEvent{
		Kind:        string(hookspkg.HookAutomationRunCompleted),
		Stream:      looppkg.WatchEventsAutomationStream,
		At:          watchEventsHookAt(time.Time{}, now),
		WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
		ProfileID:   strings.TrimSpace(payload.ProfileID),
		RunID:       strings.TrimSpace(payload.RunID),
		SessionID:   strings.TrimSpace(payload.SessionID),
		Payload: map[string]any{
			daemonPayloadJobIDKey:           strings.TrimSpace(payload.JobID),
			daemonPayloadTriggerIDKey:       strings.TrimSpace(payload.TriggerID),
			daemonPayloadAgentNameKey:       strings.TrimSpace(payload.AgentName),
			daemonPayloadSessionIDKey:       strings.TrimSpace(payload.SessionID),
			watchEventsPayloadAttemptKey:    payload.Attempt,
			watchEventsPayloadDurationMSKey: payload.DurationMS,
		},
		LedgerKind: string(hookspkg.HookAutomationRunCompleted),
	}
}

func watchEventsAutomationRunFailedEvent(
	payload *hookspkg.AutomationRunFailedPayload,
	now func() time.Time,
) looppkg.WatchEvent {
	return looppkg.WatchEvent{
		Kind:        string(hookspkg.HookAutomationRunFailed),
		Stream:      looppkg.WatchEventsAutomationStream,
		At:          watchEventsHookAt(time.Time{}, now),
		WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
		ProfileID:   strings.TrimSpace(payload.ProfileID),
		RunID:       strings.TrimSpace(payload.RunID),
		SessionID:   strings.TrimSpace(payload.SessionID),
		Payload: map[string]any{
			daemonPayloadJobIDKey:          strings.TrimSpace(payload.JobID),
			daemonPayloadTriggerIDKey:      strings.TrimSpace(payload.TriggerID),
			daemonPayloadAgentNameKey:      strings.TrimSpace(payload.AgentName),
			daemonPayloadSessionIDKey:      strings.TrimSpace(payload.SessionID),
			watchEventsPayloadAttemptKey:   payload.Attempt,
			watchEventsPayloadErrorKey:     strings.TrimSpace(payload.Error),
			watchEventsPayloadWillRetryKey: payload.WillRetry,
		},
		LedgerKind: string(hookspkg.HookAutomationRunFailed),
	}
}

func watchEventsEventPostRecordEvent(
	payload *hookspkg.EventPostRecordPayload,
	now func() time.Time,
) looppkg.WatchEvent {
	sessionID := strings.TrimSpace(payload.SessionID)
	sequence := payload.Sequence
	return looppkg.WatchEvent{
		Kind:        string(hookspkg.HookEventPostRecord),
		Seq:         sequence,
		Stream:      looppkg.WatchEventsSessionStreamForSession(sessionID),
		At:          watchEventsHookAt(payload.Timestamp, now),
		WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
		ProfileID:   strings.TrimSpace(payload.ProfileID),
		SessionID:   sessionID,
		Payload: map[string]any{
			watchEventsPayloadRecordTypeKey: strings.TrimSpace(payload.RecordType),
			watchEventsPayloadSequenceKey:   sequence,
			watchEventsPayloadTurnIDKey:     strings.TrimSpace(payload.TurnID),
			watchEventsPayloadAgentNameKey:  strings.TrimSpace(payload.AgentName),
			watchEventsPayloadSessionIDKey:  sessionID,
		},
		LedgerKind: string(hookspkg.HookEventPostRecord),
	}
}

func watchEventsLoopTerminalEvent(
	payload *hookspkg.LoopTerminalPayload,
	now func() time.Time,
) looppkg.WatchEvent {
	return looppkg.WatchEvent{
		Kind:        string(hookspkg.HookLoopTerminal),
		Stream:      looppkg.WatchEventsLoopStream,
		At:          watchEventsHookAt(payload.Timestamp, now),
		WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
		ProfileID:   strings.TrimSpace(payload.ProfileID),
		ExecutionID: strings.TrimSpace(payload.ExecutionID),
		RunID:       strings.TrimSpace(payload.RunID),
		LoopRunID:   strings.TrimSpace(payload.LoopRunID),
		LoopName:    strings.TrimSpace(payload.LoopName),
		SessionID:   strings.TrimSpace(payload.SessionID),
		Payload: map[string]any{
			daemonStatusField:            strings.TrimSpace(payload.Status),
			"to":                         strings.TrimSpace(payload.Status),
			"cause":                      strings.TrimSpace(payload.Cause),
			"reason_code":                strings.TrimSpace(payload.ReasonCode),
			watchEventsPayloadDetailsKey: watchEventsRawJSONValue(payload.Details),
		},
		LedgerKind: "status_changed",
	}
}

func watchEventsLoopNodeTerminalEvent(
	payload *hookspkg.LoopNodeTerminalPayload,
	now func() time.Time,
) looppkg.WatchEvent {
	executionID := firstNonEmptyWatchEventsValue(payload.ExecutionID, payload.RunID)
	return looppkg.WatchEvent{
		Kind:        string(hookspkg.HookLoopNodeTerminal),
		Stream:      looppkg.WatchEventsLoopStream,
		At:          watchEventsHookAt(payload.Timestamp, now),
		WorkspaceID: strings.TrimSpace(payload.WorkspaceID),
		ProfileID:   strings.TrimSpace(payload.ProfileID),
		ExecutionID: executionID,
		RunID:       executionID,
		LoopRunID:   strings.TrimSpace(payload.LoopRunID),
		LoopName:    strings.TrimSpace(payload.LoopName),
		SessionID:   strings.TrimSpace(payload.SessionID),
		Payload: map[string]any{
			watchEventsPayloadNodeIDKey:     strings.TrimSpace(payload.NodeID),
			watchEventsPayloadGenerationKey: payload.Generation,
			daemonExecutionIDKey:            executionID,
			"run_status":                    strings.TrimSpace(payload.RunStatus),
			watchEventsPayloadErrorKey:      strings.TrimSpace(payload.Error),
			watchEventsPayloadDetailsKey:    watchEventsRawJSONValue(payload.Details),
		},
		LedgerKind: watchEventsLoopNodeLedgerKind(payload),
	}
}

func watchEventsLoopNodeLedgerKind(payload *hookspkg.LoopNodeTerminalPayload) string {
	if strings.TrimSpace(payload.Error) != "" ||
		execution.Status(payload.RunStatus).Normalize() == execution.StatusFailed {
		return "node_failed"
	}
	return "node_succeeded"
}

func watchEventsHookAt(timestamp time.Time, now func() time.Time) string {
	if timestamp.IsZero() {
		if now == nil {
			timestamp = time.Now().UTC()
		} else {
			timestamp = now().UTC()
		}
	}
	return timestamp.UTC().Format(time.RFC3339Nano)
}

func watchEventsRawJSONValue(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return string(raw)
	}
	return value
}
