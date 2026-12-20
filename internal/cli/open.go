package cli

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"

	"github.com/spf13/cobra"
)

const openCommandKey = "open"

func newOpenCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   openCommandKey,
		Short: "Open the CompozyOS web UI in the default browser",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			runtimeContext, err := loadRuntimeContext(deps)
			if err != nil {
				return err
			}
			client, err := deps.newClient(runtimeContext.Target)
			if err != nil {
				return err
			}
			status, err := client.DaemonStatus(ctx)
			if err != nil {
				return wrapCLIError("open: daemon is not running", err)
			}
			webURL, err := webUIURL(status)
			if err != nil {
				return err
			}
			return deps.openBrowser(ctx, webURL)
		},
	}
}

func webUIURL(status DaemonStatus) (string, error) {
	if status.HTTPHost == "" || status.HTTPPort == 0 {
		return "", cliErrorf("open: daemon did not report a valid HTTP address")
	}
	return fmt.Sprintf("http://%s:%d", status.HTTPHost, status.HTTPPort), nil
}

func openBrowser(ctx context.Context, url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case platformDarwin:
		cmd = exec.CommandContext(ctx, openCommandKey, url)
	case platformWindows:
		cmd = exec.CommandContext(ctx, "cmd", "/c", "start", url)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	return cmd.Start()
}
