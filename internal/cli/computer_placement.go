package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
)

type placementClient interface {
	PreviewComputerPlacement(
		context.Context,
		contract.ComputerPlacementRequest,
	) (contract.ComputerPlacementResponse, error)
}

var _ placementClient = (*daemonClient)(nil)

func (c *daemonClient) PreviewComputerPlacement(
	ctx context.Context,
	req contract.ComputerPlacementRequest,
) (contract.ComputerPlacementResponse, error) {
	var result contract.ComputerPlacementResponse
	err := c.doJSON(ctx, http.MethodPost, contract.ComputersPath+"/placement", nil, req, &result)
	return result, err
}

func newComputerPlacementCommand(deps commandDeps) *cobra.Command {
	var workspace string
	cmd := &cobra.Command{Use: "placement", Short: "Preview the computer for a new session", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			profiles, client, err := profileResolutionClientFromDeps(deps)
			if err != nil {
				return err
			}
			project, err := placementWorkspace(cmd, deps, profiles, client, strings.TrimSpace(workspace))
			if err != nil {
				return err
			}
			preview, ok := client.(placementClient)
			if !ok {
				return cliErrorf("daemon client does not support computer placement")
			}
			result, err := preview.PreviewComputerPlacement(
				cmd.Context(),
				contract.ComputerPlacementRequest{Workspace: project},
			)
			if err != nil {
				if api, ok := errors.AsType[*daemonAPIError](err); ok && api.payload.Code == "no_eligible_computer" {
					format, formatErr := resolveOutputFormat(cmd)
					if formatErr != nil {
						return formatErr
					}
					if format == OutputHuman {
						var lines []string
						for _, id := range slices.Sorted(maps.Keys(api.payload.Details)) {
							lines = append(lines, id+": "+api.payload.Details[id])
						}
						return withCommandExitCode(
							1,
							fmt.Errorf(
								"%s: %s\n%s",
								api.payload.Code,
								humanLabel(api.payload.Error),
								strings.Join(lines, "\n"),
							),
						)
					}
				}
				return withCommandExitCode(1, err)
			}
			return writeCommandOutput(
				cmd,
				outputBundle{jsonValue: result, human: func() (string, error) { return placementTable(result), nil }},
			)
		}}
	cmd.Flags().StringVar(&workspace, workspaceFlagName, "", "Override workspace (ID, name, or path)")
	return cmd
}

func placementWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	profiles profileResolutionClient,
	client workspaceLookupClient,
	ref string,
) (string, error) {
	// The placement route returns candidate states even for an unknown project name or ID.
	if ref != "" && !workspaceRefLooksLikePath(ref) {
		_, err := resolveProfileForWorkspaceWithArchived(
			cmd.Context(), cmd, deps, profiles, workspaceResolution{}, false, false,
		)
		return ref, err
	}
	project, err := resolveCommandWorkspace(
		cmd.Context(), cmd, deps, client, workspaceResolutionRequest{FlagRef: ref},
	)
	return project.ID, err
}

func placementTable(p contract.ComputerPlacementResponse) string {
	preferences := map[int]string{0: "Manual only", 25: "Less often", 50: "Normal", 100: "Prefer"}
	states := map[string]string{
		"selected":                   "Selected",
		"available":                  cliAvailableValue,
		"automatic_limit_reached":    "Full",
		"cpu_busy":                   "High CPU load",
		"memory_busy":                "Low memory",
		"low_disk":                   "Low disk space",
		"on_battery":                 "On battery",
		"manual_only":                "Manual only",
		"computer_offline":           "Offline",
		"computer_disabled":          "Disabled",
		"local_execution_disabled":   "Local execution off",
		"project_not_found":          "Project not found",
		"provider_unavailable":       "Provider unavailable",
		"model_unavailable":          "Model unavailable",
		"agent_unavailable":          "Agent unavailable",
		"skill_unavailable":          "Skill unavailable",
		"mcp_server_unavailable":     "MCP server unavailable",
		"setup_requires_full_access": "Setup requires full access",
		"not_permitted":              "Not permitted",
		"update_required":            "Update required",
		"no_answer":                  "No answer",
	}
	_, headers := humanTableLabels("", []string{"COMPUTER", "AGENTS", "PREFERENCE", "STATE"})
	rows := [][]string{headers}
	for _, c := range p.Candidates {
		agents := "-"
		if c.Agents != nil {
			agents = fmt.Sprintf("%d/%d", c.Agents.Occupied, c.Agents.Limit)
		}
		state, ok := states[c.State]
		if !ok {
			state = c.State
		}
		state = humanLabel(state)
		if c.ComputerID == localComputer {
			state += " " + humanLabel("(this computer)")
		}
		preference, ok := preferences[c.Preference]
		if !ok {
			preference = fmt.Sprint(c.Preference)
		}
		rows = append(rows, []string{c.Name, agents, humanLabel(preference), state})
	}
	rows = singleLineHumanTableRows(rows)
	widths := humanTableColumnWidths(rows)
	var table strings.Builder
	for _, row := range rows {
		writeHumanTableRow(&table, row, widths)
	}
	return fmt.Sprintf(
		"%s: %s\n%s\n\n%s",
		humanLabel("Auto"),
		p.Name,
		p.Message,
		strings.TrimSuffix(table.String(), "\n"),
	)
}
