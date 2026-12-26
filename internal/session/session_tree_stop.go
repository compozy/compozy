package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/compozy/compozy/internal/store"
)

const defaultTreeStopConcurrency = 4

func (m *Manager) treeStopConcurrency() int {
	if m.treeStopLimit <= 0 {
		return defaultTreeStopConcurrency
	}
	return m.treeStopLimit
}

// Stop siblings together. Keep results in discovery order for deterministic failures.
func (m *Manager) stopTreeBatch(
	ctx context.Context,
	ids []string,
	stop func(context.Context, string) error,
) []error {
	results := make([]error, len(ids))
	if len(ids) == 1 {
		results[0] = stop(ctx, ids[0])
		return results
	}
	for offset, chunk := 0, ids; len(chunk) > 0; {
		n := min(len(chunk), m.treeStopConcurrency())
		var workers sync.WaitGroup
		for i, id := range chunk[:n] {
			workers.Go(func() { results[offset+i] = stop(ctx, id) })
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
				results := m.stopTreeBatch(ctx, chunk, func(ctx context.Context, id string) error {
					if _, active := m.Get(id); !active {
						return ErrSessionNotFound
					}
					return m.stopUnreplacedDeleteTreeSession(ctx, id)
				})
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
