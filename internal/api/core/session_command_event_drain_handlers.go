package core

import "context"

// resetCommandEventDrains reopens the command event drain registry for a
// transport that starts again, so accepted commands drain their events instead
// of blocking on an unread delivery buffer.
func (h *BaseHandlers) resetCommandEventDrains() {
	if h == nil || h.commandEventDrains == nil {
		return
	}
	h.commandEventDrains.reset()
}

// ShutdownCommandEventDrains stops accepting command event drains and waits
// for the running ones, so no drain outlives the transport.
func (h *BaseHandlers) ShutdownCommandEventDrains(ctx context.Context) error {
	if h == nil || h.commandEventDrains == nil {
		return nil
	}
	return h.commandEventDrains.Shutdown(ctx)
}
