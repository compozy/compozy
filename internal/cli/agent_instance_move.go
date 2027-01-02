package cli

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/spf13/cobra"
)

const (
	instanceMoveCommand   = "move-to-computer"
	instanceMoveRestore   = "restore-here"
	instanceMoveDryRun    = "dry-run"
	instanceMoveCanceled  = "move canceled"
	instanceMovePreflight = "preflight"
)

func newInstanceMoveCommand(deps commandDeps) *cobra.Command {
	var options agentInstanceOptions
	var request contract.AgentInstanceMoveRequest
	var yes, dryRun bool
	cmd := &cobra.Command{
		Use:   instanceMoveCommand + " <agent-or-instance>",
		Short: "Move an always-on agent to another computer",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(request.TargetComputerID) == "" {
				return withCommandExitCode(2, cliErrorf("--to is required"))
			}
			client, err := instanceMoveClient(cmd, deps)
			if err != nil {
				return withCommandExitCode(2, err)
			}
			scope, err := options.query(cmd, deps, client, configShowKey)
			if err != nil {
				return withCommandExitCode(2, err)
			}
			id, err := resolveInstanceID(cmd, client, strings.TrimSpace(args[0]), scope.Get(workspaceSkillSource))
			if err != nil {
				return withCommandExitCode(2, err)
			}
			target, err := resolveComputer(cmd.Context(), client, strings.TrimSpace(request.TargetComputerID))
			if err != nil {
				return withCommandExitCode(2, err)
			}
			body := request
			body.TargetComputerID = string(target.ID)
			return client.moveAgentInstance(cmd, id, body, dryRun, yes)
		},
	}
	decisionScopeFlags(cmd, &options)
	flags := cmd.Flags()
	flags.StringVar(&request.TargetComputerID, "to", "", "Target computer name or ID")
	flags.StringVar(&request.TargetProfileID, "target-profile", "", "Target profile ID")
	flags.StringVar(&request.TargetWorkspaceID, "target-workspace", "", "Target workspace ID")
	flags.BoolVar(&dryRun, instanceMoveDryRun, false, "Show the plan without moving the agent")
	flags.BoolVar(&yes, yesFlagName, false, "Confirm the move")
	cmd.MarkFlagsMutuallyExclusive(instanceMoveDryRun, yesFlagName)
	cmd.AddCommand(
		instanceMoveAction(deps, statusCommandKey, "Show the agent move status"),
		instanceMoveAction(deps, "cancel", "Cancel the agent move before confirmation"),
		instanceMoveAction(deps, instanceMoveRestore, "Restore the local copy of the agent"),
	)
	return cmd
}

func instanceMoveClient(cmd *cobra.Command, deps commandDeps) (*daemonClient, error) {
	bindInstanceCaller(cmd, deps)
	base, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	c, ok := base.(*daemonClient)
	if !ok {
		return nil, cliErrorf("the daemon client does not support computer moves")
	}
	return c, nil
}

func (c *daemonClient) moveAgentInstance(cmd *cobra.Command, id string,
	request contract.AgentInstanceMoveRequest, dryRun, yes bool) error {
	path := "/api/agent-instances/" + url.PathEscape(id) + "/computer-move"
	var result contract.AgentInstanceMoveResponse
	if !yes {
		err := c.doJSONWithClient(
			cmd.Context(),
			http.MethodPost,
			path+"/preflight",
			nil,
			request,
			&result,
			c.streamHTTPClient(),
		)
		if err != nil {
			return withCommandExitCode(2, err)
		}
		if dryRun || !result.Eligible {
			return writeInstanceMove(cmd, &result, true)
		}
		fmt.Fprint(cmd.ErrOrStderr(), instanceMoveText(&result))
		fmt.Fprintf(cmd.ErrOrStderr(), commandLabel(cmd, "%s %q to %s? [y/N] "), commandLabel(cmd, "Move"),
			result.AgentName, cmp.Or(result.Target.ComputerName, result.Target.ComputerID))
		if err := readMoveConfirmation(cmd, cmd.InOrStdin(), commandLabel(cmd, instanceMoveCanceled)); err != nil {
			return err
		}
		result = contract.AgentInstanceMoveResponse{}
	}
	if err := c.doJSONWithClient(
		cmd.Context(),
		http.MethodPost,
		path,
		nil,
		request,
		&result,
		c.streamHTTPClient(),
	); err != nil {
		return withCommandExitCode(2, err)
	}
	return writeInstanceMove(cmd, &result, false)
}

func instanceMoveAction(deps commandDeps, action, short string) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{Use: action + " <move-id>", Short: short, Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := instanceMoveClient(cmd, deps)
			if err != nil {
				return err
			}
			path := "/api/agent-instance-moves/" + url.PathEscape(strings.TrimSpace(args[0]))
			var result contract.AgentInstanceMoveResponse
			if action == statusCommandKey || (action == instanceMoveRestore && !yes) {
				if err := client.doJSON(cmd.Context(), http.MethodGet, path, nil, nil, &result); err != nil {
					return err
				}
				if action == statusCommandKey {
					return writeInstanceMove(cmd, &result, false)
				}
				if !result.CanRestore {
					return cliErrorf("This copy cannot be restored here.")
				}
				fmt.Fprintf(cmd.ErrOrStderr(), commandLabel(cmd, "Restore %q here from the copy made at %s? [y/N] "),
					result.AgentName, moveLocalTime(result.CopyAt))
				if err := readMoveConfirmation(
					cmd,
					cmd.InOrStdin(),
					commandLabel(cmd, instanceMoveCanceled),
				); err != nil {
					return err
				}
				result = contract.AgentInstanceMoveResponse{}
			}
			if err := client.doJSONWithClient(cmd.Context(), http.MethodPost, path+"/"+action, nil, nil, &result,
				client.streamHTTPClient()); err != nil {
				return withCommandExitCode(1, err)
			}
			return writeInstanceMove(cmd, &result, false)
		},
	}
	if action == instanceMoveRestore {
		cmd.Flags().BoolVar(&yes, yesFlagName, false, "Confirm the restore")
	}
	return cmd
}

