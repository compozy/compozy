package cli

import (
	"context"

	"path/filepath"

	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	skillbundled "github.com/compozy/compozy/skills"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	agentLocalSkillSource = "agent-local"
)

const (
	additionalSkillSource       = "additional"
	agentsSkillSource           = compozyconfig.SkillSourceAgents
	bundledSkillSource          = "bundled"
	claudeSkillSource           = compozyconfig.SkillSourceClaude
	compozySkillSource          = compozyconfig.SkillSourceCompozy
	customSkillSource           = "custom"
	marketplaceSkillSource      = "marketplace"
	profileSkillSource          = "profile"
	userSkillSource             = "user"
	workspaceProfileSkillSource = "workspace_profile"
	skillExposeAction           = "expose"
	skillUnexposeAction         = "unexpose"
	skillExposureHealthyStatus  = "healthy"
)

type skillCommandScope struct {
	query     SkillQuery
	useDaemon bool
}

func loadSkillCommandContext(ctx context.Context, deps commandDeps, agentName string) (skillCommandContext, error) {
	runtime, err := loadRuntimeContext(deps)
	if err != nil {
		return skillCommandContext{}, wrapCLIError("cli: load skill runtime context", err)
	}

	registry := skills.NewRegistry(skills.RegistryConfig{
		BundledFS:        skillbundled.FS(),
		GlobalSkillRoots: compozyconfig.ResolveGlobalSkillRoots(&runtime.Config.Skills, runtime.HomePaths),
		GlobalAgentsDir:  runtime.HomePaths.AgentsDir,
		DisabledSkills:   append([]string(nil), runtime.Config.Skills.DisabledSkills...),
		SkillsEnabled:    new(runtime.Config.Skills.Enabled),
	})
	if err := registry.LoadAll(ctx); err != nil {
		return skillCommandContext{}, wrapCLIError("cli: load skill registry", err)
	}

	var resolved *workspacepkg.ResolvedWorkspace
	if selection, ok := ctx.Value(profileResolutionContextKey{}).(profileResolution); ok {
		profileName := strings.TrimSpace(selection.Profile.Name)
		if profileName != "" {
			profileConfig, loadErr := compozyconfig.LoadForHome(
				runtime.HomePaths,
				compozyconfig.WithProfile(profileName),
			)
			if loadErr != nil {
				return skillCommandContext{}, wrapCLIError("cli: load profile skill config", loadErr)
			}
			resolved = &workspacepkg.ResolvedWorkspace{
				ProfileID: strings.TrimSpace(selection.Profile.ID), ProfileName: profileName,
				ProfileRoot: filepath.Join(runtime.HomePaths.ProfilesDir, profileName), Config: profileConfig,
			}
		}
	}
	var skillList []*skills.Skill
	if strings.TrimSpace(agentName) != "" {
		skillList, err = registry.ForAgent(ctx, resolved, agentName)
		if err != nil {
			return skillCommandContext{}, wrapCLIError("cli: load agent skills", err)
		}
	} else {
		skillList, err = registry.ForWorkspace(ctx, resolved)
		if err != nil {
			return skillCommandContext{}, wrapCLIError("cli: load global skills", err)
		}
	}

	return skillCommandContext{
		bundledFS: skillbundled.FS(),
		registry:  registry,
		skills:    skillList,
	}, nil
}

func resolveSkillCommandScope(
	ctx context.Context,
	cmd *cobra.Command,
	deps commandDeps,
) (skillCommandScope, error) {
	workspaceRef, err := commandWorkspaceFlag(cmd)
	if err != nil {
		return skillCommandScope{}, err
	}
	agentRef, err := commandSkillAgentFlag(cmd)
	if err != nil {
		return skillCommandScope{}, err
	}

	// The skills of this computer cannot stand in for the skills of another computer.
	otherComputer := otherComputerSelected(deps)
	needsDaemon := otherComputer || workspaceRef != "" || strings.TrimSpace(deps.getenv(workspaceEnvName)) != ""
	client, err := clientFromDeps(deps)
	if err != nil {
		if needsDaemon {
			return skillCommandScope{}, err
		}
		return skillCommandScope{query: SkillQuery{ForAgent: agentRef}}, nil
	}
	resolution, resolved, err := resolveContextualCommandWorkspace(ctx, cmd, deps, client, workspaceRef)
	if err != nil {
		if needsDaemon {
			return skillCommandScope{}, err
		}
		return skillCommandScope{query: SkillQuery{ForAgent: agentRef}}, nil
	}

	scope := skillCommandScope{
		query: SkillQuery{
			ForAgent: agentRef,
		},
		useDaemon: resolved || otherComputer,
	}
	if resolved {
		scope.query.Workspace = resolution.ID
		if scope.query.ForAgent == "" && resolution.Source == workspaceResolutionSessionIdentity {
			scope.query.ForAgent = resolution.IdentityAgent
		}
	}
	return scope, nil
}

