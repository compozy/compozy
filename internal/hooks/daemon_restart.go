package hooks

import "context"

// DaemonRestartSettledPayload counts work from this restart across all profiles.
type DaemonRestartSettledPayload struct {
	PayloadBase
	RestartID string              `json:"restart_id"`
	Kind      string              `json:"kind"`
	Counts    DaemonRestartCounts `json:"counts"`
}

type DaemonRestartCounts struct {
	Continued  int64 `json:"continued"`
	Relaunched int64 `json:"relaunched"`
	Reopened   int64 `json:"reopened"`
	Ended      int64 `json:"ended"`
	NeedsYou   int64 `json:"needs_you"`
	Pending    int64 `json:"pending"`
}

type DaemonRestartObservationPatch struct{}

// Only unscoped declarations can observe counts across profiles.
func (DaemonRestartSettledPayload) HookProfileID() string { return "" }

func (h *Hooks) DispatchDaemonRestartSettled(ctx context.Context, payload DaemonRestartSettledPayload) error {
	payload.Event = HookDaemonRestartSettled
	_, err := h.executeDispatch(
		ctx,
		payload.Event,
		payload,
		dispatchConfig[DaemonRestartSettledPayload, DaemonRestartObservationPatch]{
			match: func(m HookMatcher, _ DaemonRestartSettledPayload) bool { return m.WorkspaceID == "" },
			apply: applyNoop[DaemonRestartSettledPayload, DaemonRestartObservationPatch],
		},
	)
	return err
}
