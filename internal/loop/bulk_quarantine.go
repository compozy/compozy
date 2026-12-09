package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

var (
	// ErrNodeAmendRequired reports a watch-retired quarantined node that cannot be requeued until amended.
	ErrNodeAmendRequired = errors.New("loop: quarantined node requires watch amendment before requeue")
	// ErrNodeNotQuarantined reports a quarantine-only verb targeting a node that is not currently quarantined.
	ErrNodeNotQuarantined = errors.New("loop: node is not quarantined")
	// ErrNodeBusy reports a concurrent control revision change or active work conflicting with a bulk mutation.
	ErrNodeBusy = errors.New("loop: node control revision changed or node is busy")
)

const (
	ReasonCodeNodeAmendRequired ReasonCode = "node_amend_required"
	ReasonCodeNodeBusy          ReasonCode = "node_busy"

	defaultBulkQuarantineLimit = 200
)

// BulkNodeOutcome classifies the per-node disposition of one bulk quarantined-node operation.
type BulkNodeOutcome string

const (
	BulkNodeOutcomeRequeued BulkNodeOutcome = "requeued"
	BulkNodeOutcomeCanceled BulkNodeOutcome = "canceled"
	BulkNodeOutcomeAmended  BulkNodeOutcome = "amended"
	BulkNodeOutcomeSkipped  BulkNodeOutcome = "skipped"
	BulkNodeOutcomeFailed   BulkNodeOutcome = "failed"
)

// WatchAmendInput amends the watch/wait subscription on one quarantined node.
type WatchAmendInput struct {
	WorkspaceID      WorkspaceID
	RunID            RunID
	NodeID           NodeID
	Events           []WatchEventOverride
	Reason           string
	ExpectedRevision *int64
	Actor            actor.Context
}

// WatchAmendMutation carries the validated amended quarantine entry into the atomic store write.
type WatchAmendMutation struct {
	WorkspaceID      WorkspaceID
	RunID            RunID
	NodeID           NodeID
	Events           []WatchEventOverride
	QuarantineEntry  json.RawMessage
	Reason           string
	ExpectedRevision *int64
	Actor            actor.Context
	RequestedAt      time.Time
}

// Validate checks that a WatchAmendMutation carries a valid identity, actor, and JSON entry.
func (m WatchAmendMutation) Validate() error {
	if strings.TrimSpace(string(m.RunID)) == "" || strings.TrimSpace(string(m.NodeID)) == "" ||
		len(m.Events) == 0 || len(m.QuarantineEntry) == 0 || !json.Valid(m.QuarantineEntry) ||
		m.RequestedAt.IsZero() {
		return fmt.Errorf("%w: watch amend mutation is incomplete", ErrValidation)
	}
	if err := m.Actor.Validate(); err != nil {
		return fmt.Errorf("%w: watch amend actor: %w", ErrValidation, err)
	}
	if m.ExpectedRevision != nil && *m.ExpectedRevision < 0 {
		return fmt.Errorf("%w: expected watch amend revision must be non-negative", ErrValidation)
	}
	return nil
}

// WatchAmendResult reports the updated node control after amending a quarantined watch/wait node.
type WatchAmendResult struct {
	Control NodeControl
	Applied bool
}

// NodeWatchAmendStore persists an amended quarantine entry fenced by control revision.
type NodeWatchAmendStore interface {
	AmendQuarantinedNodeWatch(context.Context, WatchAmendMutation) (WatchAmendResult, error)
}

// QuarantinedNodeQuery selects quarantined nodes matching a concrete reason within one profile scope.
type QuarantinedNodeQuery struct {
	ReadScope        actor.ReadScope
	WorkspaceID      WorkspaceID
	AllWorkspaces    bool
	RunID            RunID
	Reason           string
	HasCursor        bool
	AfterWorkspaceID WorkspaceID
	AfterRunID       RunID
	AfterNodeID      NodeID
	Limit            int
}

