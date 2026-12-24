package sessiondb

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

// Readers restore the original bytes here. No marker leaves this package.

// contentHydrator collects referenced rows and loads their blobs together.
type contentHydrator struct {
	queries *sqlcgen.Queries
	rows    []referencedContent
	hashes  map[contentHash]struct{}
}

type referencedContent struct {
	target     *string
	references []contentLiteral
}

func checkContentEncoding(encoding int64) error {
	if encoding != contentInline && encoding != contentReferenced {
		return fmt.Errorf("store: unsupported content encoding %d", encoding)
	}
	return nil
}

// add queues one referenced row. The target must stay valid until flush.
func (h *contentHydrator) add(ctx context.Context, target *string) error {
	references, err := contentReferences(*target)
	if err != nil {
		return err
	}
	if h.hashes == nil {
		h.hashes = make(map[contentHash]struct{})
	}
	for _, reference := range references {
		h.hashes[reference.hash] = struct{}{}
	}
	h.rows = append(h.rows, referencedContent{target: target, references: references})
	if len(h.hashes) >= contentBlobQuerySize {
		return h.flush(ctx)
	}
	return nil
}

func (h *contentHydrator) flush(ctx context.Context) error {
	if len(h.rows) == 0 {
		return nil
	}
	literals, err := loadContentLiterals(ctx, h.queries, h.hashes)
	if err != nil {
		return err
	}
	for _, row := range h.rows {
		size := len(*row.target)
		for _, reference := range row.references {
			size += len(literals[reference.hash]) - (reference.end - reference.start)
		}
		*row.target = replaceContentLiterals(*row.target, row.references, size,
			func(result *strings.Builder, hash contentHash) { result.WriteString(literals[hash]) })
	}
	h.rows, h.hashes = nil, nil
	return nil
}

// loadContentLiterals returns text for every hash. A missing or damaged blob
// gives an explicit notice in its own literal, so the other rows stay readable.
func loadContentLiterals(
	ctx context.Context, queries *sqlcgen.Queries, hashes map[contentHash]struct{},
) (map[contentHash]string, error) {
	keys := make([][]byte, 0, len(hashes))
	for hash := range hashes {
		keys = append(keys, hash[:])
	}
	literals := make(map[contentHash]string, len(hashes))
	// One row can hold more references than SQLite permits as query parameters.
	for chunk := range slices.Chunk(keys, contentBlobQuerySize) {
		blobs, err := queries.ListContentBlobs(ctx, chunk)
		if err != nil {
			return nil, fmt.Errorf("store: read content blobs: %w", err)
		}
		for _, blob := range blobs {
			hash := contentHash(blob.Hash)
			literal, err := decodeContentBlob(blob)
			if err != nil {
				literal = unreadableContentNotice(ctx, hash, err)
			}
			literals[hash] = literal
		}
	}
	for hash := range hashes {
		if _, ok := literals[hash]; !ok {
			literals[hash] = unreadableContentNotice(ctx, hash, errors.New("store: content blob is missing"))
		}
	}
	return literals, nil
}

// The notice replaces the inside of a JSON string, so it must not need escapes.
func unreadableContentNotice(ctx context.Context, hash contentHash, err error) string {
	id := hex.EncodeToString(hash[:])
	slog.Default().ErrorContext(ctx, "store: stored tool content is unreadable", "content_blob", id, "error", err)
	return "[CompozyOS cannot read this tool content. The stored content blob " + id + " is missing or damaged.]"
}

// referencedSequences names the events of one page that hold references.
type referencedSequences map[int64]struct{}

func (r *referencedSequences) add(sequence, encoding int64) error {
	if err := checkContentEncoding(encoding); err != nil {
		return fmt.Errorf("%w at event sequence %d", err, sequence)
	}
	if encoding == contentInline {
		return nil
	}
	if *r == nil {
		*r = make(referencedSequences)
	}
	(*r)[sequence] = struct{}{}
	return nil
}

func (r referencedSequences) hydrate(
	ctx context.Context, queries *sqlcgen.Queries, events []store.SessionEvent,
) error {
	if len(r) == 0 {
		return nil
	}
	hydrator := contentHydrator{queries: queries}
	for i := range events {
		if _, ok := r[events[i].Sequence]; !ok {
			continue
		}
		if err := hydrator.add(ctx, &events[i].Content); err != nil {
			return fmt.Errorf("store: restore event sequence %d: %w", events[i].Sequence, err)
		}
	}
	return hydrator.flush(ctx)
}

func hydrateEntryParts(
	ctx context.Context, queries *sqlcgen.Queries, rows []sqlcgen.ListTranscriptEntryPartsRow,
) error {
	hydrator := contentHydrator{queries: queries}
	for i := range rows {
		if err := checkContentEncoding(rows[i].ContentEncoding); err != nil {
			return err
		}
		if rows[i].ContentEncoding == contentInline {
			continue
		}
		if err := hydrator.add(ctx, &rows[i].Content); err != nil {
			return err
		}
	}
	return hydrator.flush(ctx)
}

// hydrateMessage reads the row encoding only when the message can hold a marker.
func hydrateMessage(ctx context.Context, queries *sqlcgen.Queries, key, message string) (string, error) {
	if !strings.Contains(message, contentMarkerPrefix) {
		return message, nil
	}
	encoding, err := queries.GetTranscriptEntryContentEncoding(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return message, nil
	}
	if err != nil {
		return "", fmt.Errorf("store: read transcript entry %q encoding: %w", key, err)
	}
	if err := checkContentEncoding(encoding); err != nil {
		return "", err
	}
	if encoding == contentInline {
		return message, nil
	}
	hydrator := contentHydrator{queries: queries}
	if err := hydrator.add(ctx, &message); err != nil {
		return "", err
	}
	if err := hydrator.flush(ctx); err != nil {
		return "", err
	}
	return message, nil
}
