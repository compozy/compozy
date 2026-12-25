package cli

import (
	"context"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/spf13/cobra"
)

const appCommandKey = "app"

const (
	appIdleState    = "idle"
	appProductState = "product"
	appRetryMethod  = "retry"
)

func newAppCommand(deps commandDeps) *cobra.Command {
	command := &cobra.Command{
		Use:                appCommandKey,
		Short:              "Manage the CompozyOS desktop app",
		DisableFlagParsing: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			return cliErrorf(unknownCommandPattern, args[0], cmd.CommandPath())
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	command.AddCommand(
		newAppOpenCommand(deps),
		newAppStatusCommand(deps),
		newAppControlCommand(deps, appRetryMethod, "Retry the current desktop app operation", appRetryMethod),
		newAppDiagnoseCommand(deps),
	)
	return command
}

func newAppStatusCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   automationStatusKey,
		Short: "Show desktop app status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			homePaths, err := deps.resolveHome()
			if err != nil {
				return wrapCLIError("app status: resolve home", err)
			}
			report, err := resolveAppStatus(cmd.Context(), deps, homePaths)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, appStatusBundle(report))
		},
	}
}

func newAppOpenCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "open [path]",
		Short: "Launch or focus the desktop app",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := ""
			if len(args) == 1 {
				target = args[0]
			}
			schemeURL, productPath, err := appTargetURL(target)
			if err != nil {
				return err
			}
			homePaths, err := deps.resolveHome()
			if err != nil {
				return wrapCLIError("app open: resolve home", err)
			}
			installation, err := deps.resolveAppInstallation(cmd.Context(), homePaths)
			if err != nil {
				return wrapCLIError("app open: resolve platform registration", err)
			}
			running, err := appRecordRunning(cmd.Context(), homePaths, deps)
			// The app link also focuses a running app, so a refused control file does not stop this command.
			if err != nil && (!installation.Installed || !isAppControlPermissionError(err)) {
				return err
			}
			if !installation.Installed && !running {
				return newAppCommandError(
					appNotInstalledCode,
					"the CompozyOS desktop app is not installed",
					nil,
				)
			}
			if running {
				result, callErr := deps.callAppControl(
					cmd.Context(),
					filepath.Join(homePaths.HomeDir, "app.sock"),
					"navigate",
					map[string]string{automationPathKey: productPath},
				)
				if callErr != nil {
					return callErr
				}
				return writeCommandOutput(cmd, appControlBundle("open", result))
			}
			if err := launchInstalledApp(cmd.Context(), homePaths, installation, schemeURL, deps); err != nil {
				return newAppCommandError(
					appLaunchFailedCode,
					"the CompozyOS desktop app could not be launched",
					err,
				)
			}
			return writeCommandOutput(cmd, appControlBundle("open", map[string]any{
				"opened":            true,
				automationTargetKey: productPath,
			}))
		},
	}
}

func newAppControlCommand(deps commandDeps, use string, short string, method string) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAppControlCommand(cmd, deps, method, nil)
		},
	}
}

func runAppControlCommand(cmd *cobra.Command, deps commandDeps, method string, params any) error {
	homePaths, err := deps.resolveHome()
	if err != nil {
		return wrapCLIError("app control: resolve home", err)
	}
	installation, err := deps.resolveAppInstallation(cmd.Context(), homePaths)
	if err != nil {
		return wrapCLIError("app control: resolve platform registration", err)
	}
	if !installation.Installed {
		return newAppCommandError(appNotInstalledCode, "the CompozyOS desktop app is not installed", nil)
	}
	result, err := deps.callAppControl(
		cmd.Context(),
		filepath.Join(homePaths.HomeDir, "app.sock"),
		method,
		params,
	)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, appControlBundle(method, result))
}

func appTargetURL(raw string) (string, string, error) {
	if strings.TrimSpace(raw) == "" {
		return "compozyos://open/", "/", nil
	}
	if raw != strings.TrimSpace(raw) || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", "", newAppCommandError(invalidTargetPathCode, "the app target must be an absolute product path", nil)
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Path == "" ||
		parsed.Fragment != "" || strings.Contains(parsed.Path, "\\") {
		return "", "", newAppCommandError(invalidTargetPathCode, "the app target is invalid", err)
	}
	for segment := range strings.SplitSeq(strings.TrimPrefix(parsed.EscapedPath(), "/"), "/") {
		decoded, decodeErr := url.PathUnescape(segment)
		if decodeErr != nil || decoded == "." || decoded == ".." ||
			strings.ContainsAny(decoded, "/\\") || strings.Contains(decoded, "://") {
			return "", "", newAppCommandError(invalidTargetPathCode, "the app target contains traversal", decodeErr)
		}
	}
	return "compozyos://open" + raw, raw, nil
}

func appRecordRunning(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	deps commandDeps,
) (bool, error) {
	_, found, err := readAppStateRecord(homePaths)
	if err != nil || !found {
		return false, err
	}
	return appControlRunning(ctx, homePaths, deps)
}

func appStatusBundle(report AppStatusReport) outputBundle {
	return outputBundle{
		jsonValue: report,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, report)
		},
		human: func() (string, error) {
			return renderHumanSection("CompozyOS desktop app", []keyValue{
				{Label: cliInstalledValue, Value: humanBool(report.Installed)},
				{Label: versionValue, Value: stringOrDash(report.AppVersion)},
				{Label: "Running", Value: humanBool(report.Running)},
				{Label: cliOutputStateValue, Value: stringOrDash(humanState("app_state.", report.State))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"app",
				[]string{marketplaceInstalledKey, appVersionKey, daemonRunningStatus, stateKey},
				[]string{
					strconv.FormatBool(report.Installed),
					report.AppVersion,
					strconv.FormatBool(report.Running),
					report.State,
				},
			), nil
		},
	}
}

func appControlBundle(action string, result any) outputBundle {
	payload := map[string]any{authoredContextActionKey: action, "result": result}
	return outputBundle{
		jsonValue: payload,
		jsonl: func(cmd *cobra.Command) error {
			return writeJSONLine(cmd, payload)
		},
		human: func() (string, error) {
			return humanLabel("Desktop app action completed: ") + humanState("app_action.", action), nil
		},
		toon: func() (string, error) {
			return renderToonObject("app", []string{authoredContextActionKey}, []string{action}), nil
		},
	}
}

func launchInstalledApp(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	installation appInstallation,
	uri string,
	deps commandDeps,
) error {
	if installation.Executable == "" {
		return deps.openBrowser(ctx, uri)
	}
	_, err := procutil.SpawnDetachedLoggedProcess(
		ctx,
		procutil.DetachedLaunchRequest{
			Binary:  installation.Executable,
			Args:    []string{uri},
			LogPath: filepath.Join(filepath.Join(homePaths.HomeDir, "logs"), "app-launch.log"),
		},
	)
	return err
}
