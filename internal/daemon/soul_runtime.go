package daemon

import (
	"context"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
)

type soulRunStore interface {
	ListExecutionsBySession(ctx context.Context, sessionID string) ([]execution.Execution, error)
}

type soulRunActivityChecker struct {
	store soulRunStore
}

func soulSnapshotStoreDependency(value any) session.SoulSnapshotStore {
	store, ok := value.(session.SoulSnapshotStore)
	if !ok {
		return nil
	}
	return store
}

func sessionHealthStoreDependency(value any) session.HealthStore {
	store, ok := value.(session.HealthStore)
	if !ok {
		return nil
	}
	return store
}

func soulRunActivityCheckerDependency(value any) session.SoulRunActivityChecker {
	store, ok := value.(soulRunStore)
	if !ok {
		return nil
	}
	return soulRunActivityChecker{store: store}
}

func (c soulRunActivityChecker) HasActiveRunForSession(
	ctx context.Context,
	sessionID string,
	now time.Time,
) (bool, error) {
	trimmedSessionID := strings.TrimSpace(sessionID)
	if c.store == nil || trimmedSessionID == "" {
		return false, nil
	}
	executions, err := c.store.ListExecutionsBySession(ctx, trimmedSessionID)
	if err != nil {
		return false, err
	}
	now = now.UTC()
	for idx := range executions {
		exec := &executions[idx]
		if strings.TrimSpace(exec.SessionID) != trimmedSessionID {
			continue
		}
		switch exec.Status.Normalize() {
		case execution.StatusClaimed, execution.StatusStarting, execution.StatusRunning:
			if exec.LeaseUntil.IsZero() || exec.LeaseUntil.After(now) {
				return true, nil
			}
		}
	}
	return false, nil
}
