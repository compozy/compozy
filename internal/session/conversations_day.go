package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// ErrInvalidConversationsDay reports an invalid daily digest request.
var ErrInvalidConversationsDay = errors.New("session: invalid conversations day request")

const (
	conversationsDayDefaultLimit    = 50
	conversationsDayMaxLimit        = 200
	conversationsDayDefaultMaxBytes = 64 * 1024
	conversationsDayMaxBytes        = 256 * 1024
	conversationDayExcerptBytes     = 1024
	conversationDayExcerptCount     = 3
	conversationDayEventLimit       = 200
	// conversationsDayOrphanedState is the reconciled state of a session whose
	// file is gone. Such a row has no readable transcript.
	conversationsDayOrphanedState = "orphaned"
)

// ConversationsDayParams scopes and bounds one daily session digest.
type ConversationsDayParams struct {
	ProfileID   string    `json:"profile_id,omitempty"`
	WorkspaceID string    `json:"workspace_id,omitempty"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	Limit       int       `json:"limit,omitempty"`
	MaxBytes    int       `json:"max_bytes,omitempty"`
}

// ConversationsDaySession is a redacted, bounded session digest entry.
type ConversationsDaySession struct {
	SessionID    string     `json:"session_id"`
	Title        string     `json:"title,omitempty"`
	Agent        string     `json:"agent,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	MessageCount int        `json:"message_count"`
	UserMessages []string   `json:"user_messages"`
	AgentSummary []string   `json:"agent_summary"`
	Decisions    []string   `json:"decisions"`
	Artifacts    []string   `json:"artifacts,omitempty"`
	Truncated    bool       `json:"truncated"`
}

// ConversationsDayResult is one daily session digest. Redactions counts markers emitted in the digest.
type ConversationsDayResult struct {
	From       time.Time                 `json:"from"`
	To         time.Time                 `json:"to"`
	Sessions   []ConversationsDaySession `json:"sessions"`
	Total      int                       `json:"total"`
	Truncated  bool                      `json:"truncated"`
	Redactions int                       `json:"redactions"`
}

type conversationsDayReader interface {
	ListAll(context.Context) ([]*Info, error)
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
	// ListCatalogRows reads the persisted session rows of the requested scope
	// and window. The digest uses it to select before it hydrates: a full
	// ListAll reads the whole session catalog and every session directory, so
	// a small digest over an old day would pay for the whole installation.
	ListCatalogRows(context.Context, store.SessionListQuery) ([]store.SessionInfo, error)
}

// ConversationsDay returns a bounded, redacted digest of sessions started in a time window.
func (m *Manager) ConversationsDay(
	ctx context.Context,
	params ConversationsDayParams,
) (ConversationsDayResult, error) {
	return conversationsDay(ctx, m, params)
}

// ListCatalogRows reads the persisted session rows of one scoped query. The
// digest selects through it so the store filters the scope and the window
// before any session detail is loaded.
func (m *Manager) ListCatalogRows(
	ctx context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	if m == nil || m.sessionCatalog == nil {
		return nil, errors.New("session: session catalog is required")
	}
	rows, err := m.sessionCatalog.ListSessions(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("session: list session catalog rows: %w", err)
	}
	return rows, nil
}

func conversationsDay(
	ctx context.Context,
	reader conversationsDayReader,
	params ConversationsDayParams,
) (ConversationsDayResult, error) {
	if ctx == nil {
		return ConversationsDayResult{}, fmt.Errorf("%w: context is required", ErrInvalidConversationsDay)
	}
	if reader == nil {
		return ConversationsDayResult{}, errors.New("session: conversations day reader is required")
	}
	if params.From.IsZero() || params.To.IsZero() || !params.From.Before(params.To) {
		return ConversationsDayResult{}, fmt.Errorf(
			"%w: from must be before to",
			ErrInvalidConversationsDay,
		)
	}

	params.From = params.From.UTC()
	params.To = params.To.UTC()
	params.ProfileID = strings.TrimSpace(params.ProfileID)
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	params.Limit = normalizedConversationsDayLimit(params.Limit)
	params.MaxBytes = normalizedConversationsDayMaxBytes(params.MaxBytes)

	selected, err := conversationsDaySelected(ctx, reader, params)
	if err != nil {
		return ConversationsDayResult{}, err
	}
	return buildConversationsDay(ctx, reader, params, selected)
}

