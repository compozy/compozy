package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/workspacedb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminaljournal "github.com/compozy/compozy/internal/terminal/journal"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (d *Daemon) bootTerminal(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil {
		return errors.New("daemon: terminal state is required")
	}
	if state.workspaceResolver == nil {
		return errors.New("daemon: terminal workspace resolver is required")
	}
	databasePool, err := newTerminalDatabasePool(d.homePaths.HomeDir, state)
	if err != nil {
		return err
	}
	cleanup.add(databasePool.Close)
	journal, err := terminaljournal.New(ctx, terminaljournal.Options{
		Databases: databasePool, HomeDir: d.homePaths.HomeDir, Logger: state.logger, Now: d.now,
	})
	if err != nil {
		return fmt.Errorf("daemon: create terminal journal: %w", err)
	}
	options := terminalManagerOptions(d, state, journal)
	if records, ok := state.registry.(terminalpkg.RecordStore); ok {
		options = append(options, terminalpkg.WithRecordStore(records))
	}
	manager, err := terminalpkg.NewManager(options...)
	if err != nil {
		return fmt.Errorf("daemon: create terminal manager: %w", err)
	}
	if err := manager.RecoverRecordsAt(ctx, state.restartInterruptedAt); err != nil {
		return fmt.Errorf("daemon: recover terminal records: %w", err)
	}
	if err := manager.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start terminal manager: %w", err)
	}
	cleanup.add(manager.Shutdown)
	state.terminals = manager
	if d.observeTerminal != nil {
		d.observeTerminal(manager)
	}
	if state.notifier != nil {
		state.notifier.setTerminalRuntime(manager)
	}
	if err := d.startTerminalRetention(ctx, state, cleanup, databasePool, journal); err != nil {
		return err
	}
	return d.bootBrowser(ctx, state, cleanup, databasePool)
}

