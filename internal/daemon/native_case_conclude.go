package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeCaseConcludeInput struct {
	Kind       string   `json:"kind"`
	Note       string   `json:"note"`
	SignalKeys []string `json:"signal_keys"`
}

// caseConclude takes no case id: the active turn names the attempt, so a refusal names no case.
func (n *daemonNativeTools) caseConclude(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input nativeCaseConcludeInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	caller, err := n.subagentCaller(ctx, scope, req)
	if errors.Is(err, session.ErrSubagentParentNotActive) {
		return caseConcludeRefusal(cases.ErrOutcomeNotParticipant)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := cases.NewService(n.deps.CaseLedger()).ConcludeAttempt(ctx, cases.AgentStatement{
		SessionID:  caller.SessionID,
		TurnID:     caller.TurnID,
		Kind:       input.Kind,
		Note:       input.Note,
		SignalKeys: input.SignalKeys,
		RequestKey: caller.ToolCallID,
	})
	if err != nil {
		return caseConcludeRefusal(err)
	}
	return structuredResult(result, "Case statement recorded.")
}

// caseConcludeRefusal answers a typed refusal and passes any other failure through.
func caseConcludeRefusal(err error) (toolspkg.ToolResult, error) {
	refusals := []struct {
		cause   error
		message string
	}{
		{cases.ErrOutcomeOperatorOnly, "Only the operator can state this result."},
		{cases.ErrOutcomeNotParticipant, "This turn works on no case."},
		{cases.ErrOutcomeInvalid, "The statement is not valid."},
		{cases.ErrOutcomeTargetRequired, "This task has several signals. Name the ones this result covers."},
		{cases.ErrOutcomeKeyConflict, "This call was already used with other content."},
	}
	for _, refusal := range refusals {
		if !errors.Is(err, refusal.cause) {
			continue
		}
		payload := map[string]any{watchEventsPayloadErrorKey: refusal.message, daemonCodeKey: refusal.cause.Error()}
		if target, ok := errors.AsType[*cases.OutcomeTargetError](err); ok {
			payload["signal_keys"] = target.SignalKeys
		}
		if invalid, ok := errors.AsType[*cases.OutcomeInvalidError](err); ok {
			payload["field"] = invalid.Field
		}
		return structuredResult(payload, refusal.message)
	}
	return toolspkg.ToolResult{}, err
}
