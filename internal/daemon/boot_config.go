package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	compozylogger "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/version"
)

func (d *Daemon) bootConfig(state *bootState, cleanup *bootCleanup) (err error) {
	cfg, err := d.loadConfig()
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("daemon: validate config: %w", err)
	}
	redact.SnapshotEnabled(cfg.Redact.Enabled)
	if err := compozyconfig.EnsureHomeLayout(d.homePaths); err != nil {
		return fmt.Errorf("daemon: ensure home layout: %w", err)
	}
	if _, _, err := compozyconfig.EnsureBootstrapAgent(d.homePaths); err != nil {
		return fmt.Errorf("daemon: ensure bootstrap agent: %w", err)
	}
	logger := d.logger
	closeLogger := d.closeLogger
	// A previous boot closed the owned writer. Give this boot its own level and close function.
	if logger == nil || d.loggerOwned {
		state.logLevel = new(slog.LevelVar)
		logger, closeLogger, err = compozylogger.New(
			compozylogger.WithLevelVar(state.logLevel),
			compozylogger.WithLevel(cfg.Log.Level),
			compozylogger.WithFile(d.homePaths.LogFile),
			compozylogger.WithFileRotation(compozylogger.FileRotationConfig{
				MaxSizeMB:       cfg.Log.MaxSizeMB,
				MaxBackups:      cfg.Log.MaxBackups,
				MaxAgeDays:      cfg.Log.MaxAgeDays,
				CompressBackups: cfg.Log.CompressBackups,
			}),
			compozylogger.WithMirrorToStderr(compozylogger.MirrorToStderrEnabled(os.Getenv)),
		)
		if err != nil {
			return fmt.Errorf("daemon: create logger: %w", err)
		}
		if d.processLogger {
			// It stays the default after close: the rotating file opens again on a write, so the last
			// lines of a shutdown are not lost. The second call covers net/http server errors.
			slog.SetDefault(logger)
			slog.SetLogLoggerLevel(slog.LevelWarn)
		}
	} else {
		logger = compozylogger.WithRedaction(logger)
	}
	if closeLogger == nil {
		closeLogger = func() error { return nil }
	}

	compozyconfig.RouteWorktreeCloneWarnings(logger)
	compozyconfig.RouteRetiredProviderWarnings(logger)
	cfg.WarnRetiredProviderReferences()

	state.cfg = cfg
	d.localComputers.Store(new(cfg.Computers))
	state.logger = logger
	state.closeLogger = closeLogger
	cleanup.add(func(context.Context) error {
		return closeLogger()
	})
	return nil
}

// logDaemonStart identifies the build and the log settings of the daemon that owns the home.
func (d *Daemon) logDaemonStart(ctx context.Context, state *bootState) {
	build := version.Current()
	state.logger.InfoContext(ctx, "daemon: starting",
		"version", build.Version,
		"commit", build.Commit,
		"pid", d.pid(),
		"go_version", runtime.Version(),
		"log_level", state.cfg.Log.Level,
		"max_size_mb", state.cfg.Log.MaxSizeMB,
		"max_backups", state.cfg.Log.MaxBackups,
		"max_age_days", state.cfg.Log.MaxAgeDays,
	)
	if previousPID := state.lock.StalePID(); previousPID != 0 {
		state.logger.WarnContext(ctx, "daemon: the previous daemon did not stop cleanly", "previous_pid", previousPID)
	}
}

func loadConfigFromHome(
	homePaths compozyconfig.HomePaths,
	getenv func(string) string,
) (compozyconfig.Config, error) {
	cfg := compozyconfig.DefaultWithHome(homePaths)
	compozyconfig.ApplyOTelEnvironment(&cfg, getenv)
	if err := compozyconfig.ApplyConfigOverlayFile(homePaths.ConfigFile, &cfg); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("daemon: load global config: %w", err)
	}
	if err := compozyconfig.ApplyConfigMCPSidecarFile(
		filepath.Join(homePaths.HomeDir, compozyconfig.MCPJSONName),
		&cfg,
	); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("daemon: load global MCP JSON: %w", err)
	}
	compozyconfig.ApplyMarketplaceCatalogEnvironment(&cfg, getenv)

	socketPath, err := compozyconfig.ResolvePath(cfg.Daemon.Socket)
	if err != nil {
		return compozyconfig.Config{}, fmt.Errorf("daemon: normalize daemon socket path: %w", err)
	}
	if strings.TrimSpace(socketPath) != "" {
		cfg.Daemon.Socket = socketPath
	}

	if err := cfg.Validate(); err != nil {
		return compozyconfig.Config{}, fmt.Errorf("daemon: validate config: %w", err)
	}

	return cfg, nil
}