// Normalize validates and bounds a QuarantinedNodeQuery without widening empty ReadScope.
func (q QuarantinedNodeQuery) Normalize() (QuarantinedNodeQuery, error) {
	q.ReadScope.ProfileID = strings.TrimSpace(q.ReadScope.ProfileID)
	if err := q.ReadScope.Validate(); err != nil {
		return QuarantinedNodeQuery{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	q.WorkspaceID = WorkspaceID(strings.TrimSpace(string(q.WorkspaceID)))
	q.RunID = RunID(strings.TrimSpace(string(q.RunID)))
	q.Reason = strings.TrimSpace(q.Reason)
	q.AfterWorkspaceID = WorkspaceID(strings.TrimSpace(string(q.AfterWorkspaceID)))
	q.AfterRunID = RunID(strings.TrimSpace(string(q.AfterRunID)))
	q.AfterNodeID = NodeID(strings.TrimSpace(string(q.AfterNodeID)))
	if q.AfterRunID != "" || q.AfterNodeID != "" {
		q.HasCursor = true
	}
	if q.Reason == "" {
		return QuarantinedNodeQuery{}, fmt.Errorf("%w: quarantine reason is required", ErrValidation)
	}
	if q.Limit <= 0 {
		q.Limit = defaultBulkQuarantineLimit
	}
	return q, nil
}

// QuarantinedNodeCandidate is one quarantined node returned for bulk operator processing.
type QuarantinedNodeCandidate struct {
	WorkspaceID     WorkspaceID
	ProfileID       string
	RunID           RunID
	NodeID          NodeID
	ItemIndex       int
	HasItemIndex    bool
	Reason          string
	Revision        int64
	QuarantineEntry json.RawMessage
}

// QuarantinedNodeReader lists quarantined nodes filtered by profile scope and quarantine reason.
type QuarantinedNodeReader interface {
	ListQuarantinedNodesByReason(context.Context, QuarantinedNodeQuery) ([]QuarantinedNodeCandidate, error)
}

// BulkNodeReasonInput selects quarantined nodes by reason (optionally narrowed to NodeIDs)
// for bulk requeue or bulk cancel.
type BulkNodeReasonInput struct {
	WorkspaceID      WorkspaceID
	AllWorkspaces    bool
	RunID            RunID
	HasNodeIDs       bool
	NodeIDs          []NodeID
	QuarantineReason string
	Reason           string
	Limit            int
	Actor            actor.Context
}

// BulkWatchAmendInput selects quarantined nodes by reason (optionally narrowed to NodeIDs)
// for bulk watch/wait amendment.
type BulkWatchAmendInput struct {
	WorkspaceID      WorkspaceID
	AllWorkspaces    bool
	RunID            RunID
	HasNodeIDs       bool
	NodeIDs          []NodeID
	QuarantineReason string
	Events           []WatchEventOverride
	Reason           string
	Limit            int
	Actor            actor.Context
}

// BulkNodeItemResult records the isolated per-node result of one bulk quarantine operation.
type BulkNodeItemResult struct {
	WorkspaceID WorkspaceID     `json:"workspace_id"`
	RunID       RunID           `json:"run_id"`
	NodeID      NodeID          `json:"node_id"`
	ItemIndex   int             `json:"item_index"`
	Outcome     BulkNodeOutcome `json:"outcome"`
	Code        string          `json:"code,omitempty"`
	Message     string          `json:"message,omitempty"`
}

// BulkNodeResult summarizes one bulk quarantined-node requeue, cancel, or amend operation.
type BulkNodeResult struct {
	Action    string               `json:"action"`
	Reason    string               `json:"reason"`
	Items     []BulkNodeItemResult `json:"items"`
	Succeeded int                  `json:"succeeded"`
	Skipped   int                  `json:"skipped"`
	Failed    int                  `json:"failed"`
}
