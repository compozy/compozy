package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

var singleResultAgent = map[toolspkg.ToolID]SingleResultReason{
	toolspkg.ToolIDFollowUpList:                  SingleResultContent,
	toolspkg.ToolIDFollowUpAdd:                   SingleResultContent,
	toolspkg.ToolIDFollowUpUpdate:                SingleResultContent,
	toolspkg.ToolIDAgentActivity:                 SingleResultCallerBounded,
	toolspkg.ToolIDAgentDraftInstructions:        SingleResultContent,
	toolspkg.ToolIDAgentHeartbeatWake:            SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceAway:             SingleResultContent,
	toolspkg.ToolIDAgentInstanceCheck:            SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceCheckIns:         SingleResultCallerBounded,
	toolspkg.ToolIDAgentInstanceQuietCheckIns:    SingleResultCallerBounded,
	toolspkg.ToolIDAgentInstanceSeen:             SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceOccurrence:       SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceProposalDismiss:  SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceDecisions:        SingleResultCallerBounded,
	toolspkg.ToolIDAgentInstanceAlwaysAsk:        SingleResultContent,
	toolspkg.ToolIDAgentInstanceProposalKinds:    SingleResultContent,
	toolspkg.ToolIDAgentInstanceProposalPick:     SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceProposalSnooze:   SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceProposalUnsnooze: SingleResultMinimal,
	toolspkg.ToolIDAgentInstanceReports:          SingleResultCallerBounded,
	toolspkg.ToolIDAgentMemoryAdd:                SingleResultMinimal,
	toolspkg.ToolIDAgentMemoryRemove:             SingleResultMinimal,
	toolspkg.ToolIDAgentMemoryReplace:            SingleResultMinimal,
	toolspkg.ToolIDAgentMemorySearch:             SingleResultContent,
	toolspkg.ToolIDAgentSkillPropose:             SingleResultMinimal,
	toolspkg.ToolIDAgentSkillReviews:             SingleResultCallerBounded,
	toolspkg.ToolIDCaseConclude:                  SingleResultMinimal,
}
