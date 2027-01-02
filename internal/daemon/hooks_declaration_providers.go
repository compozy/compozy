package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	hookspkg "github.com/compozy/compozy/internal/hooks"

	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type profiledExtensionHookRuntime interface {
	HookDeclarationsForProfiles(context.Context, []extensionpkg.ProfileLens) ([]hookspkg.HookDecl, error)
}

// hookBindingDeclarations are the hooks of one provider. The held sources declare no hook in this
// pass, and the publisher keeps the records that they already published.
type hookBindingDeclarations struct {
	decls []hookspkg.HookDecl
	held  heldSources
}

type hookBindingDeclarationProvider func(context.Context) (hookBindingDeclarations, error)

// completeHookDeclarations adapts a provider that has no source to hold.
func completeHookDeclarations(provider hookspkg.DeclarationProvider) hookBindingDeclarationProvider {
	return func(ctx context.Context) (hookBindingDeclarations, error) {
		decls, err := provider(ctx)
		return hookBindingDeclarations{decls: decls}, err
	}
}

func chainDeclarationProviders(providers ...hookBindingDeclarationProvider) hookspkg.DeclarationProvider {
	return func(ctx context.Context) ([]hookspkg.HookDecl, error) {
		chained := make([]hookspkg.HookDecl, 0, len(providers))
		for idx, provider := range providers {
			if provider == nil {
				continue
			}

			items, err := provider(ctx)
			if err != nil {
				return nil, fmt.Errorf("daemon: load hook declarations from provider %d: %w", idx+1, err)
			}
			chained = append(chained, items.decls...)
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
		return sharedRestartHooks(decls, lenses)
	}
}

// The extension manager projects global declarations once per profile. Only a declaration
// shared by all active profiles can observe the daemon totals.
func sharedRestartHooks(decls []hookspkg.HookDecl, profiles []extensionpkg.ProfileLens) ([]hookspkg.HookDecl, error) {
	if !slices.ContainsFunc(decls, func(d hookspkg.HookDecl) bool {
		return d.Event == hookspkg.HookDaemonRestartSettled
	}) {
		return decls, nil
	}
	restart := make([]profileHookDeclarations, len(profiles))
	byProfile := make(map[string]*projectHookDeclarations, len(profiles))
	for i, profile := range profiles {
		restart[i].profileID = profile.ID
		byProfile[profile.ID] = &restart[i].hooks
	}
	other := make([]hookspkg.HookDecl, 0, len(decls))
	for _, decl := range decls {
		if decl.Event != hookspkg.HookDaemonRestartSettled {
			other = append(other, decl)
			continue
		}
		if hooks := byProfile[decl.PlacementProfileID()]; hooks != nil && decl.Matcher.WorkspaceID == "" {
			hooks.configured = append(hooks.configured, decl.WithPlacement("", nil))
		}
	}
	lenses := hookProfileLenses{profiles: profiles}
	shared, err := lenses.merge(restart, nil)
	if err != nil {
		return nil, err
	}
	for _, decl := range shared.configured {
		if decl.PlacementProfileID() == "" {
			other = append(other, decl)
		}
	}
	return other, nil
}

func workspaceDeclarationProvider(
	skillsRegistry *skills.Registry,
	registry workspaceRegistryReader,
	workspaceResolver workspacepkg.RuntimeResolver,
	profiles extensionProfileCatalog,
	allowedMarketplaceHooks []string,
	logger *slog.Logger,
) hookBindingDeclarationProvider {
	if logger == nil {
		logger = slog.Default()
	}
	gate := newSkillHookGate(allowedMarketplaceHooks, logger)

	return func(ctx context.Context) (hookBindingDeclarations, error) {
		load := func(resolved *workspacepkg.ResolvedWorkspace) (projectHookDeclarations, error) {
			return declareProjectHooks(ctx, skillsRegistry, resolved, gate)
		}
		lenses, err := newHookProfileLenses(ctx, registry, workspaceResolver, profiles, load, logger)
		if err != nil {
			return hookBindingDeclarations{}, err
		}
		// One registry snapshot per rebuild keeps config, agent and skill hooks
		// scoped to the same roots. The next rebuild rechecks missing roots.
		workspaces, held, err := registeredWorkspaces(ctx, registry, workspaceResolver, logger)
		if err != nil {
			return hookBindingDeclarations{}, err
		}
		consent, changingConsent := ctx.Value(hookConsentChangeKey{}).(hookConsentChange)
		if changingConsent && !consent.revoke && !slices.ContainsFunc(
			workspaces, func(ws workspacepkg.ResolvedWorkspace) bool { return ws.ID == consent.workspaceID },
		) {
			return hookBindingDeclarations{}, fmt.Errorf(
				"daemon: cannot load hooks for workspace %q",
				consent.workspaceID,
			)
		}

		projects := make([]projectHookDeclarations, 0, len(workspaces)+1)
		withoutProject, err := lenses.withoutProject(ctx)
		if err != nil {
			return hookBindingDeclarations{}, err
		}
		projects = append(projects, withoutProject)
		for idx := range workspaces {
			resolved := &workspaces[idx]
			project, err := lenses.inProject(ctx, resolved)
			if err != nil {
				if ctx.Err() != nil || consent.approvesWorkspace(resolved.ID) {
					return hookBindingDeclarations{}, err
				}
				held = append(held, heldProject(&resolved.Workspace, err))
				continue
			}
			held = append(held, heldAgentDefinitions(resolved)...)
			projects = append(projects, project)
		}
		return hookBindingDeclarations{decls: orderProjectHooks(projects), held: held}, nil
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

// declareProjectHooks validates each hook, because one invalid hook holds only its own project.
func declareProjectHooks(
	ctx context.Context,
	skillsRegistry *skills.Registry,
	resolved *workspacepkg.ResolvedWorkspace,
	gate *skillHookGate,
) (projectHookDeclarations, error) {
	configured, err := workspaceHookDeclarations(resolved)
	if err != nil {
		return projectHookDeclarations{}, err
	}
	project := projectHookDeclarations{configured: configured}
	if skillsRegistry != nil {
		project.skills, err = projectSkillHookDeclarations(ctx, skillsRegistry, resolved, gate)
		if err != nil {
			return projectHookDeclarations{}, err
		}
	}
	for _, decls := range [][]hookspkg.HookDecl{project.configured, project.skills} {
		for idx := range decls {
			if _, err := validateHookBindingSpec(ctx, hookBindingScope(decls[idx]), decls[idx]); err != nil {
				return projectHookDeclarations{}, fmt.Errorf(
					"daemon: validate hook %q for workspace %q: %w", decls[idx].Name, resolved.WorkspaceID, err,
				)
			}
		}
	}
	return project, nil
}

// heldAgentDefinitions lists the agents of a project whose file does not load. Their published hooks stay.
func heldAgentDefinitions(resolved *workspacepkg.ResolvedWorkspace) heldSources {
	var held heldSources
	for _, diagnostic := range resolved.AgentDiagnostics {
		if compozyconfig.IsReservedAgentName(diagnostic.Name) ||
			slices.ContainsFunc(resolved.Agents, func(agent compozyconfig.AgentDef) bool {
				return agent.Name == diagnostic.Name
			}) {
			continue
		}
		held = append(held, heldSource{
			kind: heldSourceAgent,
			name: diagnostic.Name,
			path: diagnostic.Path,
			scope: resources.ResourceScope{
				Kind: resources.ResourceScopeKindWorkspace,
				ID:   strings.TrimSpace(resolved.ID),
			},
			err: errors.New(diagnostic.Message),
		})
	}
	return held
}

func projectSkillHookDeclarations(
	ctx context.Context,
	skillsRegistry *skills.Registry,
	resolved *workspacepkg.ResolvedWorkspace,
	gate *skillHookGate,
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
		var decls []hookspkg.HookDecl
		for _, skill := range gate.allowedSkills(activeSkills, &resolved.Config) {
			decls = append(decls, scopeWorkspaceHookDecls(profileSkillHooks(skill, resolved), resolved)...)
		}
		return decls, nil
	}

	var decls []hookspkg.HookDecl
	for _, agent := range resolved.Agents {
		activeSkills, err := activeSkillsForHookDeclarations(
			ctx,
			skillsRegistry,
			resolved,
			agent.Name,
			gate.logger,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"daemon: resolve active skills for workspace %q agent %q: %w",
				resolved.WorkspaceID,
				agent.Name,
				err,
			)
		}
		for _, skill := range gate.allowedSkills(activeSkills, &resolved.Config) {
			decls = append(
				decls,
				scopeWorkspaceAgentHookDecls(profileSkillHooks(skill, resolved), resolved, agent.Name)...,
			)
		}
	}
	return decls, nil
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
