package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/gofrs/flock"
)

// Only the CLI that still waits for this process can request a final stop.
// A failed signal, a timeout, or CLI process death releases the lock.
func stopIntentPath(path string, target Info) string {
	return fmt.Sprintf("%s.stop-%d-%d", path, target.PID, target.StartedAt.UnixNano())
}

// StopReceiptPath isolates delayed CLI writes from later instances, including reused PIDs.
func StopReceiptPath(path string, target Info) string {
	return stopIntentPath(path, target) + ".stopped"
}

func HoldStopIntent(ctx context.Context, path string, target Info) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := stopIntentPath(path, target)
	lease := flock.New(name)
	held, err := lease.TryLock()
	if err != nil {
		return nil, fmt.Errorf("daemon: acquire stop intent: %w", err)
	}
	if !held {
		return nil, errors.New("daemon: stop already in progress")
	}
	// Keep the inode stable across retries. Only the next boot retires this instance.
	return func() error {
		if err := lease.Close(); err != nil {
			return fmt.Errorf("daemon: release stop intent %q: %w", name, err)
		}
		return nil
	}, nil
}

func hasStopIntent(ctx context.Context, path string, target Info) bool {
	name := stopIntentPath(path, target)
	if _, err := os.Stat(name); err != nil {
		return false
	}
	probe := flock.New(name)
	acquired, err := probe.TryRLock()
	if err != nil {
		slog.WarnContext(ctx, "daemon: inspect stop intent", "path", name, "error", err)
		return false
	}
	if acquired {
		if err := probe.Close(); err != nil {
			slog.WarnContext(ctx, "daemon: release stop intent probe", "path", name, "error", err)
		}
	}
	return !acquired
}
