package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspace"
)

type projectConsentStore interface {
	PendingProjectBackfill(context.Context, string, string) (bool, error)
	ListProjectApprovals(context.Context, string, string) ([]store.ProjectApproval, error)
	SaveProjectApprovals(context.Context, string, string, []store.ProjectApproval, bool) error
	DeleteProjectApproval(context.Context, string, string, store.ProjectApproval) error
}

func (s *bootState) resolveProjectConsent(ctx context.Context, ws *workspace.ResolvedWorkspace, complete bool) error {
	repo, ok := s.registry.(projectConsentStore)
	if !ok || ws.ID == "" {
		return nil
	}
	profile := ws.ProfileID
	if profile == "" {
		profile = store.DefaultProfileID
	}
	pending, err := repo.PendingProjectBackfill(ctx, profile, ws.ID)
	if err != nil {
		return fmt.Errorf("daemon: check pending backfill for profile %q workspace %q: %w", profile, ws.ID, err)
	}
	if pending && (!complete || ws.ProfileName == "") {
		name := ws.ProfileName
		if name == "" {
			name = daemonDefaultProfileName
		}
		if _, err := s.workspaceResolver.ResolveForProfile(ctx, ws.ID, name); err != nil {
			return fmt.Errorf(
				"daemon: resolve profile for backfill for profile %q workspace %q: %w",
				profile,
				ws.ID,
				err,
			)
		}
		pending = false
	}
	if complete {
		if err := collectProjectSkills(ctx, ws); err != nil {
			return fmt.Errorf("daemon: collect skills for profile %q workspace %q: %w", profile, ws.ID, err)
		}
	}
	if pending {
		items := ws.Config.ProjectDeclarations(ws.RootDir)
		rows := make([]store.ProjectApproval, 0, len(items))
		for _, item := range items {
			rows = append(rows, projectApprovalRecord(item))
		}
		if err := repo.SaveProjectApprovals(ctx, profile, ws.ID, rows, true); err != nil {
			return fmt.Errorf("daemon: save backfill for profile %q workspace %q: %w", profile, ws.ID, err)
		}
	}
	rows, err := repo.ListProjectApprovals(ctx, profile, ws.ID)
	if err != nil {
		return fmt.Errorf("daemon: list approvals for profile %q workspace %q: %w", profile, ws.ID, err)
	}
	grants := make([]config.ProjectDeclaration, 0, len(rows))
	for _, r := range rows {
		grants = append(
			grants,
			config.ProjectDeclaration{
				Kind:       r.Kind,
				Source:     r.Source,
				Name:       r.Name,
				Digest:     r.Digest,
				ApprovedAt: r.ApprovedAt,
			},
		)
	}
	ws.Config.ApplyProjectApprovals(ws.RootDir, ws.Agents, grants)
	return nil
}

func collectProjectSkills(ctx context.Context, ws *workspace.ResolvedWorkspace) error {
	for _, path := range ws.Skills {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("daemon: delete approval %q for profile %q workspace %q: %w", item.ID, profile, id, err)
		}
		var source skills.SkillSource
		switch path.DiscoveryLayer() {
		case config.WorkspaceDiscoverySourceWorkspace, "":
			source = skills.SourceWorkspace
		case config.WorkspaceDiscoverySourceWorkspaceProfile:
			source = skills.SourceWorkspaceProfile
		case config.WorkspaceDiscoverySourceAdditional:
			source = skills.SourceAdditional
		default:
			continue
		}
		skill, err := skills.ParseSkillFileWithSource(filepath.Join(path.Dir, "SKILL.md"), source)
		if err != nil {
			continue
		}
		for _, h := range skill.Hooks {
			ws.Config.AddProjectHook(skill.FilePath, h)
		}
	}
	return ctx.Err()
}

func projectApprovalRecord(item config.ProjectDeclaration) store.ProjectApproval {
	return store.ProjectApproval{
		Kind:       item.Kind,
		Source:     item.Source,
		Name:       item.Name,
		Digest:     item.Digest,
		ApprovedAt: approvalTimestamp(),
	}
}

func (s *bootState) ChangeProjectConsent(
	ctx context.Context,
	profile, id string,
	item config.ProjectDeclaration,
	revoke bool,
) error {
	repo, ok := s.registry.(projectConsentStore)
	if !ok {
		return errors.New("daemon: project consent store is unavailable")
	}
	row := projectApprovalRecord(item)
	if revoke {
		if err := repo.DeleteProjectApproval(ctx, profile, id, row); err != nil {
			return fmt.Errorf("daemon: save approval %q for profile %q workspace %q: %w", item.ID, profile, id, err)
		}
	} else if err := repo.SaveProjectApprovals(ctx, profile, id, []store.ProjectApproval{row}, false); err != nil {
		return err
	}
	s.workspaceResolver.Invalidate(id)
	if s.hookBindings != nil {
		return s.hookBindings.Sync(ctx)
	}
	return nil
}

type projectHookCatalog struct {
	*hooks.Hooks
	state *bootState
}

func (c projectHookCatalog) CatalogForWorkspace(
	ctx context.Context,
	filter hooks.CatalogFilter,
) ([]hooks.CatalogEntry, error) {
	active, err := c.Catalog(filter)
	if err != nil || filter.WorkspaceID == "" || c.state.workspaceResolver == nil {
		return active, err
	}
	name := daemonDefaultProfileName
	if filter.ProfileID != "" && c.state.profiles != nil {
		name, err = c.state.profiles.ProfileName(ctx, filter.ProfileID)
		if err != nil {
			return nil, fmt.Errorf(
				"daemon: resolve profile %q for workspace %q: %w",
				filter.ProfileID,
				filter.WorkspaceID,
				err,
			)
		}
	}
	ws, err := c.state.workspaceResolver.ResolveForProfile(ctx, filter.WorkspaceID, name)
	if err != nil {
		return nil, fmt.Errorf("daemon: resolve workspace %q for profile %q: %w", filter.WorkspaceID, name, err)
	}
	for _, raw := range scopeWorkspaceHookDecls(ws.Config.WaitingProjectHooks(), &ws) {
		if entry, ok := hooks.WaitingCatalogEntry(raw, filter); ok {
			active = append(active, entry)
		}
	}
	return active, nil
}
