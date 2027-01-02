package cli

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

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
	ctx := cmd.Context()
	if localizedCommand(cmd) {
		ctx = context.WithValue(ctx, clientLanguageContextKey{}, cliPortuguese)
	}
	row, err := client.GetSubagent(ctx, workspace, id)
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
		row, err = returns.ReturnSubagent(ctx, row.WorkspaceID, row.SubagentID)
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
	}
	if p := row.Placement; p != nil {
		fmt.Fprintf(&out, humanLabel("Placed        %s\n"), p.Message)
	}
	if r := row.CodeReturn; r != nil {
		fmt.Fprintf(
			&out,
			humanLabel("Code          %s · %s · %s · merge: %s\n"),
			humanState(remoteStatePrefix, r.State),
			subagentQuantity(r.Commits, "1 commit", "%s commits"),
			subagentQuantity(r.ChangedFilesTotal, "1 file", "%s files"),
			humanState(remoteStatePrefix, r.Merge),
		)
		if r.Ref != "" {
			fmt.Fprintf(&out, humanLabel("Ref           %s\n"), r.Ref)
		}
		if r.ExpiresAt != nil {
			fmt.Fprintf(&out, humanLabel("Retry until   %s\n"), r.ExpiresAt.Local().Format(humanLabel(time.DateTime)))
		}
	}
	return out.String()
}

func subagentQuantity(count int, one, many string) string {
	if count == 1 && !usePortuguese() {
		return one
	}
	return humanQuantity(int64(count), one, many)
}

func absentSubagentDetails(row *contract.SubagentPayload) string {
	if row.Computer == nil || row.Computer.Absent == nil {
		return ""
	}
	a := row.Computer.Absent
	var parts []string
	if len(a.Skills) > 0 {
		parts = append(parts, fmt.Sprintf(humanLabel("skills: %s"), strings.Join(a.Skills, ", ")))
	}
	if len(a.MCPServers) > 0 {
		parts = append(parts, fmt.Sprintf(humanLabel("MCP servers: %s"), strings.Join(a.MCPServers, ", ")))
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf(humanLabel("Absent        %s\n"), strings.Join(parts, " · "))
}
