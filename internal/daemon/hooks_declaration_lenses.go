package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	extensionpkg "github.com/compozy/compozy/internal/extension"
	hookspkg "github.com/compozy/compozy/internal/hooks"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// hookLensResolver resolves the configuration that a profile sees in a project and in work without a project.
type hookLensResolver interface {
	workspacepkg.ProfileRuntimeResolver
	workspacepkg.UserRuntimeResolver
}

// hookProfileLenses declares the hooks that each active profile sees. Work of a profile reads the
// configuration of that profile, so its hooks must come from the same configuration.
type hookProfileLenses struct {
	resolver   hookLensResolver
	profiles   []extensionpkg.ProfileLens
	projectIDs []string
	load       hookDeclarationLoader
	logger     *slog.Logger
	// unscoped has, for each profile, the published hooks whose event names no project.
	unscoped map[string]map[string]struct{}
}

type hookDeclarationLoader func(*workspacepkg.ResolvedWorkspace) (projectHookDeclarations, error)

type profileHookDeclarations struct {
	profileID string
	rootDir   string
	hooks     projectHookDeclarations
}

// newHookProfileLenses lists the projects before the caller resolves them. A project that is registered in
// between then gets a hook two times until the next rebuild. The other order gives it no hook.
func newHookProfileLenses(
	ctx context.Context,
	registry workspaceRegistryReader,
	workspaceResolver workspacepkg.RuntimeResolver,
	profiles extensionProfileCatalog,
	load hookDeclarationLoader,
	logger *slog.Logger,
) (hookProfileLenses, error) {
	resolver, ok := workspaceResolver.(hookLensResolver)
	if !ok || registry == nil || profiles == nil {
		return hookProfileLenses{load: load}, nil
	}
	rows, err := profiles.List(ctx)
	if err != nil {
		return hookProfileLenses{}, fmt.Errorf("daemon: list profiles for hooks rebuild: %w", err)
	}
	projects, err := registry.ListWorkspaces(ctx)
	if err != nil {
		return hookProfileLenses{}, fmt.Errorf("daemon: list workspaces for hooks rebuild: %w", err)
	}
	projectIDs := make([]string, 0, len(projects))
	for idx := range projects {
		if projects[idx].ArchivedAt == nil {
			projectIDs = append(projectIDs, strings.TrimSpace(projects[idx].ID))
		}
	}
	slices.Sort(projectIDs)
	return hookProfileLenses{
		resolver:   resolver,
		profiles:   activeExtensionProfileLenses(rows),
		projectIDs: projectIDs,
		load:       load,
		logger:     logger,
	}, nil
}

// withoutProject declares the hooks for work without a project. It runs before the projects, which leave out
// the hooks that it already publishes for all projects.
//
// It skips a profile whose configuration does not load, because that profile cannot start such work.
func (l *hookProfileLenses) withoutProject(ctx context.Context) (projectHookDeclarations, error) {
	lenses := make([]profileHookDeclarations, 0, len(l.profiles))
	for _, profile := range l.profiles {
		lens, err := l.loadProfile(profile, func() (workspacepkg.ResolvedWorkspace, error) {
			return l.resolver.ResolveUser(ctx, profile.ID)
		})
		if err != nil {
			if ctx.Err() != nil {
				return projectHookDeclarations{}, fmt.Errorf(
					"daemon: declare hooks of profile %q without a project: %w", profile.Name, err,
				)
			}
			l.warnSkipped(profile, "", err)
			continue
		}
		lenses = append(lenses, lens)
	}
	unscoped, err := unscopedHookKeys(lenses)
	if err != nil {
		return projectHookDeclarations{}, err
	}
	l.unscoped = unscoped
	return l.merge(lenses, l.projectIDs)
}

// inProject declares the hooks for work in one project. A profile whose configuration does not load gets the
// hooks of the project itself, so that a hook that protects the project continues to run.
func (l *hookProfileLenses) inProject(
	ctx context.Context,
	project *workspacepkg.ResolvedWorkspace,
) (projectHookDeclarations, error) {
	if len(l.profiles) == 0 {
		return l.load(project)
	}
	lenses := make([]profileHookDeclarations, 0, len(l.profiles))
	consent, changingConsent := ctx.Value(hookConsentChangeKey{}).(hookConsentChange)
	for _, profile := range l.profiles {
		lens, err := l.loadProfile(profile, func() (workspacepkg.ResolvedWorkspace, error) {
			return l.resolver.ResolveForProfile(ctx, project.ID, profile.Name)
		})
		if err != nil {
			if ctx.Err() != nil ||
				(changingConsent && consent.approvesWorkspace(project.ID) && consent.profileID == profile.ID) {
				return projectHookDeclarations{}, fmt.Errorf(
					"daemon: declare hooks of profile %q for workspace %q: %w", profile.Name, project.ID, err,
				)
			}
			l.warnSkipped(profile, project.ID, err)
			lens, err = l.loadProfile(profile, func() (workspacepkg.ResolvedWorkspace, error) {
				// The skills of a profile are selected by its ID.
				fallback := *project
				fallback.Agents = slices.Clone(project.Agents)
				fallback.Config = project.Config.WithoutProjectConsent(fallback.Agents)
				fallback.ProfileID, fallback.ProfileName = profile.ID, profile.Name
				return fallback, nil
			})
			if err != nil {
				return projectHookDeclarations{}, err
			}
		}
		if err := lens.dropUnscoped(l.unscoped[lens.profileID]); err != nil {
			return projectHookDeclarations{}, err
		}
		lenses = append(lenses, lens)
	}
	return l.merge(lenses, nil)
}

