package contract

import (
	"time"

	"github.com/compozy/compozy/internal/transcript"
)

const (
	// SessionSearchQueryRequiredCode marks a search without a word, a file or a command.
	SessionSearchQueryRequiredCode = "session_search_query_required"
	// SessionSearchQueryTooLongCode marks a search text above the size limit.
	SessionSearchQueryTooLongCode = "session_search_query_too_long"
	// SessionSearchParameterInvalidCode marks a parameter that the search does not accept.
	SessionSearchParameterInvalidCode = "session_search_parameter_invalid"
	// SessionSearchMatchGoneCode marks a preview of a message that the session does not have now.
	SessionSearchMatchGoneCode = "session_search_match_gone"
)

// SessionSearchFilterStatus tells if a filter changed the answer.
type SessionSearchFilterStatus string

const (
	// SessionSearchFilterApplied is the only status that can come with results.
	SessionSearchFilterApplied SessionSearchFilterStatus = "applied"
	// SessionSearchFilterUnknownValue has a value that names nothing.
	SessionSearchFilterUnknownValue SessionSearchFilterStatus = "unknown_value"
	// SessionSearchFilterInvalidValue has a value that the daemon cannot use.
	SessionSearchFilterInvalidValue SessionSearchFilterStatus = "invalid_value"
)

// SessionSearchFilterStatusValues lists every status for the published schema.
func SessionSearchFilterStatusValues() []string {
	return []string{
		string(SessionSearchFilterApplied),
		string(SessionSearchFilterUnknownValue),
		string(SessionSearchFilterInvalidValue),
	}
}

// SessionSearchAuthor tells who wrote a message.
type SessionSearchAuthor string

const (
	SessionSearchAuthorOperator   SessionSearchAuthor = "operator"
	SessionSearchAuthorAgent      SessionSearchAuthor = "agent"
	SessionSearchAuthorSession    SessionSearchAuthor = "session"
	SessionSearchAuthorAutomation SessionSearchAuthor = "automation"
)

// SessionSearchAuthorValues lists every author for the published schema.
func SessionSearchAuthorValues() []string {
	return []string{
		string(SessionSearchAuthorOperator),
		string(SessionSearchAuthorAgent),
		string(SessionSearchAuthorSession),
		string(SessionSearchAuthorAutomation),
	}
}

// SessionSearchTargetKind tells what a tool used.
type SessionSearchTargetKind string

const (
	SessionSearchTargetFile    SessionSearchTargetKind = "file"
	SessionSearchTargetCommand SessionSearchTargetKind = "command"
)

// SessionSearchTargetKindValues lists every kind for the published schema.
func SessionSearchTargetKindValues() []string {
	return []string{string(SessionSearchTargetFile), string(SessionSearchTargetCommand)}
}

// SessionSearchTargetAction tells what a tool did with a target.
type SessionSearchTargetAction string

const (
	SessionSearchTargetRead    SessionSearchTargetAction = "read"
	SessionSearchTargetEdit    SessionSearchTargetAction = "edit"
	SessionSearchTargetWrite   SessionSearchTargetAction = "write"
	SessionSearchTargetDelete  SessionSearchTargetAction = "delete"
	SessionSearchTargetMove    SessionSearchTargetAction = "move"
	SessionSearchTargetExecute SessionSearchTargetAction = "execute"
)

// SessionSearchTargetActionValues lists every action for the published schema.
func SessionSearchTargetActionValues() []string {
	return []string{
		string(SessionSearchTargetRead),
		string(SessionSearchTargetEdit),
		string(SessionSearchTargetWrite),
		string(SessionSearchTargetDelete),
		string(SessionSearchTargetMove),
		string(SessionSearchTargetExecute),
	}
}

// SessionSearchSegment is a part of a text. The joined segments are the complete text.
type SessionSearchSegment = transcript.SearchSegment

// SessionSearchTerm is one word or phrase that the daemon found in the search text.
type SessionSearchTerm struct {
	Text string `json:"text"`
}

// SessionSearchFilter is one key:value pair that the daemon found in the search text.
type SessionSearchFilter struct {
	Key    string                    `json:"key"`
	Value  string                    `json:"value"`
	Status SessionSearchFilterStatus `json:"status"`
}

// SessionSearchQuery shows how the daemon read the search text.
type SessionSearchQuery struct {
	Terms   []SessionSearchTerm   `json:"terms"`
	Filters []SessionSearchFilter `json:"filters"`
}

// SessionSearchChild names the session under a result that matches by its title.
type SessionSearchChild struct {
	SessionID     string                 `json:"session_id"`
	AgentName     string                 `json:"agent_name"`
	TitleSegments []SessionSearchSegment `json:"title_segments"`
}

// SessionSearchSessionResult is one top-level session that matches by a title.
type SessionSearchSessionResult struct {
	Session       SessionPayload         `json:"session"`
	TitleSegments []SessionSearchSegment `json:"title_segments"`
	// Child is present when only a session under this one matches.
	Child *SessionSearchChild `json:"child,omitempty"`
	// Match is the best message of this session, or of a session under it when this one has none. It is
	// present when MatchCount is more than zero.
	Match *SessionSearchMatch `json:"match,omitempty"`
	// MatchCount is the number of messages that match in this session and in the sessions under it.
	MatchCount int     `json:"match_count"`
	Score      float64 `json:"score"`
}

