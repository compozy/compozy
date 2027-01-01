package inputqueue

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// EnqueueQuotaWait persists a durable provider-quota wait row. Duplicate inserts for the same
// source turn return the existing row and created=false.
func (s *Service) EnqueueQuotaWait(
	ctx context.Context,
	insert store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, bool, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return store.SessionInputQueueEntry{}, false, errors.New("inputqueue: quota wait store is unavailable")
	}
	if insert.ID == "" {
		id, err := s.newID()
		if err != nil {
			return store.SessionInputQueueEntry{}, false, err
		}
		insert.ID = id
	}
	if insert.Now.IsZero() {
		insert.Now = s.now()
	}
	if insert.QueueCap <= 0 {
		insert.QueueCap = max(s.cfg.QueueCap, 1)
	}
	insert.Refused = insert.Refused.Clone()
	if insert.Refused != nil {
		for index := range insert.Refused.Followers {
			id, err := s.newID()
			if err != nil {
				return store.SessionInputQueueEntry{}, false, err
			}
			insert.Refused.Followers[index].RestoredID = id
		}
	}
	return owner.EnqueueQuotaWaitInput(ctx, insert)
}

// PendingQuotaWaits lists queued or dispatching quota wait rows for one session.
func (s *Service) PendingQuotaWaits(ctx context.Context, sessionID string) ([]store.SessionInputQueueEntry, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return nil, nil
	}
	return owner.ListPendingQuotaWaitInputsForSession(ctx, sessionID)
}

// AllPendingQuotaWaits lists queued or dispatching quota wait rows across unarchived sessions.
func (s *Service) AllPendingQuotaWaits(ctx context.Context) ([]store.SessionInputQueueEntry, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return nil, nil
	}
	return owner.ListPendingQuotaWaitInputs(ctx)
}

// ListStoppedQuotaWaitSessionIDs returns unarchived stopped sessions with queued wait rows.
func (s *Service) ListStoppedQuotaWaitSessionIDs(ctx context.Context) ([]string, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return nil, nil
	}
	return owner.ListStoppedQuotaWaitSessionIDs(ctx)
}

// CancelQuotaWaits cancels queued quota wait rows for a session (filtered by mode when non-empty).
func (s *Service) CancelQuotaWaits(
	ctx context.Context,
	sessionID string,
	mode string,
) ([]store.SessionInputQueueEntry, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return nil, nil
	}
	return owner.CancelPendingQuotaWaitInputs(ctx, sessionID, mode, s.now())
}

// CancelLifecycleQuotaWaits cancels queued or dispatching quota wait rows before a stop, archive, or delete.
func (s *Service) CancelLifecycleQuotaWaits(
	ctx context.Context,
	sessionID string,
) ([]store.SessionInputQueueEntry, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return nil, nil
	}
	return owner.CancelLifecycleQuotaWaitInputs(ctx, sessionID, s.now())
}

// CancelQuotaWaitForSourceTurn removes a queued wait row if its source turn finished with a result.
func (s *Service) CancelQuotaWaitForSourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (bool, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return false, nil
	}
	return owner.CancelQuotaWaitBySourceTurn(ctx, sessionID, sourceTurnID, s.now())
}

// RemoveQuotaWaitForSourceTurn deletes a queued wait row, and the followers behind it, when its source turn
// continues. It is then as if the row was never written.
func (s *Service) RemoveQuotaWaitForSourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (bool, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return false, nil
	}
	return owner.RemoveQuotaWaitBySourceTurn(ctx, sessionID, sourceTurnID)
}

// HasQuotaWaitForSourceTurn reports whether a quota wait row was recorded for sourceTurnID.
func (s *Service) HasQuotaWaitForSourceTurn(ctx context.Context, sessionID, sourceTurnID string) (bool, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return false, nil
	}
	return owner.HasQuotaWaitForSourceTurn(ctx, sessionID, sourceTurnID)
}

// QuotaWaitForSourceTurn returns the quota wait row that was recorded for sourceTurnID, in any status.
func (s *Service) QuotaWaitForSourceTurn(
	ctx context.Context,
	sessionID string,
	sourceTurnID string,
) (store.SessionInputQueueEntry, bool, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return store.SessionInputQueueEntry{}, false, nil
	}
	return owner.GetQuotaWaitForSourceTurn(ctx, sessionID, sourceTurnID)
}

// InputsOfTurn returns the queue rows that turnID carried, in any status.
func (s *Service) InputsOfTurn(
	ctx context.Context,
	sessionID string,
	turnID string,
) ([]store.SessionInputQueueEntry, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return nil, nil
	}
	return owner.ListSessionInputsOfTurn(ctx, sessionID, turnID)
}

// QuotaWaitNow returns the queue service clock for consistent wait timestamps.
func (s *Service) QuotaWaitNow() time.Time {
	return s.now()
}

// ReplaceDispatchingQuotaWait atomically settles one dispatching quota wait row as canceled and,
// when replacement is non-nil, inserts the replacement queued wait row in the same transaction.
func (s *Service) ReplaceDispatchingQuotaWait(
	ctx context.Context,
	sessionID string,
	entryID string,
	replacement *store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return store.SessionInputQueueEntry{}, errors.New("inputqueue: quota wait store is unavailable")
	}
	var prepared *store.SessionInputQueueInsert
	if replacement != nil {
		copyInsert := *replacement
		if copyInsert.ID == "" {
			id, err := s.newID()
			if err != nil {
				return store.SessionInputQueueEntry{}, err
			}
			copyInsert.ID = id
		}
		if copyInsert.Now.IsZero() {
			copyInsert.Now = s.now()
		}
		if copyInsert.QueueCap <= 0 {
			copyInsert.QueueCap = max(s.cfg.QueueCap, 1)
		}
		prepared = &copyInsert
	}
	return owner.ReplaceDispatchingQuotaWaitInput(ctx, sessionID, entryID, prepared, s.now())
}

func (s *Service) UpdateQuotaWaitRoute(ctx context.Context, sessionID, entryID string,
	before, after *store.SessionInputQuotaWait) (bool, error) {
	owner, ok := s.store.(store.SessionInputQuotaWaitStore)
	if !ok {
		return false, nil
	}
	return owner.UpdateQuotaWaitRoute(ctx, sessionID, entryID, before, after)
}
