package daemon

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/resources"
	skillspkg "github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"golang.org/x/sync/errgroup"
)

func appendScopedSkillResources(
	desired *agentSkillDeclarations,
	fallback resources.ResourceScope,
	source skillPublicationSource,
	skills []*skillspkg.Skill,
	allowed ...resources.ResourceScopeKind,
) {
	allowedKinds := make(map[resources.ResourceScopeKind]struct{}, len(allowed))
	for _, kind := range allowed {
		allowedKinds[kind] = struct{}{}
	}
	type scopedSkills struct {
		scope  resources.ResourceScope
		skills []*skillspkg.Skill
	}
	groups := make([]scopedSkills, 0, len(allowedKinds)+1)
	indexByScope := make(map[string]int, len(allowedKinds)+1)
	for _, skill := range skills {
		if skill == nil {
			continue
		}
		scope := skill.ResourceScope.Normalize()
		if scope.Kind == "" {
			scope = fallback.Normalize()
		}
		if len(allowedKinds) > 0 {
			if _, ok := allowedKinds[scope.Kind]; !ok {
				continue
			}
		}
		key := string(scope.Kind) + "\x00" + scope.ID
		index, exists := indexByScope[key]
		if !exists {
			groups = append(groups, scopedSkills{scope: scope})
			index = len(groups) - 1
			indexByScope[key] = index
		}
		groups[index].skills = append(groups[index].skills, skill)
	}
	for _, group := range groups {
		appendSkillResources(desired, group.scope, source, group.skills)
	}
}

// skillDiscoveryWorkers bounds the projects whose skill folders one publication pass reads together.
const skillDiscoveryWorkers = 4

type skillDiscovery struct {
	skills []*skillspkg.Skill
	err    error
}

// discoverProjectSkills keeps the order of the projects, and it keeps the error of each project.
func discoverProjectSkills(
	ctx context.Context,
	registry *skillspkg.Registry,
	projects []workspacepkg.ResolvedWorkspace,
) ([]skillDiscovery, error) {
	discovered := make([]skillDiscovery, len(projects))
	if registry == nil {
		return discovered, nil
	}
	var group errgroup.Group
	group.SetLimit(skillDiscoveryWorkers)
	for idx := range projects {
		group.Go(func() error {
			item := &discovered[idx]
			item.skills, _, item.err = registry.DiscoverWorkspace(ctx, &projects[idx])
			return ctx.Err()
		})
	}
	if err := group.Wait(); err != nil {
		return nil, fmt.Errorf("daemon: discover project skills: %w", err)
	}
	return discovered, nil
}

func holdInvalidAgents(
	desired *agentSkillDeclarations,
	scope resources.ResourceScope,
	problems []compozyconfig.AgentDefProblem,
) {
	for _, problem := range problems {
		desired.held = append(desired.held, heldSource{
			kind: heldSourceAgent, name: problem.Name, path: problem.Path, scope: scope, err: problem.Err,
		})
	}
}

// appendUserAgentSkillResources leaves out each invalid personal agent. An unreadable folder does not
// show which agents or skills exist, so it holds the complete user scope.
func appendUserAgentSkillResources(
	ctx context.Context,
	desired *agentSkillDeclarations,
	homePaths compozyconfig.HomePaths,
	registry *skillspkg.Registry,
) error {
	scope := resources.ResourceScope{Kind: resources.ResourceScopeKindUser}
	hold := func(path string, err error) error {
		if ctx.Err() != nil {
			return err
		}
		desired.held = append(desired.held, heldSource{kind: heldSourceUser, path: path, scope: scope, err: err})
		return nil
	}
	agents, problems, err := compozyconfig.DiscoverWorkspaceAgentDefs("", nil, homePaths, "")
	if err != nil {
		return hold(homePaths.AgentsDir, fmt.Errorf("daemon: discover global agents: %w", err))
	}
	holdInvalidAgents(desired, scope, problems)
	appendAgentResources(desired, scope, "config/global", agents)
	if registry == nil {
		return nil
	}
	skills, _, err := registry.DiscoverGlobal(ctx)
	if err != nil {
		return hold(homePaths.SkillsDir, fmt.Errorf("daemon: discover global skills: %w", err))
	}
	appendScopedSkillResources(
		desired, scope, skillPublicationSource{prefix: "skills/global"}, skills, resources.ResourceScopeKindUser,
	)
	return nil
}

func appendWorkspaceAgentSkillResources(
	ctx context.Context,
	desired *agentSkillDeclarations,
	workspaces []workspacepkg.ResolvedWorkspace,
	registry *skillspkg.Registry,
) error {
	discovered, err := discoverProjectSkills(ctx, registry, workspaces)
	if err != nil {
		return err
	}
	for idx := range workspaces {
		resolved := &workspaces[idx]
		scope := resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspace,
			ID:   strings.TrimSpace(resolved.ID),
		}
		if err := discovered[idx].err; err != nil {
			desired.held = append(desired.held, heldProject(
				&resolved.Workspace, fmt.Errorf("daemon: discover workspace %q skills: %w", scope.ID, err),
			))
			continue
		}
		appendAgentResources(desired, scope, "config/workspace/"+scope.ID, resolved.Agents)
		appendScopedSkillResources(
			desired,
			scope,
			skillPublicationSource{prefix: "skills/workspace/" + scope.ID},
			discovered[idx].skills,
			resources.ResourceScopeKindWorkspace,
		)
	}
	return nil
}

