package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

const (
	// MaxActionResultBytes is the maximum ordinary worker/Goal result payload size (16 MiB).
	MaxActionResultBytes = 16 * 1024 * 1024
	// MaxControlResultBytes is the coordinator control payload limit (64 KiB), independent of action limits.
	MaxControlResultBytes = 64 * 1024
	maxFailureBytes       = 16 * 1024

	// CoordinatorFailureKind identifies the typed safe coordinator diagnostic envelope.
	CoordinatorFailureKind             = "coordinator_failure"
	maxCoordinatorFailureCodeBytes     = 96
	maxCoordinatorFailureCauseBytes    = 512
	maxCoordinatorFailureRecoveryBytes = 512
)

var (
	coordinatorCompletedResult = json.RawMessage(`{"kind":"coordinator"}`)
	defaultCoordinatorFailure  = Failure{
		Error: "The Loop coordinator failed before it could settle the run.",
		Metadata: json.RawMessage(
			`{"kind":"coordinator_failure","code":"coordinator_failed",` +
				`"cause":"The Loop coordinator failed before it could settle the run.",` +
				`"recovery":"Inspect daemon logs for the correlated coordinator execution, ` +
				`correct the underlying condition, then start a new run."}`,
		),
	}
)

// CoordinatorCompletedResult returns the canonical durable result JSON for a completed coordinator.
func CoordinatorCompletedResult() json.RawMessage {
	return cloneRawJSON(coordinatorCompletedResult)
}

// ControlResult is a neutral coordinator-owned completion envelope.
type ControlResult struct {
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

// Validate reports whether a neutral coordinator-control envelope is bounded and credential-free.
func (r ControlResult) Validate(path string) error {
	if strings.TrimSpace(r.Kind) == "" {
		return fmt.Errorf("%w: %s.kind is required", ErrValidation, path)
	}
	if actor.ContainsRawClaimToken(r.Kind) {
		return fmt.Errorf("%w: %s.kind must not contain raw lease credentials", ErrValidation, path)
	}
	if len(r.Payload) == 0 {
		return fmt.Errorf("%w: %s.payload is required", ErrValidation, path)
	}
	if containsRawClaimTokenJSON(r.Payload) {
		return fmt.Errorf("%w: %s.payload must not contain raw lease credentials", ErrValidation, path)
	}
	if _, err := normalizeTerminalJSON(r.Payload, MaxControlResultBytes); err != nil {
		return err
	}
	return nil
}

// ActionResult captures the durable JSON output returned by one completed Loop action execution.
type ActionResult struct {
	Value              json.RawMessage `json:"value,omitempty"`
	TokensUsed         int64           `json:"tokens_used,omitzero"`
	CoordinatorControl *ControlResult  `json:"coordinator_control,omitzero"`
}

// StoredValue returns the serialized loop_executions.result_json representation.
func (r ActionResult) StoredValue() (json.RawMessage, error) {
	if r.CoordinatorControl == nil {
		return cloneRawJSON(r.Value), nil
	}
	payload, err := json.Marshal(r.CoordinatorControl)
	if err != nil {
		return nil, fmt.Errorf("execution: marshal coordinator control: %w", err)
	}
	return payload, nil
}

// Validate reports whether the action result respects payload limits and credential hygiene.
func (r ActionResult) Validate(maxValueBytes int64) error {
	if maxValueBytes <= 0 {
		maxValueBytes = MaxActionResultBytes
	}
	if r.TokensUsed < 0 {
		return fmt.Errorf("%w: tokens_used must be nonnegative", ErrValidation)
	}
	if r.CoordinatorControl != nil {
		if len(bytes.TrimSpace(r.Value)) > 0 {
			return fmt.Errorf("%w: value and coordinator_control are mutually exclusive", ErrValidation)
		}
		return r.CoordinatorControl.Validate("action_result.coordinator_control")
	}
	_, err := normalizeTerminalJSON(r.Value, maxValueBytes)
	return err
}

// CoordinatorFailure is the bounded operator-safe diagnostic for coordinator execution failures.
type CoordinatorFailure struct {
	Kind     string `json:"kind"`
	Code     string `json:"code"`
	Cause    string `json:"cause"`
	Recovery string `json:"recovery"`
}

// NewCoordinatorFailure builds a validated safe coordinator failure for persistence and projection.
func NewCoordinatorFailure(code string, cause string, recovery string) (Failure, error) {
	details := CoordinatorFailure{
		Kind:     CoordinatorFailureKind,
		Code:     strings.TrimSpace(code),
		Cause:    strings.TrimSpace(cause),
		Recovery: strings.TrimSpace(recovery),
	}
	if err := details.validate(); err != nil {
		return Failure{}, err
	}
	metadata, err := json.Marshal(details)
	if err != nil {
		return Failure{}, fmt.Errorf("execution: marshal coordinator failure: %w", err)
	}
	return (Failure{Error: details.Cause, Metadata: metadata}).normalize()
}

// CoordinatorFailureFromFailure parses a valid typed coordinator failure envelope.
func CoordinatorFailureFromFailure(failure Failure) (CoordinatorFailure, bool) {
	normalized, err := failure.normalize()
	if err != nil || len(normalized.Metadata) == 0 {
		return CoordinatorFailure{}, false
	}
	var details CoordinatorFailure
	if err := json.Unmarshal(normalized.Metadata, &details); err != nil {
		return CoordinatorFailure{}, false
	}
	details.Kind = strings.TrimSpace(details.Kind)
	details.Code = strings.TrimSpace(details.Code)
	details.Cause = strings.TrimSpace(details.Cause)
	details.Recovery = strings.TrimSpace(details.Recovery)
	if err := details.validate(); err != nil || normalized.Error != details.Cause {
		return CoordinatorFailure{}, false
	}
	return details, true
}

// CanonicalCoordinatorFailure returns a bounded operator-safe coordinator failure,
// replacing untyped or invalid metadata with the canonical fallback.
func CanonicalCoordinatorFailure(failure Failure) Failure {
	details, ok := CoordinatorFailureFromFailure(failure)
	if !ok {
		return cloneDefaultCoordinatorFailure()
	}
	canonical, err := NewCoordinatorFailure(details.Code, details.Cause, details.Recovery)
	if err != nil {
		return cloneDefaultCoordinatorFailure()
	}
	return canonical
}

// SafeCoordinatorFailure extracts any typed SafeFailureProvider from err or returns the canonical fallback.
func SafeCoordinatorFailure(err error) Failure {
	type safeFailureProvider interface {
		error
		SafeExecutionFailure() Failure
	}
	if provider, ok := errors.AsType[safeFailureProvider](err); ok {
		return CanonicalCoordinatorFailure(provider.SafeExecutionFailure())
	}
	return cloneDefaultCoordinatorFailure()
}

func cloneDefaultCoordinatorFailure() Failure {
	return Failure{
		Error:    defaultCoordinatorFailure.Error,
		Metadata: cloneRawJSON(defaultCoordinatorFailure.Metadata),
	}
}

func (f CoordinatorFailure) validate() error {
	if strings.TrimSpace(f.Kind) != CoordinatorFailureKind {
		return fmt.Errorf("%w: coordinator failure kind must be %q", ErrValidation, CoordinatorFailureKind)
	}
	if err := validateCoordinatorFailureField("code", f.Code, maxCoordinatorFailureCodeBytes); err != nil {
		return err
	}
	if err := validateCoordinatorFailureField("cause", f.Cause, maxCoordinatorFailureCauseBytes); err != nil {
		return err
	}
	return validateCoordinatorFailureField("recovery", f.Recovery, maxCoordinatorFailureRecoveryBytes)
}

func validateCoordinatorFailureField(name string, value string, maxBytes int) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%w: coordinator failure %s is required", ErrValidation, name)
	}
	if len([]byte(trimmed)) > maxBytes {
		return fmt.Errorf("%w: coordinator failure %s exceeds %d bytes", ErrValidation, name, maxBytes)
	}
	return nil
}

