package cli

import (
	"errors"
	"fmt"
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/spf13/cobra"
)

const (
	automationAgentFlag            = "agent"
	automationLoopFlag             = "loop"
	automationLoopWorkspaceFlag    = "loop-workspace"
	automationLoopInputFlag        = "loop-input"
	automationLoopInputMappingFlag = "loop-input-mapping"
	automationLoopInputCommandFlag = "loop-input-command"
)

type automationCreateTargetInput struct {
	TargetKind            string
	TargetInstance        string
	AgentName             string
	Prompt                string
	LoopName              string
	LoopWorkspaceRef      string
	LoopInputFlags        []string
	LoopInputMappingFlags []string
	LoopInputCommand      string
}

type automationCreateTarget struct {
	InstanceScope string
	Kind          automationpkg.TargetKind
	AgentName     string
	Prompt        string
	LoopTarget    *automationpkg.LoopTarget
}

func bindAutomationCreateTargetFlags(
	cmd *cobra.Command,
	input *automationCreateTargetInput,
	allowInputMapping bool,
) {
	cmd.Flags().StringVar(
		&input.AgentName,
		automationAgentFlag,
		"",
		"Agent definition name; choose either --agent or --loop",
	)
	cmd.Flags().StringVar(
		&input.Prompt,
		automationPromptKey,
		"",
		"Agent prompt body; must be empty for Loop targets",
	)
	cmd.Flags().StringVar(
		&input.LoopName,
		automationLoopFlag,
		"",
		"Loop name; choose either --loop or --agent",
	)
	cmd.Flags().StringVar(
		&input.LoopWorkspaceRef,
		automationLoopWorkspaceFlag,
		"",
		"Workspace that owns the Loop; required for global automation",
	)
	cmd.Flags().StringArrayVar(
		&input.LoopInputFlags,
		automationLoopInputFlag,
		nil,
		"Static Loop input as key=value; repeat for multiple inputs",
	)
	cmd.Flags().StringVar(
		&input.LoopInputCommand,
		automationLoopInputCommandFlag,
		"",
		"Resolve Loop inputs at each fire by running a shell command in the workspace",
	)
	if allowInputMapping {
		cmd.Flags().StringVar(
			&input.TargetInstance,
			"target-instance",
			"",
			"Always-on agent name, not an instance ID, whose check receives the event",
		)
		cmd.Flags().StringArrayVar(
			&input.LoopInputMappingFlags,
			automationLoopInputMappingFlag,
			nil,
			"Loop input mapping as key=template; repeat for multiple mappings",
		)
	}
}

func buildAutomationCreateTarget(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	scope automationpkg.Scope,
	scopeWorkspaceID string,
	input automationCreateTargetInput,
	allowInputMapping bool,
) (automationCreateTarget, error) {
	if err := validateJobTargetFlags(input); err != nil {
		return automationCreateTarget{}, err
	}
	if input.TargetKind == string(automationpkg.TargetKindAgentInstance) {
		input.TargetInstance = input.AgentName
		return buildAutomationInstanceTarget(scope, scopeWorkspaceID, input)
	}
	if input.TargetInstance != "" {
		if !allowInputMapping {
			return automationCreateTarget{}, errors.New(
				"cli: use --target-kind agent_instance and --agent for a scheduled job",
			)
		}
		if input.AgentName != "" {
			return automationCreateTarget{}, errors.New("cli: --target-instance cannot be combined with --agent")
		}
		if input.LoopName != "" {
			return automationCreateTarget{}, errors.New("cli: --target-instance cannot be combined with --loop")
		}
		return buildAutomationInstanceTarget(scope, scopeWorkspaceID, input)
	}
	agentName := strings.TrimSpace(input.AgentName)
	loopName := strings.TrimSpace(input.LoopName)
	switch {
	case agentName != "" && loopName != "":
		return automationCreateTarget{}, errors.New("cli: --agent and --loop cannot be combined")
	case agentName != "":
		return buildAutomationAgentTarget(agentName, input)
	case loopName != "":
		return buildAutomationLoopTarget(
			cmd,
			deps,
			client,
			scope,
			scopeWorkspaceID,
			loopName,
			input,
			allowInputMapping,
		)
	case automationLoopTargetOptionsPresent(input):
		return automationCreateTarget{}, errors.New("cli: --loop is required when Loop target flags are set")
	default:
		return automationCreateTarget{}, errors.New("cli: either --agent or --loop is required")
	}
}

func validateJobTargetFlags(input automationCreateTargetInput) error {
	switch automationpkg.TargetKind(input.TargetKind) {
	case "":
		return nil
	case automationpkg.TargetKindAgentInstance:
		if strings.TrimSpace(input.AgentName) == "" || input.LoopName != "" || input.TargetInstance != "" {
			return errors.New(
				"cli: --target-kind agent_instance requires --agent and excludes --loop and --target-instance",
			)
		}
	case automationpkg.TargetKindAgent:
		if input.AgentName == "" {
			return errors.New("cli: --target-kind agent requires --agent")
		}
	case automationpkg.TargetKindLoop:
		if input.LoopName == "" {
			return errors.New("cli: --target-kind loop requires --loop")
		}
	default:
		return errors.New("cli: --target-kind must be agent, agent_instance or loop")
	}
	return nil
}

