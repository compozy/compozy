package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	PendingInteractionKindPermission = "permission"
	PendingInteractionKindClarify    = "clarify"

	PendingInteractionStatusPending  = "pending"
	PendingInteractionStatusOrphaned = "orphaned"
	PendingInteractionStatusResolved = "resolved"
	PendingInteractionStatusTimedOut = "timed_out"
	PendingInteractionStatusCanceled = "canceled"

	PendingInteractionTitleMaxBytes   = 200
	PendingInteractionPayloadMaxBytes = 4096
	PendingClarifyPayloadMaxBytes     = 512 << 10
	// An answered form also holds up to 20 × 4,000 characters at six JSON bytes each, plus framing.
	ResolvedClarifyPayloadMaxBytes       = PendingClarifyPayloadMaxBytes + (512 << 10)
	pendingDescriptionMaxBytes           = 1024
	PendingInteractionResolutionMaxBytes = 240
	// PendingInteractionChoiceMaxBytes bounds one stored choice label by its
	// JSON-encoded size, the quotes excluded. The durable payload budget is an
	// encoded budget, so the bound is measured on the encoded form: a label
	// whose characters expand when it is encoded is shortened to what the
	// payload can carry, instead of pushing the whole payload past the limit.
	PendingInteractionChoiceMaxBytes = 120
	// PendingInteractionAnswerTextMaxBytes bounds the winning answer's free-text
	// companion. It is the structured winner's own limit, not the display limit
	// of the resolution: the companion travels with the winning choice set, so a
	// reader must observe the answer the operator gave. The limit leaves room
	// for the rest of the durable payload inside PendingInteractionPayloadMaxBytes.
	PendingInteractionAnswerTextMaxBytes = 2048
)

const (
	PendingInteractionOutcomeApplied              = "applied"
	PendingInteractionOutcomeAnswered             = "answered"
	PendingInteractionOutcomeResolvedAfterRestart = "resolved-after-restart"
	PendingInteractionOutcomeAlreadyResolved      = "already-resolved"
	PendingInteractionOutcomeQueueFull            = "queue-full"
)

var (
	ErrPendingInteractionNotFound        = errors.New("store: pending interaction not found")
	ErrPendingInteractionAlreadyResolved = errors.New("store: pending interaction already resolved")
	ErrPendingInteractionConflict        = errors.New("store: pending interaction conflict")
	ErrPendingInteractionStatusInvalid   = errors.New("store: pending interaction status is invalid")
)

// SessionAttention is the catalog-owned attention projection for one session.
type SessionAttention struct {
	FailureIdentity        string
	PendingPermissionCount int
	PendingClarifyCount    int
	AttentionRevision      int64
	LastSettledRevision    int64
	LastSeenRevision       int64
	LastSeenAt             *time.Time
	AttentionChangedAt     *time.Time
	// EndedEarlyTurnID names the settled turn that ended without a delivery or open
	// work signal; empty when the session's last turn did not stop early.
	EndedEarlyTurnID string
	// Later is the operator's deferral of a stopped session; nil when it is not parked.
	Later *SessionLater
	// LaterReturnedAt marks a session the daemon brought back from Later until the
	// operator sees or resumes it.
	LaterReturnedAt *time.Time
	// FailureSeenAt records when the operator marked a stopped session's failure as
	// seen; the failure then leaves Needs you until the session changes state or fails again.
	FailureSeenAt *time.Time
}

// CloneSessionAttention returns an isolated copy of an optional attention projection.
func CloneSessionAttention(attention *SessionAttention) *SessionAttention {
	if attention == nil {
		return nil
	}
	cloned := *attention
	if attention.LastSeenAt != nil {
		cloned.LastSeenAt = new(*attention.LastSeenAt)
	}
	if attention.AttentionChangedAt != nil {
		cloned.AttentionChangedAt = new(*attention.AttentionChangedAt)
	}
	cloned.Later = CloneSessionLater(attention.Later)
	if attention.LaterReturnedAt != nil {
		cloned.LaterReturnedAt = new(*attention.LaterReturnedAt)
	}
	if attention.FailureSeenAt != nil {
		cloned.FailureSeenAt = new(*attention.FailureSeenAt)
	}
	return &cloned
}