func conversationsDaySelected(
	ctx context.Context,
	reader conversationsDayReader,
	params ConversationsDayParams,
) ([]*Info, error) {
	rows, err := reader.ListCatalogRows(ctx, conversationsDayQuery(params))
	if err != nil {
		return nil, fmt.Errorf("session: list conversations day sessions: %w", err)
	}
	selected := make([]*Info, 0, len(rows))
	for index := range rows {
		row := &rows[index]
		if !conversationsDayRowMatches(row, params) {
			continue
		}
		selected = append(selected, sessionInfoFromCatalog(row))
	}
	slices.SortFunc(selected, func(a, b *Info) int {
		if createdAt := a.CreatedAt.Compare(b.CreatedAt); createdAt != 0 {
			return createdAt
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return selected, nil
}

// conversationsDayQuery scopes the catalog read to the profile, workspace and
// window the digest asked for, so the selection happens in the store instead
// of after a full catalog hydration.
func conversationsDayQuery(params ConversationsDayParams) store.SessionListQuery {
	query := store.SessionListQuery{
		ReadScope:   store.ReadScope{AllProfiles: true},
		Archive:     store.SessionArchiveInclude,
		CreatedFrom: params.From,
		CreatedTo:   params.To,
	}
	if profileID := strings.TrimSpace(params.ProfileID); profileID != "" {
		query.ReadScope = store.ReadScope{ProfileID: profileID}
	}
	if workspaceID := strings.TrimSpace(params.WorkspaceID); workspaceID != "" {
		query.WorkspaceID = workspaceID
	}
	return query
}

// conversationsDayRowMatches keeps the digest's own scope rules, so a row the
// store returns outside them never reaches the digest.
//
// A row whose session file is gone is reconciled as orphaned. It has no
// readable transcript, and counting it would fail the whole digest when its
// events are read, so it is excluded before the selection is counted.
func conversationsDayRowMatches(row *store.SessionInfo, params ConversationsDayParams) bool {
	if row == nil {
		return false
	}
	if conversationsDayRowOrphaned(row) {
		return false
	}
	if profileID := strings.TrimSpace(params.ProfileID); profileID != "" &&
		strings.TrimSpace(row.ProfileID) != profileID {
		return false
	}
	if workspaceID := strings.TrimSpace(params.WorkspaceID); workspaceID != "" &&
		strings.TrimSpace(row.WorkspaceID) != workspaceID {
		return false
	}
	return !row.CreatedAt.Before(params.From) && row.CreatedAt.Before(params.To)
}

// conversationsDayRowOrphaned reports whether the row's session file is gone.
// Reconciliation keeps such a row with the orphaned state.
func conversationsDayRowOrphaned(row *store.SessionInfo) bool {
	return strings.EqualFold(strings.TrimSpace(row.State), conversationsDayOrphanedState)
}

func buildConversationsDay(
	ctx context.Context,
	reader conversationsDayReader,
	params ConversationsDayParams,
	selected []*Info,
) (ConversationsDayResult, error) {
	result := ConversationsDayResult{
		From:     params.From,
		To:       params.To,
		Sessions: make([]ConversationsDaySession, 0, min(len(selected), params.Limit)),
		Total:    len(selected),
	}
	for _, info := range selected {
		if len(result.Sessions) >= params.Limit {
			result.Truncated = true
			break
		}
		appended, skipped, err := appendConversationsDaySession(ctx, reader, params.MaxBytes, &result, info)
		if err != nil {
			return ConversationsDayResult{}, err
		}
		if skipped {
			// A session with no readable transcript is not a session of the
			// window: leaving it in the count would make the total differ from
			// the returned list for a reason the caller cannot see.
			result.Total--
			continue
		}
		if !appended {
			result.Truncated = true
			break
		}
	}
	if !conversationsDayFits(result, params.MaxBytes) {
		return ConversationsDayResult{}, fmt.Errorf("%w: max_bytes is too small", ErrInvalidConversationsDay)
	}
	return result, nil
}

// appendConversationsDaySession adds one session to the digest. It reports
// whether the entry was appended and whether the session was skipped because
// its transcript is gone.
func appendConversationsDaySession(
	ctx context.Context,
	reader conversationsDayReader,
	maxBytes int,
	result *ConversationsDayResult,
	info *Info,
) (bool, bool, error) {
	entry, redactions, err := conversationsDaySession(ctx, reader, info)
	if err != nil {
		// A session that disappeared between the selection and its events has
		// no readable transcript. It is skipped, so one vanished session does
		// not fail the whole digest.
		if errors.Is(err, ErrSessionNotFound) {
			return false, true, nil
		}
		return false, false, err
	}
	candidate := *result
	candidate.Sessions = append(append([]ConversationsDaySession(nil), result.Sessions...), entry)
	candidate.Redactions += redactions
	if !conversationsDayFits(candidate, maxBytes) {
		return false, false, nil
	}
	*result = candidate
	return true, false, nil
}

func normalizedConversationsDayLimit(value int) int {
	if value <= 0 {
		return conversationsDayDefaultLimit
	}
	return min(value, conversationsDayMaxLimit)
}

func normalizedConversationsDayMaxBytes(value int) int {
	if value <= 0 {
		return conversationsDayDefaultMaxBytes
	}
	return min(value, conversationsDayMaxBytes)
}

func conversationsDayFits(result ConversationsDayResult, maxBytes int) bool {
	encoded, err := json.Marshal(result)
	return err == nil && len(encoded) <= maxBytes
}

func conversationsDaySession(
	ctx context.Context,
	reader conversationsDayReader,
	info *Info,
) (ConversationsDaySession, int, error) {
	entry, redactions := newConversationsDayEntry(info)
	events, eventTruncated, err := conversationsDayEvents(ctx, reader, info.ID)
	if err != nil {
		return ConversationsDaySession{}, 0, fmt.Errorf("session: read events for %q: %w", info.ID, err)
	}
	entry.Truncated = eventTruncated
	var userMessages, agentSummaries, decisions int
	var agentReply strings.Builder
	flushAgentReply := func() {
		if strings.TrimSpace(agentReply.String()) == "" {
			agentReply.Reset()
			return
		}
		entry.MessageCount++
		agentSummaries++
		var shortened bool
		entry.AgentSummary, redactions, shortened = appendConversationsDayExcerpt(
			entry.AgentSummary,
			agentReply.String(),
			redactions,
		)
		entry.Truncated = entry.Truncated || shortened
		agentReply.Reset()
	}
	for _, stored := range events {
		event, err := transcript.UnmarshalAgentEvent(stored.Content)
		if err != nil {
			continue
		}
		switch event.Type {
		case acp.EventTypeUserMessage:
			flushAgentReply()
			entry.MessageCount++
			userMessages++
			var shortened bool
			entry.UserMessages, redactions, shortened = appendConversationsDayExcerpt(
				entry.UserMessages,
				event.Text,
				redactions,
			)
			entry.Truncated = entry.Truncated || shortened
		case acp.EventTypeAgentMessage:
			agentReply.WriteString(event.Text)
		default:
			flushAgentReply()
		}
		if event.Decision != "" {
			decisions++
			var shortened bool
			entry.Decisions, redactions, shortened = appendConversationsDayExcerpt(
				entry.Decisions,
				event.Decision,
				redactions,
			)
			entry.Truncated = entry.Truncated || shortened
		}
	}
	flushAgentReply()
	entry.Truncated = entry.Truncated || userMessages > len(entry.UserMessages) ||
		agentSummaries > len(entry.AgentSummary) || decisions > len(entry.Decisions)
	return entry, redactions, nil
}

func newConversationsDayEntry(info *Info) (ConversationsDaySession, int) {
	entry := ConversationsDaySession{
		StartedAt:    info.CreatedAt.UTC(),
		UserMessages: make([]string, 0),
		AgentSummary: make([]string, 0),
		Decisions:    make([]string, 0),
	}
	entry.SessionID, _, _ = redactConversationsDayString(info.ID)
	entry.Title, _, _ = redactConversationsDayString(info.Name)
	entry.Agent, _, _ = redactConversationsDayString(info.AgentName)
	if info.State == StateStopped {
		endedAt := info.UpdatedAt.UTC()
		entry.EndedAt = &endedAt
	}
	return entry, strings.Count(entry.Title, redact.Marker) + strings.Count(entry.Agent, redact.Marker)
}

func conversationsDayEvents(
	ctx context.Context,
	reader conversationsDayReader,
	sessionID string,
) ([]store.SessionEvent, bool, error) {
	events, err := reader.Events(ctx, sessionID, store.EventQuery{
		Types: []string{
			acp.EventTypeUserMessage,
			acp.EventTypeAgentMessage,
			acp.EventTypePermission,
			// Tool events are not emitted in the digest, but they end the current
			// assistant segment, so the reply grouping needs them as boundaries.
			acp.EventTypeToolCall,
			acp.EventTypeToolResult,
		},
		Forward: true,
		Limit:   conversationDayEventLimit + 1,
		Archive: store.EventArchiveAll,
	})
	if err != nil || len(events) <= conversationDayEventLimit {
		return events, false, err
	}
	return events[:conversationDayEventLimit], true, nil
}

func appendConversationsDayExcerpt(values []string, value string, redactions int) ([]string, int, bool) {
	if len(values) >= conversationDayExcerptCount || strings.TrimSpace(value) == "" {
		return values, redactions, false
	}
	value, count, shortened := redactConversationsDayString(value)
	return append(values, value), redactions + count, shortened
}

func redactConversationsDayString(value string) (string, int, bool) {
	redacted := strings.TrimSpace(diagnostics.Redact(value))
	bounded := diagnostics.RedactAndBound(value, conversationDayExcerptBytes)
	return bounded, strings.Count(bounded, redact.Marker), len(redacted) > len(bounded)
}
