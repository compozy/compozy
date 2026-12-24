package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

// One page holds decoded tool output beside the text, so its size needs a bound of its own.
const finishedPageBytes = 8 << 20

var (
	_ transcript.FinishedReader = (*SessionDB)(nil)
	_ transcript.FinishedReader = (*ReadOnlySessionDB)(nil)
)

// TranscriptFinished reads finished messages on the read pool of a live session.
func (s *SessionDB) TranscriptFinished(
	ctx context.Context,
	query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	if s == nil || s.db == nil {
		return transcript.FinishedPage{}, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.FinishedPage{}, store.ErrClosed
	}
	return queryTranscriptFinished(ctx, s.readDB, query)
}

// TranscriptFinished reads finished messages without a live writer.
func (s *ReadOnlySessionDB) TranscriptFinished(
	ctx context.Context,
	query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	if s == nil || s.db == nil {
		return transcript.FinishedPage{}, errors.New("store: read-only session database is required")
	}
	return queryTranscriptFinished(ctx, s.db, query)
}

func queryTranscriptFinished(
	ctx context.Context,
	db *sql.DB,
	query transcript.FinishedQuery,
) (transcript.FinishedPage, error) {
	query, err := query.Normalize()
	if err != nil {
		return transcript.FinishedPage{}, err
	}
	page := transcript.FinishedPage{Next: query.AfterUpdated}
	err = readTranscriptNavigation(ctx, db, func(queries *sqlcgen.Queries, generation int64) error {
		page.Generation = generation
		last, readErr := queries.LastTranscriptUpdate(ctx)
		if readErr != nil {
			return readErr
		}
		page.LastSequence = last
		return readFinishedEntries(ctx, queries, query, &page)
	})
	if err != nil {
		return transcript.FinishedPage{}, err
	}
	return page, nil
}

func readFinishedEntries(
	ctx context.Context,
	queries *sqlcgen.Queries,
	query transcript.FinishedQuery,
	page *transcript.FinishedPage,
) error {
	rows, err := queries.ListFinishedTranscriptEntries(ctx, sqlcgen.ListFinishedTranscriptEntriesParams{
		AfterSequence: query.AfterUpdated, SequenceLimit: int64(query.Limit),
	})
	if err != nil {
		return err
	}
	page.Entries = make([]transcript.FinishedEntry, 0, len(rows))
	groups, size := 0, 0
	for _, row := range rows {
		if row.UpdatedSequence != page.Next {
			if size >= finishedPageBytes {
				page.More = true
				return nil
			}
			page.Next = row.UpdatedSequence
			groups++
		}
		entry, bytes, err := readFinishedEntry(ctx, queries, row)
		if err != nil {
			return err
		}
		size += bytes
		page.Entries = append(page.Entries, entry)
	}
	page.More = groups == query.Limit
	return nil
}

func readFinishedEntry(
	ctx context.Context,
	queries *sqlcgen.Queries,
	row sqlcgen.ListFinishedTranscriptEntriesRow,
) (transcript.FinishedEntry, int, error) {
	entry := transcript.FinishedEntry{
		Key: row.EntryKey, StartSequence: row.StartSequence, UpdatedSequence: row.UpdatedSequence,
		Kind: transcript.EntryKind(row.Kind),
	}
	if row.At != "" {
		at, err := time.Parse(time.RFC3339Nano, row.At)
		if err != nil {
			return transcript.FinishedEntry{}, 0, fmt.Errorf("%w: invalid event timestamp at %d: %v",
				transcript.ErrProjectionCorrupt, row.StartSequence, err)
		}
		entry.At = at
	}
	stored, err := queries.GetTranscriptEntryMessage(ctx, row.EntryKey)
	if err != nil {
		return transcript.FinishedEntry{}, 0, err
	}
	if !stored.MessageJson.Valid {
		return entry, 0, nil
	}
	message, err := (projectedMessage{row.EntryKey, stored.MessageJson, row.PartCount, true}).decode(ctx, queries)
	if err != nil {
		return transcript.FinishedEntry{}, 0, err
	}
	entry.Message = &message
	return entry, messageBytes(&message), nil
}

func messageBytes(message *transcript.UIMessage) int {
	total := len(message.Metadata)
	for index := range message.Parts {
		part := &message.Parts[index]
		total += len(
			part.Text,
		) + len(
			part.Input,
		) + len(
			part.RawInput,
		) + len(
			part.Output,
		) + len(
			part.Data,
		) + len(
			part.URL,
		)
	}
	return total
}