// AttentionSnapshot returns an isolated zero-safe attention projection.
func (s *SessionInfo) AttentionSnapshot() SessionAttention {
	if s == nil || s.Attention == nil {
		return SessionAttention{}
	}
	return *CloneSessionAttention(s.Attention)
}

// Unseen reports whether the latest settled turn has not been observed.
func (a SessionAttention) Unseen() bool {
	return a.LastSettledRevision > a.LastSeenRevision
}

// PendingInteractionPayload is the allowlisted interaction body, including the canonical answer for idempotent retries.
type PendingInteractionPayload struct {
	Answer             *PendingClarifyAnswer `json:"answer,omitempty"`
	Mode               string                `json:"mode,omitempty"`
	Description        string                `json:"description,omitempty"`
	Recommended        *int                  `json:"recommended,omitempty"`
	ChoiceDescriptions []string              `json:"choice_descriptions,omitempty"`
	Questions          []PendingClarifyItem  `json:"questions,omitempty"`

	Action    string   `json:"action,omitempty"`
	Resource  string   `json:"resource,omitempty"`
	Choices   []string `json:"choices,omitempty"`
	Decisions []string `json:"decisions,omitempty"`
	// ChoicesOnly marks a clarify question that refuses free-text answers.
	ChoicesOnly bool `json:"choices_only,omitempty"`
	// Multiple marks a clarify question answered with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
	// AnswerIndices carries the indices the winning answer marked on a multiple
	// clarify question. The stored resolution is display text; these indices are
	// the structured winner, so a competing answer returns the same set instead of
	// rebuilding it from labels.
	AnswerIndices []int `json:"answer_indices,omitempty"`
	// AnswerText carries the winning answer's free-text companion. It travels with
	// the indices so the structured winner survives a truncated or ambiguous
	// display resolution.
	AnswerText string `json:"answer_text,omitempty"`
	ToolID     string `json:"tool_id,omitempty"`
	// ToolKind is the ACP tool kind of a permission request (edit, execute, ...); Action holds
	// the ACP operation that raised it.
	ToolKind string `json:"tool_kind,omitempty"`
}

type PendingClarifyAnswer struct {
	Choice *int `json:"choice,omitempty"`
	// ChoiceIndices carries the marked choices of a multiple question, in the
	// order the operator marked them.
	ChoiceIndices []int                      `json:"choice_indices,omitempty"`
	Text          string                     `json:"text,omitempty"`
	Answers       []PendingClarifyItemAnswer `json:"answers,omitempty"`
}
type PendingClarifyItemAnswer struct {
	Choice *int `json:"choice,omitempty"`
	// ChoiceIndices carries the marked choices of a multiple questionnaire item.
	ChoiceIndices []int  `json:"choice_indices,omitempty"`
	Text          string `json:"text,omitempty"`
}
type PendingClarifyItem struct {
	Question           string   `json:"question"`
	Description        string   `json:"description,omitempty"`
	Choices            []string `json:"choices,omitempty"`
	ChoicesOnly        bool     `json:"choices_only,omitempty"`
	Recommended        *int     `json:"recommended,omitempty"`
	ChoiceDescriptions []string `json:"choice_descriptions,omitempty"`
	// Multiple marks the item the operator answers with a set of choices.
	Multiple bool `json:"multiple,omitempty"`
	// TruncatedChoices counts the choices dropped for exceeding the choice cap.
	TruncatedChoices int `json:"truncated_choices,omitempty"`
}

// PendingInteraction is one restart-durable operator decision request.
type PendingInteraction struct {
	ExpiresAt         *time.Time
	InteractionID     string
	SessionID         string
	Kind              string
	ProviderRequestID string
	TurnID            string
	Title             string
	Payload           PendingInteractionPayload
	Status            string
	CreatedAt         time.Time
	ResolvedAt        *time.Time
	Resolution        string
	ResolvedBy        string
}

