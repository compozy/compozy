package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/frontmatter"
	hookspkg "github.com/compozy/compozy/internal/hooks"
)

// EditAgentDefFile rewrites one AGENT.md frontmatter block while preserving the prompt body.
func EditAgentDefFile(path string, mutate func(*AgentDef) error) (agent AgentDef, err error) {
	if strings.TrimSpace(path) == "" {
		return AgentDef{}, fmt.Errorf("config: agent file path is required")
	}
	if mutate == nil {
		return AgentDef{}, fmt.Errorf("config: agent mutate callback is required")
	}

	directory, name, err := fileutil.OpenParentDirectory(path)
	if err != nil {
		return AgentDef{}, fmt.Errorf("open agent file parent %q: %w", path, err)
	}
	defer func() {
		if closeErr := directory.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close agent file parent %q: %w", path, closeErr))
		}
	}()
	return editAgentDefFileInDirectory(directory, name, path, mutate)
}

func editAgentDefFileInDirectory(
	directory *fileutil.Directory,
	name string,
	path string,
	mutate func(*AgentDef) error,
) (AgentDef, error) {
	content, _, err := directory.ReadRegularFile(name)
	if err != nil {
		return AgentDef{}, fmt.Errorf("read agent file %q: %w", path, err)
	}
	parts, err := frontmatter.Split(content)
	if err != nil {
		return AgentDef{}, fmt.Errorf("parse agent file %q: %w", path, wrapFrontmatterError(err))
	}

	var parsed parsedAgentDef
	if err := decodeAgentFrontmatter(parts.Metadata, &parsed); err != nil {
		return AgentDef{}, fmt.Errorf("parse agent file %q: %w", path, err)
	}

	if parsed.Kind == retiredAgentKind {
		parsed.Kind = AgentKindAlwaysOn
	}
	agent, err := agentDefFromParsedFile(path, parts, parsed)
	if err != nil {
		return AgentDef{}, err
	}
	originalAgentName := agent.Name
	originalKind := agent.EffectiveKind()
	originalAppearance := CloneAgentAppearance(agent.Appearance)

	if err := mutate(&agent); err != nil {
		return AgentDef{}, err
	}
	if err := agent.ValidateIdentity(); err != nil {
		return AgentDef{}, err
	}
	if agent.EffectiveKind() != originalKind {
		return AgentDef{}, ErrAgentKindImmutable
	}
	if !EqualAgentAppearance(originalAppearance, agent.Appearance) {
		if err := ValidateAgentAppearanceForKind(agent.Appearance, agent.Kind); err != nil {
			return AgentDef{}, err
		}
	}
	agent.Name = NormalizeAgentName(agent.Name)
	agent.Skills = normalizeAgentSkillsConfig(agent.Skills)
	agent.CategoryPath = normalizeAgentCategoryPath(agent.CategoryPath)
	agent.Hooks, err = normalizeAgentDefinitionHookEdits(agent.Hooks, originalAgentName, agent.Name)
	if err != nil {
		return AgentDef{}, fmt.Errorf("validate agent file %q: %w", path, err)
	}
	if err := agent.Validate(); err != nil {
		return AgentDef{}, fmt.Errorf("validate agent file %q: %w", path, err)
	}

	if err := applyAgentDefToParsed(&parsed, agent); err != nil {
		return AgentDef{}, fmt.Errorf("marshal agent file %q: %w", path, err)
	}
	meta, err := yaml.Marshal(parsed)
	if err != nil {
		return AgentDef{}, fmt.Errorf("marshal agent file %q: %w", path, err)
	}

	rendered := renderAgentMarkdown(meta, agent.Prompt)
	if err := writePersistedFileInDirectory(directory, name, path, rendered, true); err != nil {
		return AgentDef{}, fmt.Errorf("write agent file %q: %w", path, err)
	}

	agent.SourcePath = filepath.Clean(path)
	return agent, nil
}

