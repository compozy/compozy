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
	for _, cause := range []error{
		cases.ErrOutcomeOperatorOnly,
		cases.ErrOutcomeNotParticipant,
		cases.ErrOutcomeOriginDenied,
		cases.ErrOutcomeInvalid,
		cases.ErrOutcomeTargetRequired,
		cases.ErrOutcomeKeyConflict,
	} {
		if !errors.Is(err, cause) {
			continue
		}
		message := cases.ErrorText(cause.Error())
		payload := map[string]any{watchEventsPayloadErrorKey: message, daemonCodeKey: cause.Error()}
		if target, ok := errors.AsType[*cases.OutcomeTargetError](err); ok {
			payload["signal_keys"] = target.SignalKeys
		}
		if invalid, ok := errors.AsType[*cases.OutcomeInvalidError](err); ok {
			payload["field"] = invalid.Field
		}
		return structuredResult(payload, message)
	}
	return toolspkg.ToolResult{}, err
}