func (l *hookProfileLenses) warnSkipped(profile extensionpkg.ProfileLens, projectID string, err error) {
	if l.logger == nil {
		return
	}
	l.logger.Warn(
		"daemon: skipped profile configuration while rebuilding hooks",
		"profile_id", profile.ID,
		hooksBridgeWorkspaceIDKey, projectID,
		"error", err,
	)
}

func (l *hookProfileLenses) loadProfile(
	profile extensionpkg.ProfileLens,
	resolve func() (workspacepkg.ResolvedWorkspace, error),
) (profileHookDeclarations, error) {
	resolved, err := resolve()
	if err != nil {
		return profileHookDeclarations{}, err
	}
	hooks, err := l.load(&resolved)
	if err != nil {
		return profileHookDeclarations{}, err
	}
	return profileHookDeclarations{
		profileID: profile.ID,
		rootDir:   strings.TrimSpace(resolved.RootDir),
		hooks:     hooks,
	}, nil
}

// merge shares identical hooks across active profiles unless consent belongs to each profile.
// The hooks do not run for work of the shadowed projects.
func (l *hookProfileLenses) merge(
	lenses []profileHookDeclarations,
	shadowed []string,
) (projectHookDeclarations, error) {
	configured, err := l.mergeSource(lenses, shadowed, func(hooks *projectHookDeclarations) []hookspkg.HookDecl {
		return hooks.configured
	})
	if err != nil {
		return projectHookDeclarations{}, err
	}
	skillHooks, err := l.mergeSource(lenses, shadowed, func(hooks *projectHookDeclarations) []hookspkg.HookDecl {
		return hooks.skills
	})
	if err != nil {
		return projectHookDeclarations{}, err
	}
	return projectHookDeclarations{configured: configured, skills: skillHooks}, nil
}

func (l *hookProfileLenses) mergeSource(
	lenses []profileHookDeclarations,
	shadowed []string,
	source func(*projectHookDeclarations) []hookspkg.HookDecl,
) ([]hookspkg.HookDecl, error) {
	type ownedHook struct {
		key       string
		profileID string
		decl      hookspkg.HookDecl
	}
	var hooks []ownedHook
	owners := make(map[string]int)
	for idx := range lenses {
		seen := make(map[string]struct{})
		for _, decl := range source(&lenses[idx].hooks) {
			key, err := hookDeclarationKey(decl)
			if err != nil {
				return nil, err
			}
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			owners[key]++
			hooks = append(hooks, ownedHook{key: key, profileID: lenses[idx].profileID, decl: decl})
		}
	}

	merged := make([]hookspkg.HookDecl, 0, len(hooks))
	published := make(map[string]struct{})
	for idx := range hooks {
		hook := &hooks[idx]
		profileID := hook.profileID
		// A held project must let one profile revoke consent without removing the other profiles' hooks.
		if owners[hook.key] == len(l.profiles) && hook.decl.PlacementConsentKey() == "" {
			if _, done := published[hook.key]; done {
				continue
			}
			published[hook.key] = struct{}{}
			profileID = ""
		}
		// An event without a project matches each project, so a shadow would stop the hook completely.
		excluded := shadowed
		if !hookEventNamesProject(hook.decl.Event) {
			excluded = nil
		}
		merged = append(merged, hook.decl.WithPlacement(profileID, excluded))
	}
	return merged, nil
}

// unscopedHookKeys lists, for each profile, the hooks whose event names no project.
func unscopedHookKeys(lenses []profileHookDeclarations) (map[string]map[string]struct{}, error) {
	keys := make(map[string]map[string]struct{}, len(lenses))
	for idx := range lenses {
		lens := &lenses[idx]
		profileKeys := make(map[string]struct{})
		for _, decls := range [][]hookspkg.HookDecl{lens.hooks.configured, lens.hooks.skills} {
			for _, decl := range decls {
				if hookEventNamesProject(decl.Event) {
					continue
				}
				key, err := lens.unscopedKey(decl)
				if err != nil {
					return nil, err
				}
				profileKeys[key] = struct{}{}
			}
		}
		keys[lens.profileID] = profileKeys
	}
	return keys, nil
}

// dropUnscoped removes the project copies of a hook that already runs for work without a project. Such an
// event has one dispatch for all projects, and each copy would run again.
func (d *profileHookDeclarations) dropUnscoped(published map[string]struct{}) error {
	if len(published) == 0 {
		return nil
	}
	for _, decls := range []*[]hookspkg.HookDecl{&d.hooks.configured, &d.hooks.skills} {
		kept := make([]hookspkg.HookDecl, 0, len(*decls))
		for _, decl := range *decls {
			if !hookEventNamesProject(decl.Event) {
				key, err := d.unscopedKey(decl)
				if err != nil {
					return err
				}
				if _, ok := published[key]; ok {
					continue
				}
			}
			kept = append(kept, decl)
		}
		*decls = kept
	}
	return nil
}

func (d *profileHookDeclarations) unscopedKey(decl hookspkg.HookDecl) (string, error) {
	if strings.TrimSpace(decl.WorkingDir) == d.rootDir {
		decl.WorkingDir = ""
	}
	// Consent identifies the binding, but does not change what runs for an event without a project.
	decl.HookPlacement = nil
	return hookDeclarationKey(decl)
}

// hookDeclarationKey identifies a declaration by all of its published fields except the owner.
func hookDeclarationKey(decl hookspkg.HookDecl) (string, error) {
	encoded, err := json.Marshal(newHookBindingCodecSpec(decl.WithPlacement("", nil)))
	if err != nil {
		return "", fmt.Errorf("daemon: encode hook %q for comparison: %w", decl.Name, err)
	}
	return string(encoded), nil
}
