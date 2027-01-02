package delegation

import (
	"context"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type spawnPolicy interface {
	preCreate(context.Context, *Child, string) error
}

// The worker owns the hook decision. Retries narrow the bounds under the delegation lock.
type spawnEvaluation struct {
	done     chan struct{}
	key      string
	created  string
	bounds   Grant
	decision Grant
	limit    int
	denied   bool
	answer   Answer
	err      error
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
	s := &spawnEvaluation{
		done: make(chan struct{}), key: key, created: e.row.CreatedAt,
		bounds: e.admission.Grant, limit: e.progress.Limit,
	}
	t.spawnRuns.Store(key, s)
	e.spawn = s
	e.afterUnlock = func() {
		if !t.RunSpawnHook(func(ctx context.Context) {
			defer close(s.done)
			s.denied = policy.preCreate(ctx, e.child(), root) != nil
			s.decision = e.admission.Grant
			s.answer, s.err = t.finishSpawn(ctx, e.row.SourceComputerID, e.row.DelegationID, s)
		}) {
			t.spawnRuns.CompareAndDelete(key, s)
			s.err = errPeerUnavailable
			close(s.done)
		}
	}
	return Answer{}, nil
}

func (t *Target) joinSpawn(ctx context.Context, e *entry, s *spawnEvaluation, current *Grant) (Answer, error) {
	// A refused retry must leave the previous bounds intact.
	bounds := s.bounds
	if err := bounds.narrow(current); err != nil {
		return Answer{}, err
	}
	s.bounds = bounds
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
		e.admission.Grant = s.acceptedGrant()
		e.progress.Limit = s.limit
		answer, err = t.acceptStart(ctx, e)
	}
	if err == nil {
		t.spawnRuns.CompareAndDelete(s.key, s)
	}
	return answer, err
}

// A hook can turn an inherited bound into a list. Keep its mode, but remove
// names that the parent lost while the hook ran.
func (s *spawnEvaluation) acceptedGrant() Grant {
	intersect := func(hook, limit Bound) Bound {
		if slices.Equal(hook.Names, limit.Names) {
			return hook
		}
		hook.Names = slices.DeleteFunc(slices.Clone(hook.Names), func(name string) bool {
			return !slices.Contains(limit.Names, name)
		})
		return hook
	}
	g := s.bounds
	g.Tools = intersect(s.decision.Tools, g.Tools)
	g.Skills = intersect(s.decision.Skills, g.Skills)
	g.MCPServers = intersect(s.decision.MCPServers, g.MCPServers)
	return g
}
