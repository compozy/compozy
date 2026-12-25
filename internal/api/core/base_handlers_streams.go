package core

import "context"

// SetStreamDone updates the transport shutdown bridge used by streaming handlers.
func (h *BaseHandlers) SetStreamDone(done <-chan struct{}) {
	if h == nil {
		return
	}
	if done == nil {
		if h.Logger != nil {
			h.Logger.Warn(
				"api: stream shutdown bridge cleared; streaming handlers will rely on caller context " +
					"until a transport installs one",
			)
		}
		done = make(chan struct{})
	}
	h.settingsMu.Lock()
	h.streamDone = done
	h.settingsMu.Unlock()
	if h.windowManagerStreams != nil {
		h.windowManagerStreams.reset()
	}
	if h.eventStreams != nil {
		h.eventStreams.reset()
	}
	if h.terminalStreams != nil {
		h.terminalStreams.reset()
	}
	h.resetCommandEventDrains()
}

// ShutdownWindowManagerStreams stops upgrades and waits for every window-manager stream.
func (h *BaseHandlers) ShutdownWindowManagerStreams(ctx context.Context) error {
	if h == nil || h.windowManagerStreams == nil {
		return nil
	}
	return h.windowManagerStreams.shutdown(ctx)
}
