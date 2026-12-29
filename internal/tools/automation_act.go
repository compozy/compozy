package tools

import (
	"context"
	"encoding/json"
)

// ActCallRecorder receives the input after hooks. Only the rule matches enter the history.
type ActCallRecorder func(context.Context, Scope, Descriptor, json.RawMessage, string, string, string) error

func WithActCallRecorder(record ActCallRecorder) RegistryOption {
	return func(r *RuntimeRegistry) { r.actCallRecorder = record }
}

func (r *RuntimeRegistry) recordActCall(ctx context.Context, scope Scope, audit *checkInDispatch, callErr error) error {
	if r.actCallRecorder == nil || scope.HumanOperator() || scope.SessionID == "" || audit.policy != nil {
		return nil
	}
	if audit.approvalID != "" {
		return r.actCallRecorder(ctx, scope, audit.descriptor, audit.input, "awaiting_approval", "", audit.approvalID)
	}
	outcome, reason := audit.callOutcome(callErr, audit.denyReason)
	if callErr != nil && reason == "" {
		if code, ok := ReasonOf(callErr); ok {
			reason = string(code)
		}
	}
	return r.actCallRecorder(ctx, scope, audit.descriptor, audit.input, outcome, reason, audit.approvalLabel)
}
