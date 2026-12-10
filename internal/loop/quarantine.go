package loop

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/retired"
)

const (
	maxQuarantineEpisodes   = 32
	maxQuarantineRequeues   = 32
	maxQuarantineEntryBytes = 8 * 1024
)

// WatchEventOverride replaces one watch-events or wait event subscription on a quarantined node.
type WatchEventOverride struct {
	Kind   string `json:"kind"`
	Filter string `json:"filter,omitempty"`
}

// QuarantineWatchAmendment records an operator-authored watch/wait override on a quarantined node.
type QuarantineWatchAmendment struct {
	Events    []WatchEventOverride `json:"events"`
	ActorKind string               `json:"actor_kind"`
	ActorID   string               `json:"actor_id"`
	Reason    string               `json:"reason,omitempty"`
	AmendedAt time.Time            `json:"amended_at"`
}

// QuarantineEntry is the self-contained, sanitized repair record retained across requeues.
type QuarantineEntry struct {
	NodeID         NodeID                    `json:"node_id"`
	Reason         string                    `json:"reason,omitempty"`
	InputRef       string                    `json:"input_ref"`
	Target         string                    `json:"target,omitempty"`
	Episodes       []QuarantineEpisode       `json:"episodes"`
	Requeues       []QuarantineProvenance    `json:"requeues,omitempty"`
	WatchAmendment *QuarantineWatchAmendment `json:"watch_amendment,omitzero"`
	Truncated      bool                      `json:"truncated,omitzero"`
}

// QuarantineEpisode captures the classified attempt chain that caused one quarantine.
type QuarantineEpisode struct {
	Generation    int           `json:"generation"`
	QuarantinedAt time.Time     `json:"quarantined_at"`
	Attempts      []NodeAttempt `json:"attempts"`
}

