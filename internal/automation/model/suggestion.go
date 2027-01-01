package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrSuggestionEqualSchedule = errors.New("automation: a schedule already has this prompt")
	ErrSuggestionPersonOnly    = errors.New("automation: only a person can accept a routine or edit a suggestion")
	ErrSuggestionNotFound      = errors.New("automation: suggestion not found")
	ErrSuggestionResolved      = errors.New("automation: suggestion already resolved")
	ErrSuggestionPendingCap    = errors.New("automation: suggestion pending cap reached")
)

// DefaultSuggestionPendingCap bounds unresolved suggestions per scope.
const DefaultSuggestionPendingCap = 5

// SuggestionSource identifies the emitter that proposed a Job.
type SuggestionSource string

const (
	// SuggestionSourceCatalog identifies the first-party starter catalog.
	SuggestionSourceCatalog SuggestionSource = "catalog"
	// SuggestionSourceUsage identifies repeated operator requests.
	SuggestionSourceUsage SuggestionSource = "usage"
	// SuggestionSourceIntegration reserves integration-derived suggestions for a future emitter.
	SuggestionSourceIntegration SuggestionSource = "integration"
)

// Validate ensures the source belongs to the closed public enum.
func (s SuggestionSource) Validate(path string) error {
	switch SuggestionSource(strings.TrimSpace(string(s))) {
	case SuggestionSourceCatalog, SuggestionSourceUsage, SuggestionSourceIntegration:
		return nil
	default:
		return fmt.Errorf("%s must be one of %q, %q, or %q: %q", path,
			SuggestionSourceCatalog, SuggestionSourceUsage, SuggestionSourceIntegration, s)
	}
}

// SuggestionStatus identifies the consent resolution state.
type SuggestionStatus string

const (
	// SuggestionStatusPending has not received operator or agent consent.
	SuggestionStatusPending SuggestionStatus = "pending"
	// SuggestionStatusAccepted records durable consent to create the Job.
	SuggestionStatusAccepted SuggestionStatus = "accepted"
	// SuggestionStatusDismissed records durable refusal.
	SuggestionStatusDismissed SuggestionStatus = "dismissed"
)

// Validate ensures the status belongs to the closed public enum.
func (s SuggestionStatus) Validate(path string) error {
	switch SuggestionStatus(strings.TrimSpace(string(s))) {
	case SuggestionStatusPending, SuggestionStatusAccepted, SuggestionStatusDismissed:
		return nil
	default:
		return fmt.Errorf("%s must be one of %q, %q, or %q: %q", path,
			SuggestionStatusPending, SuggestionStatusAccepted, SuggestionStatusDismissed, s)
	}
}

// SuggestionEvidence links one occurrence to its original message.
type SuggestionEvidence struct {
	SessionID  string    `json:"session_id"`
	MessageID  string    `json:"message_id"`
	OccurredAt time.Time `json:"occurred_at"`
}

// Suggestion is a profile-owned proposal for a prefilled Job. ProfileID binds
// the pending cap and payload to one profile. WorkspaceID is empty for global
// automation and otherwise binds the same proposal and payload to one workspace.
type Suggestion struct {
	PersonOnly  bool                 `json:"person_only,omitzero"`
	Evidence    []SuggestionEvidence `json:"evidence,omitempty"`
	ID          string               `json:"id"`
	ProfileID   string               `json:"profile_id"`
	WorkspaceID string               `json:"workspace_id"`
	Source      SuggestionSource     `json:"source"`
	DedupKey    string               `json:"dedup_key"`
	Status      SuggestionStatus     `json:"status"`
	Payload     Job                  `json:"payload"`
	CreatedAt   time.Time            `json:"created_at"`
	ResolvedAt  *time.Time           `json:"resolved_at,omitempty"`
}

// ConfigIDDigest binds generated automation identifiers to their original scope and key.
func ConfigIDDigest(parts ...string) string {
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		normalized = append(normalized, strings.TrimSpace(part))
	}
	sum := sha256.Sum256([]byte(strings.Join(normalized, "\n")))
	return hex.EncodeToString(sum[:8])
}

// PendingStarter identifies a reproducible catalog row with no recorded decision.
func (s *Suggestion) PendingStarter() bool {
	if s.Source != SuggestionSourceCatalog || s.Status != SuggestionStatusPending || s.ResolvedAt != nil ||
		len(s.Evidence) > 0 || !strings.HasPrefix(s.DedupKey, "catalog:v1:") {
		return false
	}
	digest := ConfigIDDigest(s.ProfileID, s.WorkspaceID, s.DedupKey)
	return s.ID == "sugcat_"+digest && s.Payload.ID == "jobsug_"+digest
}

// Validate ensures persisted suggestion metadata and resolution state are coherent.
func (s *Suggestion) Validate(path string) error {
	if strings.TrimSpace(s.ID) == "" {
		return errors.New(nestedPath(path, "id") + " is required")
	}
	if strings.TrimSpace(s.ProfileID) == "" {
		return errors.New(nestedPath(path, "profile_id") + " is required")
	}
	if err := s.Source.Validate(nestedPath(path, "source")); err != nil {
		return err
	}
	if strings.TrimSpace(s.DedupKey) == "" {
		return errors.New(nestedPath(path, "dedup_key") + " is required")
	}
	if err := s.Status.Validate(nestedPath(path, "status")); err != nil {
		return err
	}
	if strings.TrimSpace(s.Payload.ID) == "" {
		return errors.New(nestedPath(path, "payload.id") + " is required")
	}
	expectedScope := AutomationScopeGlobal
	if strings.TrimSpace(s.WorkspaceID) != "" {
		expectedScope = AutomationScopeWorkspace
	}
	if s.Payload.Scope != expectedScope {
		return fmt.Errorf(
			"%s must be %q: %q",
			nestedPath(path, "payload.scope"),
			expectedScope,
			s.Payload.Scope,
		)
	}
	if strings.TrimSpace(s.Payload.WorkspaceID) != strings.TrimSpace(s.WorkspaceID) {
		return fmt.Errorf(
			"%s must match %s",
			nestedPath(path, "payload.workspace_id"),
			nestedPath(path, "workspace_id"),
		)
	}
	if strings.TrimSpace(s.Payload.ProfileID) != strings.TrimSpace(s.ProfileID) {
		return fmt.Errorf(
			"%s must match %s",
			nestedPath(path, "payload.profile_id"),
			nestedPath(path, "profile_id"),
		)
	}
	if s.Payload.Source != JobSourceDynamic {
		return fmt.Errorf(
			"%s must be %q: %q",
			nestedPath(path, "payload.source"),
			JobSourceDynamic,
			s.Payload.Source,
		)
	}
	if err := s.Payload.Validate(nestedPath(path, "payload")); err != nil {
		return err
	}
	if s.CreatedAt.IsZero() {
		return errors.New(nestedPath(path, "created_at") + " is required")
	}
	if s.Status == SuggestionStatusPending && s.ResolvedAt != nil {
		return errors.New(nestedPath(path, "resolved_at") + " must be empty while status is pending")
	}
	if s.Status != SuggestionStatusPending && (s.ResolvedAt == nil || s.ResolvedAt.IsZero()) {
		return errors.New(nestedPath(path, "resolved_at") + " is required after resolution")
	}
	return nil
}
