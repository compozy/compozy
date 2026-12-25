package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/sessionprocess"
)

// A person waits for the answer of this scan. A refusal costs that person the file restore, so the
// scan has more time under load than the best-effort reads of the process list.
const checkpointProcessScanTimeout = 10 * time.Second

// The process service starts after the session manager.
func checkpointLiveProcesses(state *bootState) func(context.Context) (sessionprocess.Snapshot, error) {
	return func(ctx context.Context) (sessionprocess.Snapshot, error) {
		service := state.sessionProcesses
		if service == nil {
			return sessionprocess.Snapshot{}, errors.New("daemon: session process inventory is unavailable")
		}
		ctx, cancel := context.WithTimeout(ctx, checkpointProcessScanTimeout)
		defer cancel()
		return service.CheckoutSnapshot(ctx)
	}
}
