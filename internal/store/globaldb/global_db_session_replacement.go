package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const sessionNotReplaced = `NOT EXISTS (
 SELECT 1 FROM session_replacements AS replacement WHERE replacement.source_session_id = sessions.id)`

func replaceDerivedSource(ctx context.Context, exec globalSQLExecutor, receipt store.SessionDerivationReceipt) error {
	source, err := sessionInWorkspace(ctx, exec, receipt.WorkspaceID, receipt.SourceSessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrSessionNotFound
	}
	if err != nil {
		return err
	}
	if source.ArchivedAt != nil {
		return store.ErrSessionArchived
	}
	if receipt.Kind != store.LineageKindContinue || source.ProfileID != receipt.ProfileID ||
		source.SessionType != "user" || (source.Lineage != nil &&
		(source.Lineage.Kind == store.LineageKindSide || source.Lineage.Kind == store.LineageKindSpawn)) {
		return store.ErrSessionNotReplaceable
	}
	queries := sqlcgen.New(exec)
	main, err := queries.IsInstanceMainSession(ctx, sql.NullString{String: source.ID, Valid: true})
	if err != nil {
		return err
	}
	if main {
		return store.ErrSessionNotReplaceable
	}
	work, err := queries.SessionReplacementBlockingWork(ctx, source.ID)
	if err != nil {
		return fmt.Errorf("store: check work before session replacement: %w", err)
	}
	if work != "" {
		return &store.SessionReplacementBlockedError{Work: work}
	}
	affected, err := queries.ReplaceDerivedSource(ctx, sqlcgen.ReplaceDerivedSourceParams{
		SourceID: source.ID,
		ChildID:  receipt.ChildSessionID,
	})
	if err != nil {
		return fmt.Errorf("store: record session replacement: %w", err)
	}
	if affected == 0 {
		return store.ErrSessionNotReplaceable
	}
	if err := queries.CopyReplacementPin(ctx, sqlcgen.CopyReplacementPinParams{
		SourceID: source.ID, ChildID: receipt.ChildSessionID,
	}); err != nil {
		return fmt.Errorf("store: copy replacement pin: %w", err)
	}
	if err := queries.CopyReplacementPlacement(ctx, sqlcgen.CopyReplacementPlacementParams{
		SourceID: source.ID, ChildID: receipt.ChildSessionID,
	}); err != nil {
		return fmt.Errorf("store: copy replacement placement: %w", err)
	}
	return nil
}

func (g *SessionRepo) SessionReplacement(ctx context.Context, sessionID string) (string, error) {
	if err := g.checkReady(ctx, "read session replacement"); err != nil {
		return "", err
	}
	id, err := g.readQueries.GetSessionReplacement(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read session replacement for %q: %w", sessionID, err)
	}
	return id, nil
}

func (g *SessionRepo) SessionReplacements(ctx context.Context) (map[string]string, error) {
	if err := g.checkReady(ctx, "list session replacements"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionReplacements(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list session replacements: %w", err)
	}
	replacements := make(map[string]string, len(rows))
	for _, row := range rows {
		replacements[row.SourceSessionID] = row.ChildSessionID
	}
	return replacements, nil
}

func guardSessionReplacement(ctx context.Context, queries *sqlcgen.Queries, id string, deleting bool) error {
	successor, err := queries.GetCurrentSessionReplacement(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: check session replacement: %w", err)
	}
	return &store.SessionReplacedError{SuccessorID: successor, Delete: deleting}
}

func (g *SessionRepo) CurrentSessionReplacement(ctx context.Context, sessionID string) (string, error) {
	if err := g.checkReady(ctx, "read current session replacement"); err != nil {
		return "", err
	}
	id, err := g.readQueries.GetCurrentSessionReplacement(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read current replacement for %q: %w", sessionID, err)
	}
	return id, nil
}

func (g *SessionRepo) SessionReplacementSource(ctx context.Context, childID string) (string, error) {
	if err := g.checkReady(ctx, "read session replacement source"); err != nil {
		return "", err
	}
	return readSessionReplacementSource(ctx, g.readQueries, childID)
}

func readSessionReplacementSource(ctx context.Context, q *sqlcgen.Queries, childID string) (string, error) {
	id, err := q.GetSessionReplacementSource(ctx, childID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read replacement source for %q: %w", childID, err)
	}
	return id, nil
}

func (g *SessionRepo) PendingReplacementStops(ctx context.Context) ([]store.SessionReplacementEdge, error) {
	if err := g.checkReady(ctx, "list pending replacement stops"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPendingReplacementStops(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list pending replacement stops: %w", err)
	}
	edges := make([]store.SessionReplacementEdge, 0, len(rows))
	for _, row := range rows {
		edges = append(edges, store.SessionReplacementEdge{SourceID: row.SourceSessionID, ChildID: row.ChildSessionID})
	}
	return edges, nil
}
