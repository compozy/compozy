package searchdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store/searchdb/sqlcgen"
)

// State tells how complete the rows of one session are.
type State string

const (
	StatePending State = "pending"
	StateReady   State = "ready"
	StateFailed  State = "failed"
)

// Author is the source of one indexed message.
type Author string

const (
	AuthorOperator   Author = "operator"
	AuthorAgent      Author = "agent"
	AuthorSession    Author = "session"
	AuthorAutomation Author = "automation"
)

// TargetKind separates files from commands.
type TargetKind string

const (
	TargetFile    TargetKind = "file"
	TargetCommand TargetKind = "command"
)

// Session is the progress of one session. Times are Unix milliseconds.
type Session struct {
	ID          string
	Generation  int64
	Sequence    int64
	Format      int64
	State       State
	FailureCode string
	CheckedAt   int64
}

// Message is one stored message.
type Message struct {
	EntryKey   string
	Sequence   int64
	Author     Author
	OccurredAt int64
	Content    string
	// SenderTitle is the title that another session had when it sent the message.
	SenderTitle string
}

// ToolTarget is one file or command with all its uses in a session.
type ToolTarget struct {
	Kind         TargetKind
	Action       string
	Target       string
	Uses         int64
	LastSequence int64
	LastAt       int64
}

// ToolUse is one file or command in one entry.
type ToolUse struct {
	Kind   TargetKind
	Action string
	Target string
	Uses   int64
}

// Entry replaces everything that the index has for one transcript entry. An empty Content removes
// its message.
type Entry struct {
	Key        string
	Sequence   int64
	Author     Author
	OccurredAt int64
	Content    string
	// SenderTitle is the title that another session had when it sent the message.
	SenderTitle string
	Uses        []ToolUse
}

// Page is one atomic step of a session: its rows and the progress that includes them.
type Page struct {
	Session Session
	// Reset removes every older row of the session first.
	Reset   bool
	Entries []Entry
}

// Counts tells how many sessions a search can use, and how many it cannot read.
type Counts struct {
	Searchable int64
	Failed     int64
}

// ApplyPage writes a page. admit runs inside the transaction after the last write, and its error
// cancels the page.
func (s *Store) ApplyPage(ctx context.Context, page Page, admit func() error) error {
	entries, err := encodePage(page.Entries)
	if err != nil {
		return fmt.Errorf("store: encode search page: %w", err)
	}
	return s.write(ctx, "index session page", func(ctx context.Context, q *sqlcgen.Queries) error {
		if page.Reset {
			if err := q.DeleteSessionMessages(ctx, page.Session.ID); err != nil {
				return fmt.Errorf("store: delete indexed messages: %w", err)
			}
			if err := q.DeleteSessionToolTargets(ctx, page.Session.ID); err != nil {
				return fmt.Errorf("store: delete indexed tool targets: %w", err)
			}
		}
		if err := q.SaveIndexedSession(ctx, sqlcgen.SaveIndexedSessionParams{
			SessionID: page.Session.ID, Generation: page.Session.Generation,
			IndexedSequence: page.Session.Sequence, Format: page.Session.Format,
			State: string(page.Session.State), FailureCode: page.Session.FailureCode,
			CheckedAt: page.Session.CheckedAt,
		}); err != nil {
			return fmt.Errorf("store: save indexed session: %w", err)
		}
		if len(page.Entries) > 0 {
			if err := replacePageEntries(ctx, q, page.Session.ID, entries); err != nil {
				return err
			}
		}
		return admit()
	})
}

type pageUse struct {
	ToolUse
	Sequence int64
	UsedAt   int64
}

type pageEntries struct {
	Removed   []string  `json:",omitempty"`
	Messages  []Message `json:",omitempty"`
	Sequences []int64   `json:",omitempty"`
	Uses      []pageUse `json:",omitempty"`
}

