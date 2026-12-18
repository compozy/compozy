package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/sessionprocess"
)

// The process service starts after the session manager.
func checkpointLiveProcesses(state *bootState) func(context.Context) (sessionprocess.Snapshot, error) {
	return func(ctx context.Context) (sessionprocess.Snapshot, error) {
		service := state.sessionProcesses
		if service == nil {
			return sessionprocess.Snapshot{}, errors.New("daemon: session process inventory is unavailable")
		}
		ctx, cancel := context.WithTimeout(ctx, sessionprocess.CaptureTimeout)
		defer cancel()
		return service.CheckoutSnapshot(ctx)
	}
}
