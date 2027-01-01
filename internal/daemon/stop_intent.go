package daemon

import (
	"errors"
	"fmt"
	"os"

	"github.com/gofrs/flock"
)

// Only the CLI that still waits for this process can request a final stop.
// A failed signal, a timeout, or CLI process death releases the lock.
func stopIntentPath(path string, target Info) string {
	return fmt.Sprintf("%s.stop-%d-%d", path, target.PID, target.StartedAt.UnixNano())
}

func HoldStopIntent(path string, target Info) (func(), error) {
	name := stopIntentPath(path, target)
	lease := flock.New(name)
	held, err := lease.TryLock()
	if err != nil {
		return nil, fmt.Errorf("daemon: acquire stop intent: %w", err)
	}
	if !held {
		return nil, errors.New("daemon: stop already in progress")
	}
	return func() {
		_ = lease.Close()
		_ = os.Remove(name)
	}, nil
}

func hasStopIntent(path string, target Info) bool {
	name := stopIntentPath(path, target)
	if _, err := os.Stat(name); err != nil {
		return false
	}
	probe := flock.New(name)
	acquired, err := probe.TryLock()
	if acquired {
		_ = probe.Close()
	}
	return err == nil && !acquired
}
