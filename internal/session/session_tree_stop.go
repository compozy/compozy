package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

const (
	defaultTreeStopConcurrency = 4
	descendantRetryDelay       = 100 * time.Millisecond
	descendantRetryMaxDelay    = time.Second
)

func (m *Manager) treeStopConcurrency() int {
	if m.treeStopLimit <= 0 {
		return defaultTreeStopConcurrency
	}
	return m.treeStopLimit
}

// Each sibling must accept its stop before the next sibling can enter its pre-stop hook.
// Accepted stops can finish together. A refusal drains them and returns only the attempted prefix.
func (m *Manager) stopTreeBatch(
	ctx context.Context,
	ids []string,
	stop func(context.Context, string, func()) error,
) []error {
	results := make([]error, len(ids))
	if len(ids) == 1 {
		results[0] = stop(ctx, ids[0], func() {})
		return results
	}
	for offset, chunk := 0, ids; len(chunk) > 0; {
		n := min(len(chunk), m.treeStopConcurrency())
		var workers sync.WaitGroup
		for i, id := range chunk[:n] {
			if err := ctx.Err(); err != nil {
				workers.Wait()
				results[offset+i] = err
				return results[:offset+i+1]
			}
			// A joined stop may finish without running our commit callback.
			ready := make(chan bool, 1)
			var once sync.Once
			decide := func(proceed bool) {
				once.Do(func() { ready <- proceed })
			}
			workers.Go(func() {
				err := stop(ctx, id, func() { decide(true) })
				results[offset+i] = err
				decide(err == nil)
			})
			if !<-ready {
				workers.Wait()
				return results[:offset+i+1]
			}
		}
		workers.Wait()
		offset += n
		chunk = chunk[n:]
	}
	return results
}

func (m *Manager) archiveStopBatch(
	ctx context.Context,
	refusal *archiveRequiresStoppedError,
	stopped map[string]bool,
) ([]string, error) {
	members := []string{refusal.member}
	limit := m.treeStopConcurrency()
	if limit == 1 || refusal.workspaceID == "" || refusal.tree == nil {
		return members, nil
	}
	rows, err := projectedSessionDescendants(ctx, refusal.tree, refusal.workspaceID, refusal.sessionID)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(rows, func(row store.SessionInfo) bool { return row.ID == refusal.member })
	if index < 0 {
		return members, nil
	}
	parent := sessionTreeParent(&rows[index])
	for i := range rows {
		id := rows[i].ID
		if id == refusal.member || stopped[id] || sessionTreeParent(&rows[i]) != parent ||
			rows[i].State == string(StateStopped) {
			continue
		}
		if _, active := m.Get(id); active {
			members = append(members, id)
			if len(members) == limit {
				break
			}
		}
	}
	return members, nil
}

// Stop the root before descendants. Keep each level behind its parents and
// re-read after spawn admission drains. Deletion still runs deepest first.
func (m *Manager) stopDeleteTree(
	ctx context.Context,
	treeStore store.SessionTreeStore,
	workspaceID, sessionID string,
) (bool, error) {
	seen := make(map[string]bool)
	pending := [][]string{{sessionID}}
	accepted := false
	for range maxDeleteTreePasses {
		for _, level := range pending {
			for chunk := range slices.Chunk(level, m.treeStopConcurrency()) {
				if err := ctx.Err(); err != nil {
					return accepted, err
				}
				results := m.stopTreeBatch(ctx, chunk, m.stopDeleteTreeMember)
				var failure error
				for i, err := range results {
					id := chunk[i]
					seen[id] = true
					if _, replaced := errors.AsType[*store.SessionReplacedError](err); replaced && id != sessionID {
						continue
					}
					if errors.Is(err, ErrSessionNotFound) {
						continue
					}
					if err == nil {
						accepted = true
					} else if failure == nil {
						failure = fmt.Errorf("session: stop %q before delete: %w", id, err)
					}
				}
				if failure != nil {
					return accepted, failure
				}
			}
		}
		if err := m.checkAdmittedSpawns(ctx); err != nil {
			return accepted, err
		}
		descendants, err := readDeleteTreeDescendants(ctx, treeStore, workspaceID, sessionID)
		if err != nil {
			return accepted, err
		}
		pending = deleteStopLevels(descendants, seen)
		if len(pending) == 0 {
			return accepted, nil
		}
	}
	return accepted, fmt.Errorf("session: delete %q: the session tree kept growing", sessionID)
}