// SessionSearchMatch is the message that stands for a result.
type SessionSearchMatch struct {
	// SessionID has the message, and can be a session under the result.
	SessionID string `json:"session_id"`
	// SessionTitle and AgentName are present when SessionID is not the session of the result.
	SessionTitle string              `json:"session_title,omitempty"`
	AgentName    string              `json:"agent_name,omitempty"`
	Sequence     int64               `json:"sequence"`
	Author       SessionSearchAuthor `json:"author"`
	// SenderTitle names the session that sent the message, when it is known.
	SenderTitle string                 `json:"sender_title,omitempty"`
	At          time.Time              `json:"at"`
	Snippet     string                 `json:"snippet"`
	Segments    []SessionSearchSegment `json:"segments"`
}

// SessionSearchMessageResult is one top-level session that matches by its messages.
type SessionSearchMessageResult struct {
	Session    SessionPayload     `json:"session"`
	Match      SessionSearchMatch `json:"match"`
	MatchCount int                `json:"match_count"`
	Score      float64            `json:"score"`
}

// SessionSearchTargetMatch is the best file or command of a result.
type SessionSearchTargetMatch struct {
	SessionID    string                    `json:"session_id"`
	SessionTitle string                    `json:"session_title,omitempty"`
	AgentName    string                    `json:"agent_name,omitempty"`
	Kind         SessionSearchTargetKind   `json:"kind"`
	Action       SessionSearchTargetAction `json:"action"`
	Target       string                    `json:"target"`
	Uses         int                       `json:"uses"`
	Sequence     int64                     `json:"sequence"`
	At           time.Time                 `json:"at"`
}

// SessionSearchTargetResult is one top-level session that used a file or a command.
type SessionSearchTargetResult struct {
	Session    SessionPayload           `json:"session"`
	Match      SessionSearchTargetMatch `json:"match"`
	MatchCount int                      `json:"match_count"`
	Score      float64                  `json:"score"`
}

// SessionSearchTruncated tells which groups have more results than the answer shows.
type SessionSearchTruncated struct {
	Sessions bool `json:"sessions"`
	Messages bool `json:"messages"`
	Targets  bool `json:"targets"`
}

// SessionSearchIndexSummary tells how complete the text results are.
type SessionSearchIndexSummary struct {
	State           SessionSearchIndexState `json:"state"`
	IndexedSessions int64                   `json:"indexed_sessions"`
	TotalSessions   int64                   `json:"total_sessions"`
}

// SessionSearchResponse is the answer of a search across sessions. A session is in one group only.
type SessionSearchResponse struct {
	Query     SessionSearchQuery           `json:"query"`
	Sessions  []SessionSearchSessionResult `json:"sessions"`
	Messages  []SessionSearchMessageResult `json:"messages"`
	Targets   []SessionSearchTargetResult  `json:"targets"`
	Truncated SessionSearchTruncated       `json:"truncated"`
	Index     SessionSearchIndexSummary    `json:"index"`
}

// SessionSearchPreviewMessage is one message of a preview. Its joined segments are source Markdown.
type SessionSearchPreviewMessage struct {
	Sequence    int64                  `json:"sequence"`
	Author      SessionSearchAuthor    `json:"author"`
	SenderTitle string                 `json:"sender_title,omitempty"`
	At          time.Time              `json:"at"`
	Selected    bool                   `json:"selected,omitzero"`
	Segments    []SessionSearchSegment `json:"segments"`
}

// SessionSearchPreviewResponse is a part of one conversation, with a window of its matches.
type SessionSearchPreviewResponse struct {
	SessionID string                        `json:"session_id"`
	Messages  []SessionSearchPreviewMessage `json:"messages"`
	// Matches has at most 50 matches around the selected message, in the order of the conversation.
	Matches []SessionSearchPreviewMessage `json:"matches"`
	// MatchOffset is the number of matches before the first one of Matches.
	MatchOffset int `json:"match_offset"`
	// MatchCount is the number of matches in the complete conversation.
	MatchCount int `json:"match_count"`
}

// SessionSearchToolSession is one compact row of the agent tool.
type SessionSearchToolSession struct {
	SessionID   string `json:"session_id"`
	Title       string `json:"title"`
	AgentName   string `json:"agent_name"`
	WorkspaceID string `json:"workspace_id"`
	Archived    bool   `json:"archived"`
	MatchCount  int    `json:"match_count"`
}

// SessionSearchToolMatch is the match of a compact row, without segments.
type SessionSearchToolMatch struct {
	SessionID    string              `json:"session_id"`
	SessionTitle string              `json:"session_title,omitempty"`
	AgentName    string              `json:"agent_name,omitempty"`
	Sequence     int64               `json:"sequence"`
	Author       SessionSearchAuthor `json:"author"`
	SenderTitle  string              `json:"sender_title,omitempty"`
	At           time.Time           `json:"at"`
	Snippet      string              `json:"snippet"`
}

// SessionSearchToolTitle is one compact row of a title match. Match is present when MatchCount is more
// than zero.
type SessionSearchToolTitle struct {
	SessionSearchToolSession
	Match *SessionSearchToolMatch `json:"match,omitempty"`
}

// SessionSearchToolMessage is one compact row with its best message.
type SessionSearchToolMessage struct {
	SessionSearchToolSession
	Match SessionSearchToolMatch `json:"match"`
}

// SessionSearchToolTarget is one compact row with its best file or command.
type SessionSearchToolTarget struct {
	SessionSearchToolSession
	Match SessionSearchTargetMatch `json:"match"`
}

// SessionSearchToolResponse is the answer of the agent tool.
type SessionSearchToolResponse struct {
	Query     SessionSearchQuery         `json:"query"`
	Sessions  []SessionSearchToolTitle   `json:"sessions"`
	Messages  []SessionSearchToolMessage `json:"messages"`
	Targets   []SessionSearchToolTarget  `json:"targets"`
	Truncated SessionSearchTruncated     `json:"truncated"`
	Index     SessionSearchIndexSummary  `json:"index"`
}
