package globaldb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// reconcileSessionChunkSize bounds how many catalog rows one reconcile write transaction holds.
const reconcileSessionChunkSize = 200

var _ store.SessionChangeReconciler = (*SessionRepo)(nil)

// ReconcileSessionChanges upserts the changed on-disk sessions in bounded transactions and marks
// orphaned every catalog session that is neither changed nor listed as unchanged. It returns each
// upserted row as read back inside the transaction that wrote it. A session that the catalog refuses
// keeps its row and is reported in the result; only a failure of the database itself stops the pass.
func (g *SessionRepo) ReconcileSessionChanges(
	ctx context.Context,
	changed []store.SessionInfo,
	unchanged []string,
) (store.SessionChangeReconcileResult, error) {
	if err := g.checkReady(ctx, "reconcile session changes"); err != nil {
		return store.SessionChangeReconcileResult{}, err
	}
	sessions, refused, present := g.normalizeReconciledSessions(changed)
	for _, id := range unchanged {
		if id = strings.TrimSpace(id); id != "" {
			present[id] = struct{}{}
		}
	}

	result := store.SessionChangeReconcileResult{
		Indexed:  make([]string, 0),
		Orphaned: make([]string, 0),
		Written:  make([]store.SessionInfo, 0, len(sessions)),
	}
	result.Refused = refused
	// The catalog IDs are read once, in the first write transaction; later chunks only add to them.
	var existing map[string]struct{}
	for start := 0; start < len(sessions); start += reconcileSessionChunkSize {
		chunk := sessions[start:min(start+reconcileSessionChunkSize, len(sessions))]
		var reconciled store.SessionChangeReconcileResult
		chunkErr := g.withImmediateTransaction(ctx, "reconcile session changes", func(exec globalSQLExecutor) error {
			if existing == nil {
				loaded, err := g.loadSessionIDs(ctx, exec)
				if err != nil {
					return err
				}
				existing = loaded
			}
			var err error
			reconciled, err = g.reconcileSessionChunk(ctx, exec, chunk, existing)
			return err
		})
		if chunkErr != nil {
			return store.SessionChangeReconcileResult{}, chunkErr
		}
		result.Indexed = append(result.Indexed, reconciled.Indexed...)
		result.Written = append(result.Written, reconciled.Written...)
		result.Refused = append(result.Refused, reconciled.Refused...)
		for _, id := range reconciled.Indexed {
			existing[id] = struct{}{}
		}
	}

	err := g.withImmediateTransaction(ctx, "reconcile orphaned sessions", func(exec globalSQLExecutor) error {
		existing, err := g.loadSessionIDs(ctx, exec)
		if err != nil {
			return err
		}
		orphaned := make([]string, 0)
		orphanedAt := store.FormatTimestamp(g.now())
		queries := sqlcgen.New(exec)
		for id := range existing {
			if _, ok := present[id]; ok {
				continue
			}
			marked, err := markReconciledSessionOrphaned(ctx, queries, id, orphanedAt)
			if err != nil {
				return err
			}
			if marked {
				orphaned = append(orphaned, id)
			}
		}
		result.Orphaned = orphaned
		return nil
	})
	if err != nil {
		return store.SessionChangeReconcileResult{}, err
	}
	return result, nil
}

func markReconciledSessionOrphaned(
	ctx context.Context,
	queries *sqlcgen.Queries,
	id, updatedAt string,
) (bool, error) {
	err := mapSessionArchivedConstraint(id, queries.MarkSessionOrphaned(ctx, sqlcgen.MarkSessionOrphanedParams{
		State: sessionStateOrphaned, UpdatedAt: updatedAt, ID: id,
	}))
	if errors.Is(err, store.ErrSessionArchived) {
		slog.WarnContext(ctx, "store: skipping archived session missing from disk",
			"session_id", id, "reason", "archived_session_missing",
		)
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: mark orphaned session %q: %w", id, err)
	}
	return true, nil
}

// reconcileSessionChunk upserts one chunk and reads every row back before the transaction
// commits, so the returned rows are exactly what this reconcile wrote. A refused upsert changes nothing,
// so the transaction keeps the other sessions of the chunk.
func (g *SessionRepo) reconcileSessionChunk(
	ctx context.Context,
	exec globalSQLExecutor,
	chunk []store.SessionInfo,
	existing map[string]struct{},
) (store.SessionChangeReconcileResult, error) {
	result := store.SessionChangeReconcileResult{Written: make([]store.SessionInfo, 0, len(chunk))}
	now := g.now()
	for index := range chunk {
		session := &chunk[index]
		if err := g.registerSession(ctx, exec, session); err != nil {
			err = fmt.Errorf("store: reconcile session %q: %w", session.ID, err)
			if ctx.Err() != nil || store.IsStorageUnavailable(err) {
				return store.SessionChangeReconcileResult{}, err
			}
			result.Refused = append(result.Refused, reconcileRefusal(session, err))
			continue
		}
		if _, ok := existing[session.ID]; !ok {
			result.Indexed = append(result.Indexed, session.ID)
		}
		row, err := scanSessionInfo(exec.QueryRowContext(ctx, sessionInfoSelectQuery+" WHERE id = ?", session.ID))
		if err != nil {
			return store.SessionChangeReconcileResult{}, fmt.Errorf(
				"store: read reconciled session %q: %w", session.ID, err,
			)
		}
		// Mirrors ListSessions, so the row compares equal to a later listing of an untouched row.
		if expiry := row.AttachExpiresAtValue(); expiry != nil && !expiry.After(now) {
			row.SetAttach("", nil)
		}
		result.Written = append(result.Written, row)
	}
	return result, nil
}

func reconcileRefusal(session *store.SessionInfo, err error) store.SessionReconcileRefusal {
	return store.SessionReconcileRefusal{
		SessionID: strings.TrimSpace(session.ID), WorkspaceID: strings.TrimSpace(session.WorkspaceID), Err: err,
	}
}

// normalizeReconciledSessions validates and de-duplicates the sessions a reconcile writes. The set names
// every session on disk, also a refused one, so none of them is marked orphaned.
func (g *SessionRepo) normalizeReconciledSessions(
	sessions []store.SessionInfo,
) ([]store.SessionInfo, []store.SessionReconcileRefusal, map[string]struct{}) {
	var refused []store.SessionReconcileRefusal
	normalized := make([]store.SessionInfo, 0, len(sessions))
	workspaces := make(map[string]string, len(sessions))
	present := make(map[string]struct{}, len(sessions))
	for index := range sessions {
		session := sessions[index]
		if err := session.Validate(); err != nil {
			refused = append(refused, reconcileRefusal(&session, err))
			present[strings.TrimSpace(session.ID)] = struct{}{}
			continue
		}
		if session.CreatedAt.IsZero() {
			session.CreatedAt = g.now()
		}
		if session.UpdatedAt.IsZero() {
			session.UpdatedAt = session.CreatedAt
		}
		if workspaceID, ok := workspaces[session.ID]; ok {
			if workspaceID != session.WorkspaceID {
				refused = append(refused, reconcileRefusal(
					&session, fmt.Errorf("%w: %s", store.ErrSessionWorkspaceMismatch, session.ID),
				))
			}
			continue
		}
		workspaces[session.ID] = session.WorkspaceID
		present[session.ID] = struct{}{}
		normalized = append(normalized, session)
	}
	return normalized, refused, present
}
