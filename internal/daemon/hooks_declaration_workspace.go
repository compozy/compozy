package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"

	"github.com/compozy/compozy/internal/skills"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type workspaceRegistryReader interface {
	ListWorkspaces(context.Context) ([]workspacepkg.Workspace, error)
}

func workspaceHookDeclarations(resolved *workspacepkg.ResolvedWorkspace) ([]hookspkg.HookDecl, error) {
	decls, err := compozyconfig.HookDeclarations(resolved.Config.Hooks, resolved.Agents)
	if err != nil {
		return nil, fmt.Errorf("daemon: load hook declarations for workspace %q: %w", resolved.WorkspaceID, err)
	}
	return scopeWorkspaceHookDecls(decls, resolved), nil
}

type missingRootSkipWarningConsumer interface {
	ConsumeMissingRootSkipWarning(workspaceID string) bool
}

func registeredWorkspaces(
	ctx context.Context,
	registry workspaceRegistryReader,
	workspaceResolver workspacepkg.RuntimeResolver,
	logger *slog.Logger,
) ([]workspacepkg.ResolvedWorkspace, error) {
	if registry == nil || workspaceResolver == nil {
		return nil, nil
	}

	workspaces, err := registry.ListWorkspaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("daemon: list workspaces for hooks rebuild: %w", err)
	}
	slices.SortFunc(workspaces, func(left, right workspacepkg.Workspace) int {
		return strings.Compare(strings.TrimSpace(left.ID), strings.TrimSpace(right.ID))
	})

	var skipWarnConsumer missingRootSkipWarningConsumer
	if consumer, ok := workspaceResolver.(missingRootSkipWarningConsumer); ok {
		skipWarnConsumer = consumer
	}
	resolvedWorkspaces := make([]workspacepkg.ResolvedWorkspace, 0, len(workspaces))
	for _, workspace := range workspaces {
		if workspace.ArchivedAt != nil {
			continue
		}
		resolved, err := workspaceResolver.Resolve(ctx, workspace.ID)
		switch {
		case err == nil:
			resolvedWorkspaces = append(resolvedWorkspaces, resolved)
		case errors.Is(err, workspacepkg.ErrWorkspaceNotFound), workspacepkg.IsRootUnavailable(err):
			if logger != nil {
				level := slog.LevelWarn
				if workspacepkg.IsRootUnavailable(err) && skipWarnConsumer != nil &&
					!skipWarnConsumer.ConsumeMissingRootSkipWarning(workspace.ID) {
					level = slog.LevelDebug
				}
				logger.Log(
					ctx,
					level,
					"daemon: skipped workspace while rebuilding hooks",
					hooksBridgeWorkspaceIDKey, workspace.ID,
					"workspace_root", workspace.RootDir,
					"error", err,
				)
			}
		default:
			return nil, fmt.Errorf("daemon: resolve workspace %q for hooks rebuild: %w", workspace.ID, err)
		}
	}

	return resolvedWorkspaces, nil
}

func filterHookDeclsBySource(decls []hookspkg.HookDecl, source hookspkg.HookSource) []hookspkg.HookDecl {
	filtered := make([]hookspkg.HookDecl, 0, len(decls))
	for _, decl := range decls {
		if decl.Source != source {
			continue
		}
		filtered = append(filtered, cloneDaemonHookDecl(decl))
	}
	return filtered
}

// scopeWorkspaceHookDecls binds workspace hook declarations to the registered runtime identity. A declaration
// that names another project does not run here.
func scopeWorkspaceHookDecls(
	decls []hookspkg.HookDecl,
	resolved *workspacepkg.ResolvedWorkspace,
) []hookspkg.HookDecl {
	scoped := make([]hookspkg.HookDecl, 0, len(decls))
	for _, decl := range decls {
		if resolved != nil && !hookMatchesProject(decl, resolved) {
			continue
		}
		cloned := cloneDaemonHookDecl(decl)
		if resolved != nil {
			if strings.TrimSpace(cloned.WorkingDir) == "" {
				cloned.WorkingDir = strings.TrimSpace(resolved.RootDir)
			}
			if hookEventNamesProject(cloned.Event) {
				cloned.Matcher.WorkspaceID = strings.TrimSpace(resolved.ID)
			}
			// Work without a project has no project folder to compare.
			if resolved.Scope != workspacepkg.ScopeUser &&
				hookspkg.MatcherFieldAllowedForEvent(cloned.Event, "workspace_root") {
				cloned.Matcher.WorkspaceRoot = strings.TrimSpace(resolved.RootDir)
			}
		}
		scoped = append(scoped, cloned)
	}
	return scoped
}

