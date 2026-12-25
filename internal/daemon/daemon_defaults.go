package daemon

import (
	"context"

	"os"
	"runtime"

	"github.com/compozy/compozy/internal/api/httpapi"
	"github.com/compozy/compozy/internal/api/udsapi"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/procutil"
)

func (d *Daemon) applyServerFactoryDefaults() {
	if d.httpFactory == nil {
		d.httpFactory = func(_ context.Context, deps RuntimeDeps) (Server, error) {
			return httpapi.New(httpServerOptions(&deps)...)
		}
	}
	if d.udsFactory == nil {
		d.udsFactory = func(_ context.Context, deps RuntimeDeps) (Server, error) {
			return udsapi.New(udsServerOptions(&deps)...)
		}
	}
}

func (d *Daemon) applySystemDefaults() {
	if d.signalProcess == nil {
		d.signalProcess = procutil.Signal
		if runtime.GOOS == daemonWindowsGOOS {
			d.signalProcess = d.signalWindowsRestart
		}
	}
	if d.processAlive == nil {
		d.processAlive = procutil.Alive
	}
	if d.executable == nil {
		// Renaming an executing binary changes os.Executable on Linux; restart must use the install path.
		binary, err := os.Executable()
		d.executable = func() (string, error) { return binary, err }
		if err == nil {
			d.runtimeInstall = newRuntimeInstall(binary, os.Args[0], currentExecutableFile(binary))
		}
	}
	if d.exitProcess == nil {
		d.exitProcess = os.Exit
	}
	if d.startDetached == nil {
		d.startDetached = defaultDetachedStart
	}
	if d.preflightReplacement == nil {
		d.preflightReplacement = defaultRestartPreflight
	}
	if d.getenv == nil {
		d.getenv = os.Getenv
	}
	if d.closeLogger == nil {
		d.closeLogger = func() error { return nil }
	}
	if d.loadConfig == nil {
		d.loadConfig = func() (compozyconfig.Config, error) {
			return loadConfigFromHome(d.homePaths, d.getenv)
		}
	}
}

func (d *Daemon) startObserverRetention(ctx context.Context) error {
	d.mu.Lock()
	observer := d.observer
	d.mu.Unlock()

	starter, ok := observer.(observerRetentionStarter)
	if !ok {
		return nil
	}
	return starter.StartRetention(ctx)
}

// startOverviewCounts runs after the boot, so the read of the event ledger does not delay the start.
func (d *Daemon) startOverviewCounts(ctx context.Context) {
	d.mu.Lock()
	observer := d.observer
	d.mu.Unlock()

	if counter, ok := observer.(observerOverviewCounter); ok {
		counter.StartOverviewCounts(ctx)
	}
}