// QuarantineProvenance attributes one operator or agent requeue request.
type QuarantineProvenance struct {
	ActorKind   string    `json:"actor_kind"`
	ActorID     string    `json:"actor_id"`
	Reason      string    `json:"reason,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
	Generation  int       `json:"generation"`
}

// QuarantineReasonRequiresWatchAmend reports whether a quarantine reason cannot be requeued until
// its retired watch event kind or filter field has been amended.
func QuarantineReasonRequiresWatchAmend(reason string) bool {
	switch strings.TrimSpace(reason) {
	case QuarantineReasonRetiredWatchEvent, QuarantineReasonRetiredWatchField:
		return true
	default:
		return false
	}
}

// QuarantineEntryNeedsWatchAmend reports whether entry requires an operator watch amendment before requeue.
func QuarantineEntryNeedsWatchAmend(entry QuarantineEntry) bool {
	return QuarantineReasonRequiresWatchAmend(entry.Reason) &&
		(entry.WatchAmendment == nil || len(entry.WatchAmendment.Events) == 0)
}

// DecodeQuarantineEntry decodes a persisted quarantine_entry_json document.
func DecodeQuarantineEntry(raw json.RawMessage) (QuarantineEntry, error) {
	return decodeQuarantineEntry(raw)
}

// EncodeQuarantineEntry normalizes, sanitizes, and bounds a QuarantineEntry to maxQuarantineEntryBytes.
func EncodeQuarantineEntry(entry QuarantineEntry) (json.RawMessage, error) {
	return encodeQuarantineEntry(entry)
}

// ValidateWatchEventOverrides verifies replacement watch/wait subscriptions against the live
// watch-events registry, retired event/field catalogs, and CEL filter syntax.
func ValidateWatchEventOverrides(events []WatchEventOverride, isWait bool) error {
	if len(events) == 0 {
		return fmt.Errorf("%w: watch amendment requires at least one event subscription", ErrValidation)
	}
	if isWait && len(events) != 1 {
		return fmt.Errorf("%w: wait node watch amendment requires exactly one event subscription", ErrValidation)
	}
	supported := SupportedWatchEvents()
	for idx, override := range events {
		kind := hooks.HookEvent(strings.TrimSpace(override.Kind))
		if kind == "" {
			return fmt.Errorf("%w: events[%d].kind is required", ErrValidation, idx)
		}
		if replacement, ok := retired.Lookup(retired.WatchEvent, string(kind)); ok {
			return fmt.Errorf(
				"%w: %s",
				ErrValidation,
				retiredWatchEventLintMessage(fmt.Sprintf("events[%d].kind", idx), string(kind), replacement),
			)
		}
		contract, ok := supported[kind]
		if !ok {
			return fmt.Errorf("%w: events[%d].kind %q is not a supported watch event", ErrValidation, idx, kind)
		}
		filter := strings.TrimSpace(override.Filter)
		if filter != "" {
			if _, err := watchEventsFilterExpr(filter); err != nil {
				return fmt.Errorf("%w: events[%d].filter is invalid: %w", ErrValidation, idx, err)
			}
			if hits, err := FindRetiredWatchFields(filter); err == nil && len(hits) > 0 {
				return fmt.Errorf(
					"%w: events[%d].filter references retired field %q; use %q instead",
					ErrValidation,
					idx,
					hits[0].Field,
					hits[0].Replacement,
				)
			}
		}
		if slices.Contains(contract.RequiredVars, watchEventsFieldSessionID) &&
			!watchEventsFilterHasSessionConstraint(filter) {
			return fmt.Errorf(
				"%w: events[%d].filter for kind %q must constrain event.session_id with equality",
				ErrValidation,
				idx,
				kind,
			)
		}
	}
	return nil
}

// ApplyQuarantineWatchAmendment validates replacement subscriptions and records WatchAmendment on
// the node's quarantine entry without clearing quarantine until an explicit requeue runs.
func ApplyQuarantineWatchAmendment(
	raw json.RawMessage,
	nodeID NodeID,
	events []WatchEventOverride,
	isWait bool,
	principal actor.Context,
	reason string,
	at time.Time,
) (json.RawMessage, error) {
	if err := principal.Validate(); err != nil {
		return nil, fmt.Errorf("%w: watch amendment actor: %w", ErrValidation, err)
	}
	if at.IsZero() {
		return nil, fmt.Errorf("%w: watch amendment timestamp is required", ErrValidation)
	}
	if err := ValidateWatchEventOverrides(events, isWait); err != nil {
		return nil, err
	}
	entry, err := decodeQuarantineEntry(raw)
	if err != nil {
		return nil, err
	}
	if entry.NodeID == "" {
		entry.NodeID = nodeID
	}
	if entry.NodeID == "" {
		return nil, fmt.Errorf("%w: quarantine entry node_id is required", ErrValidation)
	}
	normalized := make([]WatchEventOverride, len(events))
	for idx, override := range events {
		normalized[idx] = WatchEventOverride{
			Kind:   strings.TrimSpace(override.Kind),
			Filter: strings.TrimSpace(override.Filter),
		}
	}
	entry.WatchAmendment = &QuarantineWatchAmendment{
		Events:    normalized,
		ActorKind: strings.TrimSpace(string(principal.Actor.Kind)),
		ActorID:   strings.TrimSpace(principal.Actor.Ref),
		Reason:    diagnostics.RedactAndBound(strings.TrimSpace(reason), 1024),
		AmendedAt: at.UTC(),
	}
	return encodeQuarantineEntry(entry)
}

func decodeQuarantineEntry(raw json.RawMessage) (QuarantineEntry, error) {
	if len(raw) == 0 {
		return QuarantineEntry{}, nil
	}
	var entry QuarantineEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return QuarantineEntry{}, fmt.Errorf("%w: decode quarantine entry: %w", ErrValidation, err)
	}
	return entry, nil
}

func encodeQuarantineEntry(entry QuarantineEntry) (json.RawMessage, error) {
	normalizeQuarantineEntry(&entry)
	if len(entry.Episodes) > maxQuarantineEpisodes {
		entry.Episodes = append([]QuarantineEpisode(nil), entry.Episodes[len(entry.Episodes)-maxQuarantineEpisodes:]...)
		entry.Truncated = true
	}
	if len(entry.Requeues) > maxQuarantineRequeues {
		entry.Requeues = append(
			[]QuarantineProvenance(nil),
			entry.Requeues[len(entry.Requeues)-maxQuarantineRequeues:]...,
		)
		entry.Truncated = true
	}
	for {
		redacted, err := marshalSanitizedQuarantineEntry(entry)
		if err != nil {
			return nil, err
		}
		if len(redacted) <= maxQuarantineEntryBytes {
			return json.RawMessage(redacted), nil
		}
		entry.Truncated = true
		if !trimOldestQuarantineEvidence(&entry) {
			return nil, fmt.Errorf(
				"%w: quarantine entry exceeds %d bytes after bounded normalization",
				ErrValidation,
				maxQuarantineEntryBytes,
			)
		}
	}
}

func normalizeQuarantineEntry(entry *QuarantineEntry) {
	if entry == nil {
		return
	}
	entry.NodeID = NodeID(diagnostics.RedactAndBound(strings.TrimSpace(string(entry.NodeID)), actionFailureCodeLimit))
	entry.Reason = diagnostics.RedactAndBound(strings.TrimSpace(entry.Reason), actionFailureCodeLimit)
	entry.InputRef = diagnostics.RedactAndBound(strings.TrimSpace(entry.InputRef), 1024)
	entry.Target = diagnostics.RedactAndBound(strings.TrimSpace(entry.Target), 1024)
	for episodeIndex := range entry.Episodes {
		for attemptIndex := range entry.Episodes[episodeIndex].Attempts {
			attempt := &entry.Episodes[episodeIndex].Attempts[attemptIndex]
			attempt.NodeID = NodeID(diagnostics.RedactAndBound(
				strings.TrimSpace(string(attempt.NodeID)), actionFailureCodeLimit,
			))
			attempt.FailureCode = diagnostics.RedactAndBound(attempt.FailureCode, actionFailureCodeLimit)
			attempt.Cause = diagnostics.RedactAndBound(attempt.Cause, actionFailureTextLimit)
			attempt.Hint = diagnostics.RedactAndBound(attempt.Hint, actionFailureTextLimit)
			attempt.Target = diagnostics.RedactAndBound(attempt.Target, 1024)
		}
	}
	for index := range entry.Requeues {
		entry.Requeues[index].ActorKind = diagnostics.RedactAndBound(entry.Requeues[index].ActorKind, 256)
		entry.Requeues[index].ActorID = diagnostics.RedactAndBound(entry.Requeues[index].ActorID, 1024)
		entry.Requeues[index].Reason = diagnostics.RedactAndBound(entry.Requeues[index].Reason, 1024)
	}
	if entry.WatchAmendment != nil {
		entry.WatchAmendment.ActorKind = diagnostics.RedactAndBound(entry.WatchAmendment.ActorKind, 256)
		entry.WatchAmendment.ActorID = diagnostics.RedactAndBound(entry.WatchAmendment.ActorID, 1024)
		entry.WatchAmendment.Reason = diagnostics.RedactAndBound(entry.WatchAmendment.Reason, 1024)
		if !entry.WatchAmendment.AmendedAt.IsZero() {
			entry.WatchAmendment.AmendedAt = entry.WatchAmendment.AmendedAt.UTC()
		}
		for index := range entry.WatchAmendment.Events {
			entry.WatchAmendment.Events[index].Kind = strings.TrimSpace(entry.WatchAmendment.Events[index].Kind)
			entry.WatchAmendment.Events[index].Filter = strings.TrimSpace(entry.WatchAmendment.Events[index].Filter)
		}
	}
}

func marshalSanitizedQuarantineEntry(entry QuarantineEntry) ([]byte, error) {
	raw, err := json.Marshal(entry)
	if err != nil {
		return nil, fmt.Errorf("loop: marshal quarantine entry: %w", err)
	}
	redacted, err := diagnostics.RedactJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("loop: sanitize quarantine entry: %w", err)
	}
	return redacted, nil
}

func trimOldestQuarantineEvidence(entry *QuarantineEntry) bool {
	if entry == nil {
		return false
	}
	if len(entry.Episodes) > 1 {
		entry.Episodes = append([]QuarantineEpisode(nil), entry.Episodes[1:]...)
		return true
	}
	if len(entry.Episodes) == 1 && len(entry.Episodes[0].Attempts) > 1 {
		entry.Episodes[0].Attempts = append([]NodeAttempt(nil), entry.Episodes[0].Attempts[1:]...)
		return true
	}
	if len(entry.Requeues) > 1 {
		entry.Requeues = append([]QuarantineProvenance(nil), entry.Requeues[1:]...)
		return true
	}
	return false
}

func quarantineInputRef(run Run, nodeID NodeID) string {
	return fmt.Sprintf("loop-run:%s:node:%s:input", run.ID, nodeID)
}

func requeueProvenance(principal actor.Context, reason string, at time.Time, generation int) QuarantineProvenance {
	return QuarantineProvenance{
		ActorKind:   strings.TrimSpace(string(principal.Actor.Kind)),
		ActorID:     strings.TrimSpace(principal.Actor.Ref),
		Reason:      diagnostics.RedactAndBound(reason, 1024),
		RequestedAt: at.UTC(),
		Generation:  generation,
	}
}
