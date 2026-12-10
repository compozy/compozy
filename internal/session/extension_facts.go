package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
)

// ExtensionSessionTurn describes the latest actual prompt turn of a session.
type ExtensionSessionTurn struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

const (
	extensionTurnCompleted = "completed"
	extensionTurnFailed    = "failed"
)

type extensionSessionEventReader interface {
	Events(context.Context, string, store.EventQuery) ([]store.SessionEvent, error)
}

// ReadExtensionSessionTurn derives the turn from canonical input and terminal events.
func ReadExtensionSessionTurn(
	ctx context.Context, reader extensionSessionEventReader, info *Info,
) (*ExtensionSessionTurn, error) {
	if info.ActiveTurnID != "" && info.State == StateActive {
		return &ExtensionSessionTurn{ID: info.ActiveTurnID, State: "running"}, nil
	}
	input, err := reader.Events(ctx, info.ID, store.EventQuery{
		Types: []string{acp.EventTypeUserMessage, acp.EventTypeSyntheticReentry}, Limit: 1,
	})
	if err != nil || len(input) == 0 || input[0].TurnID == "" {
		return nil, err
	}
	turn := &ExtensionSessionTurn{ID: input[0].TurnID, State: extensionTurnFailed}
	rows, err := reader.Events(ctx, info.ID, store.EventQuery{
		TurnID: turn.ID, Types: []string{acp.EventTypeDone, acp.EventTypeError}, TopLevelOnly: true, Limit: 1,
	})
	if err != nil || len(rows) == 0 || rows[0].Type == acp.EventTypeError {
		return turn, err
	}
	event, err := transcript.UnmarshalAgentEvent(rows[0].Content)
	if err != nil {
		return nil, err
	}
	turn.State = extensionTurnCompleted
	if event.PromptStopReason == acp.PromptStopReasonCancelled {
		turn.State = "canceled"
	}
	return turn, nil
}

// SetExtensionSessionCatalogObserver installs the daemon-owned observer for provider notices.
func (m *Manager) SetExtensionSessionCatalogObserver(observe func(CatalogEvent)) {
	m.catalogEventsMu.Lock()
	defer m.catalogEventsMu.Unlock()
	m.extensionCatalogObserver = observe
}

// ExtensionSessionInfo reads a session snapshot with annotation ownership and archive state.
func (m *Manager) ExtensionSessionInfo(ctx context.Context, id string) (*Info, error) {
	info, err := m.StoredStatus(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := m.overlaySessionAnnotations(ctx, []*Info{info}); err != nil {
		return nil, err
	}
	return info, nil
}

func (m *Manager) deletedExtensionSessionInfo(ctx context.Context, info *Info) *Info {
	m.catalogEventsMu.Lock()
	configured := m.extensionCatalogObserver != nil
	m.catalogEventsMu.Unlock()
	if !configured {
		return info
	}
	snapshot := *info
	if err := m.overlaySessionAnnotations(ctx, []*Info{&snapshot}); err != nil || snapshot.Annotation == nil {
		return info
	}
	turn, err := ReadExtensionSessionTurn(ctx, m, &snapshot)
	if err != nil {
		m.logger.DebugContext(ctx, "session: read latest turn for extension deletion notice", "error", err)
	}
	snapshot.DeletedTurn = turn
	return &snapshot
}
