package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
)

const (
	// NodeWaitKindTimer parks a cell until its durable timestamp is due.
	NodeWaitKindTimer = "timer"
	// NodeWaitKindEvent parks a cell until a matching watch event is admitted.
	NodeWaitKindEvent = "event"
	// NodeWaitKindApprovalEscalation parks a gate while its escalation ladder remains active.
	NodeWaitKindApprovalEscalation = "approval_escalation"
	// NodeWaitKindRequest parks a human request until answer, expiry, or cancellation.
	NodeWaitKindRequest = "request"
	// NodeWaitKindMonitor parks a cell while the daemon observes external work for it.
	NodeWaitKindMonitor = "monitor"
)

// NodeWaitIntent persists one wait in the same transaction as its waiting cell.
type NodeWaitIntent struct {
	NodeID           NodeID          `json:"node_id"`
	ItemIndex        int             `json:"item_index,omitzero"`
	Kind             string          `json:"kind"`
	ResumeAt         *time.Time      `json:"resume_at,omitempty"`
	NextEscalationAt *time.Time      `json:"next_escalation_at,omitempty"`
	Expect           json.RawMessage `json:"expect,omitempty"`
	ClaimState       WaitClaimState  `json:"claim_state,omitempty"`
	ClaimedByKind    string          `json:"claimed_by_kind,omitempty"`
	ClaimedByID      string          `json:"claimed_by_id,omitempty"`
	ClaimedAt        *time.Time      `json:"claimed_at,omitempty"`
	AheadPayload     json.RawMessage `json:"ahead_payload,omitempty"`
	MonitorSpec      json.RawMessage `json:"monitor_spec,omitempty"`
	IssuedEpoch      int64           `json:"issued_epoch"`
	CreatedAt        time.Time       `json:"created_at"`
}

// WaitResumeMutation admits one payload into a durable wait.
type WaitResumeMutation struct {
	WorkspaceID       WorkspaceID
	RunID             RunID
	Generation        int
	NodeID            NodeID
	ItemIndex         int
	Payload           json.RawMessage
	ClaimedByKind     string
	ClaimedByID       string
	AdmissionAttempts int
	RequestedAt       time.Time
}

// WaitResumeResult reports the winning provenance and committed coordinator wake.
type WaitResumeResult struct {
	Wait        NodeWait
	Coordinator *execution.Execution
	Won         bool
}

// WaitEventFence is the event ledger position that a parked event wait stores. An event up to this
// position cannot resume the wait: the reject policy refuses it, and the consume policy already
// read it without a match.
type WaitEventFence struct {
	Policy  dsl.WaitAheadArrival `json:"policy"`
	Cursors map[string]int64     `json:"cursors"`
}

func encodeWaitEventFence(policy dsl.WaitAheadArrival, cursors map[string]int64) (json.RawMessage, error) {
	raw, err := json.Marshal(WaitEventFence{Policy: policy, Cursors: cloneInt64Map(cursors)})
	if err != nil {
		return nil, fmt.Errorf("loop: encode wait event fence: %w", err)
	}
	return raw, nil
}

// DecodeWaitEventFence returns the ledger position of a parked event wait. A wait that an older
// version parked with the consume policy has no fence.
func DecodeWaitEventFence(raw json.RawMessage) (WaitEventFence, bool, error) {
	if len(raw) == 0 {
		return WaitEventFence{}, false, nil
	}
	var fence WaitEventFence
	if err := json.Unmarshal(raw, &fence); err != nil {
		return WaitEventFence{}, false, fmt.Errorf("%w: decode wait event fence: %v", ErrValidation, err)
	}
	if !dsl.IsKnownWaitAheadArrival(fence.Policy) {
		return WaitEventFence{}, false, nil
	}
	for stream, cursor := range fence.Cursors {
		if strings.TrimSpace(stream) == "" || cursor < 0 {
			return WaitEventFence{}, false, fmt.Errorf("%w: wait event fence is invalid", ErrValidation)
		}
	}
	return fence, true, nil
}

// WaitAdmission owns the atomic wait claim and coordinator reservation.
type WaitAdmission interface {
	ResumeWait(context.Context, WaitResumeMutation) (WaitResumeResult, error)
}

