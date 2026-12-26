package cli

import (
	"cmp"
	"fmt"
	"io"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	mcpHomeIsolated = "isolated"
	mcpHomeOperator = "operator"
	mcpHomeCustom   = "custom"
)

func newMCPAllowCommand(deps commandDeps) *cobra.Command {
	var workspaceRef, digest string
	var revoke bool
	cmd := &cobra.Command{
		Use:   "allow <server>",
		Short: "Allow or revoke an exact project MCP definition",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			resolved, err := resolveCommandWorkspace(
				cmd.Context(),
				cmd,
				deps,
				client,
				workspaceResolutionRequest{FlagRef: workspaceRef},
			)
			if err != nil {
				return err
			}
			if resolved.ID == "" {
				return cliErrorf("cli: --workspace is required")
			}

			approvalClient, ok := client.(MCPApprovalClient)
			if !ok {
				return cliErrorf("cli: MCP approvals are unavailable")
			}
			profiles, _, err := profileResolutionClientFromDeps(deps)
			if err != nil {
				return err
			}
			lens, err := resolveCommandProfile(cmd.Context(), cmd, deps, profiles, client)
			if err != nil {
				return err
			}
			profile := lens.Profile.Name
			label := resolved.Name
			if label == "" {
				label = resolved.ID
			}

			body := contract.SettingsMCPApprovalRequest{
				WorkspaceID:      resolved.ID,
				Profile:          profile,
				DefinitionDigest: digest,
			}
			if !revoke && body.DefinitionDigest == "" {
				if err := resolveMCPApprovalDigest(cmd, client, args[0], &body); err != nil {
					return err
				}
			}
			result, err := approvalClient.SetSettingsMCPApproval(cmd.Context(), args[0], body, revoke)
			if err != nil {
				return err
			}
			if revoke {
				result.Approval = contract.SettingsMCPApprovalPayload{
					ServerName:  args[0],
					WorkspaceID: body.WorkspaceID,
					Profile:     profile,
					State:       "waiting",
				}
			}
			return writeMCPApprovalOutput(cmd, result, args[0], label, profile, revoke)
		},
	}
	cmd.Flags().StringVar(&workspaceRef, workspaceSkillSource, "", "Project workspace (ID, name, or path)")
	cmd.Flags().StringVar(&digest, "digest", "", "Approve only this definition digest")
	cmd.Flags().BoolVar(&revoke, "revoke", false, "Revoke project MCP consent")
	return cmd
}

func resolveMCPApprovalDigest(
	cmd *cobra.Command, client DaemonClient, name string, body *contract.SettingsMCPApprovalRequest,
) error {
	format, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	scope := contract.SettingsLayeredScopeProfile
	collection, listErr := client.ListSettingsMCPServers(
		cmd.Context(),
		scope,
		body.WorkspaceID,
		body.Profile,
		MCPServerStatusCached,
	)
	if listErr != nil {
		return listErr
	}
	matches := 0
	for i := range collection.MCPServers {
		server := &collection.MCPServers[i]
		if server.Name != name || server.Owner != "" && server.Owner != "manual" {
			continue
		}
		matches++
		if matches > 1 {
			return cliErrorf("cli: multiple MCP declarations named %s; use --digest to select the observed definition",
				name,
			)
		}
		body.DefinitionDigest = server.Approval.DefinitionDigest
		if _, err := fmt.Fprintf(
			cmd.ErrOrStderr(),
			"%s · %s · %s %v\n",
			server.Name,
			server.Transport,
			server.Command,
			server.Args,
		); err != nil {
			return err
		}
		if err := writeMCPLaunch(cmd.ErrOrStderr(), format, server.Launch); err != nil {
			return err
		}
	}
	return nil
}

// writeMCPLaunch shows the folder and the home that a stdio server gets at its next start.
func writeMCPLaunch(out io.Writer, format OutputFormat, launch *contract.SettingsMCPLaunchPayload) error {
	if launch == nil {
		return nil
	}
	home := format.label("a private folder of this server")
	switch launch.Home {
	case mcpHomeOperator:
		home = format.label("your home folder")
	case mcpHomeCustom:
		home = format.label("a folder that the definition selects")
	}
	if launch.HomeFolder != "" {
		home = fmt.Sprintf("%s (%s)", home, launch.HomeFolder)
	}
	_, err := fmt.Fprintf(
		out, format.label("  Folder: %s\n  Home: %s\n"), cmp.Or(launch.FolderError, launch.Folder), home,
	)
	return err
}

func formatMCPApprovalOutput(name, label, profile string, revoke bool) string {
	message := "Allowed %s in %s for profile %s. Sessions can use it from their next message.\n"
	if revoke {
		message = "Revoked %s in %s for profile %s. Its tools stop working on the next call.\n"
	}
	return fmt.Sprintf(humanLabel(message), name, label, profile)
}

func writeMCPApprovalOutput(
	cmd *cobra.Command, result contract.SettingsMCPApprovalResponse, name, label, profile string, revoke bool,
) error {
	return writeCommandOutput(cmd, outputBundle{jsonValue: result,
		jsonl: func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
		toon: func() (string, error) {
			return renderToonObject(
				"approval",
				[]string{"server_name", automationWorkspaceIDKey, profileFlagName, appTokenStateFlag},
				[]string{
					result.Approval.ServerName,
					result.Approval.WorkspaceID,
					result.Approval.Profile,
					result.Approval.State,
				},
			), nil
		}, human: func() (string, error) {
			return formatMCPApprovalOutput(name, label, profile, revoke), nil
		}})
}
