package contract

import (
	"time"

	apicontract "github.com/compozy/compozy/internal/api/contract"

	observepkg "github.com/compozy/compozy/internal/observe"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// SessionSummary is the lightweight host-visible session listing shape.

type SessionSummary struct {
	Turn       *session.ExtensionSessionTurn     `json:"turn,omitempty"`
	StoppedBy  string                            `json:"stopped_by,omitempty"`
	StopSeq    int64                             `json:"stop_seq"`
	ID         string                            `json:"id"`
	Name       string                            `json:"name,omitempty"`
	Agent      string                            `json:"agent"`
	Runtime    apicontract.SessionRuntimePayload `json:"runtime"`
	Workspace  string                            `json:"workspace,omitempty"`
	State      session.State                     `json:"state"`
	ArchivedAt *time.Time                        `json:"archived_at"`
	CreatedAt  time.Time                         `json:"created_at"`
}

// SessionStatus is the detailed host-visible session status shape.
type SessionStatus struct {
	LimitFallback *apicontract.LimitFallbackPayload `json:"limit_fallback,omitempty"`
	InstanceTeam  *apicontract.AgentInstanceTeam    `json:"instance_team,omitempty"`
	SessionID     string                            `json:"session_id"`
	Name          string                            `json:"name,omitempty"`
	Agent         string                            `json:"agent"`
	Runtime       apicontract.SessionRuntimePayload `json:"runtime"`
	WorkspaceID   string                            `json:"workspace_id,omitempty"`
	Workspace     string                            `json:"workspace,omitempty"`
	State         session.State                     `json:"state"`
	ArchivedAt    *time.Time                        `json:"archived_at"`
	StopReason    store.StopReason                  `json:"stop_reason,omitempty"`
	StopDetail    string                            `json:"stop_detail,omitempty"`
	CreatedAt     time.Time                         `json:"created_at"`
	UpdatedAt     time.Time                         `json:"updated_at"`
}

// SessionUsage is the host-visible token aggregate for one session.
type SessionUsage struct {
	InputTokens      *int64   `json:"input_tokens,omitempty"`
	OutputTokens     *int64   `json:"output_tokens,omitempty"`
	CacheReadTokens  *int64   `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int64   `json:"cache_write_tokens,omitempty"`
	TotalTokens      *int64   `json:"total_tokens,omitempty"`
	TotalCost        *float64 `json:"total_cost,omitempty"`
	CostCurrency     string   `json:"cost_currency,omitempty"`
	CostStatus       string   `json:"cost_status,omitempty"`
	CostSource       string   `json:"cost_source,omitempty"`
	TurnCount        int64    `json:"turn_count"`
}

type SessionsUsageSummaryParams struct {
	WorkspaceID string                  `json:"workspace_id"`
	Annotation  SessionAnnotationFilter `json:"annotation"`
	Windows     []SessionUsageWindow    `json:"windows,omitempty"`
	// Turns asks for the tokens of single turns. One call accepts at most 200 turn IDs.
	Turns []SessionUsageTurns `json:"turns,omitempty"`
}

type SessionUsageTurns struct {
	SessionID string   `json:"session_id"`
	TurnIDs   []string `json:"turn_ids"`
}

// SessionUsageWindow selects completed usage receipts in [from, to).
type SessionUsageWindow struct {
	SessionID string `json:"session_id"`
	From      string `json:"from"`
	To        string `json:"to"`
}

type SessionUsageRow struct {
	SessionID string       `json:"session_id"`
	Usage     SessionUsage `json:"usage"`
}

type SessionsUsageSummaryResult struct {
	Sessions []SessionUsageRow `json:"sessions"`
	Complete bool              `json:"complete"`
	// Turns has only the turns with a token report. A reported zero is a report.
	Turns []SessionTurnUsage `json:"turns,omitempty"`
}

type SessionTurnUsage struct {
	SessionID   string `json:"session_id"`
	TurnID      string `json:"turn_id"`
	TotalTokens int64  `json:"total_tokens"`
}

// SessionsVerdictResult is the completed verdict turn.
type SessionsVerdictResult struct {
	SessionID      string `json:"session_id"`
	Text           string `json:"text"`
	Tokens         *int64 `json:"tokens,omitempty"`
	TokensReported bool   `json:"tokens_reported"`
	Status         string `json:"status"`
	StopReason     string `json:"stop_reason"`
	StopError      string `json:"stop_error,omitempty"`
	ArchiveError   string `json:"archive_error,omitempty"`
	DurationMS     int64  `json:"duration_ms"`
}

// SessionEvent is the host-visible session or observe event record.
type SessionEvent struct {
	Sequence  int64     `json:"sequence,omitempty"`
	TurnID    string    `json:"turn_id,omitempty"`
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	Data      any       `json:"data,omitempty"`
}

// SessionCreateResult returns the created session identifier.
type SessionCreateResult struct {
	SessionID string `json:"session_id"`
}

// SessionPromptResult reports an immediate or deferred prompt admission.
type SessionPromptResult struct {
	WaitingForOperator    bool                       `json:"waiting_for_operator,omitempty"`
	StopReason            string                     `json:"stop_reason,omitempty"`
	Disposition           session.Disposition        `json:"disposition,omitempty"`
	SteerDelivery         store.SteerDeliveryMode    `json:"steer_delivery,omitempty"`
	EntryID               string                     `json:"entry_id,omitempty"`
	Status                string                     `json:"status"`
	Mode                  apicontract.PromptMode     `json:"mode,omitempty"`
	Delivery              apicontract.PromptDelivery `json:"delivery"`
	MessageID             string                     `json:"message_id"`
	IdempotencyKey        string                     `json:"idempotency_key"`
	Replayed              bool                       `json:"replayed"`
	TurnID                string                     `json:"turn_id,omitempty"`
	QueueEntryID          string                     `json:"queue_entry_id,omitempty"`
	QueuePosition         int                        `json:"queue_position,omitempty"`
	QueueGeneration       int64                      `json:"queue_generation,omitempty"`
	EstimatedSendAt       *time.Time                 `json:"estimated_send_at,omitempty"`
	PreviousTurnID        string                     `json:"previous_turn_id,omitempty"`
	CanceledQueuedEntries int                        `json:"canceled_queued_entries,omitempty"`
}

// SessionInputOrigin is the public sender identity without reply routing or installation details.
type SessionInputOrigin struct {
	Kind       string `json:"kind"`
	Provenance string `json:"provenance,omitempty"`
	SessionID  string `json:"session_id,omitempty"`
}

// SessionInput is one durable input waiting for session dispatch.
type SessionInput struct {
	Origin          *SessionInputOrigin                        `json:"origin,omitempty"`
	OwnerKind       string                                     `json:"owner_kind,omitempty"`
	SyntheticKind   string                                     `json:"synthetic_kind,omitempty"`
	CoalescedWakes  int                                        `json:"coalesced_wakes,omitempty"`
	SteerDelivery   store.SteerDeliveryMode                    `json:"steer_delivery,omitempty"`
	ID              string                                     `json:"id"`
	SessionID       string                                     `json:"session_id"`
	MessageID       string                                     `json:"message_id,omitempty"`
	IdempotencyKey  string                                     `json:"idempotency_key,omitempty"`
	TargetTurnID    string                                     `json:"target_turn_id,omitempty"`
	Status          string                                     `json:"status"`
	Mode            apicontract.PromptMode                     `json:"mode"`
	Delivery        apicontract.PromptDelivery                 `json:"delivery"`
	Text            string                                     `json:"text"`
	QueueGeneration int64                                      `json:"queue_generation"`
	EnqueuedAt      time.Time                                  `json:"enqueued_at"`
	Runtime         *apicontract.PromptRuntimeSelectionPayload `json:"runtime,omitempty"`
}

// SessionInputListResult returns pending input in daemon dispatch order.
type SessionInputListResult struct {
	Inputs []SessionInput `json:"inputs"`
}

// SessionInputResult returns one durable pending input.
type SessionInputResult struct {
	Input SessionInput `json:"input"`
}

// ObserveHealth is the host-visible daemon health payload.
type ObserveHealth = observepkg.Health
