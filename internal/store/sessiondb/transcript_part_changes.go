package sessiondb

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

func (read transcriptRead) readChangedTranscriptEntry(
	ctx context.Context, queries *sqlcgen.Queries, row sqlcgen.ListTranscriptChangesRow, base *transcript.PatchBase,
) (transcript.Entry, error) {
	stored := projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0}
	if base != nil && base.StartSequence == row.StartSequence && !stored.complete &&
		base.Sequence < row.UpdatedSequence &&
		base.PartCount > 0 &&
		int64(base.PartCount) <= stored.parts &&
		!row.MarkerJson.Valid {
		entry, err := stored.readPartChanges(ctx, queries, base, read.details)
		if err != nil {
			return transcript.Entry{}, fmt.Errorf("store: read changed parts of %q: %w", stored.key, err)
		}
		if entry.PartsPatch != nil {
			entry.Sequence = row.UpdatedSequence
			entry.StartSequence = row.StartSequence
			entry.EventType = row.EventType
			return entry, nil
		}
	}
	return read.entry(
		ctx,
		queries,
		stored,
		row.StartSequence,
		row.UpdatedSequence,
		row.EventType,
		row.MarkerJson,
	)
}

func (m projectedMessage) readPartChanges(
	ctx context.Context, queries *sqlcgen.Queries, base *transcript.PatchBase, details transcript.DetailMode,
) (transcript.Entry, error) {
	changes, err := queries.ListChangedTranscriptEntryParts(ctx, sqlcgen.ListChangedTranscriptEntryPartsParams{
		EntryKey: m.key, AfterSequence: base.Sequence, TextField: partTextField,
	})
	if err != nil || len(changes) == 0 {
		return transcript.Entry{}, err
	}
	rows := make([]sqlcgen.ListTranscriptEntryPartsRow, len(changes))
	indexes := make([]int, 0)
	for i, change := range changes {
		if change.PartIndex < 0 || change.PartIndex >= m.parts {
			return transcript.Entry{}, fmt.Errorf(
				"%w: invalid changed part index %d",
				transcript.ErrProjectionCorrupt,
				change.PartIndex,
			)
		}
		if i == 0 || changes[i-1].PartIndex != change.PartIndex {
			indexes = append(indexes, int(change.PartIndex))
		}
		rows[i] = sqlcgen.ListTranscriptEntryPartsRow(change)
		rows[i].PartIndex = int64(len(indexes) - 1)
	}
	cards, err := prepareToolReferences(rows, details)
	if err != nil {
		return transcript.Entry{}, err
	}
	if err := hydrateEntryParts(ctx, queries, rows); err != nil {
		return transcript.Entry{}, err
	}
	for _, row := range rows {
		// A split rune requires the preceding bytes from the full message.
		if row.Field == partTextField && !utf8.ValidString(row.Content) {
			return transcript.Entry{}, nil
		}
	}
	count := m.parts
	m.parts = 0
	message, err := m.decode(ctx, queries)
	if err != nil {
		return transcript.Entry{}, err
	}
	message.Parts, err = assembleProjectionParts(rows, int64(len(indexes)), false)
	if err != nil {
		return transcript.Entry{}, fmt.Errorf("%w: decode changed parts: %v", transcript.ErrProjectionCorrupt, err)
	}
	cards.apply(message.Parts, rows, base.StartSequence)
	for i := range message.Parts {
		part := &message.Parts[i]
		if (part.Type == "text" || part.Type == "reasoning") && part.Text == "" {
			return transcript.Entry{}, nil
		}
	}
	return transcript.Entry{Message: message, PartsPatch: &transcript.PartsPatch{
		BaseSequence: base.Sequence, BaseCount: base.PartCount, PartCount: int(count), Indexes: indexes,
	}}, nil
}
