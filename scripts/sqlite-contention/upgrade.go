//go:build !sqlite_contention_baseline

package main

import (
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
func upgradeFixture(opts options) (err error) {
	if _, err := os.Stat(sessionPath(opts, 0)); err != nil {
		return fmt.Errorf("expected a copied contention fixture: %w", err)
	}
	paths, err := config.ResolveHomePathsFrom(opts.root)
	if err != nil {
		return err
	}
	lock := flock.New(paths.DaemonLock)
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("another process owns the fixture lock")
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	return measure(opts,
		globaldb.WithOperatorHomeDir(opts.root),
		globaldb.WithDaemonUpgradeAuthority(paths),
		globaldb.WithSessionEventMetadataOpener(sessiondb.NewEventMetadataOpener(paths.SessionsDir)),
	)
}