// SanitizePendingInteraction applies the public redaction and size boundary to a canonical record.
func SanitizePendingInteraction(interaction PendingInteraction) PendingInteraction {
	if interaction.ExpiresAt != nil {
		interaction.ExpiresAt = new(interaction.ExpiresAt.UTC())
	}
	content := PendingInteractionCreate{
		InteractionID:     interaction.InteractionID,
		SessionID:         interaction.SessionID,
		Kind:              interaction.Kind,
		ProviderRequestID: interaction.ProviderRequestID,
		TurnID:            interaction.TurnID,
		Title:             interaction.Title,
		Payload:           interaction.Payload,
		CreatedAt:         interaction.CreatedAt,
	}.Normalize()
	resolution := PendingInteractionTransition{
		InteractionID: interaction.InteractionID,
		Status:        interaction.Status,
		Resolution:    interaction.Resolution,
		ResolvedBy:    interaction.ResolvedBy,
		At:            interaction.CreatedAt,
	}.Normalize()
	interaction.InteractionID = content.InteractionID
	interaction.SessionID = content.SessionID
	interaction.Kind = content.Kind
	interaction.ProviderRequestID = content.ProviderRequestID
	interaction.TurnID = content.TurnID
	interaction.Title = content.Title
	interaction.Payload = content.Payload
	interaction.Status = strings.TrimSpace(interaction.Status)
	interaction.Resolution = resolution.Resolution
	interaction.ResolvedBy = resolution.ResolvedBy
	if interaction.ResolvedAt != nil {
		interaction.ResolvedAt = new(interaction.ResolvedAt.UTC())
	}
	return interaction
}

// PendingInteractionCreate records one new pending provider request.
type PendingInteractionCreate struct {
	ExpiresAt         *time.Time
	InteractionID     string
	SessionID         string
	Kind              string
	ProviderRequestID string
	TurnID            string
	Title             string
	Payload           PendingInteractionPayload
	CreatedAt         time.Time
}

// Normalize redacts and bounds content before it can reach persistence.
func (r PendingInteractionCreate) Normalize() PendingInteractionCreate {
	r.InteractionID = strings.TrimSpace(r.InteractionID)
	r.SessionID = strings.TrimSpace(r.SessionID)
	r.Kind = strings.TrimSpace(r.Kind)
	r.ProviderRequestID = strings.TrimSpace(r.ProviderRequestID)
	r.TurnID = strings.TrimSpace(r.TurnID)
	r.Title = diagnostics.RedactAndBound(r.Title, PendingInteractionTitleMaxBytes)
	r.Payload = normalizePendingInteractionPayload(r.Payload)
	// A question accepted without room for its answer loses the operator's
	// answer at commit time: the payload write rejects an encoded payload above
	// the durable limit. The choice labels are shortened so the question keeps
	// the room its answer needs.
	r.Payload = FitPendingInteractionPayloadForAnswer(r.Payload, PendingInteractionPayloadLimit(r.Kind))
	if !r.CreatedAt.IsZero() {
		r.CreatedAt = r.CreatedAt.UTC()
	}
	return r
}

// PendingInteractionPayloadLimit reports the encoded size one interaction
// payload may keep. A clarification carries a form or a questionnaire, so it
// owns the larger budget; every other interaction keeps the small one.
func PendingInteractionPayloadLimit(kind string) int {
	if kind == PendingInteractionKindClarify {
		return PendingClarifyPayloadMaxBytes
	}
	return PendingInteractionPayloadMaxBytes
}

