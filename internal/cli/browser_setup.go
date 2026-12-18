package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/spf13/cobra"
)

func newBrowserSetupCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Diagnose local Chromium dependencies and sandbox access",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if agentIdentityEnvironmentPresent(deps) {
				return errors.New("browser_operator_only")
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
				if status.ExecutablePath == "" {
					return errors.New("Run compozy browser engine install before the Linux dependency check.")
				}
				ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
				defer cancel()
				output, err := exec.CommandContext(ctx, "ldd", status.ExecutablePath).CombinedOutput()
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
					return errors.New(
						"AppArmor restricts user namespaces. Ask the host administrator to permit the Chromium executable in its AppArmor profile.",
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
