package tools

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
)

type checkInDispatch struct {
	approvalID    string
	approvalLabel string
	recorder      CheckInRecorder
	policy        *CheckInPolicy
	decision      *CheckInDecision
	descriptor    Descriptor
	input         json.RawMessage
	semanticError bool
	invoked       bool
	attempted     bool
	denyReason    string
	started       time.Time
}

// checkInInputDigest identifies repeated calls. The tool decides if it accepts input that has no canonical form,
// such as a repeated key, so the audit compares its exact bytes.
func checkInInputDigest(input json.RawMessage) string {
	if digest, err := HeldInputDigest(input); err == nil {
		return digest
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(input))
}

func (a *checkInDispatch) begin(ctx context.Context, reason string) error {
	if a == nil || a.policy == nil || a.decision != nil || a.attempted {
		return nil
	}
	a.attempted = true
	if a.policy.Unbound {
		return NewToolError(
			ErrorCodeDenied,
			a.descriptor.ID,
			string(ReasonPolicyDenied),
			ErrToolDenied,
			ReasonPolicyDenied,
		)
	}
	if a.recorder == nil {
		return NewToolError(
			ErrorCodeDenied,
			a.descriptor.ID,
			string(ReasonCheckInAuditUnavailable),
			ErrToolDenied,
			ReasonCheckInAuditUnavailable,
		)
	}
	// The invocation path supplies the hook's final input. Denied calls can contain invalid JSON.
	var digest string
	if reason == "" {
		digest = checkInInputDigest(normalizeCallInput(a.input))
	}
	preview := diagnostics.RedactAndBound(string(a.input), 512)
	decision, err := a.recorder.Begin(
		ctx,
		CheckInAttempt{
			OccurrenceID:   a.policy.OccurrenceID,
			ToolID:         a.descriptor.ID,
			Backend:        a.descriptor.Backend.Kind,
			MCPServer:      a.descriptor.Backend.MCPServer,
			Access:         AccessOf(a.descriptor),
			DenyReason:     reason,
			InputDigest:    digest,
			ArgsPreview:    preview,
			MatchedReadIDs: MatchRequiredReads(a.descriptor, a.input, a.policy.RequiredReads),
		},
		*a.policy,
	)
	if err != nil {
		return NewToolError(
			ErrorCodeDenied,
			a.descriptor.ID,
			string(ReasonCheckInAuditUnavailable),
			err,
			ReasonCheckInAuditUnavailable,
		)
	}
	a.decision = &decision
	if !decision.Allowed {
		return NewToolError(
			ErrorCodeDenied,
			a.descriptor.ID,
			decision.Reason,
			ErrToolDenied,
			ReasonCode(decision.Reason),
		)
	}
	return nil
}
func (a *checkInDispatch) finish(ctx context.Context, callErr error) error {
	// An unbound session has no occurrence to own a ledger row.
	if a == nil || a.policy == nil || a.policy.Unbound {
		return nil
	}
	reason := a.denyReason
	if callErr != nil && reason == "" {
		reason = string(ReasonCheckInPolicyUnavailable)
		if r, ok := ReasonOf(callErr); ok {
			reason = string(r)
		}
	}
	if a.decision == nil && !a.attempted {
		if err := a.begin(ctx, reason); err != nil && a.decision == nil {
			return err
		}
	}
	if a.decision == nil {
		return nil
	}
	outcome, reason := a.callOutcome(callErr, reason)
	decision := "denied"
	if a.decision.Allowed {
		decision = "allowed"
	}
	slog.InfoContext(
		ctx,
		"heartbeat.check_in.tool_call",
		"occurrence_id",
		a.policy.OccurrenceID,
		"instance_id",
		a.policy.InstanceID,
		"tool_id",
		a.descriptor.ID,
		"access",
		AccessOf(a.descriptor),
		"decision",
		decision,
		"outcome",
		outcome,
		"deny_reason",
		reason,
	)
	return a.recorder.Finish(ctx, a.policy.OccurrenceID, a.decision.Seq, outcome, reason, time.Since(a.started))
}

func (a *checkInDispatch) callOutcome(callErr error, reason string) (string, string) {
	outcome := "denied"
	if a.invoked {
		outcome = "ok"
		if callErr != nil || a.semanticError {
			outcome = "error"
			reason = string(ErrorCodeBackendFailed)
			if e, ok := errors.AsType[*ToolError](callErr); ok {
				reason = string(e.Code)
			}
			if errors.Is(callErr, context.Canceled) || errors.Is(callErr, context.DeadlineExceeded) ||
				errors.Is(callErr, ErrToolCanceled) ||
				errors.Is(callErr, ErrToolTimedOut) {
				outcome = "cancelled" //nolint:misspell // persisted enum
			}
		}
	}
	return outcome, reason
}

func WithCheckInRecorder(recorder CheckInRecorder) RegistryOption {
	return func(r *RuntimeRegistry) { r.checkInRecorder = recorder }
}

// MatchRequiredReads checks the final input before the audit discards its raw values.
func MatchRequiredReads(d Descriptor, input json.RawMessage, rules []RequiredReadSpec) []string {
	if AccessOf(d) != AccessRead || len(rules) == 0 {
		return nil
	}
	var fields map[string]jsontext.Value
	if len(input) > 0 && jsonv2.Unmarshal(input, &fields) != nil {
		return nil
	}
	var ids []string
	for _, rule := range rules {
		if !rule.MatchesTool(string(d.ID)) {
			continue
		}
		matches := true
		for key, expected := range rule.ExpectedArgs {
			raw := fields[key]
			var actual string
			switch raw.Kind() {
			case '"':
				if jsonv2.Unmarshal(raw, &actual) != nil {
					matches = false
				}
			case '0', 't', 'f':
				actual = string(raw)
			default:
				matches = false
			}
			if !matches || actual != expected {
				matches = false
				break
			}
		}
		if matches {
			ids = append(ids, rule.ID)
		}
	}
	return ids
}
