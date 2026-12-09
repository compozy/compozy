package session

import (
	"context"
	"encoding/json/v2"
	"slices"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) PublishMoveEvent(ctx context.Context, id, kind, key string, data any) bool {
	info, err := m.Status(ctx, id)
	if err != nil || info == nil {
		return false
	}
	raw, err := json.Marshal(data)
	if err != nil {
		m.logger.WarnContext(ctx, "encode session move event", "event", kind, "error", err)
		return false
	}
	now := m.now()
	if key == "" {
		key = ulid.Make().String()
	}
	eventID := kind + ":" + key
	event := acp.AgentEvent{Type: kind, SessionID: id, TurnID: eventID, Timestamp: now, Raw: raw,
		ActorKind: sessionSystemActorKind, ActorID: sessionDaemonActorID,
	}.WithEventID(eventID)
	content, err := marshalAgentEvent(event)
	if err == nil {
		var persisted store.SessionEvent
		var inserted bool
		persisted, inserted, err = m.appendDurableSessionEvent(ctx, id, store.SessionEvent{
			ID:        eventID,
			SessionID: id,
			TurnID:    eventID,
			Type:      kind,
			AgentName: info.AgentName,
			Content:   content,
			Timestamp: now,
		})
		if err == nil && inserted {
			m.publishSessionEventByID(ctx, id, persisted)
			m.notifyAgentEventFromInfo(ctx, info, event)
		}
	}
	if err != nil {
		m.logger.WarnContext(ctx, "record session move event", "event", kind, "error", err)
	}
	return err == nil
}

func (m *Manager) publishMoveTransition(ctx context.Context, row *store.SessionMove, kind string) {
	data := map[string]any{
		"move_id":              row.MoveID,
		sessionIDFieldKey:      row.SessionID,
		"role":                 row.Role,
		"phase":                row.Phase,
		"generation":           row.Generation,
		"worktree_disposition": row.WorktreeDisposition,
		"source": MoveIdentity{
			MoveComputer: MoveComputer{ComputerID: row.SourceComputerID, Name: row.SourceComputerName},
			SessionID:    row.SourceSessionID,
		},
		"target": MoveIdentity{
			MoveComputer: MoveComputer{ComputerID: row.TargetComputerID, Name: row.TargetComputerName},
			SessionID:    row.TargetSessionID,
		},
		"kid": row.SourceSigningKID,
	}
	if kind == events.SessionMoveRequested {
		data["by"] = "operator"
	}
	if row.ErrorCode != "" {
		data["error"] = map[string]string{reportEvidenceCodeKey: row.ErrorCode, "message": row.ErrorMessage}
		data["stopped_writers"] = moveEventWriters(ReadMoveJournalFacts(row).StoppedWriters)
	}
	m.PublishMoveEvent(ctx, row.SessionID, kind, row.MoveID, data)
}

func moveEventWriters(writers []MoveWriter) []MoveWriter {
	projected := slices.Clone(writers)
	for i := range projected {
		projected[i].ID = writers[i].ApprovalID()
	}
	return projected
}
