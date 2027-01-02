package core

import (
	"context"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type subagentRosterSubscriber interface {
	SubscribeSubagentRosterUpdates(context.Context, string) (<-chan session.SubagentUpdate, func(), error)
}

func (h *BaseHandlers) subscribeSubagents(
	ctx context.Context,
	sessionID string,
) (<-chan session.SubagentUpdate, func(), error) {
	subscriber, ok := h.Subagents.(subagentRosterSubscriber)
	if !ok {
		return nil, func() {}, nil
	}
	return subscriber.SubscribeSubagentRosterUpdates(ctx, sessionID)
}

func (h *BaseHandlers) writeSubagentsSnapshot(
	ctx context.Context,
	writer FlushWriter,
	sessionID string,
	info *session.Info,
) error {
	if h.Subagents == nil {
		return nil
	}
	workspaceID := ""
	if info != nil {
		workspaceID = info.WorkspaceID
	}
	// The snapshot replaces the client's whole roster, so it carries every row:
	// a row missing from it would read as an unconfirmed (still running) card.
	all := []contract.SubagentPayload{}
	query := store.SubagentListQuery{
		WorkspaceID:     workspaceID,
		ParentSessionID: sessionID,
		Limit:           subagentSnapshotPageSize,
	}
	for {
		page, err := h.Subagents.List(ctx, query)
		if err != nil {
			return err
		}
		all = append(all, subagentPagePayloads(page, "")...)
		if page.NextCursor == "" {
			break
		}
		query.Cursor = page.NextCursor
	}
	return WriteSSE(writer, SSEMessage{Name: contract.SessionStreamEventSubagentsSnapshot,
		Data: contract.SubagentsSnapshotEvent{SessionID: sessionID, Subagents: all}})
}

const subagentSnapshotPageSize = 200

func writeSubagentUpdate(writer FlushWriter, sessionID string, update *session.SubagentUpdate) error {
	if update.ParentSessionID != sessionID {
		return nil
	}
	// A deleted row is gone from the roster: the client drops it by id instead of
	// replacing a row it can no longer read.
	if update.Removed {
		return WriteSSE(writer, SSEMessage{
			Name: contract.SessionStreamEventSubagentRemoved,
			Data: contract.SubagentRemovedEvent{
				SessionID:  sessionID,
				SubagentID: update.Subagent.ID,
			},
		})
	}
	return WriteSSE(writer, SSEMessage{
		Name: contract.SessionStreamEventSubagentUpdated,
		Data: contract.SubagentUpdatedEvent{
			SessionID: sessionID,
			Subagent:  contract.SubagentFromDomain(&update.Subagent),
		},
	})
}

func (h *BaseHandlers) streamSubagentUpdate(
	writer FlushWriter, sessionID string, update *session.SubagentUpdate, open bool,
) bool {
	if !open {
		return false
	}
	if err := writeSubagentUpdate(writer, sessionID, update); err != nil {
		h.writeTranscriptStreamError(writer, err)
		return false
	}
	return true
}
