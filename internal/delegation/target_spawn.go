package delegation

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type spawnPolicy interface {
	preCreate(context.Context, *Child, string) error
}

// The worker owns the decision. Each peer request only waits for its result.
type spawnEvaluation struct {
	done    chan struct{}
	key     string
	created string
	grant   Grant
	limit   int
	denied  bool
	answer  Answer
	err     error
}

func (s *spawnEvaluation) wait(ctx context.Context) (Answer, error) {
	// Leave time for the peer to receive a retryable response before the start deadline.
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case <-s.done:
		return s.answer, s.err
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	case <-timer.C:
		return Answer{}, errPeerUnavailable
	}
}

// The caller holds the delegation lock until it registers the evaluation.
func (t *Target) beginSpawn(e *entry, key string, policy spawnPolicy, root string) (Answer, error) {
	if t.RunSpawnHook == nil {
		return Answer{}, errPeerUnavailable
	}
	s := &spawnEvaluation{done: make(chan struct{}), key: key, created: e.row.CreatedAt, limit: e.progress.Limit}
	t.spawnRuns.Store(key, s)
	e.spawn = s
	e.afterUnlock = func() {
		if !t.RunSpawnHook(func(ctx context.Context) {
			defer close(s.done)
			s.denied = policy.preCreate(ctx, e.child(), root) != nil
			s.grant = e.admission.Grant
			s.answer, s.err = t.finishSpawn(ctx, e.row.SourceComputerID, e.row.DelegationID, s)
		}) {
			t.spawnRuns.CompareAndDelete(key, s)
			s.err = errPeerUnavailable
			close(s.done)
		}
	}
	return Answer{}, nil
}

func (t *Target) joinSpawn(ctx context.Context, e *entry, s *spawnEvaluation) (Answer, error) {
	select {
	case <-s.done:
		// A failed journal write must not repeat the hooks.
		return t.commitSpawn(ctx, e, s)
	default:
		e.spawn = s
		return Answer{}, nil
	}
}

func (t *Target) finishSpawn(ctx context.Context, source, id string, s *spawnEvaluation) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	unlock, err := t.locks.acquire(ctx, s.key)
	if err != nil {
		return Answer{}, err
	}
	defer unlock()
	e, err := t.load(ctx, source, id)
	if err != nil {
		return Answer{}, err
	}
	return t.commitSpawn(ctx, e, s)
}

func (t *Target) commitSpawn(ctx context.Context, e *entry, s *spawnEvaluation) (Answer, error) {
	if e.row.CreatedAt != s.created || e.row.CancelRequestedAt != "" ||
		e.row.Phase != reserved && e.row.Phase != received {
		t.spawnRuns.CompareAndDelete(s.key, s)
		return Answer{}, errCanceled
	}
	last, err := store.ParseTimestamp(e.row.LastSeenAt)
	if err != nil {
		return Answer{}, err
	}
	if !t.Now().Before(last.Add(24 * time.Hour)) {
		if err := t.stopSilent(ctx, e); err != nil {
			return Answer{}, err
		}
		if e.row.CancelRequestedAt == "" {
			return Answer{}, errPeerUnavailable
		}
		t.spawnRuns.CompareAndDelete(s.key, s)
		return Answer{}, errCanceled
	}
	var answer Answer
	if s.denied {
		e.state.Failure = failure{code: spawnHookDenied}.payload()
		if err := t.release(e); err != nil {
			return Answer{}, err
		}
		answer.Refusal = spawnHookDenied
		err = t.save(ctx, e, e.row.Phase, true)
	} else {
		e.admission.Grant = s.grant
		e.progress.Limit = s.limit
		answer, err = t.acceptStart(ctx, e)
	}
	if err == nil {
		t.spawnRuns.CompareAndDelete(s.key, s)
	}
	return answer, err
}
