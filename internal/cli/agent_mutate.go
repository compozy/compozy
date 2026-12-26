package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/spf13/cobra"
)

const agentClientInitError = "cli: initialize agent client"

func newAgentCreateCommand(deps commandDeps) *cobra.Command {
	var flags agentDefinitionFlags
	cmd := &cobra.Command{
		Use:   cliNamedCreateUse,
		Short: "Create a global or workspace-local agent definition",
		Long:  "Create a global or workspace-local agent definition through a running CompozyOS daemon.",
		Example: `  compozy agent create pricing_strategist \
    --workspace ~/dev/ad8 \
    --provider claude \
    --model claude-sonnet-5 \
    --reasoning-effort max \
    --prompt "You own pricing strategy." \
    -o json`,
		Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return wrapCLIError(agentClientInitError, err)
			}
			request, err := createAgentRequestFromFlags(cmd, deps, client, args[0], &flags)
			if err != nil {
				return wrapCLIError("cli: build create-agent request", err)
			}
			agent, err := client.CreateAgent(withClientAgentShell(cmd.Context(), deps), request)
			if err != nil {
				return wrapCLIError("cli: create agent", err)
			}
			if err := writeCommandOutput(cmd, agentBundle(&agent)); err != nil {
				return wrapCLIError("cli: write created agent output", err)
			}
			return nil
		},
	}
	cmd.Flags().String(workspaceSkillSource, "", "Override workspace binding (ID, name, or path)")
	addAgentDefinitionFlags(cmd, &flags)
	cmd.Flags().
		StringArrayVar(&flags.mcpServers, "mcp-server", nil, "Attach a configured MCP server by name (repeatable)")
	addAgentFallbackChainFlags(cmd, &flags)
	return cmd
}

func newAgentUpdateCommand(deps commandDeps) *cobra.Command {
	var flags agentDefinitionFlags
	var expectedDigest string
	cmd := &cobra.Command{
		Use:   cliNamedUpdateUse,
		Short: "Update an agent definition for future sessions",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return wrapCLIError(agentClientInitError, err)
			}
			workspace, err := resolveWorkspaceFlagOverride(cmd, deps, client, false)
			if err != nil {
				return wrapCLIError("cli: prepare update workspace", err)
			}
			request, err := updateAgentRequestFromFlags(
				cmd,
				client,
				args[0],
				workspace,
				expectedDigest,
				&flags,
			)
			if err != nil {
				return wrapCLIError("cli: build update-agent request", err)
			}
			agent, err := client.UpdateAgent(withClientAgentShell(cmd.Context(), deps), args[0], request)
			if err != nil {
				return wrapCLIError("cli: update agent", err)
			}
			if err := writeCommandOutput(cmd, agentBundle(&agent)); err != nil {
				return wrapCLIError("cli: write updated agent output", err)
			}
			return nil
		},
	}
	cmd.Flags().String(workspaceSkillSource, "", "Override workspace context (ID, name, or path)")
	cmd.Flags().
		StringArrayVar(&flags.removeMCPServers, "remove-mcp-server", nil, "Detach a saved MCP server by name (repeatable)")
	cmd.Flags().StringVar(&expectedDigest, "expected-digest", "", "Definition digest from the last read")
	addAgentDefinitionFlags(cmd, &flags)
	cmd.Flags().
		StringArrayVar(&flags.mcpServers, "mcp-server", nil, "Attach a configured MCP server by name (repeatable)")
	addAgentFallbackChainFlags(cmd, &flags)
	return cmd
}

func newAgentDeleteCommand(deps commandDeps) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   cliNamedDeleteUse,
		Short: "Durably delete an agent definition",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := confirmAgentDelete(cmd, args[0], yes, deps.inputIsTerminal); err != nil {
				return promptReadError("cli: confirm agent deletion", err)
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return wrapCLIError(agentClientInitError, err)
			}
			workspace, err := resolveWorkspaceFlagOverride(cmd, deps, client, false)
			if err != nil {
				return wrapCLIError("cli: prepare delete workspace", err)
			}
			result, err := client.DeleteAgent(cmd.Context(), args[0], workspace)
			if err != nil {
				return wrapCLIError("cli: delete agent", err)
			}
			if err := writeCommandOutput(cmd, agentDeleteBundle(result)); err != nil {
				return wrapCLIError("cli: write deleted agent output", err)
			}
			return nil
		},
	}
	cmd.Flags().String(workspaceSkillSource, "", "Override workspace context (ID, name, or path)")
	cmd.Flags().BoolVar(&yes, yesFlagName, false, "Confirm durable deletion without prompting")
	return cmd
}

