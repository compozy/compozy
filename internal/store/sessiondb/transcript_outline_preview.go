package sessiondb

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	outlinePreviewRunes = 160
	// maxCachedOutlinePreviews bounds the retained previews of one database handle. The newest
	// replies stay, because they change most. Older replies are read again on each outline.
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
	// order holds the keys of next from the oldest reply to the newest.
	order []string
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
	if _, held := p.next.replies[key]; !held {
		if len(p.order) == maxCachedOutlinePreviews {
			delete(p.next.replies, p.order[0])
			p.order = p.order[1:]
		}
		p.order = append(p.order, key)
	}
	p.next.replies[key] = preview
	return preview.text, nil
}

// readReplyPreview returns the same preview as the decoded reply without its tool payloads.
func readReplyPreview(ctx context.Context, queries *sqlcgen.Queries, key string) (string, error) {
	row, err := queries.GetTranscriptEntryMessage(ctx, key)
	if err != nil {
		return "", fmt.Errorf("store: read reply %q: %w", key, err)
	}
	if !row.MessageJson.Valid {
		return "", fmt.Errorf("%w: missing transcript message %q", transcript.ErrProjectionCorrupt, key)
	}
	// An older projection stored the complete reply in this document.
	var message struct {
		Parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"parts"`
	}
	if err := jsonv2.Unmarshal([]byte(row.MessageJson.String), &message, json.DefaultOptionsV1()); err != nil {
		return "", fmt.Errorf("%w: decode message %q: %v", transcript.ErrProjectionCorrupt, key, err)
	}
	var parts []transcript.UIMessagePart
	if row.PartCount == 0 {
		for _, part := range message.Parts {
			if part.Type == uiTextPartType {
				parts = append(parts, transcript.UIMessagePart{Type: part.Type, Text: part.Text})
			}
		}
		return replyPreview(parts), nil
	}
	indexes, err := replyTextParts(ctx, queries, key, row.PartCount)
	if err != nil {
		return "", err
	}
	for _, index := range indexes {
		var settled bool
		parts, settled, err = appendReplyText(ctx, queries, key, index, parts)
		if err != nil {
			return "", err
		}
		if settled {
			break
		}
	}
	return replyPreview(parts), nil
}

// replyTextParts returns the text parts of one reply. It proves that each stored part has a header,
// so a damaged reply is an error and not a shorter preview.
func replyTextParts(ctx context.Context, queries *sqlcgen.Queries, key string, count int64) ([]int64, error) {
	rows, err := queries.ListTranscriptEntryPartHeaders(ctx, sqlcgen.ListTranscriptEntryPartHeadersParams{
		EntryKey: key, HeaderField: partHeaderField,
	})
	if err != nil {
		return nil, fmt.Errorf("store: read reply %q part headers: %w", key, err)
	}
	if int64(len(rows)) != count {
		return nil, fmt.Errorf(
			"%w: reply %q has %d parts, expected %d", transcript.ErrProjectionCorrupt, key, len(rows), count,
		)
	}
	var indexes []int64
	for position, row := range rows {
		if row.PartIndex != int64(position) || row.Header == "" {
			return nil, fmt.Errorf(
				"%w: reply %q has no header for part %d", transcript.ErrProjectionCorrupt, key, position,
			)
		}
		var header struct {
			Type string `json:"type"`
		}
		if err := jsonv2.Unmarshal([]byte(row.Header), &header, json.DefaultOptionsV1()); err != nil {
			return nil, fmt.Errorf(
				"%w: decode reply %q part %d: %v", transcript.ErrProjectionCorrupt, key, position, err,
			)
		}
		if header.Type == uiTextPartType {
			indexes = append(indexes, row.PartIndex)
		}
	}
	return indexes, nil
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
