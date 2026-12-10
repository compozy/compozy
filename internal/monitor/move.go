package monitor

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

type MoveWatch struct {
	Monitor    Monitor
	Repository string
	Number     int
}

func (s *Service) MoveWatches(sessionID string) []MoveWatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []MoveWatch
	for _, item := range s.sessions[sessionID] {
		if !item.occupies() && item.state.Status != StatusUndelivered {
			continue
		}
		watch := MoveWatch{Monitor: item.state.observable()}
		if item.pullRequest != nil {
			watch.Repository, watch.Number = item.pullRequest.repoKey, item.pullRequest.cursor.Number
		}
		result = append(result, watch)
	}
	slices.SortFunc(result, func(left, right MoveWatch) int {
		return strings.Compare(left.Monitor.ID, right.Monitor.ID)
	})
	return result
}

// RecreateMovedPullRequest verifies the original PR using the target's forge credentials.
func (s *Service) RecreateMovedPullRequest(ctx context.Context, spec Spec, repository string, number int) error {
	target, err := s.resolvePullRequest(ctx, spec)
	if err != nil {
		return err
	}
	if target.RepoKey != repository || number < 1 {
		return fmt.Errorf("%w: missing move pull request identity", ErrInvalid)
	}
	observation, ok := s.readPullRequest(ctx, target)
	if !ok {
		return ctx.Err()
	}
	if observation.Lookup != PullRequestFound || observation.Number != number {
		return fmt.Errorf("%w: pull request %d is unavailable", ErrNotFound, number)
	}
	for _, watch := range s.MoveWatches(spec.SessionID) {
		if watch.Repository == repository && watch.Monitor.Branch == target.Branch &&
			watch.Monitor.Status != StatusUndelivered {
			return nil
		}
	}
	_, err = s.Create(ctx, spec)
	return err
}
