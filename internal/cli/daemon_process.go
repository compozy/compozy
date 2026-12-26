package cli

import (
	"cmp"
	"context"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/account"
	compozyconfig "github.com/compozy/compozy/internal/config"

	compozylogger "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/procutil"
)

const compozyHomeEnvKey = "COMPOZY_HOME"

func spawnDetachedDaemonProcess(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	executable func() (string, error),
) (daemonProcess, error) {
	if ctx == nil {
		return nil, cliErrorf("cli: daemon process context is required")
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		return nil, err
	}

	binary, err := executable()
	if err != nil {
		return nil, wrapCLIError("cli: resolve executable", err)
	}

	sandbox := compozylogger.WithMirrorToStderrEnv(procutil.WithoutInternalHandoffEnv(os.Environ()), false)
	if homePaths.HomeDir != "" {
		sandbox = withSandboxEnvVar(sandbox, compozyHomeEnvKey, homePaths.HomeDir)
	}
	if token := cmp.Or(os.Getenv(procutil.InternalAccountTokenEnv), os.Getenv(account.TokenEnv)); token != "" {
		sandbox = append(sandbox, procutil.InternalAccountTokenEnv+"="+token)
	}
	child, err := procutil.SpawnDetachedLoggedProcess(ctx, procutil.DetachedLaunchRequest{
		DaemonHandoff: true,
		Binary:        binary,
		Args:          []string{daemonDaemonKey, daemonStartKey, "--foreground", "--" + internalChildFlagName},
		Sandbox:       sandbox,
		LogPath:       homePaths.DaemonStdioLogFile,
	})
	if err != nil {
		return nil, wrapCLIError("cli: spawn detached daemon", err)
	}

	return child, nil
}

func withSandboxEnvVar(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if k, _, ok := strings.Cut(entry, "="); ok && strings.EqualFold(k, key) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, key+"="+value)
}
