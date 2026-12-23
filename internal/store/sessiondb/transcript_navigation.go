package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

var (
	_ transcript.NavigationReader = (*SessionDB)(nil)
	_ transcript.NavigationReader = (*ReadOnlySessionDB)(nil)
)

// TranscriptSearch reads matching projected messages from the whole retained history.
func (s *SessionDB) TranscriptSearch(
	ctx context.Context,
	query transcript.SearchQuery,
) (transcript.SearchResult, error) {
	if s == nil || s.db == nil {
		return transcript.SearchResult{}, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.SearchResult{}, store.ErrClosed
	}
	return queryTranscriptSearch(ctx, s.readDB, query)
}

// TranscriptOutline reads the operator-message trail from the retained projection.
func (s *SessionDB) TranscriptOutline(ctx context.Context) (transcript.OutlineResult, error) {
	if s == nil || s.db == nil {
		return transcript.OutlineResult{}, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.OutlineResult{}, store.ErrClosed
	}
	return queryTranscriptOutline(ctx, s.readDB)
}

// TranscriptSearch reads matching messages without a live writer.
func (s *ReadOnlySessionDB) TranscriptSearch(
	ctx context.Context,
	query transcript.SearchQuery,
) (transcript.SearchResult, error) {
	if s == nil || s.db == nil {
		return transcript.SearchResult{}, errors.New("store: read-only session database is required")
	}
	return queryTranscriptSearch(ctx, s.db, query)
}

// TranscriptOutline reads the operator-message trail without a live writer.
func (s *ReadOnlySessionDB) TranscriptOutline(ctx context.Context) (transcript.OutlineResult, error) {
	if s == nil || s.db == nil {
		return transcript.OutlineResult{}, errors.New("store: read-only session database is required")
	}
	return queryTranscriptOutline(ctx, s.db)
}

func queryTranscriptSearch(
	ctx context.Context,
	db *sql.DB,
	query transcript.SearchQuery,
) (transcript.SearchResult, error) {
	query, err := query.Normalize()
	if err != nil {
		return transcript.SearchResult{}, err
	}
	find := literalMatch(query.Query)
	if query.Match == transcript.SearchMatchWords {
		find = wordsMatch(query.Query)
	}
	result := transcript.SearchResult{Matches: make([]transcript.SearchMatch, 0, query.Limit)}
	err = readTranscriptNavigation(ctx, db, func(queries *sqlcgen.Queries) error {
		var cursor int64
		for {
			rows, readErr := queries.ListTranscriptSearchCandidates(ctx, sqlcgen.ListTranscriptSearchCandidatesParams{
				AfterSequence: cursor, RowLimit: 200,
			})
			if readErr != nil {
				return readErr
			}
			for _, row := range rows {
				stored := projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0}
				message, decodeErr := stored.decode(ctx, queries)
				if decodeErr != nil {
					return decodeErr
				}
				if match, found := find(transcript.EntryKind(row.Kind), message); found {
					if len(result.Matches) == query.Limit {
						result.Truncated = true
						return nil
					}
					match.Sequence, match.TurnID, match.Role = row.StartSequence, row.TurnID, message.Role
					result.Matches = append(result.Matches, match)
				}
				cursor = row.StartSequence
			}
			if len(rows) < 200 {
				return nil
			}
		}
	})
	if err != nil {
		return transcript.SearchResult{}, err
	}
	return result, nil
}

func queryTranscriptOutline(ctx context.Context, db *sql.DB) (transcript.OutlineResult, error) {
	result := transcript.OutlineResult{Entries: []transcript.OutlineEntry{}}
	err := readTranscriptNavigation(ctx, db, func(queries *sqlcgen.Queries) error {
		var cursor int64
		for {
			rows, readErr := queries.ListTranscriptOutlineCandidates(ctx, sqlcgen.ListTranscriptOutlineCandidatesParams{
				AfterSequence: cursor, RowLimit: 200,
			})
			if readErr != nil {
				return readErr
			}
			for _, row := range rows {
				entry, ok, mapErr := navigationOutlineEntry(ctx, queries, row)
				if mapErr != nil {
					return mapErr
				}
				if ok {
					result.Entries = append(result.Entries, entry)
				}
				cursor = row.StartSequence
			}
			if len(rows) < 200 {
				return nil
			}
		}
	})
	if err != nil {
		return transcript.OutlineResult{}, err
	}
	return result, nil
}

