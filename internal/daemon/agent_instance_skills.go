package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (r instanceDefinitions) resolveWorkspace(
	ctx context.Context,
	profileID, workspaceID string,
) (workspacepkg.ResolvedWorkspace, error) {
	if workspaceID == "" {
		return r.workspaces.ResolveUser(ctx, profileID)
	}
	name, err := r.profiles.ProfileName(ctx, profileID)
	if err != nil {
		return workspacepkg.ResolvedWorkspace{}, err
	}
	return r.workspaces.ResolveForProfile(ctx, workspaceID, name)
}

func (d *Daemon) bindInstanceSkillReviews(
	state *bootState,
	provider instanceRepositoryProvider,
	definitions instanceDefinitions,
) {
	api := state.agentInstances
	reviews := provider.SkillReviews()
	api.SkillProposals = &agentinstance.SkillProposalService{
		Store: reviews, Evidence: reviews, Authority: api.Authority,
		DraftRoot: filepath.Join(d.homePaths.HomeDir, "skill-reviews"),
		HomeID:    skillInstallHomeID(d.homePaths.HomeDir),
		Publisher: skillCatalogPublisher{state: state},
		Locks:     agentinstance.NewSkillInstallLocks(),
		AutoApprove: func(ctx context.Context, instanceID string) (bool, error) {
			instance, err := api.Store.Get(ctx, instanceID)
			return err == nil && instance.ArchivedAt == nil && instance.SkillAutoApprove, err
		},
		SkillNameInUse: func(ctx context.Context, instance agentinstance.Instance, name string) (bool, error) {
			resolved, err := definitions.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
			if err != nil {
				return false, err
			}
			agent, err := definitions.agents.ResolveAgent(instance.AgentName, &resolved)
			if err != nil {
				return false, err
			}
			inventory, err := state.skillsRegistry.ForAgentDef(ctx, &resolved, agent)
			return slices.ContainsFunc(inventory, func(skill *skills.Skill) bool {
				return skill.Meta.Name == name
			}), err
		},
	}
	api.SkillRecoveryRoot = definitions.skillRecoveryRoot
	api.SkillTarget = func(ctx context.Context, instance agentinstance.Instance) (string, []string, error) {
		resolved, target, err := definitions.skillTargetRoot(ctx, instance)
		if err != nil {
			return "", nil, err
		}
		if state.skillsRegistry == nil {
			return "", nil, errors.New("skill source roots unavailable")
		}
		roots, err := state.skillsRegistry.SkillSourceRoots(ctx, &resolved)
		if err != nil {
			return "", nil, err
		}
		scans := []string{target}
		for _, root := range roots {
			scans = append(scans, root.Spec.Dir)
		}
		return target, scans, nil
	}
}

// reconcileSkillInstalls runs the skill install Reconcile for every target root of this home's
// instances, archived ones included. Root lookup and reconcile failures are logged per instance or
// root and never block startup; a retained conflict stays blocked until the operator resolves it.
func reconcileSkillInstalls(ctx context.Context, state *bootState, definitions instanceDefinitions) {
	api := state.agentInstances
	seen := map[string]bool{}
	// Archived instances are included: an interrupted install under a root whose last instance was
	// archived is still recovered.
	query := agentinstance.ListQuery{AllProfiles: true, AllWorkspaces: true, IncludeArchived: true, Limit: 100}
	for {
		page, err := api.Store.List(ctx, query)
		if err != nil {
			state.logger.ErrorContext(ctx, "daemon: list instances for skill install reconcile", "error", err)
			return
		}
		for _, instance := range page {
			root, err := definitions.skillRecoveryRoot(ctx, instance)
			if err != nil {
				state.logger.ErrorContext(ctx, "daemon: locate skill root for startup reconcile",
					"instance_id", instance.ID, "error", err)
				continue
			}
			if root == "" || seen[root] {
				continue
			}
			seen[root] = true
			if err := api.SkillProposals.ReconcileTargetRoot(ctx, root); err != nil {
				state.logger.ErrorContext(ctx, "daemon: reconcile skill installs at startup",
					"target_root", root, "error", err)
			}
		}
		if len(page) < query.Limit {
			return
		}
		query.AfterID = page[len(page)-1].ID
	}
}

