package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// The documented wire limits give every extension a predictable response budget.
const (
	sessionReadMessageLimit = 12
	sessionReadTextBytes    = 1024
	sessionReadTitleBytes   = 256
)

type hostAPITranscriptReader interface {
	TranscriptPage(context.Context, string, transcript.PageQuery) (transcript.Page, error)
}

var _ hostAPITranscriptReader = (*session.Manager)(nil)

func (h *HostAPIHandler) handleSessionsRead(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.SessionReadParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	profileID := strings.TrimSpace(info.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	if profileID != hostAPIProfileID(ctx) {
		return nil, notFoundRPCError("session", info.ID, session.ErrSessionNotFound)
	}
	reader, ok := h.sessions.(hostAPITranscriptReader)
	if !ok {
		return nil, errors.New("extension: transcript reader is not configured")
	}
	page, err := reader.TranscriptPage(ctx, info.ID, transcript.PageQuery{
		Limit: sessionReadMessageLimit, ConversationTail: true,
	})
	if errors.Is(err, session.ErrSessionNotFound) {
		return nil, notFoundRPCError("session", info.ID, err)
	}
	if err != nil {
		return nil, err
	}
	return sessionReadProjection(info, page), nil
}

func sessionReadProjection(info *session.Info, page transcript.Page) extensioncontract.SessionReadResult {
	result := extensioncontract.SessionReadResult{
		SessionID:    info.ID,
		Title:        diagnostics.RedactAndBound(info.Name, sessionReadTitleBytes),
		StartedAt:    info.CreatedAt.UTC(),
		UpdatedAt:    info.UpdatedAt.UTC(),
		MessageCount: page.MessageCount,
		Messages:     make([]extensioncontract.SessionReadMessage, 0, len(page.Entries)),
		HasOlder:     page.HasOlder,
	}
	for _, entry := range page.Entries {
		message := entry.Message
		message.Parts = slices.DeleteFunc(slices.Clone(message.Parts), func(part transcript.UIMessagePart) bool {
			return part.ParentToolCallID != ""
		})
		text := diagnostics.RedactAndBound(transcript.UIMessageText(message), sessionReadTextBytes)
		if text != "" {
			result.Messages = append(result.Messages, extensioncontract.SessionReadMessage{
				Role: message.Role,
				Text: text,
			})
		}
	}
	return result
}
