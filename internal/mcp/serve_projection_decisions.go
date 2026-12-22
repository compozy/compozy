package mcp

import extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"

const (
	projectionReasonBrowserExcluded    = "browser operations use the native browser tools"
	projectionReasonAgentsExcluded     = "agents are outside the approved MCP families"
	projectionReasonAutomationExcluded = "automation is outside the approved MCP families"
	projectionReasonModelsExcluded     = "models are outside the approved MCP families"
	projectionReasonLoopsExcluded      = "Loop inspection uses the native Loop tools"
	projectionReasonVerdictExcluded    = "verdict sessions require operator-granted session.verdict consent"
)

// Every Host API method must appear here. This table is deliberately explicit so registry drift fails closed.
var hostAPIProjectionDecisions = map[extensionprotocol.HostAPIMethod]projectionDecision{
	extensionprotocol.HostAPIMethodWorktreesGet:    {Reason: "checkout ownership is scoped to extensions"},
	extensionprotocol.HostAPIMethodWorktreesRemove: {Reason: "checkout ownership is scoped to extensions"},
	extensionprotocol.HostAPIMethodSessionsVerdict: {Reason: projectionReasonVerdictExcluded},
	extensionprotocol.HostAPIMethodSessionsUsage:   {Publish: true},
	extensionprotocol.HostAPIMethodSessionsUsageSummary: {
		Reason: "usage groups require an extension-owned annotation namespace",
	},
	extensionprotocol.HostAPIMethodSessionsList:        {Publish: true},
	extensionprotocol.HostAPIMethodSessionsChildCreate: {Reason: "requires an active extension tool invocation"},
	extensionprotocol.HostAPIMethodSessionsAnnotate: {
		Reason: "annotation writes require an extension-owned namespace",
	},
	extensionprotocol.HostAPIMethodSessionsCreate:        {Publish: true},
	extensionprotocol.HostAPIMethodSessionsArchive:       {Publish: true},
	extensionprotocol.HostAPIMethodSessionsUnarchive:     {Publish: true},
	extensionprotocol.HostAPIMethodSessionsPrompt:        {Publish: true},
	extensionprotocol.HostAPIMethodSessionsPromptStatus:  {Reason: "prompt admission status is scoped to extensions"},
	extensionprotocol.HostAPIMethodSessionsRuntimeSet:    {Publish: true},
	extensionprotocol.HostAPIMethodSessionsRuntimeClear:  {Publish: true},
	extensionprotocol.HostAPIMethodSessionsInputsList:    {Publish: true},
	extensionprotocol.HostAPIMethodSessionsInputsReplace: {Publish: true},
	extensionprotocol.HostAPIMethodSessionsInputsCancel:  {Publish: true},
	extensionprotocol.HostAPIMethodSessionsInputsPromote: {Publish: true},
	extensionprotocol.HostAPIMethodSessionsStop:          {Publish: true},
	extensionprotocol.HostAPIMethodSessionsStatus:        {Publish: true},
	extensionprotocol.HostAPIMethodSessionsEvents:        {Publish: true},
	extensionprotocol.HostAPIMethodSessionsRead:          {Reason: "conversation excerpts are scoped to extensions"},
	extensionprotocol.HostAPIMethodSessionsSoulRefresh:   {Publish: true},
	extensionprotocol.HostAPIMethodSessionsHealthGet:     {Publish: true},
	extensionprotocol.HostAPIMethodSessionsStatusGet:     {Publish: true},
	extensionprotocol.HostAPIMethodObserveHealth: {
		Reason: "observe is outside the approved MCP families",
	},
	extensionprotocol.HostAPIMethodListLogs: {Reason: "logs are outside the approved MCP families"},
	extensionprotocol.HostAPIMethodSkillsList: {
		Reason: "skills are outside the approved MCP families",
	},
	extensionprotocol.HostAPIMethodModelsList:              {Reason: projectionReasonModelsExcluded},
	extensionprotocol.HostAPIMethodModelsRefresh:           {Reason: projectionReasonModelsExcluded},
	extensionprotocol.HostAPIMethodModelsStatus:            {Reason: projectionReasonModelsExcluded},
	extensionprotocol.HostAPIMethodAgentsSoulGet:           {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsSoulValidate:      {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsSoulPut:           {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsSoulDelete:        {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsSoulHistory:       {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsSoulRollback:      {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatGet:      {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatValidate: {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatPut:      {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatDelete:   {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatHistory:  {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatRollback: {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatStatus:   {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodAgentsHeartbeatWake:     {Reason: projectionReasonAgentsExcluded},
	extensionprotocol.HostAPIMethodPanelsBadge: {
		Reason: "badge updates require an extension-owned session panel",
	},
	extensionprotocol.HostAPIMethodAssetsRegister: {
		Reason: "asset registration requires extension-owned data scoped to a workspace and profile",
	},
	extensionprotocol.HostAPIMethodViewPatch: {
		Reason: "method requires an extension-owned view session",
	},
	extensionprotocol.HostAPIMethodLoopsUsage:               {Publish: true},
	extensionprotocol.HostAPIMethodBrowserOpen:              {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserList:              {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserGet:               {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserClose:             {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserReopen:            {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserNavigate:          {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserSnapshot:          {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserSaveScreenshot:    {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserAct:               {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserWait:              {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserLogs:              {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserProfilesList:      {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserRequestLogin:      {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserJournalList:       {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodBrowserJournalExport:     {Reason: projectionReasonBrowserExcluded},
	extensionprotocol.HostAPIMethodAutomationJobs:           {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationJobsGet:        {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationJobsCreate:     {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationJobsUpdate:     {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationJobsDelete:     {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationJobsTrigger:    {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationJobsRuns:       {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggers:       {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggersGet:    {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggersCreate: {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggersUpdate: {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggersDelete: {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggersRuns:   {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationTriggersFire:   {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodAutomationRuns:           {Reason: projectionReasonAutomationExcluded},
	extensionprotocol.HostAPIMethodLoopExecutionsList:       {Reason: projectionReasonLoopsExcluded},
	extensionprotocol.HostAPIMethodLoopExecutionsGet:        {Reason: projectionReasonLoopsExcluded},
	extensionprotocol.HostAPIMethodLoopExecutionsResult:     {Reason: projectionReasonLoopsExcluded},
	extensionprotocol.HostAPIMethodResourcesList:            {Publish: true},
	extensionprotocol.HostAPIMethodResourcesGet:             {Publish: true},
	extensionprotocol.HostAPIMethodResourcesSnapshot:        {Publish: true},
	extensionprotocol.HostAPIMethodClarifyAsk: {
		Reason: "clarify is outside the approved MCP families",
	},
}
