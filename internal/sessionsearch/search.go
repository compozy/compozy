package sessionsearch

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
)

const (
	// candidateLimit bounds the messages that one search reads for a word of three characters or more.
	candidateLimit = 10_000
	// newestLimit bounds the messages that one search reads when the index cannot find any word.
	newestLimit = 20_000
	// textCharacters is the shortest word that a search looks for inside messages.
	textCharacters = 2
	// snippetCharacters is about two lines of a result row.
	snippetCharacters = 160
	slowSearch        = 250 * time.Millisecond
)

// searchSize has the numbers that a log line can show. It never has text.
type searchSize struct {
	permitted  int
	candidates int
}

// Search finds the sessions of a scope by their titles, their messages, and the files and commands of
// their tools. A search database that cannot answer gives an index state, and not an error.
func (x *Indexer) Search(ctx context.Context, request Request) (Result, error) {
	started, revision := time.Now(), x.currentRevision()
	query, err := request.validate()
	if err != nil {
		return Result{}, err
	}
	population, err := request.Scope.SearchableSessions(ctx, catalogWords(query.Terms))
	if err != nil {
		return Result{}, fmt.Errorf("sessionsearch: read searchable sessions: %w", err)
	}
	permitted := withoutSession(population.Sessions, request.ExcludeSessionID)
	status, err := x.scopeStatus(ctx, permitted)
	if err != nil {
		return Result{}, err
	}
	result := Result{Terms: query.Terms, Index: status, revision: revision}
	var filters filterSet
	result.Filters, filters = resolveFilters(query.Filters, &population, started)
	if !allApplied(result.Filters) {
		return result, nil
	}
	refs := permitted
	if len(query.Filters) != 0 {
		refs = filters.narrow(permitted)
	}
	result.refs = refs
	size := searchSize{permitted: len(refs)}
	if len(query.Terms) == 0 {
		err = x.searchTargets(ctx, refs, &filters, request.Limit, &result, &size)
	} else {
		err = x.searchText(ctx, refs, &filters, request.Limit, &result, &size)
	}
	if err != nil {
		return Result{}, err
	}
	x.DropRemoved(&result)
	if elapsed := time.Since(started); elapsed > slowSearch {
		x.logger.Warn("session search: slow search", "duration", elapsed,
			"sessions", size.permitted, "candidates", size.candidates,
			"title_results", len(result.Sessions), "message_results", len(result.Messages),
			"target_results", len(result.Targets))
	}
	return result, nil
}

// searchText fills the title and the message group. A file or a command narrows the sessions first,
// at any time, because the dates of a search with words belong to the messages and the titles.
func (x *Indexer) searchText(
	ctx context.Context, refs []SessionRef, filters *filterSet, limit int, result *Result, size *searchSize,
) error {
	refs, more, err := x.withTargets(ctx, refs, filters.targets, searchdb.Period{}, result)
	if err != nil {
		return err
	}
	groups, err := x.findMessages(ctx, refs, filters, result, size)
	if err != nil {
		return err
	}
	fillTitles(result, rankTitles(refs, result.Terms), limit)
	if err := x.fillMessages(ctx, result, groups, refs, limit); err != nil {
		return err
	}
	result.SessionsTruncated = result.SessionsTruncated || more
	result.MessagesTruncated = result.MessagesTruncated || more
	return nil
}

func withoutSession(refs []SessionRef, sessionID string) []SessionRef {
	if sessionID == "" {
		return refs
	}
	kept := make([]SessionRef, 0, len(refs))
	for index := range refs {
		if refs[index].ID != sessionID && !slices.Contains(refs[index].Ancestors, sessionID) {
			kept = append(kept, refs[index])
		}
	}
	return kept
}

// findMessages reads and groups the messages that match. Only served sessions reach the database, so
// the text of another session never uses a part of the candidate limit.
func (x *Indexer) findMessages(
	ctx context.Context, refs []SessionRef, filters *filterSet, result *Result, size *searchSize,
) ([]messageGroup, error) {
	match := newMatcher(result.Terms)
	database, served := x.served(refs)
	if match.longest < textCharacters || database == nil || len(served) == 0 {
		return nil, nil
	}
	query := searchdb.TextQuery{
		SessionIDs: served, Phrases: match.indexPhrases(), Authors: filters.authors, Period: filters.period,
		Limit: candidateLimit,
	}
	if len(query.Phrases) == 0 {
		query.Limit = newestLimit
	}
	var found []scoredMessage
	now := time.Now()
	more, err := database.SearchMessages(ctx, query, func(candidate *searchdb.Candidate) {
		size.candidates++
		age := now.Sub(time.UnixMilli(candidate.OccurredAt))
		if score, ok := match.scoreKey(candidate.Key, candidate.Author, age); ok {
			found = append(found, scoredMessage{
				id: candidate.ID, sessionID: candidate.SessionID, occurredAt: candidate.OccurredAt, score: score,
			})
		}
	})
	if err != nil {
		return nil, x.readFailed(ctx, result, err)
	}
	result.MessagesTruncated = more
	// A clear or a rewind can hide a session while the query runs.
	return groupMessages(found, x.servedRoots(refs)), nil
}