func newAgentDuplicateCommand(deps commandDeps) *cobra.Command {
	var flags agentDefinitionFlags
	var scope string
	cmd := &cobra.Command{
		Use:   "duplicate <source> <new-name>",
		Short: "Duplicate an agent definition without exposing secrets",
		Args:  exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return wrapCLIError(agentClientInitError, err)
			}
			request, err := duplicateAgentRequestFromFlags(cmd, deps, client, args[1], scope, &flags)
			if err != nil {
				return wrapCLIError("cli: build duplicate-agent request", err)
			}
			agent, err := client.DuplicateAgent(withClientAgentShell(cmd.Context(), deps), args[0], request)
			if err != nil {
				return wrapCLIError("cli: duplicate agent", err)
			}
			if err := writeCommandOutput(cmd, agentBundle(&agent)); err != nil {
				return wrapCLIError("cli: write duplicated agent output", err)
			}
			return nil
		},
	}
	cmd.Flags().String(workspaceSkillSource, "", "Override source or target workspace (ID, name, or path)")
	cmd.Flags().StringVar(&scope, "scope", "", "Target scope: global or workspace (default: source origin)")
	addAgentDefinitionFlags(cmd, &flags)
	return cmd
}

func confirmAgentDelete(
	cmd *cobra.Command,
	name string,
	yes bool,
	isTerminal func(io.Reader) bool,
) error {
	if yes {
		return nil
	}
	mode, err := resolveInheritedOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode != OutputHuman {
		return cliErrorf("cli: agent deletion requires --yes for structured output")
	}
	input := cmd.InOrStdin()
	if isTerminal == nil || !isTerminal(input) {
		return cliErrorf("cli: agent deletion requires --yes when stdin is not interactive")
	}
	if _, err := fmt.Fprintf(
		cmd.ErrOrStderr(),
		humanLabel("Delete agent %q? [y/N] "),
		strings.TrimSpace(name),
	); err != nil {
		return wrapCLIError("cli: write agent deletion prompt", err)
	}
	line, err := readPromptLine(cmd.Context(), input, cmd.ErrOrStderr(), "cli: read agent deletion consent")
	if err != nil {
		return err
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	if !promptYes(answer) {
		return cliErrorf("cli: agent deletion declined")
	}
	return nil
}

func agentDeleteBundle(result contract.DeleteAgentResponse) outputBundle {
	return outputBundle{
		jsonValue: result,
		human: func() (string, error) {
			return renderHumanSection("Agent deleted", []keyValue{
				{Label: automationNameValue, Value: result.Name},
				{Label: cliOriginValue, Value: string(result.Origin)},
				{Label: "Unshadowed Origin", Value: stringOrDash(string(result.UnshadowedOrigin))},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject("agent_deleted", []string{
				automationNameKey, cliOriginKey, "unshadowed_origin",
			}, []string{
				result.Name, string(result.Origin), string(result.UnshadowedOrigin),
			}), nil
		},
	}
}

func normalizePublicAgentName(name string) (string, error) {
	name = compozyconfig.NormalizeAgentName(name)
	if err := compozyconfig.ValidateAgentName(name); err != nil {
		return "", err
	}
	return name, nil
}

func validateAgentReasoningEffort(value string) error {
	if err := session.ValidateReasoningEffort(strings.TrimSpace(value)); err != nil {
		return wrapCLIError("cli: invalid agent reasoning effort", err)
	}
	return nil
}

func parseAgentCreateScope(value string) (contract.AgentCreateScope, error) {
	scope := contract.AgentCreateScope(strings.ToLower(strings.TrimSpace(value)))
	switch scope {
	case "", contract.AgentCreateScopeGlobal, contract.AgentCreateScopeWorkspace:
		return scope, nil
	default:
		return "", cliErrorf("cli: invalid agent scope %q", value)
	}
}

func humanAgentValidationError(err error) string {
	if invalid, ok := errors.AsType[*compozyconfig.InvalidAgentNameError](err); ok && invalid.Error() == err.Error() {
		if invalid.Name == "" {
			return humanLabel(invalid.Error())
		}
		return fmt.Sprintf(
			humanLabel("agent name %q must start with a lowercase letter, use only lowercase letters, numbers, "+
				"hyphens, or underscores, and be at most %d characters"),
			invalid.Name, compozyconfig.AgentNameMaxLength,
		)
	}
	if errors.Is(err, compozyconfig.ErrAgentKindInvalid) || errors.Is(err, compozyconfig.ErrAgentKindImmutable) ||
		errors.Is(err, session.ErrInvalidRuntimeOverride) {
		return humanLabel(err.Error())
	}
	if errors.Is(err, compozyconfig.ErrCommandMissingExecutable) {
		message := compozyconfig.ErrCommandMissingExecutable.Error()
		if path, ok := strings.CutSuffix(err.Error(), ": "+message); ok {
			return path + ": " + humanLabel(message)
		}
	}
	return err.Error()
}
