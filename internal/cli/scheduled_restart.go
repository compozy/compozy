package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/update"
	"github.com/spf13/cobra"
)

type restartOptions struct{ dryRun, whenIdle, wait, status, keep, cancel bool }

func (o restartOptions) selected() bool {
	return o.dryRun || o.whenIdle || o.wait || o.status || o.keep || o.cancel
}

func addIdleFlags(cmd *cobra.Command, idle, wait *bool) {
	cmd.Flags().BoolVar(idle, "when-idle", false, "Schedule the operation when the daemon is idle")
	cmd.Flags().BoolVar(wait, "wait", false, "Wait for the scheduled operation to finish")
}

func (o *restartOptions) flags(cmd *cobra.Command) {
	addIdleFlags(cmd, &o.whenIdle, &o.wait)
	cmd.Flags().BoolVar(&o.dryRun, "dry-run", false, "Show what a restart affects")
	cmd.Flags().BoolVar(&o.status, "status", false, "Show the open schedule or the specified schedule ID")
	cmd.Flags().BoolVar(&o.keep, "keep-waiting", false, "Keep waiting for idle")
	cmd.Flags().BoolVar(&o.cancel, "cancel", false, "Cancel the scheduled restart or update")
	cmd.MarkFlagsMutuallyExclusive("dry-run", "when-idle", "status", "keep-waiting", "cancel")
}

type restartScheduleClient interface {
	RestartImpact(context.Context) (contract.RestartImpact, error)
	RestartSchedule(context.Context, string, any) (*contract.ScheduledRestart, error)
}

func localScheduler(deps commandDeps, home config.HomePaths) (restartScheduleClient, error) {
	target, err := resolveLocalClientTarget(deps, home)
	if err != nil {
		return nil, err
	}
	client, err := newClientForTarget(deps, target)
	if err != nil {
		return nil, err
	}
	service, ok := client.(restartScheduleClient)
	if !ok {
		return nil, unsupportedSchedule()
	}
	return service, nil
}

func unsupportedSchedule() error {
	return cliErrorf("when_idle_unsupported: This CompozyOS cannot wait for idle. Update it, or restart now.")
}

func (c *daemonClient) RestartImpact(ctx context.Context) (contract.RestartImpact, error) {
	var result contract.RestartImpact
	err := c.doJSON(ctx, http.MethodGet, contract.RestartImpactPath, nil, nil, &result)
	return result, err
}

func (c *daemonClient) RestartSchedule(ctx context.Context, id string, body any) (*contract.ScheduledRestart, error) {
	path := contract.ScheduledRestartsPath
	if id != "" {
		if !strings.HasPrefix(id, "srs-") || strings.ContainsAny(id, "/\\") {
			return nil, cliErrorf("Invalid scheduled restart ID.")
		}
		path += "/" + url.PathEscape(id)
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
		if id != "" {
			path += "/answer"
		}
	}
	var response contract.ScheduledRestartResponse
	err := c.doJSON(ctx, method, path, nil, body, &response)
	if api, ok := errors.AsType[*daemonAPIError](err); ok && id == "" && api.statusCode == http.StatusNotFound {
		return nil, unsupportedSchedule()
	}
	return response.ScheduledRestart, err
}

func (o restartOptions) run(cmd *cobra.Command, deps commandDeps, args []string) error {
	if len(args) > 0 && !o.status {
		return cliErrorf("cli: a schedule ID requires --status")
	}
	if o.wait && !o.whenIdle {
		return cliErrorf("cli: --wait requires --when-idle")
	}
	runtime, err := loadRuntimeContext(deps)
	if err != nil {
		return err
	}
	client, err := localScheduler(deps, runtime.HomePaths)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	if o.dryRun {
		impact, err := client.RestartImpact(ctx)
		if err != nil {
			return err
		}
		row := func(item contract.RestartImpactItem) []string {
			return []string{string(item.Effect), item.SessionID, item.Label}
		}
		return writeCommandOutput(
			cmd,
			listBundle(
				impact,
				impact.Items,
				"Restart impact",
				[]string{"Effect", agentKernelSessionValue, "Item"},
				"items",
				[]string{"effect", "session_id", sessionLabelKey},
				func(item contract.RestartImpactItem) []string {
					values := row(item)
					values[0] = humanLabel(string(item.Effect))
					return values
				},
				row,
			),
		)
	}
	if o.whenIdle {
		return createSchedule(cmd, client, contract.ScheduleRestartRequest{Action: "restart"}, o.wait)
	}
	id := ""
	if len(args) > 0 {
		id = args[0]
	}
	current, err := client.RestartSchedule(ctx, id, nil)
	if err != nil {
		return err
	}
	if current == nil {
		return cliErrorf("no_scheduled_restart: No restart is scheduled.")
	}
	if o.keep || o.cancel {
		answer := "keep_waiting"
		if o.cancel {
			answer = "cancel"
		}
		current, err = client.RestartSchedule(
			ctx,
			current.ID,
			contract.ScheduledRestartAnswer{Answer: contract.RestartAnswer(answer), Revision: current.Revision},
		)
		if err != nil {
			return err
		}
	}
	return printSchedule(cmd, current)
}

