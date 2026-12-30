package hooks

import "context"

// DispatchSessionMessagePersisted runs the session.message_persisted hook dispatch.
func (h *Hooks) DispatchSessionMessagePersisted(
	ctx context.Context,
	payload SessionMessagePersistedPayload,
) (SessionMessagePersistedPayload, error) {
	return h.executeDispatch(
		ctx,
		HookSessionMessagePersisted,
		payload,
		dispatchConfig[SessionMessagePersistedPayload, AuthoredContextObservationPatch]{
			match: matchSessionMessagePersisted,
			apply: applyNoop[SessionMessagePersistedPayload, AuthoredContextObservationPatch],
		},
	)
}

// DispatchTurnStart runs the turn.start hook pipeline.
func (h *Hooks) DispatchTurnStart(ctx context.Context, payload TurnStartPayload) (TurnStartPayload, error) {
	return h.executeDispatch(
		ctx,
		HookTurnStart,
		payload,
		dispatchConfig[TurnStartPayload, TurnStartPatch]{
			match:  matchTurn,
			apply:  applyNoop[TurnStartPayload, TurnStartPatch],
			denied: turnPatchDenied,
		},
	)
}

// DispatchTurnEnd runs the turn.end hook pipeline.
func (h *Hooks) DispatchTurnEnd(ctx context.Context, payload TurnEndPayload) (TurnEndPayload, error) {
	return h.executeDispatch(
		ctx,
		HookTurnEnd,
		payload,
		dispatchConfig[TurnEndPayload, TurnEndPatch]{
			match:  matchTurn,
			apply:  applyNoop[TurnEndPayload, TurnEndPatch],
			denied: turnPatchDenied,
		},
	)
}

// DispatchMessageStart runs the message.start hook pipeline.
func (h *Hooks) DispatchMessageStart(ctx context.Context, payload MessageStartPayload) (MessageStartPayload, error) {
	return h.executeDispatch(
		ctx,
		HookMessageStart,
		payload,
		dispatchConfig[MessageStartPayload, MessageStartPatch]{
			match:  matchMessage,
			apply:  applyMessagePatch,
			denied: messagePatchDenied,
		},
	)
}

// DispatchMessageDelta runs the message.delta hook dispatch.
func (h *Hooks) DispatchMessageDelta(ctx context.Context, payload MessageDeltaPayload) (MessageDeltaPayload, error) {
	return h.executeDispatch(
		ctx,
		HookMessageDelta,
		payload,
		dispatchConfig[MessageDeltaPayload, MessageDeltaPatch]{
			match:  matchMessage,
			apply:  applyMessagePatch,
			denied: messagePatchDenied,
		},
	)
}

// DispatchMessageEnd runs the message.end hook pipeline.
func (h *Hooks) DispatchMessageEnd(ctx context.Context, payload MessageEndPayload) (MessageEndPayload, error) {
	return h.executeDispatch(
		ctx,
		HookMessageEnd,
		payload,
		dispatchConfig[MessageEndPayload, MessageEndPatch]{
			match:  matchMessage,
			apply:  applyMessagePatch,
			denied: messagePatchDenied,
		},
	)
}

func (h *Hooks) DispatchTurnDeliveryChecked(
	ctx context.Context,
	payload TurnDeliveryCheckedPayload,
) (TurnDeliveryCheckedPayload, error) {
	return h.executeDispatch(
		ctx,
		HookTurnDeliveryChecked,
		payload,
		dispatchConfig[TurnDeliveryCheckedPayload, AuthoredContextObservationPatch]{
			match: func(m HookMatcher, p TurnDeliveryCheckedPayload) bool { return matchTurn(m, p.TurnPayload) },
			apply: applyNoop[TurnDeliveryCheckedPayload, AuthoredContextObservationPatch],
		},
	)
}
