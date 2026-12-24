package sessiondb

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

// contentBlobQuerySize bounds the hashes of one blob query and the blobs held in memory.
const contentBlobQuerySize = 256

type storedContent struct {
	text     string
	encoding int64
}

// contentEncoder moves the long tool literals of one write to content blobs.
// Events own all blobs. The projection refers only to blobs that events made.
type contentEncoder struct {
	blobs []sqlcgen.InsertContentBlobParams
	known map[contentHash]struct{}
}

func (e *contentEncoder) remember(hash contentHash) {
	if e.known == nil {
		e.known = make(map[contentHash]struct{})
	}
	e.known[hash] = struct{}{}
}

func longEventLiterals(eventType, content string) []contentLiteral {
	if eventType != acp.EventTypeToolCall && eventType != acp.EventTypeToolResult {
		return nil
	}
	return longContentLiterals(content, eventToolLiteral)
}

func (e *contentEncoder) encodeEvent(eventType, content string) (storedContent, error) {
	literals := longEventLiterals(eventType, content)
	if len(literals) == 0 {
		return storedContent{text: content}, nil
	}
	for _, literal := range literals {
		if _, ok := e.known[literal.hash]; ok {
			continue
		}
		blob, err := encodeContentBlob(literal.hash, content[literal.start:literal.end])
		if err != nil {
			return storedContent{}, err
		}
		e.blobs = append(e.blobs, blob)
		e.remember(literal.hash)
	}
	return storedContent{text: referenceContentLiterals(content, literals), encoding: contentReferenced}, nil
}

// encodeProjection refers to the literals that a blob already holds and keeps the rest inline.
func (e *contentEncoder) encodeProjection(
	ctx context.Context, queries *sqlcgen.Queries, content string, selects func(jsontext.Pointer) bool,
) (storedContent, error) {
	literals := longContentLiterals(content, selects)
	var unknown [][]byte
	for i := range literals {
		if _, ok := e.known[literals[i].hash]; !ok {
			unknown = append(unknown, literals[i].hash[:])
		}
	}
	for hashes := range slices.Chunk(unknown, contentBlobQuerySize) {
		stored, err := queries.ListContentBlobHashes(ctx, hashes)
		if err != nil {
			return storedContent{}, fmt.Errorf("store: find content blobs: %w", err)
		}
		for _, hash := range stored {
			if len(hash) == len(contentHash{}) {
				e.remember(contentHash(hash))
			}
		}
	}
	literals = slices.DeleteFunc(literals, func(literal contentLiteral) bool {
		_, ok := e.known[literal.hash]
		return !ok
	})
	unreadable, err := unreadableReferences(ctx, queries, content, selects)
	if err != nil {
		return storedContent{}, err
	}
	if len(unreadable) > 0 {
		literals = append(literals, unreadable...)
		slices.SortFunc(literals, func(a, b contentLiteral) int { return cmp.Compare(a.start, b.start) })
	}
	if len(literals) == 0 {
		return storedContent{text: content}, nil
	}
	return storedContent{text: referenceContentLiterals(content, literals), encoding: contentReferenced}, nil
}

// unreadableReferences finds the notices of blobs that cannot be read now. A projection built from
// such a notice keeps the reference, so it shows the original again after the blob is restored.
func unreadableReferences(
	ctx context.Context, queries *sqlcgen.Queries, content string, selects func(jsontext.Pointer) bool,
) ([]contentLiteral, error) {
	notices := unreadableContentLiterals(content, selects)
	if len(notices) == 0 {
		return nil, nil
	}
	hashes := make(map[contentHash]struct{}, len(notices))
	for _, notice := range notices {
		hashes[notice.hash] = struct{}{}
	}
	stored, err := loadContentLiterals(ctx, queries, hashes)
	if err != nil {
		return nil, err
	}
	// Output that only quotes a notice of a readable blob is ordinary text.
	return slices.DeleteFunc(notices, func(notice contentLiteral) bool {
		return stored[notice.hash] != content[notice.start:notice.end]
	}), nil
}

func (e *contentEncoder) encodeParts(
	ctx context.Context, queries *sqlcgen.Queries, parts []sqlcgen.UpsertTranscriptEntryPartParams,
) error {
	for i := range parts {
		part := &parts[i]
		if part.Field < partInputField || part.Field > partDataField {
			continue
		}
		stored, err := e.encodeProjection(ctx, queries, part.Content, anyLiteral)
		if err != nil {
			return err
		}
		part.Content, part.ContentEncoding = stored.text, stored.encoding
	}
	return nil
}

// encodeContents runs before the write transaction, so hashing and compression never hold the writer.
func (plan *transcriptWritePlan) encodeContents(ctx context.Context, queries *sqlcgen.Queries) error {
	var encoder contentEncoder
	plan.contents = make([]storedContent, len(plan.events))
	for i := range plan.events {
		var err error
		if plan.contents[i], err = encoder.encodeEvent(plan.events[i].Type, plan.events[i].Content); err != nil {
			return err
		}
	}
	for i := range plan.entries {
		if err := encoder.encodeParts(ctx, queries, plan.entries[i].parts); err != nil {
			return err
		}
	}
	plan.blobs = encoder.blobs
	return nil
}
