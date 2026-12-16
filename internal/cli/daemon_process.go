package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
		return nil, errors.New("cli: daemon process context is required")
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		return nil, err
	}

	binary, err := executable()
	if err != nil {
		return nil, fmt.Errorf("cli: resolve executable: %w", err)
	}

	sandbox := compozylogger.WithMirrorToStderrEnv(procutil.WithoutInternalHandoffEnv(os.Environ()), false)
	if homePaths.HomeDir != "" {
		sandbox = withSandboxEnvVar(sandbox, compozyHomeEnvKey, homePaths.HomeDir)
	}
	if token := cmp.Or(os.Getenv(procutil.InternalAccountTokenEnv), os.Getenv(account.TokenEnv)); token != "" {
		sandbox = append(sandbox, procutil.InternalAccountTokenEnv+"="+token)
	}
	child, err := procutil.SpawnDetachedLoggedProcess(ctx, procutil.DetachedLaunchRequest{
		Binary:  binary,
		Args:    []string{daemonDaemonKey, daemonStartKey, "--foreground", "--" + internalChildFlagName},
		Sandbox: sandbox,
		LogPath: daemonStdioLogPath(homePaths),
	})
	if err != nil {
		return nil, fmt.Errorf("cli: spawn detached daemon: %w", err)
	}

	return child, nil
}

// A lifetime stdio handle prevents structured log rotation on Windows.
func daemonStdioLogPath(homePaths compozyconfig.HomePaths) string {
	return filepath.Join(filepath.Dir(homePaths.LogFile), "daemon-stdio.log")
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