// skillTargetRoot is the root an instance installs approved skills into: the workspace skills root,
// or the definition's agent-local skills directory for a global instance. Live requests resolve the
// agent definition for both.
func (r instanceDefinitions) skillTargetRoot(
	ctx context.Context,
	instance agentinstance.Instance,
) (workspacepkg.ResolvedWorkspace, string, error) {
	resolved, err := r.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
	if err != nil {
		return resolved, "", err
	}
	agent, err := r.agents.ResolveAgent(instance.AgentName, &resolved)
	if err != nil {
		return resolved, "", err
	}
	target, err := skillTargetFor(resolved.RootDir, instance, agent.SourcePath)
	return resolved, target, err
}

// skillRecoveryRoot is the target root startup recovery and conflict discovery reach. A workspace root
// comes from the workspace alone, so it is found even after the instance's agent definition was
// removed; only a global instance needs its definition to locate the root. An instance whose root is
// absent or out of scope (workspace gone or archived, agent unavailable, no target) returns "" with no
// error; any other lookup failure is returned so discovery is never silently incomplete.
func (r instanceDefinitions) skillRecoveryRoot(ctx context.Context, instance agentinstance.Instance) (string, error) {
	root, err := r.locateSkillRecoveryRoot(ctx, instance)
	if skillRootAbsent(err) {
		return "", nil
	}
	return root, err
}

func skillRootAbsent(err error) bool {
	return errors.Is(err, workspacepkg.ErrWorkspaceNotFound) || errors.Is(err, workspacepkg.ErrWorkspaceRootMissing) ||
		errors.Is(err, store.ErrWorkspaceArchived) || errors.Is(err, workspacepkg.ErrAgentNotAvailable) ||
		errors.Is(err, agentinstance.ErrSkillReviewNoTarget)
}

func (r instanceDefinitions) locateSkillRecoveryRoot(
	ctx context.Context,
	instance agentinstance.Instance,
) (string, error) {
	if instance.WorkspaceID == "" {
		_, target, err := r.skillTargetRoot(ctx, instance)
		return target, err
	}
	resolved, err := r.resolveWorkspace(ctx, instance.ProfileID, instance.WorkspaceID)
	if err != nil {
		return "", err
	}
	return skillTargetFor(resolved.RootDir, instance, "")
}

// skillTargetFor derives the target root: the workspace skills root for a workspace instance, the
// skills directory beside the agent definition (agentSource) for a global one.
func skillTargetFor(
	workspaceRoot string,
	instance agentinstance.Instance,
	agentSource string,
) (string, error) {
	if instance.WorkspaceID != "" {
		return filepath.Join(workspaceRoot, compozyconfig.DirName, compozyconfig.SkillsDirName), nil
	}
	if !filepath.IsAbs(agentSource) {
		return "", agentinstance.ErrSkillReviewNoTarget
	}
	return filepath.Join(filepath.Dir(agentSource), compozyconfig.SkillsDirName), nil
}

// skillCatalogPublisher refreshes the skill catalog after a committed skill change.
type skillCatalogPublisher struct{ state *bootState }

var _ agentinstance.SkillPublisher = skillCatalogPublisher{}

func (p skillCatalogPublisher) SkillPublished(ctx context.Context) error {
	if p.state.agentSkillResources == nil {
		return errors.New("skill resource publication unavailable")
	}
	return ignoreHeldExtensions(p.state.agentSkillResources.SyncSkills(ctx))
}

// skillInstallHomeID is the SHA-256 of the canonical home directory, written into install-log
// entries so each home projects only its own reviews.
func skillInstallHomeID(homeDir string) string {
	if canonical, err := fileutil.CanonicalPathWithExistingPrefix(homeDir); err == nil {
		homeDir = canonical
	}
	sum := sha256.Sum256([]byte(homeDir))
	return hex.EncodeToString(sum[:])
}
