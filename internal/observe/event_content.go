package observe

import (
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/events"
)

func observedEventContent(event acp.AgentEvent) []byte {
	switch strings.TrimSpace(event.Type) {
	case events.TranscriptMarkerCreated,
		events.TranscriptMarkerRedacted,
		events.SessionStreamSnapshotServed,
		events.SessionStreamSubscribed,
		events.SessionStreamOverflowFallback,
		events.StreamConsumerDegraded,
		events.SessionSupervisionWarning,
		events.SessionSupervisionStopped,
		events.SessionSupervisionSourceError:
		return acp.CloneRawMessage(event.Raw)
	default:
		return nil
	}
}

// isAgentActivity selects the events that [observability] enabled = false stops to record. The outcome of a turn,
// permission and clarification requests, runtime warnings, and lifecycle events stay as the audit record.
func isAgentActivity(eventType string) bool {
	switch eventType {
	case acp.EventTypeUserMessage,
		acp.EventTypeSyntheticReentry,
		acp.EventTypePromptDelivery,
		acp.EventTypeAgentMessage,
		acp.EventTypeThought,
		acp.EventTypePlan,
		acp.EventTypeToolCall,
		acp.EventTypeToolResult,
		acp.EventTypeUsage,
		acp.EventTypeSystem,
		acp.EventTypeNativeTask,
		acp.EventTypeAvailableCommands,
		acp.EventTypeRuntimeProgress:
		return true
	default:
		return false
	}
}
