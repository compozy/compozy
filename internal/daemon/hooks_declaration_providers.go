package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"strings"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	hookspkg "github.com/compozy/compozy/internal/hooks"

	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type profiledExtensionHookRuntime interface {
	HookDeclarationsForProfiles(context.Context, []extensionpkg.ProfileLens) ([]hookspkg.HookDecl, error)
}

func chainDeclarationProviders(providers ...hookspkg.DeclarationProvider) hookspkg.DeclarationProvider {
	return func(ctx context.Context) ([]hookspkg.HookDecl, error) {
		chained := make([]hookspkg.HookDecl, 0, len(providers))
		for idx, provider := range providers {
			if provider == nil {
				continue
			}

			decls, err := provider(ctx)
			if err != nil {
				return nil, fmt.Errorf("daemon: load hook declarations from provider %d: %w", idx+1, err)
			}
			chained = append(chained, decls...)
		}
		return chained, nil
	}
}

func extensionDeclarationProvider(
	getRuntime func() extensionRuntime,
	profiles extensionProfileCatalog,
) hookspkg.DeclarationProvider {
	return func(ctx context.Context) ([]hookspkg.HookDecl, error) {
		if getRuntime == nil {
			return nil, nil
		}

		runtime := getRuntime()
		if runtime == nil {
			return nil, nil
		}
		projector, ok := runtime.(profiledExtensionHookRuntime)
		if !ok {
			return nil, errors.New("daemon: extension runtime does not support profile hook projection")
		}
		lenses := []extensionpkg.ProfileLens{{
			ID: store.DefaultProfileID, Name: daemonDefaultProfileName,
		}}
		if profiles != nil {
			rows, err := profiles.List(ctx)
			if err != nil {
				return nil, fmt.Errorf("daemon: list profiles for extension hook projection: %w", err)
			}
			lenses = activeExtensionProfileLenses(rows)
		}
		decls, err := projector.HookDeclarationsForProfiles(ctx, lenses)
		if err != nil {
			return nil, fmt.Errorf("daemon: project hook declarations from extension runtime: %w", err)
		}
		return decls, nil
	}
}

func workspaceDeclarationProvider(
	skillsRegistry *skills.Registry,
	registry workspaceRegistryReader,
	workspaceResolver workspacepkg.RuntimeResolver,
	profiles extensionProfileCatalog,
	allowedMarketplaceHooks []string,
	logger *slog.Logger,
) hookspkg.DeclarationProvider {
	if logger == nil {
		logger = slog.Default()
	}
	allowed := marketplaceHookAllowlist(allowedMarketplaceHooks)

	return func(ctx context.Context) ([]hookspkg.HookDecl, error) {
		load := func(resolved *workspacepkg.ResolvedWorkspace) (projectHookDeclarations, error) {
			return declareProjectHooks(ctx, skillsRegistry, resolved, allowed, logger)
		}
		lenses, err := newHookProfileLenses(ctx, registry, workspaceResolver, profiles, load, logger)
		if err != nil {
			return nil, err
		}
		// One registry snapshot per rebuild keeps config, agent and skill hooks
		// scoped to the same roots. The next rebuild rechecks missing roots.
		workspaces, err := registeredWorkspaces(ctx, registry, workspaceResolver, logger)
		if err != nil {
			return nil, err
		}
		projects := make([]projectHookDeclarations, 0, len(workspaces)+1)
		withoutProject, err := lenses.withoutProject(ctx)
		if err != nil {
			return nil, err
		}
		projects = append(projects, withoutProject)
		for idx := range workspaces {
			project, err := lenses.inProject(ctx, &workspaces[idx])
			if err != nil {
				return nil, err
			}
			projects = append(projects, project)
		}
		return orderProjectHooks(projects), nil
	}
}

type projectHookDeclarations struct {
	configured []hookspkg.HookDecl
	skills     []hookspkg.HookDecl
}

// orderProjectHooks lists the config hooks, then the agent hooks, then the skill hooks of all projects.
func orderProjectHooks(projects []projectHookDeclarations) []hookspkg.HookDecl {
	decls := make([]hookspkg.HookDecl, 0, len(projects))
	for _, source := range []hookspkg.HookSource{hookspkg.HookSourceConfig, hookspkg.HookSourceAgentDefinition} {
		for idx := range projects {
			decls = append(decls, filterHookDeclsBySource(projects[idx].configured, source)...)
		}
	}
	for idx := range projects {
		decls = append(decls, projects[idx].skills...)
	}
	return decls
}

