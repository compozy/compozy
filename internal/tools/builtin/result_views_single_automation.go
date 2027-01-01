package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

var singleResultAutomation = map[toolspkg.ToolID]SingleResultReason{
	toolspkg.ToolIDAutomationDiscardedEvents:  SingleResultMinimal,
	toolspkg.ToolIDAutomationPrecheckTest:     SingleResultMinimal,
	toolspkg.ToolIDAutomationTriggerTemplates: SingleResultMinimal,
	toolspkg.ToolIDAutomationJobsDelete:       SingleResultMinimal,
	toolspkg.ToolIDAutomationJobsHistory:      SingleResultCallerBounded,
	toolspkg.ToolIDAutomationJobsTrigger:      SingleResultMinimal,
	toolspkg.ToolIDAutomationRunsCancel:       SingleResultMinimal,
	toolspkg.ToolIDAutomationRunsGet:          SingleResultMinimal,
	toolspkg.ToolIDAutomationRunsList:         SingleResultCallerBounded,
	toolspkg.ToolIDAutomationTriggersDelete:   SingleResultMinimal,
	toolspkg.ToolIDAutomationTriggersHistory:  SingleResultCallerBounded,
}