// buildAutomationInstanceTarget targets an always-on agent by name. The prompt is an optional
// instruction for its check; the daemon rejects an instance ID in place of the agent name.
func buildAutomationInstanceTarget(
	scope automationpkg.Scope,
	scopeWorkspaceID string,
	input automationCreateTargetInput,
) (automationCreateTarget, error) {
	if automationLoopTargetOptionsPresent(input) {
		return automationCreateTarget{}, errors.New("cli: Loop target flags cannot be used with --target-instance")
	}
	target := automationCreateTarget{
		Kind:          automationpkg.TargetKindAgentInstance,
		AgentName:     strings.TrimSpace(input.TargetInstance),
		Prompt:        strings.TrimSpace(input.Prompt),
		InstanceScope: scopeWorkspaceID,
	}
	if scope == automationpkg.AutomationScopeGlobal {
		target.InstanceScope = layoutProfileScopeGlobal
	}
	return target, nil
}

func buildAutomationAgentTarget(
	agentName string,
	input automationCreateTargetInput,
) (automationCreateTarget, error) {
	if automationLoopTargetOptionsPresent(input) {
		return automationCreateTarget{}, errors.New("cli: Loop target flags cannot be used with --agent")
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return automationCreateTarget{}, errors.New("cli: --prompt is required with --agent")
	}
	return automationCreateTarget{
		Kind:      automationpkg.TargetKindAgent,
		AgentName: agentName,
		Prompt:    prompt,
	}, nil
}

func buildAutomationLoopTarget(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	scope automationpkg.Scope,
	scopeWorkspaceID string,
	loopName string,
	input automationCreateTargetInput,
	allowInputMapping bool,
) (automationCreateTarget, error) {
	if strings.TrimSpace(input.AgentName) != "" || strings.TrimSpace(input.Prompt) != "" ||
		cmd.Flags().Changed(automationPromptKey) {
		return automationCreateTarget{}, errors.New("cli: --agent and --prompt must be empty with --loop")
	}
	if !allowInputMapping && len(input.LoopInputMappingFlags) > 0 {
		return automationCreateTarget{}, errors.New("cli: scheduled Loop targets do not support input mapping")
	}
	workspaceID, err := resolveAutomationLoopWorkspace(
		cmd,
		deps,
		client,
		scope,
		scopeWorkspaceID,
		input.LoopWorkspaceRef,
	)
	if err != nil {
		return automationCreateTarget{}, err
	}
	inputs, err := parseAutomationLoopInputs(input.LoopInputFlags)
	if err != nil {
		return automationCreateTarget{}, err
	}
	inputCommand, err := parseAutomationLoopInputCommand(input.LoopInputCommand)
	if err != nil {
		return automationCreateTarget{}, err
	}
	inputMapping, err := parseAutomationLoopInputMappings(input.LoopInputMappingFlags)
	if err != nil {
		return automationCreateTarget{}, err
	}
	return automationCreateTarget{
		Kind: automationpkg.TargetKindLoop,
		LoopTarget: &automationpkg.LoopTarget{
			WorkspaceID:  workspaceID,
			LoopName:     loopName,
			Inputs:       inputs,
			InputMapping: inputMapping,
			InputCommand: inputCommand,
		},
	}, nil
}

func automationLoopTargetOptionsPresent(input automationCreateTargetInput) bool {
	return strings.TrimSpace(input.LoopWorkspaceRef) != "" ||
		len(input.LoopInputFlags) > 0 ||
		len(input.LoopInputMappingFlags) > 0 ||
		strings.TrimSpace(input.LoopInputCommand) != ""
}

func parseAutomationLoopInputCommand(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	command := strings.TrimSpace(raw)
	if command == "" {
		return "", errors.New("cli: --loop-input-command must not be blank")
	}
	return command, nil
}

func resolveAutomationLoopWorkspace(
	cmd *cobra.Command,
	deps commandDeps,
	client workspaceLookupClient,
	scope automationpkg.Scope,
	scopeWorkspaceID string,
	workspaceRef string,
) (string, error) {
	trimmedRef := strings.TrimSpace(workspaceRef)
	if scope == automationpkg.AutomationScopeGlobal && trimmedRef == "" {
		return "", errors.New("cli: --loop-workspace is required for a global Loop target")
	}
	if trimmedRef == "" {
		return strings.TrimSpace(scopeWorkspaceID), nil
	}
	resolution, err := resolveCommandWorkspace(
		cmd.Context(),
		cmd,
		deps,
		client,
		workspaceResolutionRequest{FlagRef: trimmedRef},
	)
	if err != nil {
		return "", fmt.Errorf("cli: resolve Loop workspace: %w", err)
	}
	if scope == automationpkg.AutomationScopeWorkspace && resolution.ID != strings.TrimSpace(scopeWorkspaceID) {
		return "", errors.New("cli: --loop-workspace must match the workspace automation scope")
	}
	return resolution.ID, nil
}

func parseAutomationLoopInputs(flags []string) (map[string]any, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	values := make(map[string]any, len(flags))
	for _, flag := range flags {
		key, rawValue, err := splitLoopKeyValue(flag)
		if err != nil {
			return nil, fmt.Errorf("cli: parse --loop-input: %w", err)
		}
		if _, exists := values[key]; exists {
			return nil, fmt.Errorf("cli: duplicate --loop-input key %q", key)
		}
		values[key] = parseLoopValue(rawValue)
	}
	return values, nil
}

func parseAutomationLoopInputMappings(flags []string) (map[string]string, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	values := make(map[string]string, len(flags))
	for _, flag := range flags {
		key, value, err := splitLoopKeyValue(flag)
		if err != nil {
			return nil, fmt.Errorf("cli: parse --loop-input-mapping: %w", err)
		}
		if _, exists := values[key]; exists {
			return nil, fmt.Errorf("cli: duplicate --loop-input-mapping key %q", key)
		}
		values[key] = value
	}
	return values, nil
}