func encodePage(entries []Entry) (string, error) {
	// Messages use the entry key. Tool uses have an independent sequence key.
	lastMessage := make(map[string]int, len(entries))
	lastUses := make(map[int64]int, len(entries))
	for i := range entries {
		lastMessage[entries[i].Key] = i
		lastUses[entries[i].Sequence] = i
	}
	var batch pageEntries
	for i := range entries {
		e := &entries[i]
		if lastMessage[e.Key] == i {
			if e.Content == "" {
				batch.Removed = append(batch.Removed, e.Key)
			} else {
				batch.Messages = append(batch.Messages, Message{
					EntryKey: e.Key, Sequence: e.Sequence, Author: e.Author,
					OccurredAt: e.OccurredAt, Content: e.Content, SenderTitle: e.SenderTitle,
				})
			}
		}
		if lastUses[e.Sequence] == i {
			batch.Sequences = append(batch.Sequences, e.Sequence)
			for _, use := range e.Uses {
				batch.Uses = append(batch.Uses, pageUse{ToolUse: use, Sequence: e.Sequence, UsedAt: e.OccurredAt})
			}
		}
	}
	encoded, err := json.Marshal(batch)
	return string(encoded), err
}

func replacePageEntries(ctx context.Context, q *sqlcgen.Queries, sessionID, page string) error {
	if err := q.DeletePageMessages(ctx, sqlcgen.DeletePageMessagesParams{
		SessionID: sessionID, Page: page,
	}); err != nil {
		return fmt.Errorf("store: delete indexed messages: %w", err)
	}
	if err := q.UpsertPageMessages(ctx, sqlcgen.UpsertPageMessagesParams{
		SessionID: sessionID, Page: page,
	}); err != nil {
		return fmt.Errorf("store: save indexed messages: %w", err)
	}
	old, err := q.ListPageTargetIDs(ctx, sqlcgen.ListPageTargetIDsParams{SessionID: sessionID, Page: page})
	if err != nil {
		return fmt.Errorf("store: read indexed tool uses: %w", err)
	}
	if err := q.DeletePageUses(ctx, sqlcgen.DeletePageUsesParams{SessionID: sessionID, Page: page}); err != nil {
		return fmt.Errorf("store: delete indexed tool uses: %w", err)
	}
	current, err := q.EnsurePageTargets(ctx, sqlcgen.EnsurePageTargetsParams{SessionID: sessionID, Page: page})
	if err != nil {
		return fmt.Errorf("store: save indexed tool targets: %w", err)
	}
	if err := q.InsertPageUses(ctx, sqlcgen.InsertPageUsesParams{SessionID: sessionID, Page: page}); err != nil {
		return fmt.Errorf("store: save indexed tool uses: %w", err)
	}
	if len(old)+len(current) == 0 {
		return nil
	}
	changed, err := jsonList(append(old, current...))
	if err != nil {
		return fmt.Errorf("store: encode changed target IDs: %w", err)
	}
	if err := q.RefreshPageTargets(ctx, changed); err != nil {
		return fmt.Errorf("store: count indexed tool uses: %w", err)
	}
	if err := q.DeleteUnusedPageTargets(ctx, changed); err != nil {
		return fmt.Errorf("store: delete unused tool targets: %w", err)
	}
	return nil
}

// MarkPending records work that must survive a restart. It keeps the rows of the session.
func (s *Store) MarkPending(ctx context.Context, sessionIDs []string, format int64) error {
	return s.write(ctx, "mark sessions for index", func(ctx context.Context, q *sqlcgen.Queries) error {
		for _, id := range sessionIDs {
			if err := q.MarkSessionPending(ctx, sqlcgen.MarkSessionPendingParams{
				SessionID: id, Format: format,
			}); err != nil {
				return fmt.Errorf("store: mark indexed session pending: %w", err)
			}
		}
		return nil
	})
}

// MarkFailed keeps the older rows of a session that cannot be read now. admit has the same task as in
// ApplyPage.
func (s *Store) MarkFailed(
	ctx context.Context, sessionID string, format int64, code string, admit func() error,
) error {
	return s.write(ctx, "mark session index failure", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := q.MarkSessionFailed(ctx, sqlcgen.MarkSessionFailedParams{
			SessionID: sessionID, Format: format, FailureCode: code,
		}); err != nil {
			return fmt.Errorf("store: mark indexed session failed: %w", err)
		}
		return admit()
	})
}

// Remove deletes every row of a session. Scrub then removes the copy in the WAL.
func (s *Store) Remove(ctx context.Context, sessionID string) error {
	return s.write(ctx, "remove session from index", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := q.DeleteIndexedSession(ctx, sessionID); err != nil {
			return fmt.Errorf("store: delete indexed session: %w", err)
		}
		return nil
	})
}

