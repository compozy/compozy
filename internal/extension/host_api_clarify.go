package extensionpkg

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const hostAPIClarifyAskPath = "clarify/ask"

// WithHostAPIClarify injects the shared clarification broker.
func WithHostAPIClarify(broker toolspkg.ClarifyBroker) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.clarifyBroker = broker
	}
}

func registerHostAPIClarifyMethodHandler(
	handler *HostAPIHandler,
	handlers map[string]hostAPIMethodFunc,
) {
	handlers[hostAPIClarifyAskPath] = handler.handleClarifyAsk
}

func (h *HostAPIHandler) handleClarifyAsk(
	ctx context.Context,
	raw json.RawMessage,
) (any, error) {
	if h.clarifyBroker == nil {
		return nil, unavailableRPCError(errors.New("extension: clarification broker is not configured"))
	}
	if h.sessions == nil {
		return nil, unavailableRPCError(errors.New("extension: session manager is not configured"))
	}

	var params extensioncontract.ClarifyAskParams
	if err := decodeStrictClarifyParams(raw, &params); err != nil {
		return nil, err
	}
	invocation, ok := h.activeToolInvocation(ctx, params.InvocationID)
	sessionID := cmp.Or(invocation.sessionID, invocation.subjectSessionID)
	if !ok || sessionID == "" {
		return nil, notFoundRPCError(
			"tool invocation",
			params.InvocationID,
			errors.New("extension: active tool invocation not found"),
		)
	}
	info, err := h.sessions.Status(ctx, sessionID)
	if err != nil {
		if errors.Is(err, session.ErrSessionNotFound) {
			return nil, notFoundRPCError("session", sessionID, err)
		}
		return nil, unavailableRPCError(err)
	}
	if info == nil || info.State != session.StateActive {
		return nil, unavailableRPCError(fmt.Errorf(
			"extension: session %q is not active",
			sessionID,
		))
	}
	question, err := (toolspkg.ClarifyQuestion{
		Description:        params.Description,
		Recommended:        params.Recommended,
		ChoiceDescriptions: params.ChoiceDescriptions,
		Questions:          params.Questions,
		ChoicesOnly:        params.ChoicesOnly,
		Question:           params.Question,
		Choices:            params.Choices,
		Multiple:           params.Multiple,
	}).Normalize()
	if err != nil {
		return nil, invalidParamsRPCError(err)
	}
	askCtx, cancelAsk := context.WithCancel(ctx)
	stopCallCancellation := context.AfterFunc(invocation.callContext, cancelAsk)
	defer func() {
		stopCallCancellation()
		cancelAsk()
	}()
	answer, err := h.clarifyBroker.Ask(askCtx, toolspkg.Scope{
		WorkspaceID: strings.TrimSpace(info.WorkspaceID),
		SessionID:   strings.TrimSpace(info.ID),
		AgentName:   strings.TrimSpace(info.AgentName),
	}, question)
	if err != nil {
		return nil, clarifyHostAPIRPCError(err)
	}
	return answer, nil
}

func decodeStrictClarifyParams(raw json.RawMessage, target *extensioncontract.ClarifyAskParams) error {
	if target == nil {
		return invalidParamsRPCError(errors.New("clarification params target is required"))
	}
	payload := bytes.TrimSpace(raw)
	if len(payload) == 0 || bytes.Equal(payload, []byte("null")) {
		payload = json.RawMessage(`{}`)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return invalidParamsRPCError(fmt.Errorf("decode params: %w", err))
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		return invalidParamsRPCError(fmt.Errorf("decode params: %w", err))
	}
	if strings.TrimSpace(target.InvocationID) == "" {
		return invalidParamsRPCError(errors.New("invocation_id is required"))
	}
	return nil
}

func clarifyHostAPIRPCError(err error) error {
	switch {
	case errors.Is(err, toolspkg.ErrClarifyInvalid):
		return invalidParamsRPCError(err)
	case errors.Is(err, toolspkg.ErrClarifyPending):
		return hostAPIStatusRPCError(409, "Conflict", map[string]string{extensionStateError: err.Error()})
	case errors.Is(err, toolspkg.ErrClarifyNotFound):
		return notFoundRPCError("clarification", "", err)
	case errors.Is(err, toolspkg.ErrClarifyCanceled), errors.Is(err, toolspkg.ErrClarifyClosed):
		return unavailableRPCError(err)
	default:
		return unavailableRPCError(err)
	}
}
