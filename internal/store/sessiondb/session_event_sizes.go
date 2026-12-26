package sessiondb

import (
	"context"
	"database/sql"

	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

// EventContentSize is the stored size of all inspected events of one type.
type EventContentSize struct {
	Type  string
	Rows  int64
	Bytes int64
}

// ReadEventContentSizes groups the newest events by type. A negative limit reads every event.
// The boolean reports that older events were left out.
func ReadEventContentSizes(ctx context.Context, db *sql.DB, limit int64) ([]EventContentSize, bool, error) {
	queries := sqlcgen.New(db)
	rows, err := queries.SummarizeRecentEventContent(ctx, limit)
	if err != nil {
		return nil, false, err
	}
	sizes := make([]EventContentSize, 0, len(rows))
	for _, row := range rows {
		sizes = append(sizes, EventContentSize{Type: row.Kind, Rows: row.RowCount, Bytes: row.SizeBytes})
	}
	if limit < 0 {
		return sizes, false, nil
	}
	more, err := queries.HasEventsBeyond(ctx, limit)
	return sizes, more, err
}
