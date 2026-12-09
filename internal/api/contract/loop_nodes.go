package contract

import (
	"encoding/json"
	"time"
)

// LoopNodeInventoryState is the closed workspace inventory vocabulary.
type LoopNodeInventoryState string

const (
	LoopNodeInventoryWaiting     LoopNodeInventoryState = "waiting"
	LoopNodeInventoryQuarantined LoopNodeInventoryState = "quarantined"
	LoopNodeInventoryAttention   LoopNodeInventoryState = "attention"
	LoopNodeInventoryRetrying    LoopNodeInventoryState = "retrying"
)

// LoopControlProvenancePayload attributes one node-control mutation.
type LoopControlProvenancePayload struct {
	ActorKind   string    `json:"actor_kind"`
	ActorID     string    `json:"actor_id"`
	Reason      string    `json:"reason,omitempty"`
	RuleID      string    `json:"rule_id,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
}

// LoopNodeControlPayload is the public durable control state for one authored node.
type LoopNodeControlPayload struct {
	LoopRunID       string                        `json:"loop_run_id"`
	NodeID          string                        `json:"node_id"`
	Paused          bool                          `json:"paused"`
	PauseProvenance *LoopControlProvenancePayload `json:"pause_provenance,omitzero"`
	Quarantined     bool                          `json:"quarantined"`
	QuarantineEntry json.RawMessage               `json:"quarantine_entry,omitempty"`
	QuarantinedAt   *time.Time                    `json:"quarantined_at,omitempty"`
	AttentionFlag   string                        `json:"attention_flag,omitempty"`
	AttentionReason string                        `json:"attention_reason,omitempty"`
	// AttentionProducerNodeID routes a dependency-parked consumer to the
	// quarantined producer that owns the repair record.
	AttentionProducerNodeID string                        `json:"attention_producer_node_id,omitempty"`
	CancelState             string                        `json:"cancel_state,omitempty"`
	CancelProvenance        *LoopControlProvenancePayload `json:"cancel_provenance,omitzero"`
	LastEvidenceAt          *time.Time                    `json:"last_evidence_at,omitempty"`
	DeathResumeStreak       int                           `json:"death_resume_streak"`
	Revision                int64                         `json:"revision"`
	UpdatedAt               time.Time                     `json:"updated_at"`
}

// LoopNodeWaitPayload is one public durable wait cell.
type LoopNodeWaitPayload struct {
	LoopRunID         string          `json:"loop_run_id"`
	Generation        int             `json:"generation"`
	NodeID            string          `json:"node_id"`
	ItemIndex         int             `json:"item_index"`
	Kind              string          `json:"kind"`
	ResumeAt          *time.Time      `json:"resume_at,omitempty"`
	NextEscalationAt  *time.Time      `json:"next_escalation_at,omitempty"`
	EscalationCursor  int             `json:"escalation_cursor"`
	ClaimState        string          `json:"claim_state"`
	ClaimedByKind     string          `json:"claimed_by_kind,omitempty"`
	ClaimedByID       string          `json:"claimed_by_id,omitempty"`
	ClaimedAt         *time.Time      `json:"claimed_at,omitempty"`
	AdmissionFailures int             `json:"admission_failures"`
	Expect            json.RawMessage `json:"expect,omitempty"`
	IssuedEpoch       int64           `json:"issued_epoch"`
	CreatedAt         time.Time       `json:"created_at"`
	AgeSeconds        int64           `json:"age_seconds"`
}

// LoopNodeInventoryItem is one stable-ordered workspace inventory row.
type LoopNodeInventoryItem struct {
	WorkspaceID string                  `json:"workspace_id,omitempty"`
	State       LoopNodeInventoryState  `json:"state"`
	LoopRunID   string                  `json:"loop_run_id"`
	LoopName    string                  `json:"loop_name"`
	Generation  int                     `json:"generation"`
	NodeID      string                  `json:"node_id"`
	ItemIndex   int                     `json:"item_index"`
	StateAt     time.Time               `json:"state_at"`
	Wait        *LoopNodeWaitPayload    `json:"wait,omitzero"`
	Control     *LoopNodeControlPayload `json:"control,omitzero"`
	Output      *LoopGenerationOutput   `json:"output,omitzero"`
}

// LoopNodeInventoryResponse is one page of workspace-scoped node state.
type LoopNodeInventoryResponse struct {
	Items      []LoopNodeInventoryItem `json:"items"`
	NextCursor string                  `json:"next_cursor,omitempty"`
}

// LoopNodePauseRequest parks one authored node.
type LoopNodePauseRequest struct {
	Mode      string `json:"mode"`
	Reason    string `json:"reason,omitempty"`
	ItemIndex *int   `json:"item_index,omitzero"`
}

// LoopNodeResumeRequest releases one authored node pause or manual wait.
type LoopNodeResumeRequest struct {
	Mode      string          `json:"mode"`
	ItemIndex *int            `json:"item_index,omitzero"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// LoopNodeMutationRequest carries optional operator context for a node mutation.
type LoopNodeMutationRequest struct {
	Reason    string `json:"reason,omitempty"`
	ItemIndex *int   `json:"item_index,omitzero"`
}

// LoopWatchEventOverride specifies one replacement watch/wait event subscription.
type LoopWatchEventOverride struct {
	Kind   string `json:"kind"`
	Filter string `json:"filter,omitempty"`
}

type LoopNodeAmendRequest struct {
	Generation int                      `json:"generation,omitzero"`
	ItemIndex  int                      `json:"item_index,omitzero"`
	Payload    json.RawMessage          `json:"payload,omitempty"`
	Events     []LoopWatchEventOverride `json:"events,omitempty"`
	Reason     string                   `json:"reason,omitempty"`
}

type LoopNodeAmendmentPayload struct {
	LoopRunID       string                     `json:"loop_run_id"`
	Generation      int                        `json:"generation"`
	NodeID          string                     `json:"node_id"`
	ItemIndex       int                        `json:"item_index"`
	Sequence        int                        `json:"amendment_seq"`
	Original        json.RawMessage            `json:"original,omitempty"`
	Amended         json.RawMessage            `json:"amended,omitempty"`
	OriginalSummary *LoopAmendmentValueSummary `json:"original_summary,omitzero"`
	AmendedSummary  *LoopAmendmentValueSummary `json:"amended_summary,omitzero"`
	ActorKind       string                     `json:"actor_kind"`
	ActorID         string                     `json:"actor_id"`
	Reason          string                     `json:"reason,omitempty"`
	CreatedAt       time.Time                  `json:"created_at"`
}

type LoopAmendmentValueSummary struct {
	ByteSize    int    `json:"byte_size"`
	ContentHash string `json:"content_hash"`
}

type LoopNodeAmendResponse struct {
	OK        bool                     `json:"ok"`
	Amendment LoopNodeAmendmentPayload `json:"amendment"`
	Control   *LoopNodeControlPayload  `json:"control,omitzero"`
}

// LoopBulkNodeReasonRequest targets quarantined nodes of a Loop run matching Reason.
type LoopBulkNodeReasonRequest struct {
	Reason  string   `json:"reason"`
	NodeIDs []string `json:"node_ids,omitempty"`
	Note    string   `json:"note,omitempty"`
	Limit   int      `json:"limit,omitzero"`
}

// LoopBulkNodeAmendRequest replaces watch/wait subscriptions on quarantined nodes matching Reason.
type LoopBulkNodeAmendRequest struct {
	Reason  string                   `json:"reason"`
	NodeIDs []string                 `json:"node_ids,omitempty"`
	Events  []LoopWatchEventOverride `json:"events"`
	Note    string                   `json:"note,omitempty"`
	Limit   int                      `json:"limit,omitzero"`
}

// LoopBulkNodeResultItem reports the isolated per-node result of one bulk quarantine operation.
type LoopBulkNodeResultItem struct {
	WorkspaceID string `json:"workspace_id,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	NodeID      string `json:"node_id"`
	ItemIndex   int    `json:"item_index"`
	Outcome     string `json:"outcome"`
	Code        string `json:"code,omitempty"`
	Message     string `json:"message,omitempty"`
}

// LoopBulkNodeResponse summarizes one bulk quarantined-node requeue, cancel, or amend operation.
type LoopBulkNodeResponse struct {
	Action    string                   `json:"action,omitempty"`
	Reason    string                   `json:"reason,omitempty"`
	Results   []LoopBulkNodeResultItem `json:"results"`
	Succeeded int                      `json:"succeeded"`
	Skipped   int                      `json:"skipped"`
	Failed    int                      `json:"failed"`
}

// LoopMutationResponse is the shared structured answer for lifecycle verbs.
type LoopMutationResponse struct {
	OK         bool                          `json:"ok"`
	RunID      string                        `json:"run_id"`
	NodeID     string                        `json:"node_id,omitempty"`
	ItemIndex  *int                          `json:"item_index,omitzero"`
	Status     string                        `json:"status,omitempty"`
	Provenance *LoopControlProvenancePayload `json:"provenance,omitzero"`
	Control    *LoopNodeControlPayload       `json:"control,omitzero"`
}

// LoopNodeInventoryStateValues returns the closed inventory-state vocabulary.
func LoopNodeInventoryStateValues() []string {
	return []string{
		string(LoopNodeInventoryWaiting),
		string(LoopNodeInventoryQuarantined),
		string(LoopNodeInventoryAttention),
		string(LoopNodeInventoryRetrying),
	}
}
