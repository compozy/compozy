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
	SessionID    string    `json:"session_id"`
	Title        string    `json:"title,omitempty"`
	Agent        string    `json:"agent,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	EndedAt      time.Time `json:"ended_at"`
	MessageCount int       `json:"message_count"`
	UserMessages []string  `json:"user_messages"`
	AgentSummary []string  `json:"agent_summary"`
	Decisions    []string  `json:"decisions,omitempty"`
	Artifacts    []string  `json:"artifacts,omitempty"`
	Truncated    bool      `json:"truncated"`
}

// ConversationsDayResult is one daily session digest.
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
}

// ConversationsDay returns a bounded, redacted digest of sessions started in a time window.
func (m *Manager) ConversationsDay(
	ctx context.Context,
	params ConversationsDayParams,
) (ConversationsDayResult, error) {
	return conversationsDay(ctx, m, params)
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
	infos, err := reader.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("session: list conversations day sessions: %w", err)
	}
	selected := make([]*Info, 0, len(infos))
	for _, info := range infos {
		if conversationsDayMatches(info, params) {
			selected = append(selected, info)
		}
	}
	slices.SortFunc(selected, func(a, b *Info) int {
		if createdAt := a.CreatedAt.Compare(b.CreatedAt); createdAt != 0 {
			return createdAt
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return selected, nil
}

func conversationsDayMatches(info *Info, params ConversationsDayParams) bool {
	return info != nil && (params.ProfileID == "" || info.ProfileID == params.ProfileID) &&
		(params.WorkspaceID == "" || info.WorkspaceID == params.WorkspaceID) &&
		!info.CreatedAt.Before(params.From) && info.CreatedAt.Before(params.To)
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
		appended, err := appendConversationsDaySession(ctx, reader, params.MaxBytes, &result, info)
		if err != nil {
			return ConversationsDayResult{}, err
		}
		if !appended {
			result.Truncated = true
			break
		}
	}
	if result.Truncated && !conversationsDayFits(result, params.MaxBytes) {
		return ConversationsDayResult{}, fmt.Errorf("%w: max_bytes is too small", ErrInvalidConversationsDay)
	}
	return result, nil
}

func appendConversationsDaySession(
	ctx context.Context,
	reader conversationsDayReader,
	maxBytes int,
	result *ConversationsDayResult,
	info *Info,
) (bool, error) {
	entry, redactions, err := conversationsDaySession(ctx, reader, info)
	if err != nil {
		return false, err
	}
	candidate := *result
	candidate.Sessions = append(append([]ConversationsDaySession(nil), result.Sessions...), entry)
	candidate.Redactions += redactions
	if !conversationsDayFits(candidate, maxBytes) {
		return false, nil
	}
	*result = candidate
	return true, nil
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
	entry := ConversationsDaySession{StartedAt: info.CreatedAt.UTC()}
	var redactions int
	entry.SessionID, redactions = redactConversationsDayString(info.ID, conversationDayExcerptBytes, redactions)
	entry.Title, redactions = redactConversationsDayString(info.Name, conversationDayExcerptBytes, redactions)
	entry.Agent, redactions = redactConversationsDayString(info.AgentName, conversationDayExcerptBytes, redactions)
	if info.State == StateStopped {
		entry.EndedAt = info.UpdatedAt.UTC()
	}

	events, err := reader.Events(ctx, info.ID, store.EventQuery{Archive: store.EventArchiveAll})
	if err != nil {
		return ConversationsDaySession{}, 0, fmt.Errorf("session: read events for %q: %w", info.ID, err)
	}
	var userMessages, agentSummaries, decisions int
	for _, stored := range events {
		if stored.Type == acp.EventTypeToolCall || stored.Type == acp.EventTypeToolResult {
			continue
		}
		event, err := transcript.UnmarshalAgentEvent(stored.Content)
		if err != nil {
			continue
		}
		switch event.Type {
		case acp.EventTypeUserMessage:
			entry.MessageCount++
			userMessages++
			entry.UserMessages, redactions = appendConversationsDayExcerpt(entry.UserMessages, event.Text, redactions)
		case acp.EventTypeAgentMessage:
			entry.MessageCount++
			agentSummaries++
			entry.AgentSummary, redactions = appendConversationsDayExcerpt(entry.AgentSummary, event.Text, redactions)
		}
		if event.Decision != "" {
			decisions++
			entry.Decisions, redactions = appendConversationsDayExcerpt(entry.Decisions, event.Decision, redactions)
		}
	}
	entry.Truncated = userMessages > len(entry.UserMessages) || agentSummaries > len(entry.AgentSummary) ||
		decisions > len(entry.Decisions)
	return entry, redactions, nil
}

func appendConversationsDayExcerpt(values []string, value string, redactions int) ([]string, int) {
	if len(values) >= conversationDayExcerptCount || strings.TrimSpace(value) == "" {
		return values, redactions
	}
	value, redactions = redactConversationsDayString(value, conversationDayExcerptBytes, redactions)
	return append(values, value), redactions
}

func redactConversationsDayString(value string, maxBytes, redactions int) (string, int) {
	redacted := diagnostics.RedactAndBound(value, maxBytes)
	if redacted == value {
		return redacted, redactions
	}
	spans := strings.Count(redacted, redact.Marker) - strings.Count(value, redact.Marker)
	return redacted, redactions + max(spans, 0)
}
