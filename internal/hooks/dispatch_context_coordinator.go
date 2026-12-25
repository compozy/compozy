package hooks

import "context"

// DispatchContextPreCompact runs the context.pre_compact hook pipeline.
func (h *Hooks) DispatchContextPreCompact(
	ctx context.Context,
	payload ContextPreCompactPayload,
) (ContextPreCompactPayload, error) {
	return h.executeDispatch(
		ctx,
		HookContextPreCompact,
		payload,
		dispatchConfig[ContextPreCompactPayload, ContextPreCompactPatch]{
			match: matchContextCompact,
			apply: applyNoop[ContextCompactionPayload, ContextCompactionPatch],
		},
	)
}

// DispatchContextPostCompact runs the context.post_compact hook pipeline.
func (h *Hooks) DispatchContextPostCompact(
	ctx context.Context,
	payload ContextPostCompactPayload,
) (ContextPostCompactPayload, error) {
	return h.executeDispatch(
		ctx,
		HookContextPostCompact,
		payload,
		dispatchConfig[ContextPostCompactPayload, ContextPostCompactPatch]{
			match: matchContextCompact,
			apply: applyNoop[ContextCompactionPayload, ContextCompactionPatch],
		},
	)
}
