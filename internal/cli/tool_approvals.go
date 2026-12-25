package cli

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/spf13/cobra"
)

func newToolApprovalsCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   observeApprovalsLabel,
		Short: "Manage remembered native-tool approval decisions",
	}
	cmd.AddCommand(newToolApprovalsSetCommand(deps))
	cmd.AddCommand(newToolApprovalsListCommand(deps))
	cmd.AddCommand(newToolApprovalsRevokeCommand(deps))
	return cmd
}

func newToolApprovalsSetCommand(deps commandDeps) *cobra.Command {
	var workspaceID string
	var decision string
	var scope string
	var agentName string
	cmd := &cobra.Command{
		Use:   "set <tool_id>",
		Short: "Set an explicit agent-wide or tool-wide approval decision",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runToolApprovalCommand(cmd, deps, func(client toolApprovalClient) error {
				resolution, ok := commandProfileResolution(cmd)
				if !ok {
					return cliErrorf("cli: profile resolution is required")
				}
				profileID := strings.TrimSpace(resolution.Profile.ID)
				if profileID == "" && resolution.Profile.Name == configDefaultKey {
					profileID = store.DefaultProfileID
				}
				resolvedWorkspaceID, err := resolveToolApprovalWorkspace(
					cmd.Context(),
					cmd,
					deps,
					client,
					workspaceID,
				)
				if err != nil {
					return err
				}
				request := toolspkg.ApprovalGrantSetRequest{
					ToolID:    toolspkg.ToolID(strings.TrimSpace(args[0])),
					Decision:  toolspkg.ApprovalGrantDecision(decision),
					Scope:     toolspkg.ApprovalGrantManagementScope(scope),
					AgentName: agentName,
				}.Normalize()
				if _, err := request.BuildGrant(profileID, resolvedWorkspaceID); err != nil {
					return err
				}
				grant, err := client.SetToolApprovalGrant(
					cmd.Context(),
					resolvedWorkspaceID,
					ToolApprovalGrantSetRequest{
						ToolID:    request.ToolID,
						Decision:  request.Decision,
						Scope:     request.Scope,
						AgentName: request.AgentName,
					},
				)
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, toolApprovalGrantSetBundle(grant))
			})
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "Override workspace (ID, name, or path)")
	cmd.Flags().StringVar(&decision, loopDecisionKey, "", "Remembered decision: allow or reject")
	cmd.Flags().StringVar(&scope, "scope", "", "Wider scope: agent or tool")
	cmd.Flags().StringVar(&agentName, "agent", "", "Agent name required by agent scope")
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func newToolApprovalsListCommand(deps commandDeps) *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   agentListKey,
		Short: "List remembered native-tool approval decisions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runToolApprovalCommand(cmd, deps, func(client toolApprovalClient) error {
				resolvedWorkspaceID, err := resolveToolApprovalWorkspace(
					cmd.Context(),
					cmd,
					deps,
					client,
					workspaceID,
				)
				if err != nil {
					return err
				}
				response, err := client.ListToolApprovalGrants(cmd.Context(), resolvedWorkspaceID)
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, toolApprovalGrantListBundle(response))
			})
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "Override workspace (ID, name, or path)")
	configureProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}

func newToolApprovalsRevokeCommand(deps commandDeps) *cobra.Command {
	var workspaceID string
	cmd := &cobra.Command{
		Use:   "revoke <grant_id>",
		Short: "Revoke one remembered native-tool approval decision",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := strings.TrimSpace(args[0])
			return runToolApprovalCommand(cmd, deps, func(client toolApprovalClient) error {
				resolvedWorkspaceID, err := resolveToolApprovalWorkspace(
					cmd.Context(),
					cmd,
					deps,
					client,
					workspaceID,
				)
				if err != nil {
					return err
				}
				if err := client.RevokeToolApprovalGrant(cmd.Context(), resolvedWorkspaceID, id); err != nil {
					return err
				}
				return writeCommandOutput(cmd, toolApprovalGrantRevokeBundle(resolvedWorkspaceID, id))
			})
		},
	}
	cmd.Flags().StringVar(&workspaceID, "workspace", "", "Override workspace (ID, name, or path)")
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func resolveToolApprovalWorkspace(
	ctx context.Context,
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	workspaceRef string,
) (string, error) {
	resolution, err := resolveCommandWorkspace(
		ctx,
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: workspaceRef},
	)
	if err != nil {
		return "", err
	}
	return resolution.ID, nil
}