func scheduleUpdate(
	cmd *cobra.Command,
	deps commandDeps,
	home config.HomePaths,
	targets []update.Target,
	wait bool,
) error {
	client, err := localScheduler(deps, home)
	if err != nil {
		return err
	}
	req := contract.ScheduleRestartRequest{Action: "update"}
	for _, target := range targets {
		req.Targets = append(req.Targets, contract.SettingsUpdateTarget(target))
	}
	return createSchedule(cmd, client, req, wait)
}

func createSchedule(
	cmd *cobra.Command,
	client restartScheduleClient,
	req contract.ScheduleRestartRequest,
	wait bool,
) error {
	ctx := cmd.Context()
	if _, err := client.RestartSchedule(ctx, "", nil); err != nil {
		return err
	}
	current, err := client.RestartSchedule(ctx, "", req)
	if err != nil {
		return err
	}
	if current == nil || current.ID == "" {
		return cliErrorf("no_scheduled_restart: No restart is scheduled.")
	}
	if wait {
		current, err = waitForSchedule(ctx, client, current, time.Second)
		if err != nil {
			return err
		}
	}
	if err := printSchedule(cmd, current); err != nil {
		return err
	}
	if wait && current.State != "applied" {
		return cliErrorf("The scheduled operation did not complete.")
	}
	return nil
}

func waitForSchedule(
	ctx context.Context,
	client restartScheduleClient,
	current *contract.ScheduledRestart,
	interval time.Duration,
) (*contract.ScheduledRestart, error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for current.State == cliWaitingKey || current.State == "asking" || current.State == "applying" {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			next, err := client.RestartSchedule(ctx, current.ID, nil)
			if err != nil {
				if api, ok := errors.AsType[*daemonAPIError](
					err,
				); ok &&
					api.statusCode != http.StatusServiceUnavailable {
					return nil, err
				}
				continue
			}
			if next == nil || next.ID != current.ID {
				return nil, cliErrorf("no_scheduled_restart: No restart is scheduled.")
			}
			current = next
		}
	}
	return current, nil
}

func printSchedule(cmd *cobra.Command, current *contract.ScheduledRestart) error {
	if current == nil {
		return cliErrorf("no_scheduled_restart: No restart is scheduled.")
	}
	return writeCommandOutput(
		cmd,
		simpleProfileBundle(
			contract.ScheduledRestartResponse{ScheduledRestart: current},
			func(format OutputFormat) string {
				lines := []string{
					fmt.Sprintf(
						"%s (%s) %s",
						format.label(string(current.Action)),
						current.ID,
						format.label(string(current.State)),
					),
				}
				for _, reason := range current.WaitsFor {
					lines = append(lines, format.label(string(reason.Reason))+"  "+reason.Label)
				}
				if current.Failure != "" {
					lines = append(lines, scheduleFailureText(format, current.Failure))
				}
				return strings.Join(lines, "\n")
			},
		),
	)
}

func scheduleFailureText(format OutputFormat, code string) string {
	if format != OutputHuman {
		return code
	}
	switch code {
	case "preflight_failed":
		return humanLabel("The replacement daemon failed its startup check.")
	case "restart_failed":
		return humanLabel("The daemon could not restart.")
	case "update_failed":
		return humanLabel("The update failed.")
	default:
		return humanLabel("The scheduled operation did not complete.")
	}
}
