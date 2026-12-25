package cli

import (
	"cmp"
	"context"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

// loadRuntimeContext refuses a configuration that does not load, because its callers read config values.
func loadRuntimeContext(deps commandDeps) (*runtimeContext, error) {
	return runtimeContextWith(deps, func(homePaths compozyconfig.HomePaths) (compozyconfig.Config, error) {
		cfg, err := deps.loadConfig()
		if err != nil {
			return compozyconfig.Config{}, configLoadError(err)
		}
		cfg.Daemon.Socket = localDaemonSocket(deps, homePaths, cfg.Daemon.Socket)
		return cfg, nil
	})
}

// loadClientRuntimeContext serves commands that only need the address of the daemon.
func loadClientRuntimeContext(deps commandDeps) (*runtimeContext, error) {
	return runtimeContextWith(deps, func(homePaths compozyconfig.HomePaths) (compozyconfig.Config, error) {
		return loadClientConfig(deps, homePaths)
	})
}

// loadRepairRuntimeContext serves commands that must work on an installation that cannot start.
func loadRepairRuntimeContext(deps commandDeps) (*runtimeContext, error) {
	return runtimeContextWith(deps, func(homePaths compozyconfig.HomePaths) (compozyconfig.Config, error) {
		cfg, err := deps.loadConfig()
		if err != nil {
			deps.warnConfigNotLoaded(err)
			cfg = compozyconfig.DefaultWithHome(homePaths)
		}
		cfg.Daemon.Socket = localDaemonSocket(deps, homePaths, cfg.Daemon.Socket)
		return cfg, nil
	})
}

func runtimeContextWith(
	deps commandDeps,
	loadConfig func(compozyconfig.HomePaths) (compozyconfig.Config, error),
) (*runtimeContext, error) {
	homePaths, err := deps.resolveHome()
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if deps.commandContext != nil {
		if commandCtx := deps.commandContext(); commandCtx != nil {
			ctx = commandCtx
		}
	}
	cfg, err := loadConfig(homePaths)
	if err != nil {
		return nil, err
	}
	if deps.computerTarget != nil {
		if selection, selected := deps.computerTarget(); selected {
			target, err := bridgeClientTarget(ctx, deps, cfg.Daemon.Socket, selection)
			if err != nil {
				return nil, err
			}
			return &runtimeContext{HomePaths: homePaths, Config: cfg, Target: target}, nil
		}
	}
	return &runtimeContext{
		HomePaths: homePaths,
		Config:    cfg,
		Target:    LocalClientTarget(cfg.Daemon.Socket),
	}, nil
}

func clientFromDeps(deps commandDeps) (DaemonClient, error) {
	runtime, err := loadClientRuntimeContext(deps)
	if err != nil {
		return nil, err
	}

	client, err := newClientForTarget(deps, runtime.Target)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// resolveLocalClientTarget keeps runtime lifecycle actions on the local socket.
func resolveLocalClientTarget(deps commandDeps, homePaths compozyconfig.HomePaths) (ClientTarget, error) {
	cfg, err := loadClientConfig(deps, homePaths)
	if err != nil {
		return ClientTarget{}, err
	}
	return LocalClientTarget(cfg.Daemon.Socket), nil
}

// loadClientConfig lets a command reach a running daemon while the configuration does not load.
// Without that daemon the broken configuration is the cause, so the error names it.
func loadClientConfig(deps commandDeps, homePaths compozyconfig.HomePaths) (compozyconfig.Config, error) {
	cfg, err := deps.loadConfig()
	if err != nil {
		if !localDaemonRuns(deps, homePaths) {
			return compozyconfig.Config{}, configLoadError(err)
		}
		deps.warnConfigNotLoaded(err)
		cfg = compozyconfig.DefaultWithHome(homePaths)
	}
	cfg.Daemon.Socket = localDaemonSocket(deps, homePaths, cfg.Daemon.Socket)
	return cfg, nil
}

// localDaemonSocket prefers the socket that the running daemon recorded. An edit of daemon.socket
// applies at the next start, so the configured path can name a socket that does not exist yet.
func localDaemonSocket(deps commandDeps, homePaths compozyconfig.HomePaths, configured string) string {
	configured = cmp.Or(strings.TrimSpace(configured), homePaths.DaemonSocket)
	if deps.readDaemonInfo == nil || deps.inspectDaemonLock == nil {
		return configured
	}
	info, err := deps.readDaemonInfo(homePaths.DaemonInfo)
	recorded := strings.TrimSpace(info.Socket)
	if err != nil || recorded == "" || filepath.Clean(recorded) == filepath.Clean(configured) {
		return configured
	}
	// A copied home carries the record of another daemon. Only the lock proves that this home owns it.
	owner, err := deps.inspectDaemonLock(homePaths.DaemonLock)
	if err != nil || !owner.Held || owner.PID != info.PID || !localDaemonRuns(deps, homePaths) {
		return configured
	}
	return recorded
}

func localDaemonRuns(deps commandDeps, homePaths compozyconfig.HomePaths) bool {
	if deps.readDaemonInfo == nil || deps.processAlive == nil || deps.processMatchesStartTime == nil {
		return false
	}
	_, running, err := daemonInfo(homePaths, deps)
	return err == nil && running
}

func currentWorkingDirectory(deps commandDeps) (string, error) {
	if deps.getwd == nil {
		return "", cliErrorf("cli: getwd dependency is required")
	}

	wd, err := deps.getwd()
	if err != nil {
		return "", wrapCLIError("cli: resolve current working directory", err)
	}
	wd = strings.TrimSpace(wd)
	if wd == "" {
		return "", cliErrorf("cli: current working directory is empty")
	}
	return wd, nil
}
