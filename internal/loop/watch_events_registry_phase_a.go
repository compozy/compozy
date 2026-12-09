package loop

import "github.com/compozy/compozy/internal/hooks"

var phaseAWatchEvents = []WatchEventsContract{
	{
		Kind:        hooks.HookLoopTerminal,
		Stream:      watchEventsLoopStream,
		LedgerTypes: []string{loopRunEventLedgerStatusChanged},
		PayloadFields: []string{
			reasonMetaStatus,
			"from",
			"to",
			"cause",
			"reason_code",
			watchEventsPayloadDetails,
		},
	},
	{
		Kind:        hooks.HookLoopNodeTerminal,
		Stream:      watchEventsLoopStream,
		LedgerTypes: []string{loopRunEventLedgerNodeSucceeded, loopRunEventLedgerNodeFailed},
		PayloadFields: []string{
			metadataNodeIDKey,
			metadataGenerationKey,
			metadataItemIndexKey,
			watchEventsPayloadExecutionID,
			reasonMetaStatus,
			"run_status",
			watchEventsPayloadError,
			watchEventsPayloadDetails,
			"output_ref",
		},
	},
	{
		Kind:        hooks.HookLoopExecutionCompleted,
		Stream:      watchEventsLoopStream,
		LedgerTypes: []string{loopRunEventLedgerExecutionCompleted},
		PayloadFields: []string{
			watchEventsPayloadExecutionID,
			actionKindMetaKey,
			metadataNodeIDKey,
			watchEventsPayloadAttempt,
			watchEventsPayloadTokensUsed,
			watchEventsPayloadAgentName,
		},
	},
	{
		Kind:        hooks.HookLoopExecutionFailed,
		Stream:      watchEventsLoopStream,
		LedgerTypes: []string{loopRunEventLedgerExecutionFailed},
		PayloadFields: []string{
			watchEventsPayloadExecutionID,
			actionKindMetaKey,
			metadataNodeIDKey,
			watchEventsPayloadAttempt,
			watchEventsPayloadTokensUsed,
			watchEventsPayloadAgentName,
			watchEventsPayloadError,
		},
	},
}
