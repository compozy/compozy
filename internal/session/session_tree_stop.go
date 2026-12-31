package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
	"golang.org/x/sync/errgroup"
)

const defaultTreeStopConcurrency = 4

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

// cancelStoppedDescendantQuotaWaits reports false when the next pass must try the child again.
func (m *Manager) cancelStoppedDescendantQuotaWaits(
	ctx context.Context, childID, rootID string, budget time.Duration,
) bool {
	childCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if err := m.CancelStoppedSessionQuotaWaits(childCtx, childID); err != nil {
		m.logger.ErrorContext(ctx, "session.tree.cancel_stopped_quota_waits",
			"session_id", childID, "root_session_id", rootID, "error", err)
		return false
	}
	return true
}

func (m *Manager) stopLiveDescendants(ctx context.Context, workspaceID, rootID string) error {
	tree, err := m.sessionTreeStore()
	if err != nil {
		return err
	}
	seen := make(map[string]bool)
	budget := TerminationBudget(m.stopConfig)
	admitted := false
	for range maxDeleteTreePasses {
		// A slow spawn must not delay the children that are already registered.
		admitted = admitted || m.checkAdmittedSpawns(ctx) == nil
		readCtx, cancel := context.WithTimeout(ctx, budget)
		rows, err := projectedSessionDescendants(readCtx, tree, workspaceID, rootID)
		cancel()
		if err != nil {
			return err
		}
		var pending []string
		for i := range rows {
			row := &rows[i]
			if seen[row.ID] || row.ID == rootID || row.ID == actingSessionID(ctx) {
				continue
			}
			if liveState(State(row.State)) || m.HasActiveResumeOrLive(row.ID) {
				pending = append(pending, row.ID)
				continue
			}
			canceled := m.cancelStoppedDescendantQuotaWaits(ctx, row.ID, rootID, budget)
			if canceled && m.HasActiveResumeOrLive(row.ID) {
				pending = append(pending, row.ID)
				continue
			}
			seen[row.ID] = canceled
		}
		if len(pending) == 0 {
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

		decided := make([]bool, len(pending))
		var workers errgroup.Group
		workers.SetLimit(m.treeStopConcurrency())
		for i, id := range pending {
			workers.Go(func() error {
				// Waiting for a worker must not consume this child's admission budget.
				childCtx, cancel := context.WithTimeout(ctx, budget)
				defer cancel()
				if err := m.RequestStop(childCtx, id, CauseUserRequested); err != nil {
					m.logger.ErrorContext(childCtx, "session.tree.stop_child", "session_id", id,
						"root_session_id", rootID, "error", err)
					// A timeout made no final decision. Re-read the child before retrying.
					if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
						return nil
					}
				}
				decided[i] = true
				return nil
			})
		}
		if err := workers.Wait(); err != nil {
			return err
		}
		for i, id := range pending {
			if decided[i] {
				seen[id] = true
			}
		}
	}
	return fmt.Errorf("session: stop %q: descendant admission did not finish", rootID)
}
