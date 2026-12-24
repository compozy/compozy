package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	outlinePreviewRunes = 160
	// maxCachedOutlinePreviews bounds the retained previews of one database handle.
	// Replies past the bound are read again on each outline.
	maxCachedOutlinePreviews = 2048
	// outlineTextChunkPage is the number of stored text chunks in one preview read.
	outlineTextChunkPage = 64
	uiTextPartType       = "text"
)

// outlinePreview is the preview of one reply revision.
type outlinePreview struct {
	updatedSequence int64
	text            string
}

// outlinePreviewSet is immutable after publication. Archive, clear and rewind change the
// generation, and every other change of a reply raises its updated sequence.
type outlinePreviewSet struct {
	generation int64
	replies    map[string]outlinePreview
}

// outlinePreviewCache keeps the reply previews of the last complete outline. Its database
// handle owns it. The zero value is ready to use and safe for concurrent use.
type outlinePreviewCache struct {
	current atomic.Pointer[outlinePreviewSet]
}

// outlinePreviewPass collects the previews of one outline read, so publication drops
// the revisions and replies that the outline no longer contains.
type outlinePreviewPass struct {
	known map[string]outlinePreview
	next  outlinePreviewSet
}

func (c *outlinePreviewCache) begin(generation int64) *outlinePreviewPass {
	pass := &outlinePreviewPass{next: outlinePreviewSet{generation: generation}}
	if current := c.current.Load(); current != nil && current.generation == generation {
		pass.known = current.replies
	}
	pass.next.replies = make(map[string]outlinePreview, len(pass.known))
	return pass
}

func (c *outlinePreviewCache) publish(pass *outlinePreviewPass) {
	c.current.Store(&pass.next)
}

func (p *outlinePreviewPass) reply(
	ctx context.Context, queries *sqlcgen.Queries, key string, updatedSequence int64,
) (string, error) {
	preview, ok := p.known[key]
	if !ok || preview.updatedSequence != updatedSequence {
		text, err := readReplyPreview(ctx, queries, key)
		if err != nil {
			return "", err
		}
		preview = outlinePreview{updatedSequence: updatedSequence, text: text}
	}
	if len(p.next.replies) < maxCachedOutlinePreviews {
		p.next.replies[key] = preview
	}
	return preview.text, nil
}

// readReplyPreview returns the same preview as the decoded reply without its tool payloads.
func readReplyPreview(ctx context.Context, queries *sqlcgen.Queries, key string) (string, error) {
	count, err := queries.GetTranscriptEntryPartCount(ctx, key)
	if err != nil {
		return "", fmt.Errorf("store: read reply %q part count: %w", key, err)
	}
	if count == 0 {
		return readInlineReplyPreview(ctx, queries, key)
	}
	var parts []transcript.UIMessagePart
	for index := int64(-1); ; {
		index, err = queries.NextTranscriptEntryTextPart(ctx, sqlcgen.NextTranscriptEntryTextPartParams{
			EntryKey: key, AfterPart: index, HeaderField: partHeaderField,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return replyPreview(parts), nil
		}
		if err != nil {
			return "", fmt.Errorf("store: find reply %q text: %w", key, err)
		}
		var settled bool
		parts, settled, err = appendReplyText(ctx, queries, key, index, parts)
		if err != nil {
			return "", err
		}
		if settled {
			return replyPreview(parts), nil
		}
	}
}

// appendReplyText adds one text part and stops as soon as later text cannot change the preview.
func appendReplyText(
	ctx context.Context, queries *sqlcgen.Queries, key string, index int64, parts []transcript.UIMessagePart,
) ([]transcript.UIMessagePart, bool, error) {
	parts = append(parts, transcript.UIMessagePart{Type: uiTextPartType})
	var text strings.Builder
	var sequence int64
	for {
		rows, err := queries.ListTranscriptEntryTextChunks(ctx, sqlcgen.ListTranscriptEntryTextChunksParams{
			EntryKey: key, PartIndex: index, TextField: partTextField,
			AfterSequence: sequence, RowLimit: outlineTextChunkPage,
		})
		if err != nil {
			return nil, false, fmt.Errorf("store: read reply %q text: %w", key, err)
		}
		for _, row := range rows {
			text.WriteString(row.Content)
			sequence = row.Sequence
		}
		parts[len(parts)-1].Text = text.String()
		if outlinePreviewSettled(parts) {
			return parts, true, nil
		}
		if len(rows) < outlineTextChunkPage {
			return parts, false, nil
		}
	}
}

func replyPreview(parts []transcript.UIMessagePart) string {
	return navigationPreview(transcript.UIMessageText(transcript.UIMessage{Parts: parts}), outlinePreviewRunes)
}

// readInlineReplyPreview reads a reply that an older projection stored as one JSON document.
func readInlineReplyPreview(ctx context.Context, queries *sqlcgen.Queries, key string) (string, error) {
	raw, err := queries.GetTranscriptEntryMessage(ctx, key)
	if err != nil {
		return "", fmt.Errorf("store: read reply %q: %w", key, err)
	}
	var message struct {
		Parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"parts"`
	}
	if err := jsonv2.Unmarshal([]byte(raw.String), &message, json.DefaultOptionsV1()); err != nil {
		return "", fmt.Errorf("%w: decode message %q: %v", transcript.ErrProjectionCorrupt, key, err)
	}
	parts := make([]transcript.UIMessagePart, 0, len(message.Parts))
	for _, part := range message.Parts {
		if part.Type == uiTextPartType {
			parts = append(parts, transcript.UIMessagePart{Type: part.Type, Text: part.Text})
		}
	}
	return replyPreview(parts), nil
}

// outlinePreviewSettled reports whether later text cannot change the preview. A rune can
// span two chunks, so the incomplete bytes at the end do not count.
func outlinePreviewSettled(parts []transcript.UIMessagePart) bool {
	text := transcript.UIMessageText(transcript.UIMessage{Parts: parts})
	for text != "" {
		if r, size := utf8.DecodeLastRuneInString(text); r != utf8.RuneError || size != 1 {
			break
		}
		text = text[:len(text)-1]
	}
	return utf8.RuneCountInString(strings.TrimSpace(text)) > outlinePreviewRunes
}
