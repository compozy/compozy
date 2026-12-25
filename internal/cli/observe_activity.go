package cli

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

func newObserveActivityCommand(deps commandDeps) *cobra.Command {
	var query PermissionRollupQuery
	cmd := &cobra.Command{
		Use: "activity", Short: "Show daily permission decisions by agent",
		Example: "  compozy observe activity --days 7 --unattended -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if query.Days < 1 || query.Days > 90 {
				return cliErrorf("--days must be between 1 and 90")
			}
			query.Agent = strings.TrimSpace(query.Agent)
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			response, err := client.PermissionRollup(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				listBundle(
					response,
					response.Rollups,
					"Daily Permission Decisions",
					[]string{"DAY", cliAgentHeader, "DECISION", "COUNT"},
					"rollups",
					[]string{"day", "agent_name", loopDecisionKey, marketplaceCategoryCountKey},
					OutputHuman.permissionRollupRow,
					OutputToon.permissionRollupRow,
				),
			)
		},
	}
	cmd.Flags().IntVar(&query.Days, "days", 30, "UTC calendar days including today (1–90)")
	cmd.Flags().StringVar(&query.Agent, "agent", "", "Filter by agent name")
	cmd.Flags().
		BoolVar(&query.Unattended, "unattended", false, "Include only automation, daemon and extension initiators")
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func (format OutputFormat) permissionRollupRow(item contract.PermissionDailyRollupPayload) []string {
	day := item.Day
	if format == OutputHuman {
		day = humanDateOnly(day)
	}
	return []string{day, item.AgentName, format.label(item.Decision), format.number(item.Count)}
}
