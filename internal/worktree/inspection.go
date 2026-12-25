package worktree

import (
	"context"
	"fmt"
)

type AgentActivity string

const (
	AgentActivityIdle    AgentActivity = "idle"
	AgentActivityRunning AgentActivity = "running"
)

type Inspection struct {
	Worktree      Worktree
	Status        *Status
	ForgeStatus   *ForgeStatus
	Repo          RepoState
	AgentActivity AgentActivity
	// EmptySubmodules lists the submodule folders that have files in the project folder and none in this worktree.
	EmptySubmodules []string
}

type DetailedListing struct {
	Worktrees  []Inspection
	Discovered []DiscoveredWorktree
	Repo       RepoState
}

// Inspect returns durable registry and cached derived state. It probes only
// repository capability; status, discovery, and forge reads remain cached.
func (s *Service) Inspect(ctx context.Context, workspaceID, ref string) (*Inspection, error) {
	item, err := s.Resolve(ctx, workspaceID, ref)
	if err != nil {
		return nil, err
	}
	workspace, err := s.resolveWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	repo, err := s.repoState(ctx, workspace)
	if err != nil {
		return nil, err
	}
	inspection, err := s.inspectItem(ctx, *item)
	if err != nil {
		return nil, err
	}
	inspection.Repo = repo
	if repo.GitAvailable && item.State == StateReady {
		inspection.EmptySubmodules = submoduleFolders(item.Path, s.projectSubmodules(ctx, workspace.Root), false)
	}
	inspection.ForgeStatus = s.readDisplayPullRequest(ctx, *item)
	return &inspection, nil
}

// ListDetails returns the registry/discovery merge plus cached status, forge,
// and live activity. Git status is refreshed only when refresh is explicit.
func (s *Service) ListDetails(
	ctx context.Context,
	workspaceID string,
	refresh, includeRemoved bool,
) (*DetailedListing, error) {
	listing, err := s.list(ctx, workspaceID, refresh, includeRemoved)
	if err != nil {
		return nil, err
	}
	inspections, err := s.inspectRows(ctx, listing.Worktrees, func() (map[string]Status, error) {
		return s.store.ListStatuses(ctx, workspaceID, includeRemoved)
	})
	if err != nil {
		return nil, err
	}
	if refresh {
		if err := s.refreshStatuses(ctx, inspections); err != nil {
			return nil, err
		}
	}
	if listing.Repo.GitAvailable {
		s.markEmptySubmodules(ctx, listing.projectRoot, inspections)
	}
	s.hydrateDisplayPullRequests(ctx, inspections)
	return &DetailedListing{Worktrees: inspections, Discovered: listing.Discovered, Repo: listing.Repo}, nil
}

// markEmptySubmodules reads the submodules of the project once for all rows.
func (s *Service) markEmptySubmodules(ctx context.Context, projectRoot string, inspections []Inspection) {
	if len(inspections) == 0 {
		return
	}
	submodules := s.projectSubmodules(ctx, projectRoot)
	for idx := range inspections {
		if item := &inspections[idx]; item.Worktree.State == StateReady {
			item.EmptySubmodules = submoduleFolders(item.Worktree.Path, submodules, false)
		}
	}
}

// inspectRows adds cached status and live activity to a list. It reads both once for all rows.
func (s *Service) inspectRows(
	ctx context.Context,
	rows []Worktree,
	readStatuses func() (map[string]Status, error),
) ([]Inspection, error) {
	inspections := make([]Inspection, 0, len(rows))
	if len(rows) == 0 {
		return inspections, nil
	}
	statuses, err := readStatuses()
	if err != nil {
		return nil, fmt.Errorf("worktree: inspect cached statuses: %w", err)
	}
	var active map[string]bool
	if s.sessions != nil {
		if active, err = s.sessions.ActiveSessionWorktrees(ctx); err != nil {
			return nil, fmt.Errorf("worktree: inspect session activity: %w", err)
		}
	}
	for _, row := range rows {
		inspection := Inspection{Worktree: row, AgentActivity: AgentActivityIdle}
		if status, ok := statuses[row.ID]; ok {
			inspection.Status = &status
		}
		if active[row.ID] {
			inspection.AgentActivity = AgentActivityRunning
		}
		inspections = append(inspections, inspection)
	}
	return inspections, nil
}

func (s *Service) inspectItem(ctx context.Context, item Worktree) (Inspection, error) {
	status, err := s.store.GetStatus(ctx, item.WorkspaceID, item.ID)
	if err != nil {
		return Inspection{}, fmt.Errorf("worktree: inspect cached status: %w", err)
	}
	activity := AgentActivityIdle
	if s.sessions != nil {
		active, activeErr := s.sessions.HasActiveSession(ctx, item.WorkspaceID, item.ID)
		if activeErr != nil {
			return Inspection{}, fmt.Errorf("worktree: inspect session activity: %w", activeErr)
		}
		if active {
			activity = AgentActivityRunning
		}
	}
	return Inspection{
		Worktree: item, Status: status, AgentActivity: activity,
	}, nil
}
