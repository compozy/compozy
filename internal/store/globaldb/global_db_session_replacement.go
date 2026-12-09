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