// Sessions returns the progress of every session in the index.
func (s *Store) Sessions(ctx context.Context) ([]Session, error) {
	rows, err := sqlcgen.New(s.readDB).ListIndexedSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list indexed sessions: %w", err)
	}
	sessions := make([]Session, len(rows))
	for index := range rows {
		sessions[index] = sessionFromRow(rows[index])
	}
	return sessions, nil
}

// Session returns the progress of one session, and false when the index does not have it.
func (s *Store) Session(ctx context.Context, sessionID string) (Session, bool, error) {
	row, err := sqlcgen.New(s.readDB).GetIndexedSession(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	if err != nil {
		return Session{}, false, fmt.Errorf("store: read indexed session: %w", err)
	}
	return sessionFromRow(row), true, nil
}

// Counts reads the totals for sessions that the current format indexed.
func (s *Store) Counts(ctx context.Context, format int64) (Counts, error) {
	row, err := sqlcgen.New(s.readDB).CountIndexedSessions(ctx, format)
	if err != nil {
		return Counts{}, fmt.Errorf("store: count indexed sessions: %w", err)
	}
	return Counts{Searchable: row.Searchable, Failed: row.Failed}, nil
}

// CountsOf reads the totals of some sessions, as Counts does for all of them. The database gives its IDs in
// two texts, because a row for each session costs much more than the comparison here.
func (s *Store) CountsOf(ctx context.Context, format int64, sessionIDs []string) (Counts, error) {
	states, err := sqlcgen.New(s.readDB).ListIndexedSessionStates(ctx, format)
	if err != nil {
		return Counts{}, fmt.Errorf("store: count indexed sessions of a scope: %w", err)
	}
	wanted := idSet(sessionIDs)
	return Counts{Searchable: countIDs(states.Searchable, wanted), Failed: countIDs(states.Failed, wanted)}, nil
}

func countIDs(lines string, wanted map[string]struct{}) (count int64) {
	for id := range strings.SplitSeq(lines, "\n") {
		if _, ok := wanted[id]; ok {
			count++
		}
	}
	return count
}

func idSet(ids []string) map[string]struct{} {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return set
}

// Messages returns the indexed messages of one session in transcript order.
func (s *Store) Messages(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := sqlcgen.New(s.readDB).ListSessionMessages(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list indexed messages: %w", err)
	}
	messages := make([]Message, len(rows))
	for index, row := range rows {
		messages[index] = Message{
			EntryKey: row.EntryKey, Sequence: row.Sequence, Author: Author(row.Author),
			OccurredAt: row.OccurredAt, Content: row.Content, SenderTitle: row.SenderTitle,
		}
	}
	return messages, nil
}

// ToolTargets returns the indexed files and commands of one session.
func (s *Store) ToolTargets(ctx context.Context, sessionID string) ([]ToolTarget, error) {
	rows, err := sqlcgen.New(s.readDB).ListSessionToolTargets(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("store: list indexed tool targets: %w", err)
	}
	targets := make([]ToolTarget, len(rows))
	for index, row := range rows {
		targets[index] = ToolTarget{
			Kind: TargetKind(row.Kind), Action: row.Action, Target: row.Target, Uses: row.Uses,
			LastSequence: row.LastSequence, LastAt: row.LastAt,
		}
	}
	return targets, nil
}

// HasToolUse tells if one entry of a session used a file or a command.
func (s *Store) HasToolUse(ctx context.Context, sessionID string, sequence int64) (bool, error) {
	found, err := sqlcgen.New(s.readDB).HasEntryToolUse(ctx, sqlcgen.HasEntryToolUseParams{
		SessionID: sessionID, Sequence: sequence,
	})
	if err != nil {
		return false, fmt.Errorf("store: read tool uses of an entry: %w", err)
	}
	return found, nil
}

func sessionFromRow(row sqlcgen.IndexedSession) Session {
	return Session{
		ID: row.SessionID, Generation: row.Generation, Sequence: row.IndexedSequence, Format: row.Format,
		State: State(row.State), FailureCode: row.FailureCode, CheckedAt: row.CheckedAt,
	}
}
