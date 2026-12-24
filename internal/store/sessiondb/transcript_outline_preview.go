package sessiondb

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"sync/atomic"
	"unicode"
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
	var preview replyPreviewText
	if row.PartCount == 0 {
		for _, part := range message.Parts {
			if part.Type == uiTextPartType {
				preview.beginPart()
				preview.add(part.Text)
				preview.endPart()
			}
		}
		return preview.String(), nil
	}
	indexes, err := replyTextParts(ctx, queries, key, row.PartCount)
	if err != nil {
		return "", err
	}
	for _, index := range indexes {
		if err := addReplyText(ctx, queries, key, index, &preview); err != nil {
			return "", err
		}
		if preview.settled() {
			break
		}
	}
	return preview.String(), nil
}

// replyTextParts returns the text parts of one reply. It proves that each stored part has one header,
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
				"%w: reply %q has no single header for part %d", transcript.ErrProjectionCorrupt, key, position,
			)
		}
		// The complete header decides if the reply is valid, as in TranscriptPage.
		var header transcript.UIMessagePart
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

// addReplyText adds one text part and stops as soon as later text cannot change the preview.
func addReplyText(
	ctx context.Context, queries *sqlcgen.Queries, key string, index int64, preview *replyPreviewText,
) error {
	preview.beginPart()
	defer preview.endPart()
	var sequence int64
	for {
		rows, err := queries.ListTranscriptEntryTextChunks(ctx, sqlcgen.ListTranscriptEntryTextChunksParams{
			EntryKey: key, PartIndex: index, TextField: partTextField,
			AfterSequence: sequence, RowLimit: outlineTextChunkPage,
		})
		if err != nil {
			return fmt.Errorf("store: read reply %q text: %w", key, err)
		}
		for _, row := range rows {
			preview.add(row.Content)
			sequence = row.Sequence
		}
		if preview.settled() || len(rows) < outlineTextChunkPage {
			return nil
		}
	}
}

// replyPreviewText builds navigationPreview(UIMessageText) from text chunks. It visits each rune once
// and keeps only the runes of the preview, so long whitespace does not cost a new scan for each page.
type replyPreviewText struct {
	text []byte
	// runes counts the runes after the leading whitespace. visible and visibleBytes end at the last
	// rune that is not whitespace.
	runes, visible, visibleBytes int
	// partial holds the bytes of a rune that continues in the next chunk.
	partial string
	// A blank part adds no text, so endPart returns to the state before the part.
	partRunes, partBytes, partVisible int
}

func (p *replyPreviewText) beginPart() {
	p.partRunes, p.partBytes, p.partVisible = p.runes, len(p.text), p.visible
	p.addRune('\n')
}

func (p *replyPreviewText) add(chunk string) {
	text := p.partial + chunk
	p.partial = ""
	for text != "" && !p.settled() {
		if !utf8.FullRuneInString(text) {
			p.partial = text
			return
		}
		r, size := utf8.DecodeRuneInString(text)
		p.addRune(r)
		text = text[size:]
	}
}

func (p *replyPreviewText) addRune(r rune) {
	space := unicode.IsSpace(r)
	if space && p.runes == 0 {
		return
	}
	if p.runes < outlinePreviewRunes {
		p.text = utf8.AppendRune(p.text, r)
	}
	p.runes++
	if !space {
		p.visible, p.visibleBytes = p.runes, len(p.text)
	}
}

func (p *replyPreviewText) endPart() {
	// The rune did not continue, so each of its bytes is invalid.
	for range len(p.partial) {
		p.addRune(utf8.RuneError)
	}
	p.partial = ""
	if p.visible == p.partVisible {
		p.runes, p.text = p.partRunes, p.text[:p.partBytes]
	}
}

// settled reports whether later text cannot change the preview.
func (p *replyPreviewText) settled() bool {
	return p.visible > outlinePreviewRunes
}

func (p *replyPreviewText) String() string {
	if p.settled() {
		return string(p.text) + "…"
	}
	return string(p.text[:p.visibleBytes])
}
