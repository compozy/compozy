package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func (c *daemonClient) ReturnSubagent(ctx context.Context, workspace, id string) (contract.SubagentPayload, error) {
	var out contract.SubagentPayload
	path, err := subagentClientPath(workspace, id)
	if err != nil {
		return out, err
	}
	err = c.doJSON(ctx, http.MethodPost, path+"/return", nil, nil, &out)
	return out, subagentClientError(err, subagentIDNotFound, id)
}

func newSubagentShowCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "show [session-id] <subagent-id>",
		Short: "Show a subagent and its result",
		Args:  cobra.RangeArgs(1, 2),
		RunE:  func(cmd *cobra.Command, args []string) error { return displaySubagent(cmd, deps, args, false) },
	}
}

func newSubagentReturnCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "return <session-id> <subagent-id>",
		Short: "Retry failed subagent returns",
		Args:  cobra.ExactArgs(2),
		RunE:  func(cmd *cobra.Command, args []string) error { return displaySubagent(cmd, deps, args, true) },
	}
}

func displaySubagent(cmd *cobra.Command, deps commandDeps, args []string, retry bool) error {
	client, workspace, err := subagentCommandClient(cmd, deps)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(args[len(args)-1])
	if id == "" {
		return cliErrorf("cli: subagent_id is required")
	}
	row, err := client.GetSubagent(cmd.Context(), workspace, id)
	if err != nil {
		return err
	}
	if len(args) == 2 && row.ParentSessionID != strings.TrimSpace(args[0]) {
		return cliErrorf(subagentIDNotFound, id)
	}
	if retry {
		returns, ok := client.(interface {
			ReturnSubagent(context.Context, string, string) (contract.SubagentPayload, error)
		})
		if !ok {
			return cliErrorf("cli: subagents are unavailable")
		}
		row, err = returns.ReturnSubagent(cmd.Context(), row.WorkspaceID, row.SubagentID)
		if err != nil {
			return err
		}
	}
	return writeCommandOutput(
		cmd,
		subagentOutput(row, func() (string, error) { return subagentDetails(&row, deps.now()), nil }),
	)
}

const remoteStatePrefix = "subagent_remote."

func remoteSubagentDetails(row *contract.SubagentPayload) string {
	var out strings.Builder
	if c := row.Computer; c != nil {
		fmt.Fprintf(&out, humanLabel("Computer      %s (%s)\n"), c.Name, humanState(remoteStatePrefix, c.Connection))
		if c.SessionID != "" {
			fmt.Fprintf(&out, humanLabel("Session       %s on %s\n"), c.SessionID, c.Name)
		}
		if c.AccountLabel != "" {
			fmt.Fprintf(&out, humanLabel("Account       %s\n"), c.AccountLabel)
		}
		if a := c.Absent; a != nil {
			fmt.Fprintf(
				&out,
				humanLabel("Absent        skills: %s · MCP servers: %s\n"),
				strings.Join(a.Skills, ", "),
				strings.Join(a.MCPServers, ", "),
			)
		}
	}
	if p := row.Placement; p != nil {
		fmt.Fprintf(&out, humanLabel("Placed        %s\n"), p.Message)
	}
	if r := row.CodeReturn; r != nil {
		fmt.Fprintf(
			&out,
			humanLabel("Code          %s · commits: %d · files: %d · merge: %s\n"),
			humanState(remoteStatePrefix, r.State),
			r.Commits,
			r.ChangedFilesTotal,
			humanState(remoteStatePrefix, r.Merge),
		)
		if r.Ref != "" {
			fmt.Fprintf(&out, humanLabel("Ref           %s\n"), r.Ref)
		}
		if r.ExpiresAt != nil {
			fmt.Fprintf(&out, humanLabel("Retry until   %s\n"), r.ExpiresAt.Local().Format("2006-01-02 15:04:05"))
		}
	}
	return out.String()
}