// Missing and superseded descendants are no longer part of the delete request.
func (m *Manager) stopDeleteTreeMember(ctx context.Context, id string, proceed func()) error {
	if _, active := m.Get(id); !active {
		proceed()
		return ErrSessionNotFound
	}
	err := m.stopUnreplacedDeleteTreeSession(ctx, id, proceed)
	if _, replaced := errors.AsType[*store.SessionReplacedError](err); replaced || errors.Is(err, ErrSessionNotFound) {
		proceed()
	}
	return err
}

// The catalog returns each parent before its children.
func deleteStopLevels(rows []store.SessionInfo, seen map[string]bool) [][]string {
	depth := make(map[string]int, len(rows))
	var levels [][]string
	for i := range rows {
		id := rows[i].ID
		if seen[id] {
			continue
		}
		level := depth[sessionTreeParent(&rows[i])]
		depth[id] = level + 1
		if len(levels) == level {
			levels = append(levels, nil)
		}
		levels[level] = append(levels[level], id)
	}
	return levels
}

// RequestStopDescendants also works when the root already stopped. Its receipt covers only the root.
func (m *Manager) RequestStopDescendants(ctx context.Context, workspaceID, rootID string) {
	// An explicit tree stop can join a shutdown through the root request.
	// A later request against an already stopped root still owns its tree.
	m.mu.RLock()
	run := m.stopRuns[rootID]
	shuttingDown := run != nil && signalClosed(run.ready) && !signalClosed(run.done) && run.cause == CauseShutdown
	m.mu.RUnlock()
	if shuttingDown {
		return
	}
	m.startTrackedPromptTask(func() {
		ctx := context.WithoutCancel(ctx)
		if err := m.stopLiveDescendants(ctx, workspaceID, rootID); err != nil {
			m.logger.ErrorContext(ctx, "session.tree.stop", "session_id", rootID, "error", err)
		}
	})
}

// stopLiveDescendants requests a stop of each live descendant and ends the quota waits of each stopped one.
// A wait that stays can open its session again, so each failed child gets another attempt in the next pass.
func (m *Manager) stopLiveDescendants(ctx context.Context, workspaceID, rootID string) error {
	tree, err := m.sessionTreeStore()
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	budget := TerminationBudget(m.stopConfig)
	admitted := false
	var failed map[string]error
	var readErr error
	for pass := range maxDeleteTreePasses {
		if len(failed) > 0 || readErr != nil {
			if err := waitForDescendantRetry(ctx, pass); err != nil {
				return errors.Join(descendantStopError(rootID, failed, readErr), err)
			}
		}
		// A slow spawn must not delay the children that are already registered.
		admitted = admitted || m.checkAdmittedSpawns(ctx) == nil
		readCtx, cancel := context.WithTimeout(ctx, budget)
		rows, err := projectedSessionDescendants(readCtx, tree, workspaceID, rootID)
		cancel()
		readErr = err
		if err != nil {
			continue
		}
		pending := m.pendingDescendants(ctx, rows, seen, rootID)
		if len(pending) == 0 {
			failed = nil
			if admitted {
				return nil
			}
			waitCtx, cancel := context.WithTimeout(ctx, budget)
			admitted = m.waitForAdmittedSpawnsContext(waitCtx) == nil
			cancel()
			if err := ctx.Err(); err != nil {
				return err
			}
			continue
		}
		admitted = false
		failed = m.stopDescendants(ctx, pending, rootID, failed, budget)
		for _, row := range pending {
			seen[row.ID] = failed[row.ID] == nil
		}
	}
	return descendantStopError(rootID, failed, readErr)
}

