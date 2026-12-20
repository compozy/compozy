package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/spf13/cobra"
)

func renderBrowserSetupExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	if errors.Is(err, headless.ErrUnsupportedPlatform) && err.Error() == headless.ErrUnsupportedPlatform.Error() {
		return humanLabel(humanErrorPrefix) + humanLabel(err.Error()), true
	}
	failure, ok := errors.AsType[*headless.HostFailure](err)
	if !ok || failure == nil || failure.Error() != err.Error() {
		return "", false
	}
	return humanLabel(humanErrorPrefix) + fmt.Sprintf(humanLabel("%s: %s. Run %s."),
		headless.ErrHostSetupRequired.Error(), humanLabel(failure.Reason), failure.RemediationCommand), true
}

func newBrowserSetupCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Diagnose local Chromium dependencies and sandbox access",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if agentIdentityEnvironmentPresent(deps) {
				return cliErrorf("browser_operator_only")
			}
			if err := headless.ClassifyHostFailure(runtime.GOOS, runtime.GOARCH, os.Getuid(), ""); err != nil {
				return err
			}
			installer := headless.NewInstaller("", "")
			status := installer.Status()
			if err := installer.Close(); err != nil {
				return err
			}
			if runtime.GOOS == "linux" {
				if filepath.Base(status.ExecutablePath) != "chrome-headless-shell" {
					return cliErrorf("run compozy browser engine install before the Linux dependency check")
				}
				ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
				defer cancel()
				// Inspect only the pinned executable in the installer directory.
				check := exec.CommandContext(ctx, "ldd", "./chrome-headless-shell")
				check.Dir = filepath.Dir(status.ExecutablePath)
				output, err := check.CombinedOutput()
				if failure := headless.ClassifyHostFailure(
					runtime.GOOS,
					runtime.GOARCH,
					os.Getuid(),
					string(output),
				); failure != nil {
					return failure
				}
				if err != nil {
					return err
				}
				const restriction = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"
				policy, err := os.ReadFile(restriction)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				if strings.TrimSpace(string(policy)) == "1" {
					return cliErrorf(
						"ask the host administrator to permit user namespaces for Chromium in its AppArmor profile",
					)
				}
			}
			data, err := json.Marshal(
				map[string]any{
					"platform":            runtime.GOOS + "/" + runtime.GOARCH,
					"engine":              status.State,
					"host_setup_required": false,
				},
			)
			if err != nil {
				return err
			}
			return browserOutput(cmd, data)
		},
	}
}