// Validate rejects incomplete identities and payloads that cannot fit the public contract.
func (r PendingInteractionCreate) Validate() error {
	normalized := r.Normalize()
	switch {
	case normalized.InteractionID == "":
		return errors.New("store: interaction id is required")
	case normalized.SessionID == "":
		return errors.New("store: interaction session id is required")
	case normalized.ProviderRequestID == "":
		return errors.New("store: provider request id is required")
	case normalized.CreatedAt.IsZero():
		return errors.New("store: interaction created_at is required")
	}
	if !ValidPendingInteractionKind(normalized.Kind) {
		return fmt.Errorf("store: invalid pending interaction kind %q", normalized.Kind)
	}
	if len(normalized.Payload.Questions) > 20 {
		return errors.New("store: too many clarification questions")
	}
	payload, err := json.Marshal(normalized.Payload)
	if err != nil {
		return fmt.Errorf("store: encode pending interaction payload: %w", err)
	}
	limit := PendingInteractionPayloadMaxBytes
	if normalized.Kind == PendingInteractionKindClarify {
		limit = PendingClarifyPayloadMaxBytes
	}
	if len(payload) > limit {
		return fmt.Errorf("store: pending interaction payload exceeds %d bytes", limit)
	}
	return nil
}

// PendingInteractionTransition moves one pending record to another lifecycle status.
type PendingInteractionTransition struct {
	Answer            *PendingClarifyAnswer
	InteractionID     string
	Status            string
	Resolution        string
	ResolvedBy        string
	At                time.Time
	ContinuationInput *SessionInputQueueInsert
	// AnswerIndices carries the indices the winning answer marked on a multiple
	// clarify question. It is stored with the transition so a competing answer
	// returns the same structured set instead of rebuilding it from labels.
	AnswerIndices []int
	// AnswerText carries the winning answer's free-text companion alongside the
	// indices, so the structured winner survives a truncated display resolution.
	AnswerText string
}

// Normalize applies the same secret and size boundary used by every read surface.
func (r PendingInteractionTransition) Normalize() PendingInteractionTransition {
	r.Answer = sanitizePendingClarifyAnswer(r.Answer)
	r.InteractionID = strings.TrimSpace(r.InteractionID)
	r.Status = strings.TrimSpace(r.Status)
	r.Resolution = diagnostics.RedactAndBound(r.Resolution, PendingInteractionResolutionMaxBytes)
	r.ResolvedBy = diagnostics.RedactAndBound(strings.TrimSpace(r.ResolvedBy), PendingInteractionResolutionMaxBytes)
	// The winning answer's companion reaches the payload the same way the
	// resolution does: redacted and bounded before it can reach persistence.
	r.AnswerText = BoundPendingInteractionAnswerText(r.AnswerText, PendingInteractionAnswerTextMaxBytes)
	if !r.At.IsZero() {
		r.At = r.At.UTC()
	}
	if r.ContinuationInput != nil {
		r.ContinuationInput = new(r.ContinuationInput.Normalize())
	}
	return r
}