// served returns the open database and the sessions whose rows it can show.
func (x *Indexer) served(refs []SessionRef) (*searchdb.Store, []string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	ids := make([]string, 0, len(refs))
	for index := range refs {
		if x.servesLocked(refs[index].ID) {
			ids = append(ids, refs[index].ID)
		}
	}
	return x.store, ids
}

func (x *Indexer) servedRoots(refs []SessionRef) map[string]string {
	x.mu.Lock()
	defer x.mu.Unlock()
	roots := make(map[string]string, len(refs))
	for index := range refs {
		if x.servesLocked(refs[index].ID) {
			roots[refs[index].ID] = refs[index].RootID
		}
	}
	return roots
}

// readFailed turns a failure of the search database into an index state. The worker can close or
// replace the file during a search, and then the state is a build.
func (x *Indexer) readFailed(ctx context.Context, result *Result, cause error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("sessionsearch: read messages: %w", err)
	}
	x.noteDamage(cause)
	x.signal()
	// The cause of a query failure can quote the query, so the log has only the code.
	x.logger.Warn("session search: search database cannot answer", "code", codeReadFailed)
	result.Messages, result.MessagesTruncated = nil, false
	result.Targets, result.TargetsTruncated = nil, false
	if _, status, _ := x.snapshot(); status.State == StateBuilding {
		result.Index.State = StateBuilding
		return nil
	}
	result.Index.State, result.Index.LastErrorCode = StateUnavailable, codeReadFailed
	return nil
}

func fillTitles(result *Result, hits []SessionHit, limit int) {
	if len(hits) > limit {
		hits, result.SessionsTruncated = hits[:limit], true
	}
	result.Sessions = hits
}

// shownMessage is one group that the answer shows. title is nil for a row of the message group.
type shownMessage struct {
	group   *messageGroup
	message *scoredMessage
	title   *SessionHit
}

// shownMessages gives the messages of a title match to its title row, and applies the limit to the other
// groups.
func shownMessages(result *Result, groups []messageGroup, limit int) []shownMessage {
	titles := make(map[string]*SessionHit, len(result.Sessions))
	for index := range result.Sessions {
		titles[result.Sessions[index].SessionID] = &result.Sessions[index]
	}
	rows := make([]shownMessage, 0, len(titles)+limit)
	shown := 0
	for index := range groups {
		group := &groups[index]
		if title := titles[group.rootID]; title != nil {
			rows = append(rows, shownMessage{group: group, message: group.titleMessage(), title: title})
			continue
		}
		if shown == limit {
			result.MessagesTruncated = true
			continue
		}
		shown++
		rows = append(rows, shownMessage{group: group, message: &group.best})
	}
	return rows
}

// fillMessages reads the text of the rows, and adds the message and the count to each of them.
func (x *Indexer) fillMessages(
	ctx context.Context, result *Result, groups []messageGroup, refs []SessionRef, limit int,
) error {
	rows := shownMessages(result, groups, limit)
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	for index := range rows {
		ids[index] = rows[index].message.id
	}
	database, _ := x.served(nil)
	if database == nil {
		return x.readFailed(ctx, result, errIndexUnavailable)
	}
	messages, err := database.MessagesByID(ctx, ids)
	if err != nil {
		return x.readFailed(ctx, result, err)
	}
	byID := refsByID(refs)
	for index := range rows {
		row := &rows[index]
		// The indexer can remove or replace a row between the two reads.
		message, ok := messages[row.message.id]
		if !ok || message.SessionID != row.message.sessionID || !x.Serves(message.SessionID) {
			continue
		}
		ref := byID[message.SessionID]
		match := newMatch(&message, ref, result.Terms)
		if row.title != nil {
			row.title.Match, row.title.MatchCount = &match, row.group.count
			continue
		}
		result.Messages = append(result.Messages, MessageHit{
			SessionID: row.group.rootID, Title: ref.RootTitle, MatchCount: row.group.count,
			Score: row.message.score, Match: match,
		})
	}
	return nil
}

func refsByID(refs []SessionRef) map[string]*SessionRef {
	byID := make(map[string]*SessionRef, len(refs))
	for index := range refs {
		byID[refs[index].ID] = &refs[index]
	}
	return byID
}

func newMatch(message *searchdb.FoundMessage, ref *SessionRef, terms []searchtext.Term) Match {
	match := Match{
		SessionID: message.SessionID, Sequence: message.Sequence, Author: message.Author,
		SenderTitle: message.SenderTitle, At: time.UnixMilli(message.OccurredAt).UTC(),
	}
	if ref.ID != ref.RootID {
		match.SessionTitle, match.AgentName = ref.Title, ref.AgentName
	}
	match.Snippet, match.Segments = searchtext.Snippet(message.Content, terms, snippetCharacters)
	return match
}
