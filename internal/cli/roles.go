package cli

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/spf13/cobra"
)

const rolesListCommandUse = "list"
const disabledProviderMessage = "provider %q is disabled; enable it in Settings → Providers or run " +
	"`compozy config set providers.%s.enabled true`"

func newRolesCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "roles",
		Short: "Inspect effective background role configuration",
	}
	cmd.AddCommand(newRolesListCommand(deps))
	cmd.AddCommand(newRolesShowCommand(deps))
	return cmd
}

func newRolesListCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   rolesListCommandUse,
		Short: "List effective background roles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			query, err := roleQueryFromCommand(cmd, deps, client)
			if err != nil {
				return err
			}
			roles, err := client.ListRoles(cmd.Context(), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, roleListBundle(roles))
		},
	}
	cmd.Flags().String("workspace", "", "Override workspace context (ID, name, or path)")
	addWideTableFlag(cmd)
	return cmd
}

func newRolesShowCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show <role>",
		Short: "Show one effective background role",
		Long: "Show one effective background role. The fallback_chain table lists each route's " +
			"provider, model, reasoning_effort, and command (the route's account; empty inherits " +
			"the agent or provider command). JSON output also carries command_fingerprint.",
		Example: `  compozy roles show auto_title
  compozy roles show auto_title -o json`,
		Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			query, err := roleQueryFromCommand(cmd, deps, client)
			if err != nil {
				return err
			}
			role, err := client.GetRole(cmd.Context(), args[0], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, roleBundle(role))
		},
	}
	cmd.Flags().String("workspace", "", "Override workspace context (ID, name, or path)")
	return cmd
}

func roleQueryFromCommand(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
) (RoleQuery, error) {
	workspace, err := commandWorkspaceFlag(cmd)
	if err != nil {
		return RoleQuery{}, err
	}
	resolution, resolved, err := resolveContextualCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspace,
	)
	if err != nil {
		return RoleQuery{}, err
	}
	if !resolved {
		return RoleQuery{}, nil
	}
	return RoleQuery{Workspace: resolution.ID}, nil
}

func roleListBundle(roles []RoleRecord) outputBundle {
	return listBundle(
		roles,
		roles,
		"Roles",
		[]string{
			roleOutputLabel,
			automationEnabledValue,
			"Resolution",
			agentOutputLabel,
			agentKernelProviderValue,
			agentKernelModelValue,
			"Diagnostics",
		},
		"roles",
		[]string{
			"role",
			cliEnabledKey,
			"resolution_mode",
			agentAgentKey,
			cliProviderKey,
			agentModelKey,
			"diagnostic_count",
		},
		OutputHuman.roleListValues,
		OutputToon.roleListValues,
	)
}

func (format OutputFormat) roleListValues(role RoleRecord) []string {
	return []string{
		role.Role,
		format.label(strconv.FormatBool(role.Enabled)),
		format.roleResolution(role.ResolutionMode),
		roleStatusValue(role.Agent),
		roleStatusValue(role.Provider),
		roleStatusValue(role.Model),
		format.count(len(role.Diagnostics)),
	}
}

func (format OutputFormat) roleResolution(mode contract.RoleResolutionMode) string {
	if format == OutputHuman {
		return humanState("role_resolution.", string(mode))
	}
	return string(mode)
}