func hookEventNamesProject(event hookspkg.HookEvent) bool {
	return hookspkg.MatcherFieldAllowedForEvent(event, hooksBridgeWorkspaceIDKey)
}

// hookMatchesProject accepts the registered ID and the durable ID, because both identify the project to an operator.
func hookMatchesProject(decl hookspkg.HookDecl, resolved *workspacepkg.ResolvedWorkspace) bool {
	if !hookEventNamesProject(decl.Event) {
		return true
	}
	named := hookspkg.HookMatcher{WorkspaceID: decl.Matcher.WorkspaceID, WorkspaceRoot: decl.Matcher.WorkspaceRoot}
	return slices.ContainsFunc([]string{resolved.ID, resolved.WorkspaceID}, func(projectID string) bool {
		return named.MatchesWorktree(hookspkg.WorktreeContext{
			WorkspaceID:   projectID,
			WorkspaceRoot: resolved.RootDir,
		})
	})
}

func scopeWorkspaceAgentHookDecls(
	decls []hookspkg.HookDecl,
	resolved *workspacepkg.ResolvedWorkspace,
	agentName string,
) []hookspkg.HookDecl {
	scoped := scopeWorkspaceHookDecls(decls, resolved)
	for idx := range scoped {
		if hookspkg.MatcherFieldAllowedForEvent(scoped[idx].Event, "agent_name") {
			scoped[idx].Matcher.AgentName = strings.TrimSpace(agentName)
		}
	}
	return scoped
}

func cloneDaemonHookDecl(src hookspkg.HookDecl) hookspkg.HookDecl {
	cloned := src
	cloned.HookPlacement = src.ClonePlacement()
	cloned.Args = append([]string(nil), src.Args...)
	cloned.Env = cloneStringMap(src.Env)
	cloned.SecretEnv = cloneStringMap(src.SecretEnv)
	cloned.Metadata = cloneStringMap(src.Metadata)
	if src.Matcher.ToolReadOnly != nil {
		value := *src.Matcher.ToolReadOnly
		cloned.Matcher.ToolReadOnly = &value
	}
	return cloned
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}

	cloned := make(map[string]string, len(src))
	maps.Copy(cloned, src)
	return cloned
}

func marketplaceHookAllowlist(values []string) map[string]struct{} {
	allowed := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		allowed[trimmed] = struct{}{}
	}

	return allowed
}

func marketplaceHookAllowed(skill *skills.Skill, allowedMarketplaceHooks map[string]struct{}) bool {
	if skill == nil {
		return false
	}

	switch skill.Source {
	case skills.SourceBundled, skills.SourceUser, skills.SourceAdditional, skills.SourceWorkspace:
		return true
	case skills.SourceProfile, skills.SourceWorkspaceProfile:
		return profileSkillHookAllowed(skill, allowedMarketplaceHooks)
	case skills.SourceMarketplace:
		return marketplaceHookConsented(skill.Provenance, allowedMarketplaceHooks)
	default:
		return false
	}
}

func marketplaceHookConsented(provenance *skills.Provenance, allowedMarketplaceHooks map[string]struct{}) bool {
	return slices.ContainsFunc(marketplaceHookConsentKeys(provenance), func(key string) bool {
		_, ok := allowedMarketplaceHooks[key]
		return ok
	})
}

func marketplaceHookConsentKeys(provenance *skills.Provenance) []string {
	if provenance == nil {
		return nil
	}

	keys := make([]string, 0, 3)
	if slug := strings.TrimSpace(provenance.Slug); slug != "" {
		keys = append(keys, slug)
		if registry := strings.TrimSpace(provenance.Registry); registry != "" {
			keys = append(keys, registry+":"+slug)
		}
	}
	if hash := strings.TrimSpace(provenance.Hash); hash != "" {
		keys = append(keys, hash)
	}

	return keys
}
