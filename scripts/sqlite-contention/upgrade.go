//go:build !sqlite_contention_baseline

package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/gofrs/flock"
)

// Only the first open of the isolated head copy owns the daemon upgrade.
// Ordinary inspection, reopen and measured load must still reject pending upgrades.
func upgradeFixture(ctx context.Context, opts options) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := os.Stat(sessionPath(opts, 0)); err != nil {
		return fmt.Errorf("expected a copied contention fixture: %w", err)
	}
	paths, err := config.ResolveHomePathsFrom(opts.root)
	if err != nil {
		return fmt.Errorf("resolve fixture home paths: %w", err)
	}
	lock := flock.New(paths.DaemonLock)
	locked, err := lock.TryLock()
	if err != nil {
		return fmt.Errorf("acquire fixture lock: %w", err)
	}
	if !locked {
		return errors.New("another process owns the fixture lock")
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	return measure(ctx, opts,
		globaldb.WithOperatorHomeDir(opts.root),
		globaldb.WithDaemonUpgradeAuthority(paths),
		globaldb.WithSessionEventMetadataOpener(sessiondb.NewEventMetadataOpener(paths.SessionsDir)),
	)
}
