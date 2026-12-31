package transcript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/searchtext"
)

// SearchMatchMode selects how a transcript search reads its text.
type SearchMatchMode string

const (
	// SearchMatchLiteral finds the text as typed in every field of a message.
	SearchMatchLiteral SearchMatchMode = "literal"
	// SearchMatchWords finds messages that have every word and phrase, in any order.
	SearchMatchWords SearchMatchMode = "words"
)

// SearchMatchModeValues lists every mode for the published schemas.
func SearchMatchModeValues() []string {
	return []string{string(SearchMatchLiteral), string(SearchMatchWords)}
}

// SearchQuery selects case-insensitive matches across retained history.
type SearchQuery struct {
	Query string
	Limit int
	// Match is literal when it is empty.
	Match SearchMatchMode
}

// Normalize applies the same bounded result limit as other transcript reads.
func (q SearchQuery) Normalize() (SearchQuery, error) {
	q.Query = strings.TrimSpace(q.Query)
	if q.Query == "" {
		return SearchQuery{}, errors.New("transcript: search query is required")
	}
	if len(q.Query) > 4096 {
		return SearchQuery{}, errors.New("transcript: search query must be at most 4096 bytes")
	}
	if q.Limit < 0 || q.Limit > maxPageLimit {
		return SearchQuery{}, fmt.Errorf("transcript: search limit must be between 0 and %d", maxPageLimit)
	}
	if q.Limit == 0 {
		q.Limit = defaultPageLimit
	}
	switch q.Match {
	case "":
		q.Match = SearchMatchLiteral
	case SearchMatchLiteral:
	case SearchMatchWords:
		if len(searchtext.Words(q.Query)) == 0 {
			return SearchQuery{}, errors.New("transcript: search query is required")
		}
	default:
		return SearchQuery{}, fmt.Errorf("transcript: search match %q must be literal or words", q.Match)
	}
	return q, nil
}

// SearchMatch identifies a matching materialized message by its stable start cursor.
type SearchMatch struct {
	// Origin gives Find the sender before the client loads the matching message.
	Origin   *OutlineOrigin `json:"origin,omitempty"`
	Sequence int64          `json:"sequence"`
	TurnID   string         `json:"turn_id"`
	Role     string         `json:"role"`
	Snippet  string         `json:"snippet"`
	// PartIndex and Field identify the first matching field in the projected message.
	// They are additive navigation hints; older readers can continue using the entry cursor.
	PartIndex *int   `json:"part_index,omitzero"`
	Field     string `json:"field,omitempty"`
	// Segments is the snippet with its matches. Only a words search has it.
	Segments []SearchSegment `json:"segments,omitempty"`
}

// SearchSegment is a part of a text. The joined segments are the complete text.
type SearchSegment struct {
	Text string `json:"text"`
	// Hit is true for a part that a word of the search matches.
	Hit bool `json:"hit,omitzero"`
}

// SearchResult reports whether additional matching messages were omitted.
type SearchResult struct {
	Matches   []SearchMatch `json:"matches"`
	Truncated bool          `json:"truncated"`
}

// OutlineOrigin identifies the sender without exposing reply routing or delivery policy.
type OutlineOrigin struct {
	Kind        string `json:"kind"`
	SessionID   string `json:"session_id,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
	TitleAtSend string `json:"title_at_send,omitempty"`
	Provenance  string `json:"provenance,omitempty"`
}

// OutlineOrigin reads only the structured attribution recorded with the message.
// Older projections can lack this metadata even for automated input.
func (m UIMessage) OutlineOrigin() *OutlineOrigin {
	var metadata struct {
		Origin *acp.PromptOriginMeta `json:"origin"`
	}
	if len(m.Metadata) == 0 || json.Unmarshal(m.Metadata, &metadata) != nil || metadata.Origin == nil {
		return nil
	}
	origin := redactPromptOrigin(metadata.Origin)
	if origin == nil || !validOutlineOrigin(*origin) {
		return nil
	}
	result := &OutlineOrigin{Kind: origin.Kind}
	switch origin.Kind {
	case acp.PromptOriginKindSession:
		result.SessionID, result.AgentName, result.TitleAtSend = origin.SessionID, origin.AgentName, origin.TitleAtSend
	case acp.PromptOriginKindExtension:
		result.Provenance = origin.Provenance
	case acp.PromptOriginKindComponent:
		result.Provenance, result.TitleAtSend = origin.Provenance, origin.TitleAtSend
	}
	return result
}

func validOutlineOrigin(origin acp.PromptOriginMeta) bool {
	if origin.IsExtension() {
		// Each stored marker stands for a nonempty identifier fragment, never raw input.
		origin.Provenance = strings.ReplaceAll(origin.Provenance, redact.Marker, "x")
	}
	return origin.Validate() == nil
}

// OutlineEntry is one operator message and its latest reply in the same turn.
type OutlineEntry struct {
	Origin       *OutlineOrigin `json:"origin,omitempty"`
	Sequence     int64          `json:"sequence"`
	TurnID       string         `json:"turn_id"`
	Preview      string         `json:"preview"`
	ReplyPreview string         `json:"reply_preview"`
	At           time.Time      `json:"at"`
}

// OutlineResult contains the lightweight operator-message trail over retained history.
type OutlineResult struct {
	Entries []OutlineEntry `json:"entries"`
}

// NavigationReader queries the existing projection without loading a UI page window.
type NavigationReader interface {
	TranscriptSearch(context.Context, SearchQuery) (SearchResult, error)
	TranscriptOutline(context.Context) (OutlineResult, error)
}

// IsOperatorOutlineMessage reports whether a projected user message is operator-authored.
func IsOperatorOutlineMessage(message UIMessage) bool {
	trimmed := bytes.TrimSpace(message.Metadata)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return true
	}
	var metadata struct {
		Origin    json.RawMessage `json:"origin"`
		Synthetic json.RawMessage `json:"synthetic"`
	}
	if err := json.Unmarshal(trimmed, &metadata); err != nil {
		return false
	}
	if hasNonNullJSONValue(metadata.Synthetic) {
		return false
	}
	if !hasNonNullJSONValue(metadata.Origin) {
		return true
	}
	var origin acp.PromptOriginMeta
	if err := json.Unmarshal(metadata.Origin, &origin); err != nil {
		return false
	}
	normalized := origin.Normalize()
	if normalized.Validate() != nil {
		return false
	}
	return normalized.IsComponent() || normalized.Kind == acp.PromptOriginKindOperator
}

func hasNonNullJSONValue(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}
