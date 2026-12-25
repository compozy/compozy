package daemon

import (
	"context"
	"errors"
	"fmt"

	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"

	profilepkg "github.com/compozy/compozy/internal/profile"

	"github.com/compozy/compozy/internal/skills"
	workspacepkg "github.com/compozy/compozy/internal/workspace"

	skillbundled "github.com/compozy/compozy/skills"
)

func (d *Daemon) bootFinalize(ctx context.Context, state *bootState) error {
	// Boot is past its discovery-heavy steps: workspace snapshots go back to their normal age bound.
	defer state.workspaceResolver.ReleaseSnapshots()
	if d.shouldVerifyBoundaries() {
		if boundaryErr := d.Boundaries(ctx); boundaryErr != nil {
			state.logger.Warn("daemon: boundary verification warning", "error", boundaryErr)
		}
	}
	return nil
}

func (d *Daemon) skillsRegistryConfig(cfg *compozyconfig.Config) skills.RegistryConfig {
	skillsConfig := compozyconfig.DefaultWithHome(d.homePaths).Skills
	if cfg == nil {
		return skills.RegistryConfig{
			BundledFS:        skillbundled.FS(),
			GlobalSkillRoots: compozyconfig.ResolveGlobalSkillRoots(&skillsConfig, d.homePaths),
			GlobalAgentsDir:  d.homePaths.AgentsDir,
		}
	}
	skillsConfig = cfg.Skills

	return skills.RegistryConfig{
		BundledFS:        skillbundled.FS(),
		GlobalSkillRoots: compozyconfig.ResolveGlobalSkillRoots(&skillsConfig, d.homePaths),
		GlobalAgentsDir:  d.homePaths.AgentsDir,
		DisabledSkills:   append([]string(nil), cfg.Skills.DisabledSkills...),
	}
}

func startSkillsWatcher(
	ctx context.Context,
	registry *skills.Registry,
	interval time.Duration,
	rootsProvider func(context.Context) ([]string, error),
	agentRootsProvider func(context.Context) ([]string, error),
	afterRefresh func(context.Context) error,
) (context.CancelFunc, chan struct{}) {
	if registry == nil {
		return nil, nil
	}

	watcherCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	watcher := skills.NewWatcher(registry, interval)
	watcher.SetRootsProvider(rootsProvider)
	watcher.SetAgentRootsProvider(agentRootsProvider)
	watcher.SetAfterRefresh(afterRefresh)
	go func() {
		defer close(done)
		watcher.Start(watcherCtx)
	}()
	return cancel, done
}

// workspaceSkillsConfigReader returns skills settings that are reloaded only after their config files change.
// It refuses a personal profile root that resolves inside the workspace.
type workspaceSkillsConfigReader interface {
	SkillsConfig(ws workspacepkg.Workspace, profileName string) (compozyconfig.SkillsConfig, error)
}

// workspaceSkillWatcherRoots leaves out the folders of a project that does not load, and it reports the
// project. The watcher reads the configuration on each poll, so it finds a repaired project itself.
func workspaceSkillWatcherRoots(
	homePaths compozyconfig.HomePaths,
	registry workspaceRegistryReader,
	profiles extensionProfileCatalog,
	configs workspaceSkillsConfigReader,
	tracker *heldSourceTracker,
) func(context.Context) ([]string, error) {
	if registry == nil || configs == nil {
		return nil
	}

	return func(ctx context.Context) ([]string, error) {
		workspaces, err := registry.ListWorkspaces(ctx)
		if err != nil {
			return nil, fmt.Errorf("daemon: list workspaces for skill watcher: %w", err)
		}

		profileNames, err := activeResourceProfileNames(ctx, profiles)
		if err != nil {
			return nil, err
		}
		roots := make([]string, 0, len(workspaces)*len(profileNames)*4)
		seen := make(map[string]struct{}, cap(roots))
		var held heldSources
		for idx := range workspaces {
			workspace := &workspaces[idx]
			for _, profileName := range profileNames {
				// SkillsConfig refuses a personal profile root inside the workspace before it reads settings.
				skillsConfig, err := configs.SkillsConfig(*workspace, profileName)
				if err != nil {
					if workspace.ArchivedAt == nil {
						held = append(held, heldProjectLayer(workspace, profileName, err))
					}
					continue
				}
				for _, root := range compozyconfig.WorkspaceDiscoveryRoots(
					workspace.RootDir, workspace.AdditionalDirs, homePaths, profileName,
				) {
					if root.Source == compozyconfig.WorkspaceDiscoverySourceGlobal {
						continue
					}
					for _, skillRoot := range root.SkillsDirs(&skillsConfig) {
						if _, exists := seen[skillRoot.Dir]; exists {
							continue
						}
						seen[skillRoot.Dir] = struct{}{}
						roots = append(roots, skillRoot.Dir)
					}
				}
			}
		}
		tracker.report(ctx, "skill folders", held.withoutLayersOfHeldProjects())

		return roots, nil
	}
}