func (c Completion) normalize(limit int64) (Completion, error) {
	if c.TokensUsed < 0 {
		return Completion{}, fmt.Errorf("%w: tokens used must be nonnegative", ErrValidation)
	}
	var result json.RawMessage
	var err error
	if c.ControlPending {
		result, err = normalizeControlResult(c.Result)
	} else {
		result, err = normalizeTerminalJSON(c.Result, limit)
	}
	if err != nil {
		return Completion{}, err
	}
	c.Result = result
	return c, nil
}

func normalizeControlResult(raw json.RawMessage) (json.RawMessage, error) {
	// Credential rejection precedes control decoding/redaction so raw claim tokens never pass silently.
	if containsRawClaimTokenJSON(raw) {
		return nil, fmt.Errorf("%w: terminal payload must not contain raw lease credentials", ErrValidation)
	}
	var control ControlResult
	if err := json.Unmarshal(raw, &control); err != nil {
		return nil, fmt.Errorf("%w: coordinator control requires a kind and payload", ErrValidation)
	}
	control.Kind = strings.TrimSpace(control.Kind)
	if control.Kind == "" || len(control.Payload) == 0 || actor.ContainsRawClaimToken(control.Kind) {
		return nil, fmt.Errorf("%w: coordinator control requires a kind and payload", ErrValidation)
	}
	// The coordinator's 64 KiB limit applies to the payload independently of the ordinary
	// action limit and the envelope encoding bytes.
	payload, err := normalizeTerminalJSON(control.Payload, MaxControlResultBytes)
	if err != nil {
		return nil, err
	}
	control.Payload = payload
	return json.Marshal(control)
}

func (f Failure) normalize() (Failure, error) {
	f.Error = strings.TrimSpace(f.Error)
	if f.Error == "" || f.TokensUsed < 0 {
		return Failure{}, fmt.Errorf("%w: failure requires a diagnostic and nonnegative usage", ErrValidation)
	}
	if len(f.Error) > maxFailureBytes {
		return Failure{}, ErrPayloadTooLarge
	}
	metadata, err := normalizeTerminalJSON(f.Metadata, maxFailureBytes)
	if err != nil {
		return Failure{}, err
	}
	f.Error, f.Metadata = actor.RedactClaimTokens(f.Error), metadata
	return f, nil
}

func normalizeTerminalJSON(raw json.RawMessage, limit int64) (json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if !json.Valid(raw) {
		return nil, fmt.Errorf("%w: terminal payload must contain valid JSON", ErrValidation)
	}
	if int64(len(raw)) > limit {
		return nil, ErrPayloadTooLarge
	}
	if actor.HasRawClaimTokenField(raw) {
		return nil, fmt.Errorf("%w: terminal payload must not contain raw lease credentials", ErrValidation)
	}
	redacted := actor.RedactClaimTokenJSON(raw)
	if int64(len(redacted)) > limit {
		return nil, ErrPayloadTooLarge
	}
	return redacted, nil
}

func containsRawClaimTokenJSON(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	if actor.HasRawClaimTokenField(raw) || actor.ContainsRawClaimToken(string(raw)) {
		return true
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return false
	}
	return containsRawClaimTokenValue(decoded)
}

func containsRawClaimTokenValue(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if actor.ContainsRawClaimToken(key) || containsRawClaimTokenValue(nested) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(typed, containsRawClaimTokenValue)
	case string:
		return actor.ContainsRawClaimToken(typed)
	}
	return false
}
