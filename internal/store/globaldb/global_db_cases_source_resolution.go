package globaldb

import (
	"context"
	"database/sql"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCaseSourceResolution(ctx context.Context, q *sqlcgen.Queries, caseID, key string, now time.Time) error {
	signal, err := q.GetCaseSignal(ctx, sqlcgen.GetCaseSignalParams{CaseID: caseID, SignalKey: key})
	if err != nil || signal.Status == "resolved" {
		return err
	}
	id, err := store.NewID("fact")
	if err != nil {
		return err
	}
	stamp := store.FormatTimestamp(now)
	if err := q.InsertCaseFact(ctx, sqlcgen.InsertCaseFactParams{
		ID: id, CaseID: caseID, SignalID: sql.NullString{String: signal.ID, Valid: true},
		Kind: "outcome", OutcomeKind: "resolved", StatedBy: "origin", Strength: 3,
		At: stamp, Detail: "{}",
	}); err != nil {
		return err
	}
	if err := q.ResolveCaseSignal(ctx, signal.ID); err != nil {
		return err
	}
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: stamp})
}