func skillShadowsRecordFromDomain(snapshot skills.SkillShadows) SkillShadowsRecord {
	return SkillShadowsRecord{
		Name:    strings.TrimSpace(snapshot.Name),
		Winner:  skillShadowEntryRecordFromDomain(snapshot.Winner),
		Shadows: skillShadowEntryRecordsFromDomain(snapshot.Shadows),
	}
}

func skillShadowEntryRecordsFromDomain(entries []skills.ShadowEntry) []contract.SkillShadowEntryPayload {
	if len(entries) == 0 {
		return nil
	}
	records := make([]contract.SkillShadowEntryPayload, 0, len(entries))
	for _, entry := range entries {
		records = append(records, skillShadowEntryRecordFromDomain(entry))
	}
	return records
}

func skillShadowEntryRecordFromDomain(entry skills.ShadowEntry) contract.SkillShadowEntryPayload {
	return contract.SkillShadowEntryPayload{
		Path:             strings.TrimSpace(entry.Path),
		Tier:             strings.TrimSpace(entry.Tier),
		Origin:           strings.TrimSpace(entry.Origin),
		ResolvedToWinner: entry.ResolvedToWinner,
		DetectedAt:       entry.DetectedAt.UTC(),
	}
}

func skillProvenanceRecordFromSkill(skill *skills.Skill, shadows skills.SkillShadows) SkillProvenanceRecord {
	provenance := SkillProvenanceRecord{
		InstalledFromExtension: strings.TrimSpace(skill.InstalledFromExtension),
		PrecedenceTier:         skills.SkillPrecedenceTierName(skill.Source),
	}
	if skill.Provenance != nil {
		provenance.Slug = strings.TrimSpace(skill.Provenance.Slug)
		provenance.Registry = strings.TrimSpace(skill.Provenance.Registry)
		provenance.Version = strings.TrimSpace(skill.Provenance.Version)
		if !skill.Provenance.InstalledAt.IsZero() {
			provenance.InstalledAt = new(skill.Provenance.InstalledAt.UTC())
		}
	}
	if len(shadows.Shadows) > 1 {
		provenance.ShadowedBy = skillShadowEntryRecordsFromDomain(shadows.Shadows[1:])
	}
	return provenance
}

func commandWorkspaceFlag(cmd *cobra.Command) (string, error) {
	// A repeatable flag is a filter. Only a single value also names the workspace of the command.
	if flag := cmd.Flags().Lookup(workspaceFlagName); flag != nil {
		if several, ok := flag.Value.(pflag.SliceValue); ok {
			if values := several.GetSlice(); len(values) == 1 {
				return strings.TrimSpace(values[0]), nil
			}
			return "", nil
		}
	}
	workspace, err := cmd.Flags().GetString(workspaceFlagName)
	if err != nil {
		return "", wrapCLIError("read workspace flag", err)
	}
	trimmed := strings.TrimSpace(workspace)
	if cmd.Flags().Changed(workspaceFlagName) && trimmed == "" {
		return "", cliErrorf("workspace flag cannot be empty")
	}
	return trimmed, nil
}

func commandSkillAgentFlag(cmd *cobra.Command) (string, error) {
	agentName, err := cmd.Flags().GetString("for-agent")
	if err != nil {
		return "", wrapCLIError("read for-agent flag", err)
	}
	trimmed := strings.TrimSpace(agentName)
	if cmd.Flags().Changed("for-agent") && trimmed == "" {
		return "", cliErrorf("for-agent flag cannot be empty")
	}
	if trimmed != "" {
		if err := compozyconfig.ValidateAgentName(trimmed); err != nil {
			return "", err
		}
	}
	return trimmed, nil
}

func normalizeSkillSourceFilter(sourceFilter string) (string, error) {
	filter := strings.ToLower(strings.TrimSpace(sourceFilter))
	switch filter {
	case "":
		return "", nil
	case bundledSkillSource,
		marketplaceSkillSource,
		userSkillSource,
		profileSkillSource,
		additionalSkillSource,
		workspaceSkillSource,
		workspaceProfileSkillSource,
		agentLocalSkillSource:
		return filter, nil
	default:
		return "", cliErrorf("cli: invalid skill source %q", sourceFilter)
	}
}

func findSkillByName(allSkills []*skills.Skill, name string) (*skills.Skill, error) {
	skillName := strings.TrimSpace(name)
	if skillName == "" {
		return nil, cliErrorf("skill name is required")
	}

	for _, skill := range allSkills {
		if skill == nil {
			continue
		}
		if skill.Meta.Name == skillName {
			return skill, nil
		}
	}

	return nil, cliErrorf("skill %q not found", skillName)
}