func appendProfiledAgentSkillResources(
	ctx context.Context,
	desired *agentSkillDeclarations,
	homePaths compozyconfig.HomePaths,
	profiles extensionProfileCatalog,
	workspaceResolver workspacepkg.RuntimeResolver,
	workspaces []workspacepkg.ResolvedWorkspace,
	registry *skillspkg.Registry,
) error {
	if profiles == nil {
		return nil
	}
	listed, err := profiles.List(ctx)
	if err != nil {
		return fmt.Errorf("daemon: list profiles for skill sync: %w", err)
	}
	for _, profile := range listed {
		if profile.State != profilepkg.StateActive {
			continue
		}
		if err := appendPersonalProfileResources(ctx, desired, homePaths, profile, registry); err != nil {
			return err
		}
		if err := appendWorkspaceProfileResources(
			ctx, desired, profile, workspaceResolver, workspaces, registry,
		); err != nil {
			return err
		}
	}
	return nil
}

func appendPersonalProfileResources(
	ctx context.Context,
	desired *agentSkillDeclarations,
	homePaths compozyconfig.HomePaths,
	profile profilepkg.WithCounts,
	registry *skillspkg.Registry,
) error {
	scope := resources.ResourceScope{Kind: resources.ResourceScopeKindProfile, ID: strings.TrimSpace(profile.ID)}
	root := filepath.Join(homePaths.ProfilesDir, profile.Name)
	hold := func(err error) error {
		if ctx.Err() != nil {
			return err
		}
		desired.held = append(desired.held, heldSource{
			kind: heldSourceProfile, name: strings.TrimSpace(profile.Name), path: root, scope: scope,
			files: heldLayerFiles(root), err: err,
		})
		return nil
	}
	cfg, err := compozyconfig.LoadForHome(homePaths, compozyconfig.WithProfile(profile.Name))
	if err != nil {
		return hold(fmt.Errorf("daemon: load profile %q config for skill sync: %w", profile.Name, err))
	}
	resolved := &workspacepkg.ResolvedWorkspace{
		ProfileID: profile.ID, ProfileName: profile.Name, ProfileRoot: root, Config: cfg,
	}
	agents, problems, err := compozyconfig.DiscoverWorkspaceAgentDefs("", nil, homePaths, profile.Name)
	if err != nil {
		return hold(fmt.Errorf("daemon: discover profile %q agents: %w", profile.Name, err))
	}
	holdInvalidAgents(desired, scope, problems)
	appendAgentResources(desired, scope, "config/profile/"+profile.ID, agents)
	if registry == nil {
		return nil
	}
	skills, _, err := registry.DiscoverWorkspace(ctx, resolved)
	if err != nil {
		return hold(fmt.Errorf("daemon: discover profile %q skills: %w", profile.Name, err))
	}
	appendScopedSkillResources(
		desired,
		scope,
		skillPublicationSource{prefix: "skills/profile/" + scope.ID},
		skills,
		resources.ResourceScopeKindProfile,
	)
	return nil
}

func appendWorkspaceProfileResources(
	ctx context.Context,
	desired *agentSkillDeclarations,
	profile profilepkg.WithCounts,
	resolver workspacepkg.RuntimeResolver,
	workspaces []workspacepkg.ResolvedWorkspace,
	registry *skillspkg.Registry,
) error {
	profileResolver, ok := resolver.(workspacepkg.ProfileRuntimeResolver)
	if !ok {
		return nil
	}
	profileName := strings.TrimSpace(profile.Name)
	projects := make([]workspacepkg.ResolvedWorkspace, 0, len(workspaces))
	scopes := make([]resources.ResourceScope, 0, len(workspaces))
	for index := range workspaces {
		workspaceID := publishedWorkspaceID(&workspaces[index])
		scope := resources.ResourceScope{
			Kind: resources.ResourceScopeKindWorkspaceProfile,
			ID:   workspaceID + workspaceProfileScopeSeparator + profileName,
		}
		if desired.held.holdsScope(scope) {
			continue
		}
		resolved, err := profileResolver.ResolveForProfile(ctx, workspaceID, profile.Name)
		if err != nil {
			err = fmt.Errorf(
				"daemon: resolve workspace %q for profile %q resource sync: %w", workspaceID, profile.Name, err,
			)
			if ctx.Err() != nil {
				return err
			}
			desired.held = append(
				desired.held,
				heldProjectProfile(&workspaces[index].Workspace, scope, profileName, err),
			)
			continue
		}
		projects = append(projects, resolved)
		scopes = append(scopes, scope)
	}
	discovered, err := discoverProjectSkills(ctx, registry, projects)
	if err != nil {
		return err
	}
	for index := range projects {
		scope := scopes[index]
		workspaceID, _, _ := strings.Cut(scope.ID, workspaceProfileScopeSeparator)
		if err := discovered[index].err; err != nil {
			desired.held = append(desired.held, heldProjectProfile(
				&projects[index].Workspace, scope, profileName,
				fmt.Errorf("daemon: discover workspace %q profile %q skills: %w", workspaceID, profile.Name, err),
			))
			continue
		}
		appendAgentResources(
			desired, scope, "config/workspace/"+workspaceID+"/profile/"+profile.ID, projects[index].Agents,
		)
		appendScopedSkillResources(
			desired,
			scope,
			skillPublicationSource{
				prefix: "skills/workspace/" + workspaceID + "/profile/" + strings.TrimSpace(profile.ID),
			},
			discovered[index].skills,
			resources.ResourceScopeKindWorkspaceProfile,
		)
	}
	return nil
}

func publishedWorkspaceID(resolved *workspacepkg.ResolvedWorkspace) string {
	if workspaceID := strings.TrimSpace(resolved.ID); workspaceID != "" {
		return workspaceID
	}
	return strings.TrimSpace(resolved.WorkspaceID)
}