// pendingDescendants returns the descendants without a final decision. Live sessions come first, so the
// waits of stopped sessions cannot delay a stop.
func (m *Manager) pendingDescendants(
	ctx context.Context, rows []store.SessionInfo, seen map[string]bool, rootID string,
) []*store.SessionInfo {
	var live, stopped []*store.SessionInfo
	for i := range rows {
		row := &rows[i]
		switch {
		case seen[row.ID] || row.ID == rootID || row.ID == actingSessionID(ctx):
		case m.descendantLive(row):
			live = append(live, row)
		default:
			stopped = append(stopped, row)
		}
	}
	return append(live, stopped...)
}

func (m *Manager) descendantLive(row *store.SessionInfo) bool {
	return liveState(State(row.State)) || m.HasActiveResumeOrLive(row.ID)
}

// stopDescendants makes one attempt for each row and returns the errors that the next pass must try again.
func (m *Manager) stopDescendants(
	ctx context.Context, rows []*store.SessionInfo, rootID string, previous map[string]error, budget time.Duration,
) map[string]error {
	results := make([]error, len(rows))
	var workers sync.WaitGroup
	slots := make(chan struct{}, m.treeStopConcurrency())
	for i, row := range rows {
		slots <- struct{}{}
		workers.Go(func() {
			defer func() { <-slots }()
			results[i] = m.stopDescendant(ctx, row, budget)
		})
	}
	workers.Wait()
	failed := make(map[string]error)
	for i, err := range results {
		id := rows[i].ID
		switch {
		case err == nil:
		case descendantStopFinal(err):
			m.logger.ErrorContext(ctx, "session.tree.stop_child", "session_id", id,
				"root_session_id", rootID, "error", err)
		default:
			failed[id] = err
			if previous[id] == nil {
				m.logger.WarnContext(ctx, "session.tree.stop_child_retry", "session_id", id,
					"root_session_id", rootID, "error", err)
			}
		}
	}
	return failed
}

// stopDescendant starts its budgets here because the time in the worker queue must not consume them.
func (m *Manager) stopDescendant(ctx context.Context, row *store.SessionInfo, budget time.Duration) error {
	if !m.descendantLive(row) {
		cancelCtx, cancel := context.WithTimeout(ctx, budget)
		err := m.CancelStoppedSessionQuotaWaits(cancelCtx, row.ID)
		cancel()
		// A reopen that passed its checks before the cancellation still starts the agent.
		if err != nil || !m.HasActiveResumeOrLive(row.ID) {
			return err
		}
	}
	stopCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	return m.RequestStop(stopCtx, row.ID, CauseUserRequested)
}

// descendantStopFinal reports whether another attempt cannot change the error: the session does not exist,
// a successor replaced it, or a hook denied the stop. All other errors get another attempt.
func descendantStopFinal(err error) bool {
	_, replaced := errors.AsType[*store.SessionReplacedError](err)
	_, denied := errors.AsType[*hookspkg.DeniedError](err)
	return replaced || denied || errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound)
}

// waitForDescendantRetry doubles the delay for each pass, up to descendantRetryMaxDelay.
func waitForDescendantRetry(ctx context.Context, pass int) error {
	timer := time.NewTimer(min(descendantRetryDelay<<max(pass-1, 0), descendantRetryMaxDelay))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func descendantStopError(rootID string, failed map[string]error, readErr error) error {
	if len(failed) == 0 && readErr == nil {
		return fmt.Errorf("session: stop %q: descendant admission did not finish", rootID)
	}
	var err error
	if readErr != nil {
		err = fmt.Errorf("session: stop %q: read descendants: %w", rootID, readErr)
	}
	for _, id := range slices.Sorted(maps.Keys(failed)) {
		err = errors.Join(err, fmt.Errorf("session: stop %q: descendant %q did not stop: %w", rootID, id, failed[id]))
	}
	return err
}
