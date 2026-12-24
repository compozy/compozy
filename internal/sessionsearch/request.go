package sessionsearch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/searchtext"
	"github.com/compozy/compozy/internal/store/searchdb"
)

const (
	// MaxQueryBytes is the longest text of one search.
	MaxQueryBytes = 512
	// MaxLimit is the largest number of rows in each group.
	MaxLimit = 50
	// DefaultLimit is the number of rows in each group when the caller gives none.
	DefaultLimit = 20
)

var (
	// ErrQueryRequired reports a search without a word, a file or a command.
	ErrQueryRequired = errors.New("add a word to search, or use file: or cmd: with a value")
	// ErrQueryTooLong reports a text of more than MaxQueryBytes.
	ErrQueryTooLong = errors.New("use a search of 512 bytes or less")
	// ErrQueryInvalid reports text that no message can have.
	ErrQueryInvalid = errors.New("q must be UTF-8 text without NUL characters")
	// ErrLimitInvalid reports a limit outside its range.
	ErrLimitInvalid = errors.New("limit must be between 1 and 50")
	// ErrAuthorInvalid reports an author that is not me or agent.
	ErrAuthorInvalid = errors.New("from must be me or agent")
	// ErrMatchGone reports a message that the session does not have now.
	ErrMatchGone = errors.New("this message is no longer in the session")
)

// SessionRef is one session that the caller can read.
type SessionRef struct {
	ID         string
	Title      string
	AgentName  string
	ActivityAt time.Time
	// TitleMatch is true when the catalog finds every word in the title, the agent or the linked work.
	TitleMatch bool
	// RootID is the top-level session, and equals ID for a top-level session.
	RootID         string
	RootTitle      string
	RootActivityAt time.Time
	// Ancestors has every session above this one in the thread, also one that the caller cannot read.
	Ancestors []string
	// WorkspaceID is empty for work outside a project.
	WorkspaceID string
	Archived    bool
	Later       bool
}

// Population is everything that one caller can read, before any limit.
type Population struct {
	Sessions []SessionRef
	// Projects has the project names of the scope by workspace ID, and Agents has its agent names. A
	// name outside the scope is absent, so a filter cannot show that it exists.
	Projects map[string]string
	Agents   []string
}

// Scope gives the sessions that one caller can read.
type Scope interface {
	// SearchableSessions returns the complete population of the scope. words marks the title matches
	// and never makes the list shorter.
	SearchableSessions(ctx context.Context, words string) (Population, error)
}

// Request is one search.
type Request struct {
	Text  string
	Limit int
	Scope Scope
	// ExcludeSessionID leaves out that session and the sessions under it.
	ExcludeSessionID string
}

// FilterStatus tells if a filter changed the answer.
type FilterStatus string

const (
	FilterApplied FilterStatus = "applied"
	// FilterUnknownValue has a value that names nothing.
	FilterUnknownValue FilterStatus = "unknown_value"
	// FilterInvalidValue has a value that this daemon cannot use.
	FilterInvalidValue FilterStatus = "invalid_value"
)

// The filter keys of the query language.
const (
	filterFrom    = "from"
	filterProject = "project"
	filterAgent   = "agent"
	filterBefore  = "before"
	filterAfter   = "after"
	filterIs      = "is"
	filterFile    = "file"
	filterCommand = "cmd"
)

// Filter is one key:value pair of the text. Any status other than applied gives empty groups.
type Filter struct {
	searchtext.Filter
	Status FilterStatus
}

// SessionHit is one session that matches by its title.
type SessionHit struct {
	SessionID     string
	Title         string
	TitleSegments []searchtext.Segment
	// Child is the session under SessionID that matches, when SessionID does not match itself.
	Child *TitleChild
	// Match is the best message of SessionID, or of a child when SessionID has none. It is present when
	// MatchCount is more than zero.
	Match      *Match
	MatchCount int
	Score      float64
}

// TitleChild names a child session that matches by its title.
type TitleChild struct {
	SessionID     string
	AgentName     string
	TitleSegments []searchtext.Segment
}

// MessageHit is one session that matches by its text.
type MessageHit struct {
	SessionID  string
	Title      string
	Match      Match
	MatchCount int
	Score      float64
}

// Match is one message that stands for the thread of a row.
type Match struct {
	// SessionID has the message. It can be a child of the session in the row.
	SessionID string
	// SessionTitle and AgentName are empty unless SessionID is a child.
	SessionTitle string
	AgentName    string
	Sequence     int64
	Author       searchdb.Author
	// SenderTitle names the session that sent the message, when it is known.
	SenderTitle string
	At          time.Time
	Snippet     string
	Segments    []searchtext.Segment
}

// TargetHit is one session that used a file or ran a command.
type TargetHit struct {
	SessionID string
	Title     string
	Match     TargetMatch
	// MatchCount is the number of files and commands that match in the thread.
	MatchCount int
	Score      float64
}

// TargetMatch is the best file or command of a session. A changed file is better than a read file.
type TargetMatch struct {
	// SessionID used the target. It can be a child of the session in the row.
	SessionID string
	// SessionTitle and AgentName are empty unless SessionID is a child.
	SessionTitle string
	AgentName    string
	Kind         searchdb.TargetKind
	Action       string
	Target       string
	Uses         int64
	// Sequence and At belong to the last use.
	Sequence int64
	At       time.Time
}

// Result is the answer of one search.
type Result struct {
	Terms             []searchtext.Term
	Filters           []Filter
	Sessions          []SessionHit
	Messages          []MessageHit
	Targets           []TargetHit
	SessionsTruncated bool
	MessagesTruncated bool
	TargetsTruncated  bool
	// Index counts only the sessions of the scope.
	Index Status

	// revision and refs let DropRemoved find the sessions that lost text after the search started.
	revision uint64
	refs     []SessionRef
}

// parseText checks the size before the content, so that a long text costs nothing.
func parseText(text string) (searchtext.Query, error) {
	if len(text) > MaxQueryBytes {
		return searchtext.Query{}, ErrQueryTooLong
	}
	if strings.ContainsRune(text, 0) {
		return searchtext.Query{}, ErrQueryInvalid
	}
	query, err := searchtext.Parse(text)
	if err != nil {
		return searchtext.Query{}, fmt.Errorf("%w: %w", ErrQueryInvalid, err)
	}
	return query, nil
}

// validate returns the parsed query of a request that can have an answer.
func (r *Request) validate() (searchtext.Query, error) {
	query, err := parseText(r.Text)
	if err != nil {
		return searchtext.Query{}, err
	}
	if len(query.Terms) == 0 && !hasTargetFilter(query.Filters) {
		return searchtext.Query{}, ErrQueryRequired
	}
	if r.Limit < 1 || r.Limit > MaxLimit {
		return searchtext.Query{}, ErrLimitInvalid
	}
	if r.Scope == nil {
		return searchtext.Query{}, errors.New("sessionsearch: search scope is required")
	}
	return query, nil
}

func hasTargetFilter(filters []searchtext.Filter) bool {
	for _, filter := range filters {
		if filter.Key == filterFile || filter.Key == filterCommand {
			return true
		}
	}
	return false
}

// catalogWords writes the terms as a query without filters.
func catalogWords(terms []searchtext.Term) string {
	words := make([]string, len(terms))
	for index, term := range terms {
		words[index] = term.Text
		if term.Phrase {
			words[index] = `"` + term.Text + `"`
		}
	}
	return strings.Join(words, " ")
}