func navigationOutlineEntry(
	ctx context.Context, queries *sqlcgen.Queries, row sqlcgen.ListTranscriptOutlineCandidatesRow,
) (transcript.OutlineEntry, bool, error) {
	message, err := (projectedMessage{raw: row.MessageJson}).decode(ctx, queries)
	if err != nil {
		return transcript.OutlineEntry{}, false, err
	}
	if !transcript.IsOperatorOutlineMessage(message) {
		return transcript.OutlineEntry{}, false, nil
	}
	entry := transcript.OutlineEntry{
		Origin:   message.OutlineOrigin(),
		Sequence: row.StartSequence, TurnID: row.TurnID,
		Preview: navigationPreview(transcript.UIMessageText(message), 160),
	}
	if row.ReplyJson.Valid {
		stored := projectedMessage{row.ReplyEntryKey, row.ReplyJson, row.ReplyPartCount, row.ReplyComplete != 0}
		reply, decodeErr := stored.decode(ctx, queries)
		if decodeErr != nil {
			return transcript.OutlineEntry{}, false, decodeErr
		}
		entry.ReplyPreview = navigationPreview(transcript.UIMessageText(reply), 160)
	}
	entry.At, err = time.Parse(time.RFC3339Nano, row.At)
	if err != nil {
		return transcript.OutlineEntry{}, false, fmt.Errorf("%w: missing or invalid outline timestamp at %d: %v",
			transcript.ErrProjectionCorrupt, row.StartSequence, err)
	}
	return entry, true, nil
}

func readTranscriptNavigation(ctx context.Context, db *sql.DB, read func(*sqlcgen.Queries) error) error {
	return readTranscriptProjection(ctx, db, func(_ transcript.ProjectionState, queries *sqlcgen.Queries) error {
		return read(queries)
	})
}

// readTranscriptProjection gives one snapshot of the projection and of the state that describes it.
func readTranscriptProjection(
	ctx context.Context, db *sql.DB, read func(transcript.ProjectionState, *sqlcgen.Queries) error,
) (err error) {
	if ctx == nil {
		return errors.New("store: transcript navigation context is required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("store: begin transcript navigation: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close transcript navigation: %w", rollbackErr))
		}
	}()
	state, err := loadProjectionState(ctx, tx)
	if err != nil {
		return err
	}
	if err := read(state, sqlcgen.New(tx)); err != nil {
		return fmt.Errorf("store: read transcript navigation: %w", err)
	}
	if err := commitTranscriptRead(ctx, tx); err != nil {
		return fmt.Errorf("store: commit transcript navigation: %w", err)
	}
	return nil
}

// messageTextField is the type of a visible text part, and its name in a match.
const messageTextField = "text"

type transcriptMatcher func(transcript.EntryKind, transcript.UIMessage) (transcript.SearchMatch, bool)

func literalMatch(query string) transcriptMatcher {
	return func(_ transcript.EntryKind, message transcript.UIMessage) (transcript.SearchMatch, bool) {
		return navigationMatch(message, query)
	}
}

// wordsMatch reads only the visible text of a message, as the search across sessions does, so that
// both name the same messages.
func wordsMatch(query string) transcriptMatcher {
	terms := searchtext.Words(query)
	return func(kind transcript.EntryKind, message transcript.UIMessage) (transcript.SearchMatch, bool) {
		if kind != transcript.EntryKindUser && kind != transcript.EntryKindAssistant {
			return transcript.SearchMatch{}, false
		}
		text := transcript.UIMessageText(message)
		if !searchtext.Matches(text, terms) {
			return transcript.SearchMatch{}, false
		}
		match := transcript.SearchMatch{Field: messageTextField}
		var segments []searchtext.Segment
		match.Snippet, segments = searchtext.Snippet(text, terms, 200)
		for _, segment := range segments {
			match.Segments = append(match.Segments, transcript.SearchSegment(segment))
		}
		for index := range message.Parts {
			// The words can be in different parts. The first part with a word is where the reader starts.
			part := &message.Parts[index]
			if part.Type == messageTextField && slices.ContainsFunc(terms, func(term searchtext.Term) bool {
				return searchtext.Matches(part.Text, []searchtext.Term{term})
			}) {
				match.PartIndex = &index
				break
			}
		}
		return match, true
	}
}

func navigationMatch(message transcript.UIMessage, query string) (transcript.SearchMatch, bool) {
	for index, part := range message.Parts {
		for _, field := range []struct{ name, text string }{
			{messageTextField, part.Text}, {sessionEventPayloadTitleKey, part.Title}, {"tool_name", part.ToolName},
			{"filename", part.Filename},
			{"error", part.ErrorText}, {"input", string(part.Input)}, {"output", string(part.Output)},
		} {
			text := field.text
			lower := strings.ToLower(text)
			at := strings.Index(lower, strings.ToLower(query))
			if at < 0 {
				continue
			}
			// Count runes in the lowercased prefix: case mapping can change UTF-8 byte lengths.
			start := max(0, len([]rune(lower[:at]))-60)
			runes := []rune(text)
			snippet := navigationPreview(string(runes[start:]), max(200, len([]rune(query))+60))
			if start > 0 {
				snippet = "…" + snippet
			}
			return transcript.SearchMatch{Snippet: snippet, PartIndex: &index, Field: field.name}, true
		}
	}
	return transcript.SearchMatch{}, false
}

func navigationPreview(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