func agentDefFromParsedFile(
	path string,
	parts frontmatter.Parts,
	parsed parsedAgentDef,
) (AgentDef, error) {
	agent := AgentDef{
		SessionEnv:        MergeSessionEnv(nil, parsed.SessionEnv),
		AutoCompactWindow: parsed.AutoCompactWindow,
		Name:              NormalizeAgentName(parsed.Name),
		DisplayName: strings.TrimSpace(
			parsed.DisplayName,
		),
		Description:     parsed.Description,
		Kind:            parsed.Kind,
		Appearance:      CloneAgentAppearance(parsed.Appearance),
		Provider:        strings.TrimSpace(parsed.Provider),
		Command:         strings.TrimSpace(parsed.Command),
		Model:           strings.TrimSpace(parsed.Model),
		ReasoningEffort: strings.TrimSpace(parsed.ReasoningEffort),
		Tools:           normalizeAgentToolPatterns(parsed.Tools),
		Toolsets:        normalizeAgentToolsetRefs(parsed.Toolsets),
		DenyTools:       normalizeAgentToolPatterns(parsed.DenyTools),
		Permissions:     strings.TrimSpace(parsed.Permissions),
		WorkspaceAccess: parsed.WorkspaceAccess,
		SessionApproval: parsed.SessionApproval,
		PermissionRules: append([]PermissionRule(nil), parsed.PermissionRules...),
		Skills:          normalizeAgentSkillsConfig(parsed.Skills),
		CategoryPath:    normalizeAgentCategoryPath(parsed.CategoryPath),
		MCPServers:      cloneMCPServers(parsed.MCPServers),
		FallbackChain:   normalizeRoleFallbacks(parsed.FallbackChain),
		Prompt:          strings.TrimSpace(parts.Body),
		SourcePath:      filepath.Clean(path),
	}
	agent.SetLeanEnvironment(parsed.LeanEnvironment)
	agent.SetAccepts(parsed.Accepts)
	agent.SetSpeed(parsed.Speed)
	normalizedOptions, err := normalizeACPOptionSelectionsAt("agent.acp_options", parsed.ACPOptions)
	if err != nil {
		return AgentDef{}, fmt.Errorf("parse agent file %q ACP options: %w", path, err)
	}
	agent.SetACPOptions(normalizedOptions)
	if len(parsed.Hooks) == 0 {
		return agent, nil
	}
	agent.Hooks = make([]hookspkg.HookDecl, 0, len(parsed.Hooks))
	for idx := range parsed.Hooks {
		raw := &parsed.Hooks[idx]
		decl, convErr := raw.toHookDecl(hookspkg.HookSourceAgentDefinition, agent.Name)
		if convErr != nil {
			return AgentDef{}, fmt.Errorf("parse agent file %q hook %d: %w", path, idx, convErr)
		}
		agent.Hooks = append(agent.Hooks, decl)
	}
	return agent, nil
}

func applyAgentDefToParsed(parsed *parsedAgentDef, agent AgentDef) error {
	parsed.AutoCompactWindow = agent.AutoCompactWindow
	parsed.LeanEnvironment = agent.LeanEnvironmentValue()
	parsed.SessionEnv = MergeSessionEnv(nil, agent.SessionEnv)
	parsed.Name = agent.Name
	parsed.DisplayName = strings.TrimSpace(agent.DisplayName)
	parsed.Description = agent.Description
	parsed.Kind = agent.Kind
	parsed.Appearance = CloneAgentAppearance(agent.Appearance)
	parsed.Provider = strings.TrimSpace(agent.Provider)
	parsed.Command = strings.TrimSpace(agent.Command)
	parsed.Model = strings.TrimSpace(agent.Model)
	parsed.ReasoningEffort = strings.TrimSpace(agent.ReasoningEffort)
	parsed.Speed = normalizeAgentSpeed(agent.SpeedValue())
	parsed.ACPOptions = canonicalACPOptionSelections(agent.ACPOptionsValue())
	parsed.Tools = cloneStrings(agent.Tools)
	parsed.Toolsets = cloneStrings(agent.Toolsets)
	parsed.DenyTools = cloneStrings(agent.DenyTools)
	parsed.Permissions = strings.TrimSpace(agent.Permissions)
	parsed.WorkspaceAccess = agent.WorkspaceAccess
	parsed.SessionApproval = agent.SessionApproval
	parsed.PermissionRules = append([]PermissionRule(nil), agent.PermissionRules...)
	parsed.Skills = normalizeAgentSkillsConfig(agent.Skills)
	parsed.CategoryPath = normalizeAgentCategoryPath(agent.CategoryPath)
	parsed.Accepts = agent.AcceptsValue()
	parsed.MCPServers = cloneMCPServers(agent.MCPServers)
	parsed.FallbackChain = normalizeRoleFallbacks(agent.FallbackChain)
	hooks, err := parsedHookDeclarationsFromHookDecls(agent.Hooks, agent.Name)
	if err != nil {
		return err
	}
	parsed.Hooks = hooks
	return nil
}

func normalizeAgentDefinitionHookEdits(
	hooks []hookspkg.HookDecl,
	originalAgentName string,
	agentName string,
) ([]hookspkg.HookDecl, error) {
	if len(hooks) == 0 {
		return nil, nil
	}

	normalized := make([]hookspkg.HookDecl, 0, len(hooks))
	for idx, hook := range hooks {
		decl := hook.Clone()
		decl.Source = hookspkg.HookSourceAgentDefinition
		matcherAgent := strings.TrimSpace(decl.Matcher.AgentName)
		switch matcherAgent {
		case "", originalAgentName, agentName:
			decl.Matcher.AgentName = agentName
		default:
			return nil, fmt.Errorf("agent.hooks[%d]: matcher.agent_name must match agent name %q", idx, agentName)
		}
		normalized = append(normalized, decl)
	}
	return normalized, nil
}

func renderAgentMarkdown(meta []byte, prompt string) []byte {
	var builder strings.Builder
	builder.WriteString("---\n")
	builder.Write(meta)
	if builder.Len() == 0 || !strings.HasSuffix(builder.String(), "\n") {
		builder.WriteByte('\n')
	}
	builder.WriteString("---\n")
	if strings.TrimSpace(prompt) != "" {
		builder.WriteByte('\n')
		builder.WriteString(strings.TrimSpace(prompt))
		builder.WriteByte('\n')
	}
	return []byte(builder.String())
}
