package sessionsearch

import (
	"context"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store/searchdb"
)

// OperatorMessages reads only finished operator messages from the supplied catalog scope.
// Check visibility after reading the text because a rewind can invalidate an index snapshot.
func (x *Indexer) OperatorMessages(
	ctx context.Context,
	refs []SessionRef,
	period searchdb.Period,
) ([]searchdb.FoundMessage, error) {
	revision := x.currentRevision()
	db, ids := x.served(refs)
	if db == nil || len(ids) < 2 {
		return nil, nil
	}
	query := searchdb.TextQuery{
		SessionIDs: ids,
		Authors:    []searchdb.Author{searchdb.AuthorOperator},
		Period:     period,
		Limit:      newestLimit,
	}
	var selected []int64
	_, err := db.SearchMessages(ctx, query, func(row *searchdb.Candidate) {
		if len(row.Key) <= 4096 {
			selected = append(selected, row.ID)
		}
	})
	if err != nil {
		return nil, err
	}
	permitted := x.servedRefs(refs)
	var messages []searchdb.FoundMessage
	for batch := range slices.Chunk(selected, 64) {
		rows, err := db.MessagesByID(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, id := range batch {
			row, found := rows[id]
			if !found || permitted[row.SessionID] == nil || row.Author != searchdb.AuthorOperator ||
				!period.Contains(time.UnixMilli(row.OccurredAt)) ||
				len(row.Content) > 4096 {
				continue
			}
			messages = append(messages, row)
		}
	}
	visible := x.servedRefs(refs)
	return slices.DeleteFunc(messages, func(msg searchdb.FoundMessage) bool {
		return visible[msg.SessionID] == nil || x.removedSince(revision, msg.SessionID)
	}), nil
}
