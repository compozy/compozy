package loop

import "github.com/compozy/compozy/internal/hooks"

const (
	watchEventsLoopStream       = "loop_run_events"
	watchEventsAutomationStream = "automation_runs"
	watchEventsObserveStream    = "event_summaries"
	watchEventsSessionStream    = "session_events"
	watchEventsSessionSeparator = ":"

	loopRunEventLedgerStatusChanged      = "status_changed"
	loopRunEventLedgerNodeSucceeded      = "node_succeeded"
	loopRunEventLedgerNodeFailed         = "node_failed"
	loopRunEventLedgerExecutionCompleted = string(RunEventExecutionCompleted)
	loopRunEventLedgerExecutionFailed    = string(RunEventExecutionFailed)

	watchEventsPayloadDetails  = "details"
	watchEventsPayloadError    = "error"
	watchEventsPayloadReason   = "reason"
	watchEventsPayloadDecision = "decision"
	watchEventsNamespaceEvent  = "event"

	watchEventsPayloadAgentName   = "agent_name"
	watchEventsPayloadAttempt     = "attempt"
	watchEventsPayloadDurationMS  = "duration_ms"
	watchEventsPayloadJobID       = "job_id"
	watchEventsPayloadTriggerID   = "trigger_id"
	watchEventsPayloadWillRetry   = "will_retry"
	watchEventsPayloadTokensUsed  = "tokens_used"
	watchEventsPayloadExecutionID = "execution_id"

	watchEventsPayloadRecordType = "record_type"
	watchEventsPayloadSequence   = "sequence"
	watchEventsPayloadTurnID     = "turn_id"
)

const (
	// WatchEventsLoopStream is the loop_run_events replay stream name.
	WatchEventsLoopStream = watchEventsLoopStream
	// WatchEventsAutomationStream is the automation_runs replay stream name.
	WatchEventsAutomationStream = watchEventsAutomationStream
	// WatchEventsObserveStream is the event_summaries replay stream name.
	WatchEventsObserveStream = watchEventsObserveStream
	// WatchEventsSessionStream is the per-session event replay stream base name.
	WatchEventsSessionStream = watchEventsSessionStream
)

// WatchEventsContract describes one supported watch-events family row.
type WatchEventsContract struct {
	Kind          hooks.HookEvent `json:"kind"`
	Stream        string          `json:"stream"`
	LedgerTypes   []string        `json:"ledger_types"`
	PayloadFields []string        `json:"payload_fields"`
	RequiredVars  []string        `json:"required_vars"`
}