func renderToolApprovalExecutionError(err error) (string, bool) {
	if !usePortuguese() || !errors.Is(err, toolspkg.ErrApprovalGrantInvalid) {
		return "", false
	}
	if message, found := portugueseOutput()[err.Error()]; found {
		return humanLabel(humanErrorPrefix) + message, true
	}
	return "", false
}

func toolApprovalGrantListBundle(response ToolApprovalGrantListRecord) outputBundle {
	return listBundle(
		response,
		response.Grants,
		"Remembered Tool Approvals",
		[]string{
			"ID",
			cliProfileHeader,
			toolOperatorToolIDHeader,
			cliAgentHeader,
			"DECISION",
			"ACCESS SCOPE",
			"INPUT DIGEST",
			"LAST USED",
		},
		"tool_approval_grants",
		[]string{
			"id",
			profileNameOutputKey,
			toolOperatorToolIDKey,
			installAgentNameKey,
			loopDecisionKey,
			"access_scope",
			"input_digest",
			"last_used_at",
		},
		func(grant ToolApprovalGrantRecord) []string {
			return []string{
				grant.ID,
				grant.ProfileName,
				grant.ToolID.String(),
				stringOrDash(grant.AgentName),
				humanLabel(string(grant.Decision)),
				stringOrDash(grant.AccessScope),
				stringOrDash(grant.InputDigest),
				humanTime(grant.LastUsedAt),
			}
		},
		func(grant ToolApprovalGrantRecord) []string {
			return []string{
				grant.ID,
				grant.ProfileName,
				grant.ToolID.String(),
				grant.AgentName,
				string(grant.Decision),
				grant.AccessScope,
				grant.InputDigest,
				formatTime(grant.LastUsedAt),
			}
		},
	)
}

func toolApprovalGrantSetBundle(grant ToolApprovalGrantRecord) outputBundle {
	scope := toolToolKey
	if grant.AgentName != "" {
		scope = agentAgentKey
	}
	return outputBundle{
		jsonValue: grant,
		human: func() (string, error) {
			return renderHumanSection("Remembered Tool Approval Set", []keyValue{
				{Label: "Grant ID", Value: grant.ID},
				{Label: authoredContextWorkspaceValue, Value: grant.WorkspaceID},
				{Label: "Tool ID", Value: grant.ToolID.String()},
				{Label: "Decision", Value: humanLabel(string(grant.Decision))},
				{Label: automationScopeValue, Value: humanLabel(scope)},
				{Label: agentOutputLabel, Value: stringOrDash(grant.AgentName)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tool_approval_grant",
				[]string{
					"id", cliWorkspaceIDKey, "tool_id", loopDecisionKey, cliOutputScopeKey, installAgentNameKey,
				},
				[]string{
					grant.ID,
					grant.WorkspaceID,
					grant.ToolID.String(),
					string(grant.Decision),
					scope,
					grant.AgentName,
				},
			), nil
		},
	}
}

func toolApprovalGrantRevokeBundle(workspaceID string, id string) outputBundle {
	payload := struct {
		RevokedID   string `json:"revoked_id"`
		WorkspaceID string `json:"workspace_id"`
	}{RevokedID: id, WorkspaceID: workspaceID}
	return outputBundle{
		jsonValue: payload,
		human: func() (string, error) {
			return renderHumanSection("Remembered Tool Approval Revoked", []keyValue{
				{Label: "Grant ID", Value: id},
				{Label: "Workspace", Value: workspaceID},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"tool_approval_grant_revoked",
				[]string{"revoked_id", cliWorkspaceIDKey},
				[]string{id, workspaceID},
			), nil
		},
	}
}