func newTerminalDatabasePool(homeDir string, state *bootState) (*workspacedb.Pool, error) {
	databasePool, err := workspacedb.NewPool(homeDir, func(
		resolveCtx context.Context,
		workspaceID string,
	) (workspacedb.ResolvedRoot, error) {
		resolved, resolveErr := state.workspaceResolver.Resolve(resolveCtx, workspaceID)
		if workspacepkg.IsRootUnavailable(resolveErr) {
			return unavailableDatabaseRoot(resolveCtx, state, workspaceID, resolveErr)
		}
		if resolveErr != nil {
			return workspacedb.ResolvedRoot{}, resolveErr
		}
		registrationID := strings.TrimSpace(resolved.ID)
		if registrationID != strings.TrimSpace(workspaceID) {
			return workspacedb.ResolvedRoot{}, fmt.Errorf(
				"daemon: resolved workspace registration %q does not match %q",
				registrationID,
				workspaceID,
			)
		}
		identityID := strings.TrimSpace(resolved.WorkspaceID)
		if identityID == "" {
			return workspacedb.ResolvedRoot{}, errors.New("daemon: resolved workspace identity is required")
		}
		return workspacedb.ResolvedRoot{RootDir: resolved.RootDir, WorkspaceID: identityID}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("daemon: create workspace database pool: %w", err)
	}
	return databasePool, nil
}

// unavailableDatabaseRoot reads the registration of a project whose folder is missing or unreadable, so the
// browser tabs and the journals in the CompozyOS home stay available.
func unavailableDatabaseRoot(
	ctx context.Context,
	state *bootState,
	workspaceID string,
	cause error,
) (workspacedb.ResolvedRoot, error) {
	registration, err := state.workspaceResolver.Get(ctx, workspaceID)
	if err != nil {
		return workspacedb.ResolvedRoot{}, errors.Join(cause, err)
	}
	if registration.ID != workspaceID {
		return workspacedb.ResolvedRoot{}, cause
	}
	return workspacedb.ResolvedRoot{RootDir: registration.RootDir, RootUnavailable: true}, nil
}

func terminalManagerOptions(
	d *Daemon,
	state *bootState,
	journal *terminaljournal.Service,
) []terminalpkg.Option {
	options := []terminalpkg.Option{
		terminalpkg.WithRelaunchPolicy(terminalRestartPolicy(state)),
		terminalpkg.WithProcessRegistry(state.processRegistry),
		terminalpkg.WithSessionWriteGuard(func(ctx context.Context, id string) (context.Context, func(), error) {
			return session.GuardMoveWriter(ctx, state.sessions, id)
		}),
		terminalpkg.WithLogger(state.logger),
		terminalpkg.WithAgentNiceness(state.cfg.Daemon.Load.AgentNiceness),
		terminalpkg.WithClock(d.now),
		terminalpkg.WithJournal(journal),
		terminalpkg.WithEnvironmentProvider(terminalEnvironmentProvider(state)),
	}
	if monitor := state.runtimeWorkers.hostLoad; monitor != nil {
		load := monitor.Snapshot()
		if load.Enabled && load.Supported {
			options = append(options, terminalpkg.WithAgentCommandPacing(
				max(1, load.LogicalCPUs/4), load.MaxWait, func() bool { return monitor.Snapshot().Pressured },
			))
		}
	}
	if state.terminalPermissions == nil {
		state.terminalPermissions = newTerminalPermissionBridge()
	}
	options = append(
		options,
		terminalpkg.WithExecAuthorizer(state.terminalPermissions),
		terminalpkg.WithWorkspaceResolver(state.workspaceResolver),
		terminalpkg.WithExecutionRootResolver(terminalExecutionRootResolver(state)),
		terminalpkg.WithWorktreeRootResolver(terminalWorktreeRootResolver(state)),
		terminalpkg.WithSessionHomeResolver(terminalSessionHome(state)),
	)
	if state.profiles != nil {
		options = append(
			options,
			terminalpkg.WithProfileNameResolver(state.profiles),
			terminalpkg.WithProfileGuard(state.profiles),
			terminalpkg.WithSettingsProvider(terminalSettingsProvider(state, d.homePaths.HomeDir)),
		)
	} else {
		settings := browserTerminalSettings(&state.cfg, d.homePaths.HomeDir)
		options = append(options, terminalpkg.WithSettingsProvider(
			func(context.Context, string, string) (terminalpkg.Settings, error) { return settings, nil },
		))
	}
	return options
}

func browserTerminalSettings(cfg *compozyconfig.Config, home string) terminalpkg.Settings {
	settings := terminalSettings(cfg.Terminal)
	settings.Inspection = cfg.Tools.Terminal.Patterns()
	if cfg.Browser.Enabled && cfg.Browser.TerminalOpen {
		settings.BrowserOpenHome = home
	}
	return settings
}
func terminalSettingsProvider(state *bootState, home string) terminalpkg.SettingsProvider {
	return func(ctx context.Context, workspaceID, profileID string) (terminalpkg.Settings, error) {
		if state == nil || state.workspaceResolver == nil || state.profiles == nil {
			return terminalpkg.Settings{}, errors.New("daemon: terminal settings dependencies are unavailable")
		}
		if workspaceID == "" || workspaceID == workspaceaccess.UserSelector {
			resolved, err := state.workspaceResolver.ResolveUser(ctx, profileID)
			if err != nil {
				return terminalpkg.Settings{}, err
			}
			settings := browserTerminalSettings(&resolved.Config, home)
			settings.Relaunch = settings.Relaunch && state.currentConfig().Terminal.Relaunch
			return settings, nil
		}
		profileName, err := state.profiles.ProfileName(ctx, profileID)
		if err != nil {
			return terminalpkg.Settings{}, err
		}
		resolved, err := state.workspaceResolver.ResolveForProfile(ctx, workspaceID, profileName)
		if err != nil {
			return terminalpkg.Settings{}, fmt.Errorf(
				"daemon: resolve terminal workspace profile %q: %w",
				profileName,
				err,
			)
		}
		settings := browserTerminalSettings(&resolved.Config, home)
		settings.Relaunch = settings.Relaunch && state.currentConfig().Terminal.Relaunch
		return settings, nil
	}
}

func terminalSettings(config compozyconfig.TerminalConfig) terminalpkg.Settings {
	return terminalpkg.Settings{
		SaveOutput:             config.SaveOutput,
		Relaunch:               config.Relaunch,
		DefaultShell:           config.DefaultShell,
		ShellIntegration:       config.ShellIntegration,
		ScrollbackBytes:        config.ScrollbackBytes,
		DetachedTTL:            config.DetachedTTL,
		ExitRetention:          config.ExitRetention,
		AgentIdleTTL:           config.AgentIdleTTL,
		Recording:              config.Recording,
		RecordingRetentionDays: config.RecordingRetentionDays,
		MaxPerWorkspace:        config.MaxPerWorkspace,
		MaxPerDaemon:           config.MaxPerDaemon,
		MaxSubscribers:         config.MaxSubscribers,
	}
}
