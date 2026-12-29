package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

func approvalEdits(changes []string, outcome toolspkg.ApprovalOutcome) (map[string]json.RawMessage, error) {
	if len(changes) == 0 {
		return nil, nil
	}
	entries := make(map[string]json.RawMessage, len(changes))
	for _, change := range changes {
		path, value, found := strings.Cut(change, "=")
		if !found || !jsontext.Pointer(path).IsValid() || path == "" || len(path) == 1 || entries[path] != nil ||
			outcome != toolspkg.ApprovalApproved {
			return nil, &cmdPaletteAPIError{statusCode: http.StatusBadRequest, payload: contract.CmdPaletteError{
				Error:   approvalEditNotAllowed,
				Message: "Use --set /path=value once per field with --decision approved.",
			}}
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		entries[path] = encoded
	}
	return entries, nil
}

func (c *daemonClient) ListPendingToolApprovals(
	ctx context.Context,
	query url.Values,
) (contract.ToolApprovalListResponse, error) {
	var result contract.ToolApprovalListResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/tools/approvals", query, nil, &result)
	return result, err
}

func newApprovalListCommand(deps commandDeps) *cobra.Command {
	var agent, instance, sessionID, state string
	var options agentInstanceOptions
	cmd := &cobra.Command{
		Use:   cliListVerb,
		Short: "List held actions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			base, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			client, ok := base.(interface {
				ListPendingToolApprovals(context.Context, url.Values) (contract.ToolApprovalListResponse, error)
			})
			if !ok {
				return cliErrorf("cli: command palette client is unavailable")
			}
			cmd.SetContext(withClientAgentShell(cmd.Context(), deps))
			query := url.Values{}
			if agent != "" {
				instances, ok := base.(agentInstancesClient)
				if !ok {
					return cliErrorf(agentInstancesUnavailable)
				}
				scope, err := options.query(cmd, deps, base, configShowKey)
				if err != nil {
					return err
				}
				instance, err = resolveInstanceID(cmd, instances, agent, scope.Get(workspaceSkillSource))
				if err != nil {
					return err
				}
			} else if cmd.Flags().Changed(workspaceSkillSource) || options.global {
				return withCommandExitCode(2, cliErrorf("Specify --agent with --workspace or --global."))
			}
			if instance != "" {
				query.Set("instance_id", instance)
			}
			if sessionID != "" {
				query.Set("session_id", sessionID)
			}
			if state != "" {
				query.Set(cliOutputStateKey, state)
			}
			result, err := client.ListPendingToolApprovals(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeInstanceResult(
				cmd,
				result,
				func() string { return heldActionsText(result.Approvals, agent, time.Now()) },
			)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&agent, "agent", "", "Filter by agent name")
	flags.StringVar(&instance, "instance-id", "", "Filter by agent instance ID")
	flags.StringVar(&sessionID, "session-id", "", "Session ID")
	flags.StringVar(&state, cliOutputStateKey, "", "Filter by state")
	flags.String(workspaceSkillSource, "", "Workspace ID, name, or path")
	flags.BoolVar(&options.global, "global", false, "Use the global scope")
	cmd.MarkFlagsMutuallyExclusive("global", workspaceSkillSource)
	cmd.MarkFlagsMutuallyExclusive("agent", "instance-id")
	configureSingleProfileCommand(cmd, deps)
	return cmd
}

func heldActionsText(rows []contract.ToolApprovalStatusResponse, agent string, now time.Time) string {
	if len(rows) == 0 {
		return humanLabel("No held actions.\n")
	}
	var out strings.Builder
	out.WriteString(humanLabel("ID\tAGENT\tACTION\tWAITS\tEXPIRES\n"))
	for _, row := range rows {
		name := cmp.Or(row.AgentName, agent, row.InstanceID)
		waits, expires := "-", "-"
		if row.RequestedAt != nil {
			end := now
			if row.ResolvedAt != nil {
				end = *row.ResolvedAt
			}
			waits = humanDuration(max(time.Duration(0), end.Sub(*row.RequestedAt)).Round(time.Second).String())
		}
		if row.ExpiresAt != nil {
			expires = fmt.Sprintf(
				humanLabel("in %s"),
				humanDuration(max(time.Duration(0), row.ExpiresAt.Sub(now)).Round(time.Second).String()),
			)
		}
		fmt.Fprintf(
			&out,
			"%s\t%s\t%s\t%s\t%s\n",
			row.ApprovalID,
			name,
			strings.Join(strings.Fields(row.Title), " "),
			waits,
			expires,
		)
	}
	return out.String()
}

// An email list can be one string or an array. Only interpret an array literal
// for a declared list so that a JSON example in a message stays text.
func approvalArrayEdits(
	ctx context.Context,
	client CmdPaletteClient,
	id string,
	edits map[string]json.RawMessage,
) error {
	var status *contract.ToolApprovalStatusResponse
	for path, raw := range edits {
		var text string
		if json.Unmarshal(raw, &text) != nil || !strings.HasPrefix(strings.TrimSpace(text), "[") {
			continue
		}
		var addresses []string
		if json.Unmarshal([]byte(text), &addresses) != nil {
			continue
		}
		if status == nil {
			current, err := client.GetPendingToolApproval(ctx, id)
			if err != nil {
				return err
			}
			status = &current
		}
		for _, field := range status.Editable {
			if field.Path == path && field.Kind == "email_list" {
				edits[path] = json.RawMessage(text)
				break
			}
		}
	}
	return nil
}