func (i NodeWaitIntent) normalized() NodeWaitIntent {
	i.NodeID = NodeID(strings.TrimSpace(string(i.NodeID)))
	i.Kind = strings.TrimSpace(i.Kind)
	if i.ClaimState == "" {
		i.ClaimState = WaitClaimWaiting
	}
	i.ClaimedByKind = strings.TrimSpace(i.ClaimedByKind)
	i.ClaimedByID = strings.TrimSpace(i.ClaimedByID)
	if i.ResumeAt != nil {
		i.ResumeAt = new(i.ResumeAt.UTC())
	}
	if i.NextEscalationAt != nil {
		i.NextEscalationAt = new(i.NextEscalationAt.UTC())
	}
	if len(i.Expect) > 0 {
		i.Expect = slices.Clone(i.Expect)
	}
	if i.ClaimedAt != nil {
		i.ClaimedAt = new(i.ClaimedAt.UTC())
	}
	if len(i.AheadPayload) > 0 {
		i.AheadPayload = slices.Clone(i.AheadPayload)
	}
	if len(i.MonitorSpec) > 0 {
		i.MonitorSpec = slices.Clone(i.MonitorSpec)
	}
	if !i.CreatedAt.IsZero() {
		i.CreatedAt = i.CreatedAt.UTC()
	}
	return i
}

func (i NodeWaitIntent) validate() error {
	if i.NodeID == "" || i.ItemIndex < 0 || i.IssuedEpoch < 1 || i.CreatedAt.IsZero() {
		return fmt.Errorf("%w: node wait intent identity is incomplete", ErrValidation)
	}
	if !validNodeWaitKind(i.Kind) {
		return fmt.Errorf("%w: node wait kind is invalid: %q", ErrValidation, i.Kind)
	}
	if i.Kind == NodeWaitKindTimer && i.ResumeAt == nil {
		return fmt.Errorf("%w: timer wait requires resume_at", ErrValidation)
	}
	if i.Kind == NodeWaitKindMonitor && (len(i.MonitorSpec) == 0 || !json.Valid(i.MonitorSpec)) {
		return fmt.Errorf("%w: monitor wait requires a valid monitor spec", ErrValidation)
	}
	if len(i.Expect) > 0 && !json.Valid(i.Expect) {
		return fmt.Errorf("%w: node wait expect must be valid JSON", ErrValidation)
	}
	if i.ClaimState != WaitClaimWaiting && i.ClaimState != WaitClaimResumed {
		return fmt.Errorf("%w: node wait intent claim state is invalid", ErrValidation)
	}
	if i.ClaimState == WaitClaimResumed && !i.hasResumeProvenance() {
		return fmt.Errorf("%w: resumed node wait intent provenance is incomplete", ErrValidation)
	}
	return nil
}

func validNodeWaitKind(kind string) bool {
	return kind == NodeWaitKindTimer || kind == NodeWaitKindEvent ||
		kind == NodeWaitKindApprovalEscalation || kind == NodeWaitKindRequest ||
		kind == NodeWaitKindMonitor
}

func (i NodeWaitIntent) hasResumeProvenance() bool {
	return i.ClaimedByKind != "" && i.ClaimedByID != "" && i.ClaimedAt != nil &&
		len(i.AheadPayload) > 0 && json.Valid(i.AheadPayload)
}

// Validate rejects wait admissions that cannot preserve identity and provenance.
func (m WaitResumeMutation) Validate() error {
	if strings.TrimSpace(string(m.WorkspaceID)) == "" || strings.TrimSpace(string(m.RunID)) == "" ||
		m.Generation < 1 || strings.TrimSpace(string(m.NodeID)) == "" || m.ItemIndex < 0 ||
		strings.TrimSpace(m.ClaimedByKind) == "" || strings.TrimSpace(m.ClaimedByID) == "" ||
		m.AdmissionAttempts < 1 || m.RequestedAt.IsZero() {
		return fmt.Errorf("%w: wait resume identity is incomplete", ErrValidation)
	}
	if len(m.Payload) == 0 || !json.Valid(m.Payload) {
		return fmt.Errorf("%w: wait resume payload must be valid JSON", ErrValidation)
	}
	return nil
}

func normalizeNodeWaitIntents(intents []NodeWaitIntent) ([]NodeWaitIntent, error) {
	if len(intents) == 0 {
		return intents, nil
	}
	result := make([]NodeWaitIntent, len(intents))
	for index, intent := range intents {
		normalized := intent.normalized()
		if err := normalized.validate(); err != nil {
			return nil, err
		}
		result[index] = normalized
	}
	return result, nil
}
