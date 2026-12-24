package globaldb

import (
	"context"
	"database/sql"
	"log/slog"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCaseJournalClear(ctx context.Context, exec globalSQLExecutor, sessionID string, epoch int64, now time.Time) {
	q := sqlcgen.New(exec)
	rows, err := q.ListCaseSessionAttempts(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "case journal lookup failed", "error", err)
		return
	}
	for _, a := range rows {
		caseSavepoint(ctx, exec, caseFactJournalCleared, &a.CaseID, sessionID, now, func() error {
			id := caseJournalPrefix + a.ID + "_" + strconv.FormatInt(epoch, 10)
			count, err := q.CaseFactCount(ctx, id)
			if err != nil || count > 0 {
				return err
			}
			if err := q.InsertCaseFact(
				ctx,
				sqlcgen.InsertCaseFactParams{
					ID:        id,
					CaseID:    a.CaseID,
					AttemptID: sql.NullString{String: a.ID, Valid: true},
					Kind:      caseFactJournalCleared,
					At:        store.FormatTimestamp(now),
					Detail:    "{}",
				},
			); err != nil {
				return err
			}
			// A cleared journal is no work, so the case keeps its end.
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: ""})
		})
	}
}