func roleBundle(role RoleRecord) outputBundle {
	return outputBundle{
		jsonValue: role,
		human: func() (string, error) {
			summary := renderHumanSection(roleOutputLabel, []keyValue{
				{Label: roleOutputLabel, Value: role.Role},
				{Label: automationEnabledValue, Value: humanBool(role.Enabled)},
				{Label: "Resolution", Value: OutputHuman.roleResolution(role.ResolutionMode)},
				{Label: agentOutputLabel, Value: stringOrDash(roleStatusValue(role.Agent))},
				{Label: agentKernelProviderValue, Value: stringOrDash(roleStatusValue(role.Provider))},
				{Label: agentKernelModelValue, Value: stringOrDash(roleStatusValue(role.Model))},
				{Label: "Reasoning Effort", Value: stringOrDash(humanLabel(roleStatusValue(role.ReasoningEffort)))},
				{Label: "Timeout", Value: stringOrDash(humanDuration(roleStatusValue(role.Timeout)))},
				{Label: "Diagnostics", Value: OutputHuman.count(len(role.Diagnostics))},
			})
			return renderHumanBlocks(
				summary,
				renderHumanTable(
					"Fallback Chain",
					[]string{"Provider", "Model", "Reasoning Effort", "Command"},
					OutputHuman.roleFallbackRows(role),
				),
				renderHumanTable(
					"Provenance",
					[]string{cliFieldValue, authoredContextSourceValue},
					OutputHuman.roleProvenanceRows(role),
				),
				renderHumanTable(
					"Diagnostics",
					[]string{"Code", lifecycleMessageValue, authoredContextAgentValue},
					OutputHuman.roleDiagnosticRows(role),
				),
			), nil
		},
		toon: func() (string, error) {
			roleHeader := renderToonObject("role", []string{
				"role",
				cliEnabledKey,
				"resolution_mode",
				agentAgentKey,
				cliProviderKey,
				agentModelKey,
				"reasoning_effort",
				cliTimeoutKey,
			}, []string{
				role.Role,
				strconv.FormatBool(role.Enabled),
				string(role.ResolutionMode),
				roleStatusValue(role.Agent),
				roleStatusValue(role.Provider),
				roleStatusValue(role.Model),
				roleStatusValue(role.ReasoningEffort),
				roleStatusValue(role.Timeout),
			})
			return renderHumanBlocks(
				roleHeader,
				renderToonArray(
					"fallback_chain",
					[]string{cliProviderKey, agentKernelModelKey, "reasoning_effort", agentCommandKey},
					OutputToon.roleFallbackRows(role),
				),
				renderToonArray(
					"provenance",
					[]string{cliFieldKey, automationSourceKey},
					OutputToon.roleProvenanceRows(role),
				),
				renderToonArray(
					"diagnostics",
					[]string{cliCodeKey, clientMessageKey, agentAgentKey},
					OutputToon.roleDiagnosticRows(role),
				),
			), nil
		},
	}
}

func (format OutputFormat) roleFallbackRows(role RoleRecord) [][]string {
	rows := make([][]string, 0, len(role.FallbackChain))
	for _, fallback := range role.FallbackChain {
		rows = append(
			rows,
			[]string{fallback.Provider, fallback.Model, format.label(fallback.ReasoningEffort), fallback.Command},
		)
	}
	return rows
}

func (format OutputFormat) roleProvenanceRows(role RoleRecord) [][]string {
	fields := slices.Sorted(maps.Keys(role.Provenance))
	rows := make([][]string, 0, len(fields))
	for _, field := range fields {
		source := role.Provenance[field]
		if format == OutputHuman {
			source = humanState("role_source.", source)
		}
		rows = append(rows, []string{field, source})
	}
	return rows
}

func (format OutputFormat) roleDiagnosticRows(role RoleRecord) [][]string {
	rows := make([][]string, 0, len(role.Diagnostics))
	for _, diagnostic := range role.Diagnostics {
		message := diagnostic.Message
		if format == OutputHuman && usePortuguese() {
			message = humanRoleDiagnostic(diagnostic)
		}
		rows = append(rows, []string{diagnostic.Code, message, diagnostic.Agent})
	}
	return rows
}

func humanRoleDiagnostic(diagnostic contract.RoleDiagnostic) string {
	switch diagnostic.Code {
	case contract.CodeRoleAgentNotFound:
		const missingAgent = "Agent %q is not available"
		if diagnostic.Message == fmt.Sprintf(missingAgent, diagnostic.Agent) {
			return fmt.Sprintf(humanLabel(missingAgent), diagnostic.Agent)
		}
	case contract.CodeProviderDisabled:
		var provider string
		if _, err := fmt.Sscanf(diagnostic.Message, "provider %q", &provider); err != nil {
			return diagnostic.Message
		}
		disabled := compozyconfig.ProviderDisabledError{Provider: provider}
		if diagnostic.Message == disabled.Error() {
			return fmt.Sprintf(humanLabel(disabledProviderMessage), provider, provider)
		}
	}
	return diagnostic.Message
}

func roleStatusValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
