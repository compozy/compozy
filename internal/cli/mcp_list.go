package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/spf13/cobra"
)

type runtimeMCPClient interface {
	ListRuntimeMCPServers(context.Context, string, string, string) (contract.RuntimeMCPServersResponse, error)
}

func (c *daemonClient) ListRuntimeMCPServers(
	ctx context.Context,
	workspace, profile, runtime string,
) (contract.RuntimeMCPServersResponse, error) {
	query := url.Values{}
	if workspace != "" {
		query.Set("workspace_id", workspace)
		query.Set("scope", "workspace")
	}
	if profile != "" {
		query.Set(profileFlagName, profile)
	}
	if runtime != "" {
		query.Set("runtime", runtime)
	}
	var result contract.RuntimeMCPServersResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/settings/runtime-mcp-servers", query, nil, &result)
	return result, err
}

func newMCPListCommand(deps commandDeps) *cobra.Command {
	var runtime, workspace string
	var compozyOnly, runtimeOnly bool
	cmd := &cobra.Command{Use: agentListKey, Short: "List CompozyOS and runtime MCP servers", Args: cobra.NoArgs}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if compozyOnly && runtimeOnly {
			return cliErrorf("--compozy-only and --runtime-only cannot be combined")
		}
		client, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		if workspace != "" {
			resolution, err := resolveCommandWorkspace(
				cmd.Context(),
				cmd,
				deps,
				client,
				workspaceResolutionRequest{FlagRef: workspace},
			)
			if err != nil {
				return err
			}
			workspace = resolution.ID
		}
		result := contract.MCPListResponse{
			CompozyServers: []contract.SettingsMCPServerItemPayload{},
			Runtimes:       []runtimemcp.Snapshot{},
		}
		if !compozyOnly {
			reader, ok := client.(runtimeMCPClient)
			if !ok {
				return cliErrorf("runtime MCP inventory client unavailable")
			}
			inventory, err := reader.ListRuntimeMCPServers(cmd.Context(), workspace, "", runtime)
			if err != nil {
				return err
			}
			result.Runtimes = inventory.Runtimes
		}
		if !runtimeOnly && runtime == "" {
			scope := contract.SettingsLayeredScopeUser
			if workspace != "" {
				scope = contract.SettingsLayeredScopeWorkspace
			}
			collection, err := client.ListSettingsMCPServers(cmd.Context(), scope, workspace, "", MCPServerStatusLive)
			if err != nil {
				return err
			}
			result.CompozyServers = collection.MCPServers
		}
		return writeCommandOutput(cmd, mcpListBundle(result))
	}
	cmd.Flags().StringVar(&runtime, "runtime", "", "Filter by runtime ID")
	cmd.Flags().StringVar(&workspace, workspaceSkillSource, "", "Workspace ID, name, or path")
	cmd.Flags().BoolVar(&compozyOnly, "compozy-only", false, "Show only CompozyOS servers")
	cmd.Flags().BoolVar(&runtimeOnly, "runtime-only", false, "Show only runtime servers")
	return cmd
}

func mcpListBundle(result contract.MCPListResponse) outputBundle {
	return outputBundle{
		jsonValue: result,
		json:      func(cmd *cobra.Command) error { return writeJSONWithoutWorkspaceResolution(cmd, result) },
		jsonl:     func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
		human: func() (string, error) {
			return renderMCPInventory(result), nil
		},
		toon: func() (string, error) {
			rows := [][]string{}
			for i := range result.CompozyServers {
				s := &result.CompozyServers[i]
				rows = append(
					rows,
					[]string{"compozy", s.Name, string(s.Scope), s.Transport, "", "", strconv.FormatBool(s.Disabled)},
				)
			}
			for _, group := range result.Runtimes {
				for _, s := range group.Servers {
					rows = append(
						rows,
						[]string{group.Runtime, s.Name, s.Scope, s.Transport, s.Approval, s.SourceLabel, ""},
					)
				}
			}
			return renderToonArray(
				"mcp_servers",
				[]string{
					"runtime",
					automationNameKey,
					"scope",
					"transport",
					"approval",
					cmdPaletteSourceFlag,
					daemonDisabledKey,
				},
				rows,
			), nil
		},
	}
}

func renderMCPInventory(result contract.MCPListResponse) string {
	var out strings.Builder
	if len(result.CompozyServers) > 0 {
		fmt.Fprintf(&out, "COMPOZYOS · %s\n", mcpServerCount(len(result.CompozyServers)))
		for i := range result.CompozyServers {
			s := &result.CompozyServers[i]
			state := ""
			if s.Disabled {
				state = "  " + humanLabel("Off")
			}
			fmt.Fprintf(&out, "  %-24s %-10s %-8s%s\n", s.Name, mcpScopeLabel(string(s.Scope)), s.Transport, state)
		}
	}
	for i := range result.Runtimes {
		group := &result.Runtimes[i]
		fmt.Fprintf(&out, "\n%s · %s\n", strings.ToUpper(group.DisplayName), mcpServerCount(len(group.Servers)))
		if group.ReadError != "" {
			fmt.Fprintln(&out, mcpInventoryReadError(group.ReadError))
		}
		for j := range group.Servers {
			s := &group.Servers[j]
			state := "—"
			switch {
			case !s.EnabledInRuntime:
				state = fmt.Sprintf(humanLabel("Off in %s"), group.DisplayName)
			case s.AlsoInCompozy:
				state = humanLabel("Also in CompozyOS")
			case s.Approval == statusOTelPending:
				state = humanLabel("Waiting for approval")
			}
			fmt.Fprintf(
				&out,
				"  %-24s %-10s %-8s %-24s %s\n",
				s.Name,
				mcpScopeLabel(s.Scope),
				s.Transport,
				state,
				s.SourceLabel,
			)
		}
		for _, note := range group.Notes {
			fmt.Fprintf(&out, "  %s\n", humanState("mcp_note.", note))
		}
	}
	return out.String()
}

func mcpServerCount(count int) string {
	return humanQuantity(int64(count), "1 server", "%s servers")
}

func mcpScopeLabel(scope string) string {
	return humanState("mcp_scope.", scope)
}

func mcpInventoryReadError(message string) string {
	if !usePortuguese() {
		return message
	}
	tail, ok := strings.CutPrefix(message, "Couldn't read ")
	location, reason, found := strings.CutLast(tail, ": ")
	if !ok || !found {
		return message
	}
	detail, known := portugueseOutput()["mcp_read."+reason]
	if !known {
		return message
	}
	return fmt.Sprintf(humanLabel("Couldn't read %s: %s"), location, detail)
}
