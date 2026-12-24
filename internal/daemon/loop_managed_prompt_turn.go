package daemon

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/acp"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
)

// readManagedGoalTurn returns every event of one prompt turn in sequence order. Tool events have no
// content. The ledger stores the type of the payload that it encodes, so the stored type is enough
// to prove the position of a tool event, and a tool event has no text, usage or compaction.
func readManagedGoalTurn(
	ctx context.Context, reader loopSessionEventReader, sessionID, promptID string,
) ([]store.SessionEvent, error) {
	query := store.EventQuery{TurnID: promptID}
	metadata, err := reader.EventMetadata(ctx, sessionID, query)
	if err != nil {
		return nil, fmt.Errorf("daemon: read managed Goal turn metadata: %w", err)
	}
	if len(metadata) == 0 {
		return nil, nil
	}
	for _, row := range metadata {
		if !isManagedGoalToolEvent(row.Type) && !slices.Contains(query.Types, row.Type) {
			query.Types = append(query.Types, row.Type)
		}
	}
	var content []store.SessionEvent
	if len(query.Types) > 0 {
		content, err = reader.Events(ctx, sessionID, query)
		if err != nil {
			return nil, fmt.Errorf("daemon: read managed Goal turn content: %w", err)
		}
	}
	events := make([]store.SessionEvent, 0, len(metadata))
	for _, row := range metadata {
		if isManagedGoalToolEvent(row.Type) {
			events = append(events, store.SessionEvent{
				ID: row.ID, SessionID: row.SessionID, Sequence: row.Sequence, TurnID: row.TurnID,
				Type: row.Type, AgentName: row.AgentName, Timestamp: row.Timestamp,
			})
			continue
		}
		// Events that the turn received after the metadata read stay outside this snapshot.
		if len(content) == 0 || content[0].Sequence != row.Sequence || content[0].Type != row.Type {
			return nil, fmt.Errorf(
				"%w: managed Goal event %d changed during the read", looppkg.ErrTransitionConflict, row.Sequence,
			)
		}
		events = append(events, content[0])
		content = content[1:]
	}
	return events, nil
}

func isManagedGoalToolEvent(eventType string) bool {
	return eventType == acp.EventTypeToolCall || eventType == acp.EventTypeToolResult
}
