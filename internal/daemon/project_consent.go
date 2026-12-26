package daemon

import (
	"context"
	"errors"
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
		return err
	}
	if pending && (!complete || ws.ProfileName == "") {
		name := ws.ProfileName
		if name == "" {
			name = daemonDefaultProfileName
		}
		if _, err := s.workspaceResolver.ResolveForProfile(ctx, ws.ID, name); err != nil {
			return err
		}
		pending = false
	}
	if complete {
		collectProjectSkills(ws)
	}
	if pending {
		items := ws.Config.ProjectDeclarations(ws.RootDir)
		rows := make([]store.ProjectApproval, 0, len(items))
		for _, item := range items {
			rows = append(rows, projectApprovalRecord(item))
		}
		if err := repo.SaveProjectApprovals(ctx, profile, ws.ID, rows, true); err != nil {
			return err
		}
	}
	rows, err := repo.ListProjectApprovals(ctx, profile, ws.ID)
	if err != nil {
		return err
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

func collectProjectSkills(ws *workspace.ResolvedWorkspace) {
	for _, path := range ws.Skills {
		var source skills.SkillSource
		switch path.Source {
		case "workspace", "":
			source = skills.SourceWorkspace
		case "workspace_profile":
			source = skills.SourceWorkspaceProfile
		case "additional":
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
	items []config.ProjectDeclaration,
	revoke bool,
) error {
	repo, ok := s.registry.(projectConsentStore)
	if !ok {
		return errors.New("daemon: project consent store is unavailable")
	}
	if revoke {
		if err := repo.DeleteProjectApproval(ctx, profile, id, projectApprovalRecord(items[0])); err != nil {
			return err
		}
	} else {
		rows := make([]store.ProjectApproval, 0, len(items))
		for _, item := range items {
			rows = append(rows, projectApprovalRecord(item))
		}
		if err := repo.SaveProjectApprovals(ctx, profile, id, rows, false); err != nil {
			return err
		}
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
			return nil, err
		}
	}
	ws, err := c.state.workspaceResolver.ResolveForProfile(ctx, filter.WorkspaceID, name)
	if err != nil {
		return nil, err
	}
	for _, h := range scopeWorkspaceHookDecls(ws.Config.WaitingProjectHooks(), &ws) {
		if filter.Event != "" && filter.Event != h.Event || filter.Source != nil && *filter.Source != h.Source ||
			filter.Mode != "" &&
				filter.Mode != h.Mode || filter.AgentName != "" && h.Matcher.AgentName != "" && h.Matcher.AgentName != filter.AgentName {
			continue
		}
		active = append(
			active,
			hooks.CatalogEntry{
				ApprovalState: "waiting",
				Name:          h.Name,
				Event:         h.Event,
				Source:        h.Source,
				SkillSource:   h.SkillSource,
				Mode:          h.Mode,
				Required:      h.Required,
				Priority:      h.Priority,
				Timeout:       h.Timeout,
				ExecutorKind:  h.ExecutorKind,
				Matcher:       h.Matcher,
			},
		)
	}
	return active, nil
}
