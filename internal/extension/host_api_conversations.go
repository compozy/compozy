package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
)

type hostAPIConversationsDayManager interface {
	ConversationsDay(context.Context, session.ConversationsDayParams) (session.ConversationsDayResult, error)
}

func (h *HostAPIHandler) handleConversationsDay(ctx context.Context, raw json.RawMessage) (any, error) {
	var params apicontract.ConversationsDayParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	params.ProfileID = hostAPIProfileID(ctx)
	params.WorkspaceID = strings.TrimSpace(params.WorkspaceID)
	manager, ok := h.sessions.(hostAPIConversationsDayManager)
	if !ok {
		return nil, errors.New("extension: conversations day reader is not configured")
	}
	result, err := manager.ConversationsDay(ctx, session.ConversationsDayParams{
		ProfileID: params.ProfileID, WorkspaceID: params.WorkspaceID, From: params.From, To: params.To,
		Limit: params.Limit, MaxBytes: params.MaxBytes,
	})
	if errors.Is(err, session.ErrInvalidConversationsDay) {
		return nil, invalidParamsRPCError(err)
	}
	if err != nil {
		return nil, err
	}
	return apicontract.ConversationsDayResult{
		From:       result.From,
		To:         result.To,
		Total:      result.Total,
		Truncated:  result.Truncated,
		Redactions: result.Redactions,
		Sessions:   conversationsDaySessions(result.Sessions),
	}, nil
}

func conversationsDaySessions(entries []session.ConversationsDaySession) []apicontract.ConversationDaySession {
	result := make([]apicontract.ConversationDaySession, 0, len(entries))
	for _, entry := range entries {
		result = append(result, apicontract.ConversationDaySession{
			SessionID:    entry.SessionID,
			Title:        entry.Title,
			Agent:        entry.Agent,
			StartedAt:    entry.StartedAt,
			EndedAt:      entry.EndedAt,
			MessageCount: entry.MessageCount,
			UserMessages: entry.UserMessages,
			AgentSummary: entry.AgentSummary,
			Decisions:    entry.Decisions,
			Artifacts:    entry.Artifacts,
			Truncated:    entry.Truncated,
		})
	}
	return result
}