func workspaceAgentWatcherRoots(
	homePaths compozyconfig.HomePaths,
	registry workspaceRegistryReader,
	profiles extensionProfileCatalog,
) func(context.Context) ([]string, error) {
	if registry == nil {
		return nil
	}
	return func(ctx context.Context) ([]string, error) {
		workspaces, err := registry.ListWorkspaces(ctx)
		if err != nil {
			return nil, fmt.Errorf("daemon: list workspaces for agent watcher: %w", err)
		}
		profileNames, err := activeResourceProfileNames(ctx, profiles)
		if err != nil {
			return nil, err
		}
		roots := make([]string, 0, len(workspaces)*len(profileNames)*3)
		seen := make(map[string]struct{}, cap(roots))
		validator := workspacepkg.NewProfileRootValidator(homePaths.HomeDir, homePaths.ProfilesDir)
		for _, workspace := range workspaces {
			for _, profileName := range profileNames {
				if err := validator.Validate(workspace.RootDir, profileName); err != nil {
					// The skill roots have the same rule, and they report the project.
					continue
				}
				for _, root := range compozyconfig.WorkspaceDiscoveryRoots(
					workspace.RootDir,
					workspace.AdditionalDirs,
					homePaths,
					profileName,
				) {
					if root.Source == compozyconfig.WorkspaceDiscoverySourceGlobal {
						continue
					}
					agentsDir := root.AgentsDir()
					if _, exists := seen[agentsDir]; exists {
						continue
					}
					seen[agentsDir] = struct{}{}
					roots = append(roots, agentsDir)
				}
			}
		}
		return roots, nil
	}
}

func activeResourceProfileNames(
	ctx context.Context,
	profiles extensionProfileCatalog,
) ([]string, error) {
	if profiles == nil {
		return []string{compozyconfig.DefaultProfileDirName}, nil
	}
	identities, err := profileIdentities(ctx, profiles)
	if err != nil {
		return nil, fmt.Errorf("daemon: list profiles for resource watcher: %w", err)
	}
	profileNames := make([]string, 0, len(identities))
	for _, profile := range identities {
		if profile.State == profilepkg.StateActive {
			profileNames = append(profileNames, profile.Name)
		}
	}
	if len(profileNames) == 0 {
		profileNames = append(profileNames, compozyconfig.DefaultProfileDirName)
	}
	return profileNames, nil
}

// profileIdentities avoids the owned-work counts of List, because watchers read profiles on each poll.
func profileIdentities(ctx context.Context, profiles extensionProfileCatalog) ([]profilepkg.Profile, error) {
	if reader, ok := profiles.(interface {
		ListIdentities(context.Context) ([]profilepkg.Profile, error)
	}); ok {
		return reader.ListIdentities(ctx)
	}
	listed, err := profiles.List(ctx)
	if err != nil {
		return nil, err
	}
	identities := make([]profilepkg.Profile, len(listed))
	for i := range listed {
		identities[i] = listed[i].Profile
	}
	return identities, nil
}

func stopSkillsWatcher(ctx context.Context, cancel context.CancelFunc, done <-chan struct{}) error {
	if cancel != nil {
		cancel()
	}
	if done == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("daemon: stop skills watcher context is required")
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func resolveDaemonPort(defaultPort int, server Server) int {
	type portReporter interface {
		Port() int
	}

	if reporter, ok := server.(portReporter); ok && reporter.Port() >= 0 {
		return reporter.Port()
	}
	return defaultPort
}
