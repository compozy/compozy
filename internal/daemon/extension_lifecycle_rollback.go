package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// extensionLifecycleRollbackTimeout bounds the steps of a rollback that restore stored state or a development link.
	// A development link can stop the failed process and start the previous one, and each start can use 15 seconds.
	// The reload of an installed extension has its own limit for each instance.
	extensionLifecycleRollbackTimeout = time.Minute
	extensionConsumerSyncTimeout      = 2 * time.Minute
)

// Compensation restores only the selected package while unrelated runtime failures remain diagnosable.
func (s *daemonExtensionService) rollbackGlobalExtensionLifecycle(
	ctx context.Context,
	name string,
	previous bool,
	cause error,
) error {
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), extensionLifecycleRollbackTimeout)
	defer cancel()
	profileID := extensionDefaultProfileLens().ID
	rollbackErr := errors.Join(
		s.registry.SetEnabledForProfile(name, profileID, previous),
		s.reloadExtensionProfile(rollbackCtx, name, profileID, previous),
	)
	if rollbackErr != nil {
		rollbackErr = fmt.Errorf("daemon: rollback extension lifecycle %q: %w", name, rollbackErr)
	}
	return errors.Join(cause, rollbackErr)
}
