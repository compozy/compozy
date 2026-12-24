package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	conversionBatchRows  = 64
	conversionBatchBytes = 4 << 20
)

// contentRowKey is the cursor of one table. Tables with an integer key use only sequence.
type contentRowKey struct {
	entry       string
	part, field int64
	sequence    int64
}

type contentRow struct {
	key  contentRowKey
	size int64
}

// contentTable reads and rewrites the rows of one table that can hold tool literals.
type contentTable interface {
	list(ctx context.Context, queries *sqlcgen.Queries, after contentRowKey) ([]contentRow, error)
	read(ctx context.Context, queries *sqlcgen.Queries, key contentRowKey) (storedContent, error)
	encode(
		ctx context.Context, queries *sqlcgen.Queries, encoder *contentEncoder, content string,
	) (storedContent, error)
	write(ctx context.Context, queries *sqlcgen.Queries, key contentRowKey, content string) error
}

// Events come first because they own the blobs that the projection refers to.
var contentTables = []contentTable{eventContents{}, entryContents{}, partContents{}}

type convertedRow struct {
	key      contentRowKey
	original string
}

// convertBatch rewrites and checks one bounded set of rows in one transaction. No other work can
// open the database, so the transaction also covers hashing and compression.
func (c *ContentConversion) convertBatch(ctx context.Context, db *sql.DB, table contentTable) error {
	var next contentRowKey
	var complete bool
	err := store.ExecuteWrite(ctx, db, func(ctx context.Context, tx *store.WriteTx) error {
		queries := sqlcgen.New(tx)
		rows, err := table.list(ctx, queries, c.after)
		if err != nil {
			return fmt.Errorf("store: list inline session content: %w", err)
		}
		next, complete = c.after, len(rows) < conversionBatchRows
		var encoder contentEncoder
		var converted []convertedRow
		var read int64
		for _, row := range rows {
			if read > 0 && read+row.size > conversionBatchBytes {
				complete = false
				break
			}
			read += row.size
			original, changed, err := convertRow(ctx, queries, table, &encoder, row.key)
			if err != nil {
				return err
			}
			if changed {
				converted = append(converted, convertedRow{key: row.key, original: original})
			}
			next = row.key
		}
		if len(converted) == 0 {
			return nil
		}
		if err := setCompactionPending(ctx, tx, true); err != nil {
			return err
		}
		return checkConvertedRows(ctx, queries, table, converted)
	})
	if errors.Is(err, ErrContentConversionMismatch) {
		// No conversion returns to this database, so a later open must reclaim its pages. If this
		// write fails, its error replaces the mismatch, and a later conversion finds it again.
		if err := setCompactionPending(ctx, db, false); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	c.after = next
	if complete {
		c.table, c.after = c.table+1, contentRowKey{}
	}
	return nil
}

func convertRow(
	ctx context.Context,
	queries *sqlcgen.Queries,
	table contentTable,
	encoder *contentEncoder,
	key contentRowKey,
) (original string, changed bool, err error) {
	content, err := table.read(ctx, queries, key)
	if err != nil {
		return "", false, fmt.Errorf("store: read inline session content: %w", err)
	}
	stored, err := table.encode(ctx, queries, encoder, content.text)
	if err != nil {
		return "", false, err
	}
	if stored.encoding == contentInline {
		return "", false, nil
	}
	for _, blob := range encoder.blobs {
		if err := queries.InsertContentBlob(ctx, blob); err != nil {
			return "", false, fmt.Errorf("store: insert converted content blob: %w", err)
		}
	}
	encoder.blobs = nil
	if err := table.write(ctx, queries, key, stored.text); err != nil {
		return "", false, fmt.Errorf("store: write converted session content: %w", err)
	}
	return content.text, true, nil
}

// checkConvertedRows reads the rows as a reader does and compares them with the original bytes.
func checkConvertedRows(
	ctx context.Context, queries *sqlcgen.Queries, table contentTable, rows []convertedRow,
) error {
	restored := make([]string, len(rows))
	hydrator := contentHydrator{queries: queries}
	for i, row := range rows {
		stored, err := table.read(ctx, queries, row.key)
		if err != nil {
			return fmt.Errorf("store: read converted session content: %w", err)
		}
		if stored.encoding != contentReferenced {
			return fmt.Errorf("%w: row encoding %d", ErrContentConversionMismatch, stored.encoding)
		}
		restored[i] = stored.text
		if err := hydrator.add(ctx, &restored[i]); err != nil {
			return conversionReadError(err)
		}
	}
	if err := hydrator.flush(ctx); err != nil {
		return conversionReadError(err)
	}
	for i, row := range rows {
		if restored[i] != row.original {
			return ErrContentConversionMismatch
		}
	}
	return nil
}

func conversionReadError(err error) error {
	if errors.Is(err, errContentMarker) {
		return errors.Join(ErrContentConversionMismatch, err)
	}
	return err
}

type eventContents struct{}

func (eventContents) list(
	ctx context.Context, queries *sqlcgen.Queries, after contentRowKey,
) ([]contentRow, error) {
	rows, err := queries.ListConvertibleEvents(ctx, sqlcgen.ListConvertibleEventsParams{
		AfterSequence: after.sequence, MinBytes: contentBlobMinBytes, RowLimit: conversionBatchRows,
	})
	result := make([]contentRow, len(rows))
	for i, row := range rows {
		result[i] = contentRow{key: contentRowKey{sequence: row.Sequence}, size: row.Size}
	}
	return result, err
}

func (eventContents) read(
	ctx context.Context, queries *sqlcgen.Queries, key contentRowKey,
) (storedContent, error) {
	row, err := queries.GetStoredEventContent(ctx, key.sequence)
	return storedContent{text: row.Content, encoding: row.ContentEncoding}, err
}

func (eventContents) encode(
	_ context.Context, _ *sqlcgen.Queries, encoder *contentEncoder, content string,
) (storedContent, error) {
	// The list holds only tool events, and both types use the same encoding.
	return encoder.encodeEvent(acp.EventTypeToolResult, content)
}

func (eventContents) write(
	ctx context.Context, queries *sqlcgen.Queries, key contentRowKey, content string,
) error {
	return queries.ReferenceEventContent(ctx, sqlcgen.ReferenceEventContentParams{
		Content: content, Sequence: key.sequence,
	})
}

type entryContents struct{}

func (entryContents) list(
	ctx context.Context, queries *sqlcgen.Queries, after contentRowKey,
) ([]contentRow, error) {
	rows, err := queries.ListConvertibleTranscriptEntries(ctx, sqlcgen.ListConvertibleTranscriptEntriesParams{
		AfterSequence: after.sequence, Kind: string(transcript.EntryKindAssistant),
		MinBytes: contentBlobMinBytes, RowLimit: conversionBatchRows,
	})
	result := make([]contentRow, len(rows))
	for i, row := range rows {
		result[i] = contentRow{key: contentRowKey{sequence: row.StartSequence}, size: row.Size}
	}
	return result, err
}

func (entryContents) read(
	ctx context.Context, queries *sqlcgen.Queries, key contentRowKey,
) (storedContent, error) {
	row, err := queries.GetStoredTranscriptEntryContent(ctx, key.sequence)
	return storedContent{text: row.MessageJson, encoding: row.ContentEncoding}, err
}

func (entryContents) encode(
	ctx context.Context, queries *sqlcgen.Queries, encoder *contentEncoder, content string,
) (storedContent, error) {
	return encoder.encodeProjection(ctx, queries, content, messageToolLiteral)
}

func (entryContents) write(
	ctx context.Context, queries *sqlcgen.Queries, key contentRowKey, content string,
) error {
	return queries.ReferenceTranscriptEntryContent(ctx, sqlcgen.ReferenceTranscriptEntryContentParams{
		MessageJson: sql.NullString{String: content, Valid: true}, StartSequence: key.sequence,
	})
}

type partContents struct{}

func (partContents) list(
	ctx context.Context, queries *sqlcgen.Queries, after contentRowKey,
) ([]contentRow, error) {
	rows, err := queries.ListConvertibleTranscriptParts(ctx, sqlcgen.ListConvertibleTranscriptPartsParams{
		AfterEntryKey: after.entry, AfterPartIndex: after.part, AfterField: after.field,
		AfterSequence: after.sequence, FirstField: partInputField, LastField: partDataField,
		MinBytes: contentBlobMinBytes, RowLimit: conversionBatchRows,
	})
	result := make([]contentRow, len(rows))
	for i, row := range rows {
		result[i] = contentRow{
			key: contentRowKey{
				entry: row.EntryKey, part: row.PartIndex, field: row.Field, sequence: row.Sequence,
			},
			size: row.Size,
		}
	}
	return result, err
}

func (partContents) read(
	ctx context.Context, queries *sqlcgen.Queries, key contentRowKey,
) (storedContent, error) {
	row, err := queries.GetStoredTranscriptPartContent(ctx, sqlcgen.GetStoredTranscriptPartContentParams{
		EntryKey: key.entry, PartIndex: key.part, Field: key.field, Sequence: key.sequence,
	})
	return storedContent{text: row.Content, encoding: row.ContentEncoding}, err
}

func (partContents) encode(
	ctx context.Context, queries *sqlcgen.Queries, encoder *contentEncoder, content string,
) (storedContent, error) {
	return encoder.encodeProjection(ctx, queries, content, anyLiteral)
}

func (partContents) write(
	ctx context.Context, queries *sqlcgen.Queries, key contentRowKey, content string,
) error {
	return queries.ReferenceTranscriptPartContent(ctx, sqlcgen.ReferenceTranscriptPartContentParams{
		Content: content, EntryKey: key.entry, PartIndex: key.part, Field: key.field, Sequence: key.sequence,
	})
}
