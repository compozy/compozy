package core

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
)

const mcpAuthGrantRejectedKind = "mcp-auth-grant-rejected"

type mcpAuthGrantNoticeReader interface {
	ListMCPAuthGrantNotices(context.Context) ([]mcpauth.GrantRejection, error)
}

func (h *BaseHandlers) mcpAuthGrantNotificationItems(
	ctx context.Context, labels map[string]string,
) ([]contract.AttentionNotificationPayload, error) {
	reader, ok := h.Observer.(mcpAuthGrantNoticeReader)
	if !ok {
		return nil, nil
	}
	notices, err := reader.ListMCPAuthGrantNotices(ctx)
	if err != nil {
		return nil, fmt.Errorf("api: read MCP OAuth grant notices: %w", err)
	}
	items := make([]contract.AttentionNotificationPayload, 0, len(notices))
	for _, notice := range notices {
		if _, registered := labels[notice.WorkspaceID]; notice.WorkspaceID != "" && !registered {
			continue
		}
		payload, title, body := mcpAuthGrantNoticePayload(notice)
		items = append(items, contract.AttentionNotificationPayload{
			ID: notice.ID, Kind: mcpAuthGrantRejectedKind, SourceID: notice.ID, WorkspaceID: notice.WorkspaceID,
			Title: title, Detail: body, OccurredAt: notice.Failure.OccurredAt, MCPAuth: &payload,
		})
	}
	return items, nil
}

func mcpAuthGrantNoticePayload(notice mcpauth.GrantRejection) (contract.MCPAuthNoticePayload, string, string) {
	target, failure := notice.Target, notice.Failure
	payload := contract.MCPAuthNoticePayload{
		Target: contract.MCPAuthNoticeTarget{
			Owner:      target.Owner,
			ServerName: target.ServerName,
			Scope:      string(target.Scope),
			ScopeID:    target.WorkspaceID,
		},
		HTTPStatus: failure.HTTPStatus, OAuthError: failure.OAuthError,
	}
	return payload, fmt.Sprintf("%s sign-in ended", target.ServerName),
		fmt.Sprintf("The provider ended this sign-in for %s (%s). Sign in again.", target.Owner, failure.Reason())
}
