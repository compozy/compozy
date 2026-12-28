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
	previewCharacters = 1200
)

// PreviewRequest selects a part of one conversation. The caller checks that the session is readable.
type PreviewRequest struct {
	SessionID string
	// Sequence selects one message, or one use of a file or a command. Without it, the preview has the
	// last messages.
	Sequence *int64
	// Text is a search text. Its words mark the messages, and its filters have no effect.
	Text string
	// Authors keep only the matches of these authors, and do not change the messages. Without one, the
	// matches of every author stay.
	Authors []searchdb.Author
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

// Preview is a part of one conversation, with a window of the matches of the complete conversation.
type Preview struct {
	SessionID string
	Messages  []PreviewMessage
	// Matches has messages with every word, in transcript order, around the selected message.
	Matches []PreviewMessage
	// MatchOffset is the number of matches before the first one of Matches.
	MatchOffset int
	// MatchCount is the number of matches in the complete conversation.
	MatchCount int
}

// Preview reads the messages around one match. It uses the session itself when the index cannot
// serve it, so that a session has a preview also during a build.
func (x *Indexer) Preview(ctx context.Context, request PreviewRequest) (Preview, error) {
	query, err := parseText(request.Text)
	if err != nil {
		return Preview{}, err
	}
	builder, err := x.currentPreview(ctx, &request, query.Terms)
	if err != nil {
		return Preview{}, err
	}
	if !builder.complete() {
		return Preview{}, ErrMatchGone
	}
	return builder.preview(request.SessionID), nil
}

// currentPreview reads again when a clear or a rewind removes text during the read. After a second
// change it gives an empty conversation, and never the older text.
func (x *Indexer) currentPreview(
	ctx context.Context, request *PreviewRequest, terms []searchtext.Term,
) (*previewBuilder, error) {
	for range previewReads {
		revision := x.currentRevision()
		builder, err := x.readPreview(ctx, request, terms)
		if err != nil {
			return nil, err
		}
		if !x.removedSince(revision, request.SessionID) {
			return builder, nil
		}
	}
	return newPreviewBuilder(request, terms), nil
}

func (x *Indexer) readPreview(
	ctx context.Context, request *PreviewRequest, terms []searchtext.Term,
) (*previewBuilder, error) {
	builder, served := x.indexedPreview(ctx, request, terms)
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("sessionsearch: read preview: %w", err)
	}
	// A message can be newer than the index.
	if served && builder.complete() {
		return builder, nil
	}
	return x.transcriptPreview(ctx, request, terms)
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
	builder := newPreviewBuilder(request, terms)
	if request.Sequence != nil {
		builder.toolUse, err = database.HasToolUse(ctx, request.SessionID, *request.Sequence)
	}
	if err == nil {
		// Only a text search needs the complete conversation to count matches.
		if len(builder.terms) == 0 {
			err = database.VisitConversationWindow(
				ctx,
				request.SessionID,
				request.Sequence,
				previewMessages,
				builder.add,
			)
		} else {
			err = database.VisitConversation(ctx, request.SessionID, builder.add)
		}
	}
	if err != nil {
		x.logger.Warn("session search: preview reads the session", "code", codeReadFailed)
		return nil, false
	}
	return builder, true
}

func (x *Indexer) transcriptPreview(
	ctx context.Context, request *PreviewRequest, terms []searchtext.Term,
) (*previewBuilder, error) {
	source, err := x.readConversation(ctx, request)
	if err != nil {
		return nil, err
	}
	builder := newPreviewBuilder(request, terms)
	builder.toolUse = source.toolUse
	for index := range source.messages {
		builder.add(&source.messages[index])
	}
	return builder, nil
}

// previewSource is what the index would have for one session.
type previewSource struct {
	messages []searchdb.Message
	// toolUse is true when the selected sequence has a file or a command.
	toolUse bool
}

// readConversation gives the messages in transcript order.
func (x *Indexer) readConversation(ctx context.Context, request *PreviewRequest) (previewSource, error) {
	byKey := make(map[string]searchdb.Message)
	toolUse := false
	var cursor, generation int64
	for {
		page, err := x.transcripts.TranscriptFinished(ctx, request.SessionID, transcript.FinishedQuery{
			AfterUpdated: cursor, Limit: pageEntries,
		})
		if errors.Is(err, ErrNoTranscript) {
			return previewSource{}, nil
		}
		if err != nil {
			return previewSource{}, fmt.Errorf("sessionsearch: read session for preview: %w", err)
		}
		// A new generation, or an older end, tells that clear or rewind replaced the history.
		if cursor > 0 && (page.Generation != generation || page.LastSequence < cursor) {
			clear(byKey)
			cursor, toolUse = 0, false
			continue
		}
		for index := range page.Entries {
			entry := indexEntry(&page.Entries[index])
			if request.Sequence != nil && entry.Sequence == *request.Sequence {
				toolUse = len(entry.Uses) > 0
			}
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
	return previewSource{messages: messages, toolUse: toolUse}, nil
}

// previewBuilder reads a conversation one message at a time and keeps only the rows of the answer.
type previewBuilder struct {
	sequence *int64
	// toolUse is true when the selected sequence has a file or a command. It can have no message, and
	// then the preview has the messages around it.
	toolUse  bool
	terms    []searchtext.Term
	match    matcher
	before   []searchdb.Message
	selected *searchdb.Message
	after    []searchdb.Message
	matches  matchWindow
}

func newPreviewBuilder(request *PreviewRequest, terms []searchtext.Term) *previewBuilder {
	builder := &previewBuilder{
		sequence: request.Sequence, terms: terms, match: newMatcher(terms),
		matches: matchWindow{sequence: request.Sequence, authors: request.Authors},
	}
	if builder.match.longest < textCharacters {
		// A search never looks for one character inside messages, so a preview does not mark it.
		builder.terms, builder.match = nil, matcher{}
	}
	return builder
}

func (b *previewBuilder) add(message *searchdb.Message) {
	passed := b.selected != nil || b.toolUse && message.Sequence > *b.sequence
	if _, ok := b.match.score(message.Content, message.Author, 0); ok {
		b.matches.add(message)
	}
	switch {
	case b.sequence != nil && message.Sequence == *b.sequence:
		b.selected = message
	case !passed:
		b.before = keepLast(b.before, *message, previewMessages)
	case len(b.after) < previewMessages:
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

func keepLast[T any](rows []T, row T, limit int) []T {
	if len(rows) == limit {
		rows = slices.Delete(rows, 0, 1)
	}
	return append(rows, row)
}

// complete reports that the conversation has what the caller selected.
func (b *previewBuilder) complete() bool { return b.sequence == nil || b.selected != nil || b.toolUse }

func (b *previewBuilder) preview(sessionID string) Preview {
	matches, offset := b.matches.rows()
	preview := Preview{SessionID: sessionID, MatchOffset: offset, MatchCount: b.matches.count}
	for index := range matches {
		preview.Matches = append(preview.Matches, b.row(&matches[index]))
	}
	shown := b.before
	if b.sequence != nil {
		var selected []searchdb.Message
		if b.selected != nil {
			selected = append(selected, *b.selected)
		}
		// Each side gives its free places to the other side.
		others := previewMessages - len(selected)
		after := min(len(b.after), max(others/2, others-len(b.before)))
		before := min(len(b.before), others-after)
		shown = slices.Concat(b.before[len(b.before)-before:], selected, b.after[:after])
	}
	for index := range shown {
		preview.Messages = append(preview.Messages, b.row(&shown[index]))
	}
	return preview
}