func declareProjectHooks(
	ctx context.Context,
	skillsRegistry *skills.Registry,
	resolved *workspacepkg.ResolvedWorkspace,
	allowed map[string]struct{},
	logger *slog.Logger,
) (projectHookDeclarations, error) {
	configured, err := workspaceHookDeclarations(resolved)
	if err != nil {
		return projectHookDeclarations{}, err
	}
	project := projectHookDeclarations{configured: configured}
	if skillsRegistry == nil {
		return project, nil
	}
	project.skills, err = projectSkillHookDeclarations(ctx, skillsRegistry, resolved, allowed, logger)
	if err != nil {
		return projectHookDeclarations{}, err
	}
	return project, nil
}

func projectSkillHookDeclarations(
	ctx context.Context,
	skillsRegistry *skills.Registry,
	resolved *workspacepkg.ResolvedWorkspace,
	allowed map[string]struct{},
	logger *slog.Logger,
) ([]hookspkg.HookDecl, error) {
	if len(resolved.Agents) == 0 {
		activeSkills, err := skillsRegistry.ForWorkspace(ctx, resolved)
		if err != nil {
			return nil, fmt.Errorf(
				"daemon: resolve active skills for workspace %q: %w",
				resolved.WorkspaceID,
				err,
			)
		}
		return appendWorkspaceSkillHookDecls(nil, activeSkills, allowed, resolved, logger), nil
	}

	var decls []hookspkg.HookDecl
	for _, agent := range resolved.Agents {
		activeSkills, err := activeSkillsForHookDeclarations(
			ctx,
			skillsRegistry,
			resolved,
			agent.Name,
			logger,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"daemon: resolve active skills for workspace %q agent %q: %w",
				resolved.WorkspaceID,
				agent.Name,
				err,
			)
		}
		decls = appendAgentSkillHookDecls(decls, activeSkills, allowed, resolved, agent.Name, logger)
	}
	return decls, nil
}

func appendWorkspaceSkillHookDecls(
	decls []hookspkg.HookDecl,
	activeSkills []*skills.Skill,
	allowed map[string]struct{},
	resolved *workspacepkg.ResolvedWorkspace,
	logger *slog.Logger,
) []hookspkg.HookDecl {
	for _, skill := range activeSkills {
		if !marketplaceHookAllowed(skill, allowed) {
			logBlockedSkillHook(logger, skill, resolved, "")
			continue
		}
		decls = append(decls, scopeWorkspaceHookDecls(skill.Hooks, resolved)...)
	}
	return decls
}

func appendAgentSkillHookDecls(
	decls []hookspkg.HookDecl,
	activeSkills []*skills.Skill,
	allowed map[string]struct{},
	resolved *workspacepkg.ResolvedWorkspace,
	agentName string,
	logger *slog.Logger,
) []hookspkg.HookDecl {
	for _, skill := range activeSkills {
		if !marketplaceHookAllowed(skill, allowed) {
			logBlockedSkillHook(logger, skill, resolved, agentName)
			continue
		}
		decls = append(decls, scopeWorkspaceAgentHookDecls(skill.Hooks, resolved, agentName)...)
	}
	return decls
}

func logBlockedSkillHook(
	logger *slog.Logger,
	skill *skills.Skill,
	resolved *workspacepkg.ResolvedWorkspace,
	agentName string,
) {
	if logger == nil || skill == nil {
		return
	}
	attrs := []any{
		"skill_name", skill.Meta.Name,
		hooksBridgeWorkspaceIDKey, resolvedHookWorkspaceID(resolved),
		bootSourceKey, skills.SkillSourceName(skill.Source),
	}
	if agentName != "" {
		attrs = append(attrs, "agent_name", agentName)
	}
	logger.Warn("daemon: blocked hook", attrs...)
}

func activeSkillsForHookDeclarations(
	ctx context.Context,
	skillsRegistry *skills.Registry,
	resolved *workspacepkg.ResolvedWorkspace,
	agentName string,
	logger *slog.Logger,
) ([]*skills.Skill, error) {
	activeSkills, err := skillsRegistry.ForAgent(ctx, resolved, agentName)
	if err == nil {
		return activeSkills, nil
	}
	if errors.Is(err, skills.ErrAgentLocalInvalid) {
		if logger != nil {
			logger.Warn(
				"daemon: skipped invalid agent-local skills while rebuilding hooks",
				hooksBridgeWorkspaceIDKey, resolvedHookWorkspaceID(resolved),
				"agent_name", agentName,
				"error", err,
			)
		}
		return nil, nil
	}
	return nil, err
}

func resolvedHookWorkspaceID(resolved *workspacepkg.ResolvedWorkspace) string {
	if resolved == nil {
		return ""
	}
	if workspaceID := strings.TrimSpace(resolved.WorkspaceID); workspaceID != "" {
		return workspaceID
	}
	return strings.TrimSpace(resolved.ID)
}
