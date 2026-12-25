package worktree

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	listStatusConcurrency = 8
	listStatusReadTimeout = 10 * time.Second
	listStatusBudget      = 30 * time.Second
)

// refreshStatuses rereads the Git status of each ready worktree of a list. A slow or broken checkout
// gets a read error in its own status. When the budget ends first, a row keeps its cached status, and
// the timestamp of that status shows its age. A long list thus always answers.
func (s *Service) refreshStatuses(ctx context.Context, inspections []Inspection) error {
	ready := make([]*Inspection, 0, len(inspections))
	for index := range inspections {
		if inspections[index].Worktree.State == StateReady {
			ready = append(ready, &inspections[index])
		}
	}
	if len(ready) == 0 {
		return nil
	}
	if _, err := s.capability.Check(ctx); err != nil {
		return err
	}
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(listStatusConcurrency)
	budgetCtx, cancel := context.WithTimeout(groupCtx, listStatusBudget)
	defer cancel()
	for _, inspection := range ready {
		group.Go(func() error {
			status, read := s.readListedStatus(budgetCtx, inspection.Worktree)
			if !read {
				return ctx.Err()
			}
			return s.saveListedStatus(groupCtx, inspection, status)
		})
	}
	return group.Wait()
}

// readListedStatus reports false when the time of the complete list ends before the read does.
func (s *Service) readListedStatus(ctx context.Context, item Worktree) (Status, bool) {
	if ctx.Err() != nil {
		return Status{}, false
	}
	readCtx, cancel := context.WithTimeout(ctx, listStatusReadTimeout)
	defer cancel()
	status := s.collectStatus(readCtx, item)
	if ctx.Err() != nil {
		return Status{}, false
	}
	if readCtx.Err() != nil {
		cause := fmt.Errorf("git status did not finish within %s", listStatusReadTimeout)
		return s.statusReadFailure(item, nil, cause), true
	}
	return status, true
}

// saveListedStatus announces only a changed status. Each announcement makes the open clients read the
// list again, and most rows of a refreshed list did not change.
func (s *Service) saveListedStatus(ctx context.Context, inspection *Inspection, status Status) error {
	item := inspection.Worktree
	err := s.store.SaveStatus(ctx, item.WorkspaceID, item.ID, status)
	if errors.Is(err, ErrNotFound) {
		// The worktree left the registry after the list read it.
		return nil
	}
	if err != nil {
		return fmt.Errorf("worktree: persist listed status: %w", err)
	}
	changed := !sameStatus(inspection.Status, status)
	inspection.Status = &status
	if changed {
		s.emit(ctx, EventStatusRefreshed, item)
	}
	return nil
}

func sameStatus(cached *Status, current Status) bool {
	if cached == nil {
		return false
	}
	previous := *cached
	previous.RefreshedAt, current.RefreshedAt = nil, nil
	return reflect.DeepEqual(previous, current)
}
