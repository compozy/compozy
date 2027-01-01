package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/store"
)

// ToolEventData carries per-outcome event details.
type ToolEventData struct {
	StartedAt time.Time
	Input     json.RawMessage
	Result    ToolResult
	Err       error
}

func (r *RuntimeRegistry) emit(
	ctx context.Context,
	target *dispatchTarget,
	req CallRequest,
	kind ToolCallEventKind,
	data ToolEventData,
) error {
	if r.events == nil {
		return nil
	}
	event := buildToolCallEvent(target, req, kind, data)
	if err := r.events.EmitToolEvent(ctx, event); err != nil {
		LogBackendFailure(ctx, target.descriptor.ID, "tool_event_write", err)
		return NewOperatorToolError(
			ErrorCodeBackendFailed,
			target.descriptor.ID,
			fmt.Sprintf("tool %q observability emit failed", target.descriptor.ID),
			fmt.Errorf("%w: %w", ErrToolBackendFailed, err),
			"Failure phase: tool_event_write. This failure is in tool observability.",
			"Inspect the daemon write-owner diagnostics. Retry reads after contention clears; "+
				"check mutation state before retrying a write.",
			ReasonBackendUnhealthy,
		)
	}
	return nil
}

func buildToolCallEvent(
	target *dispatchTarget,
	req CallRequest,
	kind ToolCallEventKind,
	data ToolEventData,
) ToolCallEvent {
	descriptor := target.descriptor
	if descriptor.ID == ToolIDNativeAppAct {
		req.SensitiveInputFields = append(slices.Clone(req.SensitiveInputFields), "key", "menu")
	}
	event := ToolCallEvent{
		RoutedBy:      req.RoutedBy,
		Kind:          kind,
		ToolID:        descriptor.ID,
		DisplayTitle:  descriptor.Presentation().DisplayTitle,
		SourceKind:    descriptor.Source.Kind,
		SourceOwner:   descriptor.Source.Owner,
		ProfileID:     req.ProfileID,
		WorkspaceID:   req.WorkspaceID,
		SessionID:     req.SessionID,
		TurnID:        req.TurnID,
		RunID:         req.RunID,
		Generation:    req.Generation,
		AgentName:     req.AgentName,
		ActorKind:     req.ActorKind,
		Risk:          descriptor.Risk,
		ReadOnly:      descriptor.ReadOnly,
		Destructive:   descriptor.Destructive,
		OpenWorld:     descriptor.OpenWorld,
		ApprovalMode:  target.view.Decision.SystemPermissionMode,
		Decision:      target.view.Decision.RegistryPolicyResult,
		ReasonCodes:   append([]ReasonCode(nil), target.view.Decision.ReasonCodes...),
		CorrelationID: req.CorrelationID,
		InputDigest:   digestRaw(redactInputForEvents(req.Input, req.SensitiveInputFields)),
	}
	event.ComputerID = req.ForwardComputer
	event.ApprovalLabel = req.ApprovalLabel
	if c := target.remote; c != nil {
		event.RemoteToolCallOrigin = &RemoteToolCallOrigin{
			RemoteComputerID: c.ComputerID,
			RemoteDeviceID:   c.DeviceID,
			RemoteSessionID:  c.SessionID,
			RemoteAgent:      c.AgentName,
		}
	}
	if descriptor.ID == ToolIDSubagentDelegate && len(data.Result.Structured) > 0 {
		var result struct {
			SubagentID string `json:"subagent_id"`
		}
		if err := json.Unmarshal(data.Result.Structured, &result); err == nil {
			event.SubagentID = result.SubagentID
		}
	}
	if !data.StartedAt.IsZero() {
		event.DurationMS = time.Since(data.StartedAt).Milliseconds()
	}
	event.RedactedInputFields = redactedInputFields(req.Input, req.SensitiveInputFields)
	if data.Result.Bytes > 0 || data.Result.Truncated {
		event.ResultBytes = data.Result.Bytes
		event.Truncated = data.Result.Truncated
		event.ResultDigest = digestToolResult(data.Result)
		event.ResultRedactionPaths = resultRedactionPaths(data.Result.Redactions)
	}
	if data.Err != nil {
		if toolErr, ok := errors.AsType[*ToolError](data.Err); ok {
			event.ErrorCode = toolErr.Code
			event.ReasonCodes = appendUniqueReasons(event.ReasonCodes, toolErr.ReasonCodes...)
		}
	}
	return event
}

func redactInputForEvents(input json.RawMessage, fields []string) json.RawMessage {
	redacted, _, err := redactRawJSON(normalizeCallInput(input), "$.input", normalizeSensitiveFields(fields), nil)
	if err != nil {
		return json.RawMessage(`{"invalid":true}`)
	}
	return redacted
}

func redactedInputFields(input json.RawMessage, fields []string) []string {
	_, redactions, err := redactRawJSON(normalizeCallInput(input), "$.input", normalizeSensitiveFields(fields), nil)
	if err != nil {
		return nil
	}
	values := make([]string, 0, len(redactions))
	for _, redaction := range redactions {
		values = append(values, redaction.Path)
	}
	return values
}

func digestToolResult(result ToolResult) string {
	data, err := json.Marshal(result)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func resultRedactionPaths(redactions []Redaction) []string {
	paths := make([]string, 0, len(redactions))
	for _, redaction := range redactions {
		if redaction.Path != "" {
			paths = append(paths, redaction.Path)
		}
	}
	return paths
}

func appendUniqueReasons(existing []ReasonCode, incoming ...ReasonCode) []ReasonCode {
	for _, reason := range incoming {
		if reason != "" && !slices.Contains(existing, reason) {
			existing = append(existing, reason)
		}
	}
	return existing
}

// LogBackendFailure records code-owned phase names without backend error text,
// request arguments, resource paths, or credentials.
func LogBackendFailure(ctx context.Context, id ToolID, phase string, err error) {
	kind := "backend_failure"
	contention, hasContention := errors.AsType[*store.WriteContentionError](err)
	switch {
	case store.IsSQLiteBusy(err):
		kind = "sqlite_contention"
	case hasContention && contention != nil:
		kind = "sqlite_writer_admission"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		kind = "context_expired"
	}
	slog.WarnContext(ctx, "native tool backend operation failed", "tool_id", id,
		"phase", phase, "failure_kind", kind)
}

// ReviewInput removes sensitive fields without changing the arguments bound to execution.
func (r CallRequest) ReviewInput() (json.RawMessage, error) {
	if r.ToolID == ToolIDNativeAppAct {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(r.Input, &fields); err != nil {
			return nil, err
		}
		if raw, ok := fields["text"]; ok {
			var text string
			if err := json.Unmarshal(raw, &text); err != nil {
				return nil, err
			}
			delete(fields, "text")
			count, err := json.Marshal(utf8.RuneCountInString(text))
			if err != nil {
				return nil, err
			}
			fields["character_count"] = count
		}
		return json.Marshal(fields)
	}
	input, _, err := redactRawJSON(
		normalizeCallInput(r.Input),
		"$.input",
		normalizeSensitiveFields(r.SensitiveInputFields),
		nil,
	)
	return input, err
}
