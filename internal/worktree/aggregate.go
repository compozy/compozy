package worktree

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

// ListAggregate reads authorized stored state without Git discovery or status refresh.
func (s *Service) ListAggregate(
	ctx context.Context,
	scope store.ReadScope,
	allowedWorkspaces map[string]bool,
	includeRemoved bool,
) (*DetailedListing, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	result := &DetailedListing{Worktrees: []Inspection{}}
	if len(allowedWorkspaces) == 0 {
		return result, nil
	}
	reader, ok := s.store.(interface {
		ListAggregate(ctx context.Context, includeRemoved bool) ([]Worktree, error)
		ListAggregateStatuses(ctx context.Context, includeRemoved bool) (map[string]Status, error)
	})
	if !ok {
		return nil, fmt.Errorf("worktree aggregate store unavailable")
	}
	rows, err := reader.ListAggregate(ctx, includeRemoved)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(row Worktree) bool {
		return !scope.Matches(row.ProfileID) || !allowedWorkspaces[row.WorkspaceID]
	})
	result.Worktrees, err = s.inspectRows(ctx, rows, func() (map[string]Status, error) {
		return reader.ListAggregateStatuses(ctx, includeRemoved)
	})
	if err != nil {
		return nil, err
	}
	s.hydrateDisplayPullRequests(ctx, result.Worktrees)
	return result, nil
}
