package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	looppkg "github.com/compozy/compozy/internal/loop"
)

type loopJudgeExecution struct {
	cancel     context.CancelFunc
	done       chan struct{}
	cleanupErr error
	sessionID  string
	loopRunID  looppkg.RunID
	revoked    bool
}

type loopJudgeExecutionRegistry struct {
	mu      sync.Mutex
	active  map[string]*loopJudgeExecution
	pending map[string]struct{}
	revoked map[string]struct{}
}

func newLoopJudgeExecutionRegistry() *loopJudgeExecutionRegistry {
	return &loopJudgeExecutionRegistry{
		active:  make(map[string]*loopJudgeExecution),
		pending: make(map[string]struct{}),
		revoked: make(map[string]struct{}),
	}
}

func (r *loopJudgeExecutionRegistry) reserve(correlationID string) (func(), error) {
	id := strings.TrimSpace(correlationID)
	if id == "" {
		return nil, errors.New("daemon: loop judge reservation id is required")
	}
	r.mu.Lock()
	if _, exists := r.pending[id]; exists {
		r.mu.Unlock()
		return nil, fmt.Errorf("daemon: loop judge execution %q is already reserved", id)
	}
	r.pending[id] = struct{}{}
	r.mu.Unlock()

	return func() {
		r.mu.Lock()
		delete(r.pending, id)
		delete(r.revoked, id)
		r.mu.Unlock()
	}, nil
}

func (r *loopGateJudgeRunner) beginExecution(
	ctx context.Context,
	correlationID string,
) (context.Context, func(error), error) {
	id := strings.TrimSpace(correlationID)
	if id == "" {
		return ctx, func(error) {}, nil
	}
	if r.executions == nil {
		return nil, nil, errors.New("daemon: loop judge execution registry is unavailable")
	}
	return r.executions.begin(ctx, id)
}

func (r *loopJudgeExecutionRegistry) begin(
	ctx context.Context,
	id string,
) (context.Context, func(error), error) {
	judgeCtx, cancel := context.WithCancel(ctx)
	execution := &loopJudgeExecution{cancel: cancel, done: make(chan struct{})}

	r.mu.Lock()
	if _, revoked := r.revoked[id]; revoked {
		delete(r.revoked, id)
		r.mu.Unlock()
		cancel()
		return nil, nil, context.Canceled
	}
	if _, exists := r.active[id]; exists {
		r.mu.Unlock()
		cancel()
		return nil, nil, fmt.Errorf("daemon: loop judge execution %q is already active", id)
	}
	r.active[id] = execution
	r.mu.Unlock()

	finish := func(err error) {
		cancel()
		r.mu.Lock()
		if r.active[id] == execution {
			delete(r.active, id)
		}
		execution.cleanupErr = err
		close(execution.done)
		r.mu.Unlock()
	}
	return judgeCtx, finish, nil
}

func (r *loopJudgeExecutionRegistry) bind(correlationID string, sessionID string, loopRunID looppkg.RunID) error {
	id := strings.TrimSpace(correlationID)
	if id == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	execution := r.active[id]
	if execution == nil {
		return fmt.Errorf("daemon: loop judge execution %q is not active", id)
	}
	execution.sessionID = strings.TrimSpace(sessionID)
	execution.loopRunID = looppkg.RunID(strings.TrimSpace(string(loopRunID)))
	if execution.revoked {
		execution.cancel()
		return context.Canceled
	}
	return nil
}

// loopRunForSession retains revoked judges until their session cleanup finishes.
func (r *loopJudgeExecutionRegistry) loopRunForSession(sessionID string) looppkg.RunID {
	if r == nil || strings.TrimSpace(sessionID) == "" {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, execution := range r.active {
		if execution.sessionID == sessionID {
			return execution.loopRunID
		}
	}
	return ""
}

func (r *loopGateJudgeRunner) bindExecution(correlationID string, sessionID string, loopRunID looppkg.RunID) error {
	if strings.TrimSpace(correlationID) == "" {
		return nil
	}
	if r == nil || r.executions == nil {
		return errors.New("daemon: loop judge execution registry is unavailable")
	}
	return r.executions.bind(correlationID, sessionID, loopRunID)
}

func (r *loopGateJudgeRunner) revokeExecution(ctx context.Context, correlationID string) error {
	if r == nil || r.executions == nil {
		return errors.New("daemon: loop judge execution registry is unavailable")
	}
	if ctx == nil {
		return errors.New("daemon: loop judge revoke context is required")
	}
	id := strings.TrimSpace(correlationID)
	if id == "" {
		return nil
	}
	r.executions.mu.Lock()
	execution := r.executions.active[id]
	if _, pending := r.executions.pending[id]; execution == nil && pending {
		r.executions.revoked[id] = struct{}{}
	}
	if execution != nil {
		execution.revoked = true
		// Creation may already be externally visible before Judge receives the
		// session ID. Let bind finish so its deferred stop preserves the audit row.
		if strings.TrimSpace(execution.sessionID) != "" {
			execution.cancel()
		}
	}
	sessionID := ""
	if execution != nil {
		sessionID = execution.sessionID
	}
	r.executions.mu.Unlock()
	if execution == nil {
		return nil
	}
	var cancelErr error
	if sessionID != "" {
		if _, err := r.sessions.CancelPrompt(ctx, sessionID); err != nil {
			cancelErr = fmt.Errorf("daemon: cancel loop judge prompt %q: %w", sessionID, err)
		}
	}
	select {
	case <-execution.done:
		return errors.Join(cancelErr, execution.cleanupErr)
	case <-ctx.Done():
		execution.cancel()
		return errors.Join(cancelErr, ctx.Err())
	}
}
