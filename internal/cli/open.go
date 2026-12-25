package cli

import (
	"context"
	"net"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

const openCommandKey = "open"

func newOpenCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   openCommandKey,
		Short: "Open the CompozyOS web UI in the default browser",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			client, err := clientFromDeps(deps)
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
			if err := writeCommandOutput(cmd, openBundle(webURL)); err != nil {
				return err
			}
			return deps.openBrowser(ctx, webURL)
		},
	}
}

// openBundle gives the URL to a person whose browser does not open.
func openBundle(webURL string) outputBundle {
	return outputBundle{
		jsonValue: struct {
			URL string `json:"url"`
		}{URL: webURL},
		human: func() (string, error) { return webURL, nil },
		toon: func() (string, error) {
			return renderToonObject(openCommandKey, []string{"url"}, []string{webURL}), nil
		},
	}
}

func webUIURL(status DaemonStatus) (string, error) {
	if status.HTTPHost == "" || status.HTTPPort == 0 {
		return "", cliErrorf("open: daemon did not report a valid HTTP address")
	}
	host := strings.Trim(status.HTTPHost, "[]")
	return "http://" + net.JoinHostPort(host, strconv.Itoa(status.HTTPPort)), nil
}

// openBrowser does not wait for the opener, so the end of this command must not stop it.
func openBrowser(ctx context.Context, url string) error {
	ctx = context.WithoutCancel(ctx)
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
