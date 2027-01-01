package daemon

import toolspkg "github.com/compozy/compozy/internal/tools"

func (n *daemonNativeTools) sessionOrchestrationToolBindings(
	sessionAvailability *toolspkg.NativeAvailabilityGroup,
	waitAvailability *toolspkg.NativeAvailabilityGroup,
	spawnAvailability *toolspkg.NativeAvailabilityGroup,
	clarifyAvailability *toolspkg.NativeAvailabilityGroup,
) map[toolspkg.ToolID]nativeToolBinding {
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDSessionContinueInterrupted: {
			call:         n.sessionContinueInterrupted,
			availability: sessionAvailability,
		},
		toolspkg.ToolIDSessionWait: {
			call: n.sessionWait, availability: waitAvailability,
		},
		toolspkg.ToolIDSessionSpawn: {
			call: n.sessionSpawn, availability: spawnAvailability,
		},
		toolspkg.ToolIDSessionStop: {
			call: n.sessionStop, availability: sessionAvailability,
		},
		toolspkg.ToolIDApprovalList:   {call: n.approvalList, availability: sessionAvailability},
		toolspkg.ToolIDApprovalCancel: {call: n.approvalCancel, availability: sessionAvailability},
		toolspkg.ToolIDSessionApprove: {
			call: n.sessionApprove, availability: sessionAvailability,
		},
		toolspkg.ToolIDSessionClarifyAnswer: {
			call: n.sessionClarifyAnswer, availability: clarifyAvailability,
		},
		toolspkg.ToolIDSessionCompact: {call: n.sessionCompact, availability: sessionAvailability},
		toolspkg.ToolIDSessionPromptCancel: {
			call: n.sessionPromptCancel, availability: sessionAvailability,
		},
	}
}
