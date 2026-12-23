package sessionsearch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	previewMessages   = 5
	previewMatches    = 50
	previewCharacters = 1200
)

// PreviewRequest selects a part of one conversation. The caller checks that the session is readable.
type PreviewRequest struct {
	SessionID string
	// Sequence selects one message. Without it, the preview has the last messages.
	Sequence *int64
	// Text is a search text. Its words mark the messages, and its filters have no effect.
	Text string
}

// PreviewMessage is one message, cut around its first match. The joined segments are source text.
type PreviewMessage struct {
	Sequence    int64
	Author      searchdb.Author
	SenderTitle string
	At          time.Time
	Selected    bool
	Segments    []searchtext.Segment
}

// Preview is a part of one conversation with the matches of the complete conversation.
type Preview struct {
	SessionID string
	Messages  []PreviewMessage
	// Matches has the messages with every word, in transcript order.
	Matches    []PreviewMessage
	MatchCount int
}

// Preview reads the messages around one match. It uses the session itself when the index cannot
// serve it, so that a session has a preview also during a build.
func (x *Indexer) Preview(ctx context.Context, request PreviewRequest) (Preview, error) {
	query, err := parseText(request.Text)
	if err != nil {
		return Preview{}, err
	}
	builder, served := x.indexedPreview(ctx, &request, query.Terms)
	if err := ctx.Err(); err != nil {
		return Preview{}, fmt.Errorf("sessionsearch: read preview: %w", err)
	}
	// A message can be newer than the index.
	if !served || !builder.complete() {
		builder, err = x.transcriptPreview(ctx, &request, query.Terms)
		if err != nil {
			return Preview{}, err
		}
	}
	if !builder.complete() {
		return Preview{}, ErrMatchGone
	}
	return builder.preview(request.SessionID), nil
}

// indexedPreview returns false when the index does not have the complete session.
func (x *Indexer) indexedPreview(
	ctx context.Context, request *PreviewRequest, terms []searchtext.Term,
) (*previewBuilder, bool) {
	database, _ := x.served(nil)
	if database == nil || !x.Serves(request.SessionID) {
		return nil, false
	}
	session, found, err := database.Session(ctx, request.SessionID)
	if err != nil || !found || session.CheckedAt == 0 || session.Format != indexFormat {
		return nil, false
	}
	builder := newPreviewBuilder(request.Sequence, terms)
	if err := database.VisitConversation(ctx, request.SessionID, builder.add); err != nil {
		x.logger.Warn("session search: preview reads the session", "code", codeReadFailed)
		return nil, false
	}
	// A clear or a rewind can hide the session during the read.
	return builder, x.Serves(request.SessionID)
}

func (x *Indexer) transcriptPreview(
	ctx context.Context, request *PreviewRequest, terms []searchtext.Term,
) (*previewBuilder, error) {
	messages, err := x.readConversation(ctx, request.SessionID)
	if err != nil {
		return nil, err
	}
	builder := newPreviewBuilder(request.Sequence, terms)
	for index := range messages {
		builder.add(&messages[index])
	}
	return builder, nil
}

// readConversation gives the messages that the index would have for a session, in transcript order.
func (x *Indexer) readConversation(ctx context.Context, sessionID string) ([]searchdb.Message, error) {
	byKey := make(map[string]searchdb.Message)
	var cursor, generation int64
	for {
		page, err := x.transcripts.TranscriptFinished(ctx, sessionID, transcript.FinishedQuery{
			AfterUpdated: cursor, Limit: pageEntries,
		})
		if errors.Is(err, ErrNoTranscript) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("sessionsearch: read session for preview: %w", err)
		}
		if cursor > 0 && page.Generation != generation {
			clear(byKey)
			cursor = 0
			continue
		}
		for index := range page.Entries {
			entry := indexEntry(&page.Entries[index])
			if entry.Content == "" {
				delete(byKey, entry.Key)
				continue
			}
			byKey[entry.Key] = searchdb.Message{
				EntryKey: entry.Key, Sequence: entry.Sequence, Author: entry.Author, OccurredAt: entry.OccurredAt,
				Content: entry.Content, SenderTitle: entry.SenderTitle,
			}
		}
		cursor, generation = page.Next, page.Generation
		if !page.More {
			break
		}
	}
	messages := make([]searchdb.Message, 0, len(byKey))
	for key := range byKey {
		messages = append(messages, byKey[key])
	}
	slices.SortFunc(messages, func(a, b searchdb.Message) int { return cmp.Compare(a.Sequence, b.Sequence) })
	return messages, nil
}

// previewBuilder reads a conversation one message at a time and keeps only the rows of the answer.
type previewBuilder struct {
	sequence *int64
	terms    []searchtext.Term
	match    matcher
	before   []searchdb.Message
	selected *searchdb.Message
	after    []searchdb.Message
	matches  []PreviewMessage
	count    int
}

func newPreviewBuilder(sequence *int64, terms []searchtext.Term) *previewBuilder {
	builder := &previewBuilder{sequence: sequence, terms: terms, match: newMatcher(terms)}
	if builder.match.longest < textCharacters {
		// A search never looks for one character inside messages, so a preview does not mark it.
		builder.terms, builder.match = nil, matcher{}
	}
	return builder
}

func (b *previewBuilder) add(message *searchdb.Message) {
	if _, ok := b.match.score(message.Content, message.Author, 0); ok {
		b.addMatch(message)
	}
	switch {
	case b.sequence != nil && message.Sequence == *b.sequence:
		b.selected = message
	case b.selected == nil:
		b.before = keepLast(b.before, *message, previewMessages)
	case len(b.after) < previewMessages-1:
		b.after = append(b.after, *message)
	}
}

func (b *previewBuilder) row(message *searchdb.Message) PreviewMessage {
	return PreviewMessage{
		Sequence: message.Sequence, Author: message.Author, SenderTitle: message.SenderTitle,
		At:       time.UnixMilli(message.OccurredAt).UTC(),
		Selected: b.sequence != nil && message.Sequence == *b.sequence,
		Segments: searchtext.Segments(message.Content, b.terms, previewCharacters),
	}
}

// addMatch keeps the list that has the selected message, so that a reader can step from it.
func (b *previewBuilder) addMatch(message *searchdb.Message) {
	b.count++
	if len(b.matches) < previewMatches || b.sequence != nil && b.selected == nil {
		b.matches = keepLast(b.matches, b.row(message), previewMatches)
	}
}

func keepLast[T any](rows []T, row T, limit int) []T {
	if len(rows) == limit {
		rows = slices.Delete(rows, 0, 1)
	}
	return append(rows, row)
}

// complete reports that the conversation has the message that the caller selected.
func (b *previewBuilder) complete() bool { return b.sequence == nil || b.selected != nil }

func (b *previewBuilder) preview(sessionID string) Preview {
	preview := Preview{SessionID: sessionID, Matches: b.matches, MatchCount: b.count}
	shown := b.before
	if b.selected != nil {
		// Each side gives its free places to the other side.
		const others = previewMessages - 1
		after := min(len(b.after), max(others/2, others-len(b.before)))
		before := min(len(b.before), others-after)
		shown = slices.Concat(b.before[len(b.before)-before:], []searchdb.Message{*b.selected}, b.after[:after])
	}
	for index := range shown {
		preview.Messages = append(preview.Messages, b.row(&shown[index]))
	}
	return preview
}
