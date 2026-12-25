package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"strings"
	"sync"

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
	allowedMarketplaceHooks []string,
	logger *slog.Logger,
) hookspkg.DeclarationProvider {
	if logger == nil {
		logger = slog.Default()
	}
	allowed := marketplaceHookAllowlist(allowedMarketplaceHooks)
	blocked := &blockedSkillHooks{logger: logger}

	return func(ctx context.Context) ([]hookspkg.HookDecl, error) {
		// One registry snapshot per rebuild keeps config, agent and skill hooks
		// scoped to the same roots. The next rebuild rechecks missing roots.
		workspaces, err := registeredWorkspaces(ctx, registry, workspaceResolver, logger)
		if err != nil {
			return nil, err
		}

		configured, err := workspaceHookDeclarations(workspaces)
		if err != nil {
			return nil, err
		}
		decls := filterHookDeclsBySource(configured, hookspkg.HookSourceConfig)
		decls = append(decls, filterHookDeclsBySource(configured, hookspkg.HookSourceAgentDefinition)...)
		if skillsRegistry == nil {
			return decls, nil
		}
		return appendSkillHookDeclarations(ctx, decls, skillsRegistry, workspaces, allowed, blocked, logger)
	}
}

func appendSkillHookDeclarations(
	ctx context.Context,
	decls []hookspkg.HookDecl,
	skillsRegistry *skills.Registry,
	workspaces []workspacepkg.ResolvedWorkspace,
	allowed map[string]struct{},
	blocked *blockedSkillHooks,
	logger *slog.Logger,
) ([]hookspkg.HookDecl, error) {
	for idx := range workspaces {
		resolved := &workspaces[idx]
		if len(resolved.Agents) == 0 {
			activeSkills, err := skillsRegistry.ForWorkspace(ctx, resolved)
			if err != nil {
				return nil, fmt.Errorf(
					"daemon: resolve active skills for workspace %q: %w",
					resolved.WorkspaceID,
					err,
				)
			}
			decls = appendWorkspaceSkillHookDecls(decls, activeSkills, allowed, resolved, blocked)
			continue
		}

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

			decls = appendAgentSkillHookDecls(decls, activeSkills, allowed, resolved, agent.Name, blocked)
		}
	}

	return decls, nil
}

func appendWorkspaceSkillHookDecls(
	decls []hookspkg.HookDecl,
	activeSkills []*skills.Skill,
	allowed map[string]struct{},
	resolved *workspacepkg.ResolvedWorkspace,
	blocked *blockedSkillHooks,
) []hookspkg.HookDecl {
	for _, skill := range activeSkills {
		if !marketplaceHookAllowed(skill, allowed) {
			blocked.log(skill, resolved, "")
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
	blocked *blockedSkillHooks,
) []hookspkg.HookDecl {
	for _, skill := range activeSkills {
		if !marketplaceHookAllowed(skill, allowed) {
			blocked.log(skill, resolved, agentName)
			continue
		}
		decls = append(decls, scopeWorkspaceAgentHookDecls(skill.Hooks, resolved, agentName)...)
	}
	return decls
}

// blockedSkillHooks writes one WARN line for each skill whose hooks the policy blocks. Each rebuild of the hook
// declarations finds the same skills again and repeats the line at DEBUG.
type blockedSkillHooks struct {
	logger   *slog.Logger
	reported sync.Map
}

type blockedSkillHookKey struct{ workspaceID, agentName, skillName, source string }

func (b *blockedSkillHooks) log(skill *skills.Skill, resolved *workspacepkg.ResolvedWorkspace, agentName string) {
	if skill == nil || len(skill.Hooks) == 0 {
		return
	}
	key := blockedSkillHookKey{
		workspaceID: resolvedHookWorkspaceID(resolved),
		agentName:   agentName,
		skillName:   skill.Meta.Name,
		source:      skills.SkillSourceName(skill.Source),
	}
	level := slog.LevelWarn
	if _, repeated := b.reported.LoadOrStore(key, struct{}{}); repeated {
		level = slog.LevelDebug
	}
	attrs := []any{
		"skill_name", key.skillName,
		hooksBridgeWorkspaceIDKey, key.workspaceID,
		bootSourceKey, key.source,
	}
	if agentName != "" {
		attrs = append(attrs, "agent_name", agentName)
	}
	b.logger.Log(context.Background(), level, "daemon: blocked hook", attrs...)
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