func writeInstanceMove(cmd *cobra.Command, m *contract.AgentInstanceMoveResponse, preview bool) error {
	if err := writeInstanceResult(cmd, m, func() string { return instanceMoveText(m) }); err != nil {
		return err
	}
	switch {
	case (preview || m.Phase == instanceMovePreflight) && !m.Eligible:
		return withCommandExitCode(2, cliErrorf("The agent cannot move yet."))
	case m.Phase == instancemove.Canceled:
		return withCommandExitCode(3, cliErrorf(instanceMoveCanceled))
	case m.Phase == instancemove.Failed || m.Phase == instancemove.Superseded:
		return withCommandExitCode(1, cliErrorf("The agent move failed."))
	}
	return nil
}

func instanceMoveText(m *contract.AgentInstanceMoveResponse) string {
	var out strings.Builder
	fmt.Fprintf(&out, humanLabel("Move %s to %s\n"), m.AgentName, cmp.Or(m.Target.ComputerName, m.Target.ComputerID))
	fmt.Fprintln(&out, strings.TrimSpace(strings.Join([]string{m.MoveID, humanLabel(m.Phase), m.ErrorCode}, " ")))
	if owner := cmp.Or(m.OwnerComputerName, m.OwnerComputerID); owner != "" {
		fmt.Fprintf(&out, humanLabel("Current computer  %s\n"), owner)
	}
	if m.CopyAt != "" {
		fmt.Fprintf(&out, humanLabel("Local copy  %s\n"), moveLocalTime(m.CopyAt))
	}
	writeMoveItems(&out, humanLabel("Moves"), m.Moves)
	if m.Usage != nil {
		writeMoveUsage(&out, humanLabel("Today"), m.Usage.Day)
		writeMoveUsage(&out, humanLabel("This month"), m.Usage.Month)
	}
	writeMoveItems(&out, humanLabel("Connect again"), m.Missing)
	writeMoveItems(&out, humanLabel("Stays"), m.Stays)
	writeMoveItems(&out, humanLabel("Blockers"), m.Blockers)
	if m.CanCancel {
		fmt.Fprintf(&out, "compozy agent instance move-to-computer cancel %s\n", m.MoveID)
	}
	if m.CanRetry {
		fmt.Fprintf(&out, "compozy agent instance move-to-computer %s --to %s --yes\n",
			m.InstanceID, m.Target.ComputerID)
	}
	if m.CanRestore {
		fmt.Fprintf(&out, "compozy agent instance move-to-computer restore-here %s\n", m.MoveID)
	}
	return out.String()
}

func writeMoveItems(out *strings.Builder, title string, items []instancemove.Item) {
	if len(items) == 0 {
		fmt.Fprintln(out, title, " ", humanLabel("none"))
		return
	}
	fmt.Fprintln(out, title)
	for _, it := range items {
		label := strings.ReplaceAll(it.Code, "_", " ")
		if it.ResourceID == "" {
			switch it.Code {
			case "uncommitted_work":
				label = "Commit the changes in the project folder"
			case "unpushed_work":
				label = "Push the commits from the project folder"
			}
		}
		fmt.Fprint(out, "  ", humanLabel(label))
		if it.Count > 0 {
			fmt.Fprint(out, "  ", humanNumber(it.Count))
		}
		detail := it.Detail
		if it.Code == agentInstanceChecksAction {
			detail = moveLocalTime(detail)
		} else if it.Code == "definition_conflict" || detail == "check_on_target" {
			detail = humanLabel(strings.ReplaceAll(detail, "_", " "))
		}
		for _, v := range []string{it.Name, detail, it.SessionID, it.ResourceID} {
			if v != "" {
				fmt.Fprint(out, "  ", v)
			}
		}
		fmt.Fprintln(out)
	}
}

func writeMoveUsage(out *strings.Builder, label string, usage instancemove.PeriodUsage) {
	tokens, usd := humanNumber(usage.Tokens), "$"+cmp.Or(usage.USD, "0")
	if usage.TokenLimit != nil {
		tokens += " / " + humanNumber(*usage.TokenLimit)
	}
	if usage.USDLimit != nil {
		usd += " / $" + *usage.USDLimit
	}
	if usage.Unpriced {
		usd += humanLabel(" (some usage unpriced)")
	}
	fmt.Fprintf(out, humanLabel("%s  %s tokens  %s\n"), label, tokens, usd)
}

func moveLocalTime(value string) string {
	if at, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return humanTimestamp(at.Local())
	}
	return value
}
