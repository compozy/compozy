package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) bindMessageReceipts(signal func(string, store.SessionMessageReceipt)) {
	if source, ok := m.sessionCatalog.(interface {
		SetSessionMessageCommitSignal(func(string, store.SessionMessageReceipt))
	}); ok {
		source.SetSessionMessageCommitSignal(signal)
	}
}

func (m *Manager) publishMessageReceipt(profile string, r store.SessionMessageReceipt) {
	// The broadcaster keeps the unprojected receipt for replay. No subscriber needs the private key.
	r.SenderKey = ""
	m.publishSessionCatalogEvent(
		CatalogEvent{
			Name:        CatalogEventNameMessage,
			ProfileID:   profile,
			WorkspaceID: r.ReceiverWorkspaceID,
			SessionID:   r.ReceiverSessionID,
			Message:     &r,
		},
	)
}

func (m *Manager) ListSessionMessageReceipts(
	ctx context.Context,
	q store.SessionMessageReceiptQuery,
) ([]store.SessionMessageReceipt, error) {
	reader, ok := m.sessionCatalog.(interface {
		ListSessionMessageReceipts(context.Context, store.SessionMessageReceiptQuery) ([]store.SessionMessageReceipt, error)
	})
	if !ok {
		return nil, errors.New("session: message receipts are unavailable")
	}
	return reader.ListSessionMessageReceipts(ctx, q)
}