// Validate ensures terminal transitions are explicit and attributable.
func (r PendingInteractionTransition) Validate() error {
	normalized := r.Normalize()
	if normalized.Answer != nil && len(normalized.Answer.Answers) > 20 {
		return errors.New("store: too many clarification answers")
	}
	if normalized.InteractionID == "" {
		return errors.New("store: interaction id is required")
	}
	if normalized.At.IsZero() {
		return errors.New("store: interaction transition time is required")
	}
	switch normalized.Status {
	case PendingInteractionStatusOrphaned:
		if normalized.Resolution != "" || normalized.ResolvedBy != "" || normalized.ContinuationInput != nil {
			return errors.New("store: orphan transition cannot resolve interaction")
		}
	case PendingInteractionStatusResolved:
		if normalized.Resolution == "" || normalized.ResolvedBy == "" {
			return errors.New("store: resolved interaction requires resolution and actor")
		}
	case PendingInteractionStatusTimedOut, PendingInteractionStatusCanceled:
		if normalized.ContinuationInput != nil {
			return errors.New("store: terminal interaction cannot enqueue a continuation")
		}
	default:
		return fmt.Errorf("store: invalid interaction transition status %q", normalized.Status)
	}
	if normalized.ContinuationInput != nil {
		if err := normalized.ContinuationInput.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// SessionAttentionCommit reports one committed canonical attention mutation.
type SessionAttentionCommit struct {
	Before      SessionAttention
	After       SessionAttention
	Interaction *PendingInteraction
	Outcome     string
}

// SessionAttentionSummary is the exact operator-wide attention aggregate.
type SessionAttentionSummary struct {
	TerminalApprovals []TerminalApprovalCount
	NeedsYou          int
	Finished          int
	ByWorkspace       []WorkspaceAttentionSummary
}

// WorkspaceAttentionSummary is one exact workspace aggregate.
type WorkspaceAttentionSummary struct {
	WorkspaceID string
	NeedsYou    int
	Finished    int
}

// SessionAttentionStore owns canonical pending interactions and revision fences.
type SessionAttentionStore interface {
	GetSessionAttention(ctx context.Context, sessionID string) (SessionAttention, error)
	CreatePendingInteraction(ctx context.Context, req PendingInteractionCreate) (SessionAttentionCommit, error)
	TransitionPendingInteraction(
		ctx context.Context,
		req PendingInteractionTransition,
	) (SessionAttentionCommit, error)
	ListPendingInteractions(ctx context.Context, sessionID string, statuses []string) ([]PendingInteraction, error)
	HasPermissionOccurrence(ctx context.Context, sessionID, requestID, turnID string, createdAt time.Time) (bool, error)
	MarkSessionSettled(ctx context.Context, sessionID string, seen bool, at time.Time) (SessionAttentionCommit, error)
	MarkSessionSeen(ctx context.Context, sessionID string, at time.Time) (SessionAttentionCommit, error)
	// MarkSessionEndedEarly records the early-stopped turn; an empty turn id clears it.
	MarkSessionEndedEarly(ctx context.Context, sessionID string, turnID string) (SessionAttentionCommit, error)
	// DismissSessionAttention marks the operator-dismissible Needs you sources as seen
	// while the occurrence still matches fence; Outcome is "unchanged" when none was
	// raised, and ErrSessionAttentionChanged reports a newer occurrence.
	DismissSessionAttention(
		ctx context.Context,
		sessionID string,
		fence SessionAttentionFence,
		at time.Time,
	) (SessionAttentionCommit, error)
}

// ErrSessionAttentionChanged rejects a dismissal whose observed occurrence was replaced.
var ErrSessionAttentionChanged = errors.New("store: session attention changed")

// SessionAttentionFence identifies the revision, early-stop turn, and failure occurrence the operator saw.
type SessionAttentionFence struct {
	FailureIdentity   string
	AttentionRevision int64
	EndedEarlyTurnID  string
}

// Fence returns the occurrence fence of this attention projection.
func (a SessionAttention) Fence() SessionAttentionFence {
	return SessionAttentionFence{
		FailureIdentity:   a.FailureIdentity,
		AttentionRevision: a.AttentionRevision,
		EndedEarlyTurnID:  a.EndedEarlyTurnID,
	}
}

// ValidPendingInteractionKind reports whether kind belongs to the durable vocabulary.
func ValidPendingInteractionKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case PendingInteractionKindPermission, PendingInteractionKindClarify:
		return true
	default:
		return false
	}
}

// ValidPendingInteractionStatus reports whether status belongs to the durable vocabulary.
func ValidPendingInteractionStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case PendingInteractionStatusPending,
		PendingInteractionStatusOrphaned,
		PendingInteractionStatusResolved,
		PendingInteractionStatusTimedOut,
		PendingInteractionStatusCanceled:
		return true
	default:
		return false
	}
}

func sanitizePendingChoices(choices []string, limit int) []string {
	result := make([]string, len(choices))
	for i, raw := range choices {
		result[i] = diagnostics.RedactAndBound(raw, limit)
	}
	return result
}

