package loop

import "github.com/compozy/compozy/internal/hooks"

var phaseCWatchEvents = []WatchEventsContract{
	// session_events streams are sequence-cursored per session. The linter requires
	// a session_id equality constraint so evaluation never scans all session DBs.
	{
		Kind:        hooks.HookEventPostRecord,
		Stream:      watchEventsSessionStream,
		LedgerTypes: []string{string(hooks.HookEventPostRecord)},
		PayloadFields: []string{
			watchEventsPayloadRecordType,
			watchEventsPayloadSequence,
			watchEventsPayloadTurnID,
			watchEventsPayloadAgentName,
			watchEventsFieldSessionID,
		},
		RequiredVars: []string{watchEventsFieldSessionID},
	},
}