func normalizePendingInteractionPayload(payload PendingInteractionPayload) PendingInteractionPayload {
	result := PendingInteractionPayload{
		Answer:             sanitizePendingClarifyAnswer(payload.Answer),
		Mode:               payload.Mode,
		ChoicesOnly:        payload.ChoicesOnly,
		Multiple:           payload.Multiple,
		Description:        diagnostics.RedactAndBound(payload.Description, pendingDescriptionMaxBytes),
		Action:             diagnostics.RedactAndBound(payload.Action, PendingInteractionTitleMaxBytes),
		Resource:           diagnostics.RedactAndBound(payload.Resource, PendingInteractionTitleMaxBytes),
		Choices:            make([]string, 0, len(payload.Choices)),
		ChoiceDescriptions: sanitizePendingChoices(payload.ChoiceDescriptions, pendingDescriptionMaxBytes),
		Decisions:          make([]string, 0, len(payload.Decisions)),
		AnswerIndices:      make([]int, 0, len(payload.AnswerIndices)),
		// The companion is the structured winner's text, not display text: it
		// carries its own limit so a read never shortens the winning answer.
		AnswerText: BoundPendingInteractionAnswerText(payload.AnswerText, PendingInteractionAnswerTextMaxBytes),
		ToolID:     diagnostics.RedactAndBound(payload.ToolID, PendingInteractionTitleMaxBytes),
		ToolKind:   diagnostics.RedactAndBound(payload.ToolKind, PendingInteractionTitleMaxBytes),
	}
	if payload.Recommended != nil {
		result.Recommended = new(*payload.Recommended)
	}
	// The stored choice labels are bounded by their encoded size, so a label
	// whose characters expand when it is encoded is shortened to what the
	// payload can carry instead of pushing the whole payload past the limit.
	for _, choice := range payload.Choices {
		if normalized := boundPendingInteractionChoiceLabel(
			choice,
			PendingInteractionChoiceMaxBytes,
		); normalized != "" {
			result.Choices = append(result.Choices, normalized)
		}
	}
	for _, item := range payload.Questions {
		item.Question = strings.TrimSpace(diagnostics.Redact(item.Question))
		item.Description = diagnostics.RedactAndBound(item.Description, pendingDescriptionMaxBytes)
		// A retry resolves the winning index against these labels. Bound the whole form,
		// not individual choices that may differ only at the end.
		choices := make([]string, len(item.Choices))
		for i, choice := range item.Choices {
			choices[i] = strings.TrimSpace(diagnostics.Redact(choice))
		}
		item.Choices = choices
		item.ChoiceDescriptions = sanitizePendingChoices(item.ChoiceDescriptions, pendingDescriptionMaxBytes)
		if item.Recommended != nil {
			item.Recommended = new(*item.Recommended)
		}
		result.Questions = append(result.Questions, item)
	}
	for _, index := range payload.AnswerIndices {
		if index < 0 {
			continue
		}
		result.AnswerIndices = append(result.AnswerIndices, index)
	}
	seen := make(map[string]struct{}, len(payload.Decisions))
	for _, decision := range payload.Decisions {
		normalized := strings.TrimSpace(decision)
		if !validPendingInteractionDecision(normalized) {
			continue
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		result.Decisions = append(result.Decisions, normalized)
	}
	return result
}

func validPendingInteractionDecision(value string) bool {
	switch value {
	case "allow-once", "allow-always", "reject-once", "reject-always":
		return true
	default:
		return false
	}
}

func sanitizePendingClarifyAnswer(answer *PendingClarifyAnswer) *PendingClarifyAnswer {
	if answer == nil {
		return nil
	}
	// The complete encoded payload has a transactional size limit. Truncating an
	// individual answer here would change the winner on an idempotent retry.
	result := &PendingClarifyAnswer{Text: strings.TrimSpace(diagnostics.Redact(answer.Text))}
	if answer.Choice != nil {
		result.Choice = new(*answer.Choice)
	}
	for _, index := range answer.ChoiceIndices {
		if index < 0 {
			continue
		}
		result.ChoiceIndices = append(result.ChoiceIndices, index)
	}
	for _, item := range answer.Answers {
		normalized := PendingClarifyItemAnswer{Text: strings.TrimSpace(diagnostics.Redact(item.Text))}
		if item.Choice != nil {
			normalized.Choice = new(*item.Choice)
		}
		for _, index := range item.ChoiceIndices {
			if index < 0 {
				continue
			}
			normalized.ChoiceIndices = append(normalized.ChoiceIndices, index)
		}
		result.Answers = append(result.Answers, normalized)
	}
	return result
}
