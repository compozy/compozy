package contract

import (
	"fmt"
	"maps"

	"github.com/compozy/compozy/internal/hooks"
)

var namedHookTypes = mergeNamedHookTypes(map[string]NamedType{
	"CredentialPayload":           {Name: "CredentialPayload", Value: hooks.CredentialPayload{}},
	"CredentialObservationPatch":  {Name: "CredentialObservationPatch", Value: hooks.CredentialObservationPatch{}},
	"SubagentSettledPayload":      {Name: "SubagentSettledPayload", Value: hooks.SubagentSettledPayload{}},
	"SubagentObservationPatch":    {Name: "SubagentObservationPatch", Value: hooks.SubagentObservationPatch{}},
	sdkPayloadBaseValue:           {Name: sdkPayloadBaseValue, Value: hooks.PayloadBase{}},
	sdkSessionContextValue:        {Name: sdkSessionContextValue, Value: hooks.SessionContext{}},
	sdkTurnContextValue:           {Name: sdkTurnContextValue, Value: hooks.TurnContext{}},
	sdkContextBlockValue:          {Name: sdkContextBlockValue, Value: hooks.ContextBlock{}},
	sdkToolRemoteCallerValue:      {Name: sdkToolRemoteCallerValue, Value: hooks.ToolRemoteCaller{}},
	sdkToolCallRefValue:           {Name: sdkToolCallRefValue, Value: hooks.ToolCallRef{}},
	sdkToolLocationValue:          {Name: sdkToolLocationValue, Value: hooks.ToolLocation{}},
	sdkPermissionOptionValue:      {Name: sdkPermissionOptionValue, Value: hooks.PermissionOption{}},
	sdkPermissionToolCallValue:    {Name: sdkPermissionToolCallValue, Value: hooks.PermissionToolCall{}},
	sdkControlPatchValue:          {Name: sdkControlPatchValue, Value: hooks.ControlPatch{}},
	"BrowserPayload":              {Name: "BrowserPayload", Value: hooks.BrowserPayload{}},
	"BrowserObservationPatch":     {Name: "BrowserObservationPatch", Value: hooks.BrowserObservationPatch{}},
	"DaemonRestartSettledPayload": {Name: "DaemonRestartSettledPayload", Value: hooks.DaemonRestartSettledPayload{}},
	"DaemonRestartObservationPatch": {
		Name:  "DaemonRestartObservationPatch",
		Value: hooks.DaemonRestartObservationPatch{},
	},
	"RemotePushPayload":             {Name: "RemotePushPayload", Value: hooks.RemotePushPayload{}},
	"RemotePushObservationPatch":    {Name: "RemotePushObservationPatch", Value: hooks.RemotePushObservationPatch{}},
	sdkSessionLifecyclePayloadValue: {Name: sdkSessionLifecyclePayloadValue, Value: hooks.SessionLifecyclePayload{}},
	"SessionPreCreatePayload":       {Name: "SessionPreCreatePayload", Value: hooks.SessionPreCreatePayload{}},
	"SessionPostCreatePayload":      {Name: "SessionPostCreatePayload", Value: hooks.SessionPostCreatePayload{}},
	"SessionPreResumePayload":       {Name: "SessionPreResumePayload", Value: hooks.SessionPreResumePayload{}},
	"SessionPostResumePayload":      {Name: "SessionPostResumePayload", Value: hooks.SessionPostResumePayload{}},
	"SessionPreStopPayload":         {Name: "SessionPreStopPayload", Value: hooks.SessionPreStopPayload{}},
	"SessionPostStopPayload":        {Name: "SessionPostStopPayload", Value: hooks.SessionPostStopPayload{}},
	"SessionRuntimeRecoveryStartedPayload": {
		Name:  "SessionRuntimeRecoveryStartedPayload",
		Value: hooks.SessionRuntimeRecoveryStartedPayload{},
	},
	"SessionRuntimeRecoverySucceededPayload": {
		Name:  "SessionRuntimeRecoverySucceededPayload",
		Value: hooks.SessionRuntimeRecoverySucceededPayload{},
	},
	"SessionRuntimeRecoveryExhaustedPayload": {
		Name:  "SessionRuntimeRecoveryExhaustedPayload",
		Value: hooks.SessionRuntimeRecoveryExhaustedPayload{},
	},
	sdkSessionCreatePatchValue:    {Name: sdkSessionCreatePatchValue, Value: hooks.SessionCreatePatch{}},
	"SessionPostCreatePatch":      {Name: "SessionPostCreatePatch", Value: hooks.SessionPostCreatePatch{}},
	"SessionPreResumePatch":       {Name: "SessionPreResumePatch", Value: hooks.SessionPreResumePatch{}},
	"SessionPostResumePatch":      {Name: "SessionPostResumePatch", Value: hooks.SessionPostResumePatch{}},
	"SessionPreStopPatch":         {Name: "SessionPreStopPatch", Value: hooks.SessionPreStopPatch{}},
	"SessionPostStopPatch":        {Name: "SessionPostStopPatch", Value: hooks.SessionPostStopPatch{}},
	sdkInputPreSubmitPayloadValue: {Name: sdkInputPreSubmitPayloadValue, Value: hooks.InputPreSubmitPayload{}},
	"InputAttachmentMetadata":     {Name: "InputAttachmentMetadata", Value: hooks.InputAttachmentMetadata{}},
	"InputMentionMetadata":        {Name: "InputMentionMetadata", Value: hooks.InputMentionMetadata{}},
	sdkInputPreSubmitPatchValue:   {Name: sdkInputPreSubmitPatchValue, Value: hooks.InputPreSubmitPatch{}},
	sdkPromptPayloadValue:         {Name: sdkPromptPayloadValue, Value: hooks.PromptPayload{}},
	sdkPromptPatchValue:           {Name: sdkPromptPatchValue, Value: hooks.PromptPatch{}},
	sdkEventRecordPayloadValue:    {Name: sdkEventRecordPayloadValue, Value: hooks.EventRecordPayload{}},
	"EventPreRecordPayload":       {Name: "EventPreRecordPayload", Value: hooks.EventPreRecordPayload{}},
	"EventPostRecordPayload":      {Name: "EventPostRecordPayload", Value: hooks.EventPostRecordPayload{}},
	sdkEventRecordPatchValue:      {Name: sdkEventRecordPatchValue, Value: hooks.EventRecordPatch{}},
	"EventPreRecordPatch":         {Name: "EventPreRecordPatch", Value: hooks.EventPreRecordPatch{}},
	"EventPostRecordPatch":        {Name: "EventPostRecordPatch", Value: hooks.EventPostRecordPatch{}},
	sdkAutomationSchedulePayloadValue: {
		Name:  sdkAutomationSchedulePayloadValue,
		Value: hooks.AutomationSchedulePayload{},
	},
	sdkAutomationJobPreFirePayloadValue: {
		Name:  sdkAutomationJobPreFirePayloadValue,
		Value: hooks.AutomationJobPreFirePayload{},
	},
	sdkAutomationJobPostFirePayloadValue: {
		Name:  sdkAutomationJobPostFirePayloadValue,
		Value: hooks.AutomationJobPostFirePayload{},
	},
	sdkAutomationTriggerPreFirePayloadValue: {
		Name:  sdkAutomationTriggerPreFirePayloadValue,
		Value: hooks.AutomationTriggerPreFirePayload{},
	},
	sdkAutomationTriggerPostFirePayloadValue: {
		Name:  sdkAutomationTriggerPostFirePayloadValue,
		Value: hooks.AutomationTriggerPostFirePayload{},
	},
	sdkAutomationRunCompletedPayloadValue: {
		Name:  sdkAutomationRunCompletedPayloadValue,
		Value: hooks.AutomationRunCompletedPayload{},
	},
	sdkAutomationRunFailedPayloadValue: {
		Name:  sdkAutomationRunFailedPayloadValue,
		Value: hooks.AutomationRunFailedPayload{},
	},
	sdkAutomationFirePatchValue: {
		Name:  sdkAutomationFirePatchValue,
		Value: hooks.AutomationFirePatch{},
	},
	sdkAutomationObservationPatchValue: {
		Name:  sdkAutomationObservationPatchValue,
		Value: hooks.AutomationObservationPatch{},
	},
	sdkAgentPreStartPayloadValue: {
		Name:  sdkAgentPreStartPayloadValue,
		Value: hooks.AgentPreStartPayload{},
	},
	sdkAgentLifecyclePayloadValue: {
		Name:  sdkAgentLifecyclePayloadValue,
		Value: hooks.AgentLifecyclePayload{},
	},
	"AgentSpawnedPayload": {
		Name:  "AgentSpawnedPayload",
		Value: hooks.AgentSpawnedPayload{},
	},
	"AgentCrashedPayload": {
		Name:  "AgentCrashedPayload",
		Value: hooks.AgentCrashedPayload{},
	},
	"AgentStoppedPayload": {
		Name:  "AgentStoppedPayload",
		Value: hooks.AgentStoppedPayload{},
	},
	sdkAgentStartPatchValue:     {Name: sdkAgentStartPatchValue, Value: hooks.AgentStartPatch{}},
	sdkAgentLifecyclePatchValue: {Name: sdkAgentLifecyclePatchValue, Value: hooks.AgentLifecyclePatch{}},
	"AgentSpawnedPatch":         {Name: "AgentSpawnedPatch", Value: hooks.AgentSpawnedPatch{}},
	"AgentCrashedPatch":         {Name: "AgentCrashedPatch", Value: hooks.AgentCrashedPatch{}},
	"AgentStoppedPatch":         {Name: "AgentStoppedPatch", Value: hooks.AgentStoppedPatch{}},
	sdkAuthoredContextProvenanceValue: {
		Name:  sdkAuthoredContextProvenanceValue,
		Value: hooks.AuthoredContextProvenance{},
	},
	sdkAuthoredMutationProvenanceValue: {
		Name:  sdkAuthoredMutationProvenanceValue,
		Value: hooks.AuthoredMutationProvenance{},
	},
	sdkAgentSoulSnapshotResolvedPayloadValue: {
		Name:  sdkAgentSoulSnapshotResolvedPayloadValue,
		Value: hooks.AgentSoulSnapshotResolvedPayload{},
	},
	sdkAgentSoulMutationAfterPayloadValue: {
		Name:  sdkAgentSoulMutationAfterPayloadValue,
		Value: hooks.AgentSoulMutationAfterPayload{},
	},
	sdkAgentHeartbeatPolicyResolvedPayloadValue: {
		Name:  sdkAgentHeartbeatPolicyResolvedPayloadValue,
		Value: hooks.AgentHeartbeatPolicyResolvedPayload{},
	},
	sdkAgentHeartbeatWakeBeforePayloadValue: {
		Name:  sdkAgentHeartbeatWakeBeforePayloadValue,
		Value: hooks.AgentHeartbeatWakeBeforePayload{},
	},
	sdkAgentHeartbeatWakeAfterPayloadValue: {
		Name:  sdkAgentHeartbeatWakeAfterPayloadValue,
		Value: hooks.AgentHeartbeatWakeAfterPayload{},
	},
	sdkSessionHealthUpdateAfterPayloadValue: {
		Name:  sdkSessionHealthUpdateAfterPayloadValue,
		Value: hooks.SessionHealthUpdateAfterPayload{},
	},
	sdkAgentInstancePayloadValue: {
		Name:  sdkAgentInstancePayloadValue,
		Value: hooks.AgentInstancePayload{},
	},
	sdkAgentInstanceObservationPatchValue: {
		Name:  sdkAgentInstanceObservationPatchValue,
		Value: hooks.AgentInstanceObservationPatch{},
	},
	sdkSessionAttentionChangedPayloadValue: {
		Name:  sdkSessionAttentionChangedPayloadValue,
		Value: hooks.SessionAttentionChangedPayload{},
	},
	sdkSessionAttentionObservationPatchValue: {
		Name:  sdkSessionAttentionObservationPatchValue,
		Value: hooks.SessionAttentionObservationPatch{},
	},
	sdkAgentHeartbeatWakePatchValue: {Name: sdkAgentHeartbeatWakePatchValue, Value: hooks.AgentHeartbeatWakePatch{}},
	sdkAuthoredContextObservationPatchValue: {
		Name:  sdkAuthoredContextObservationPatchValue,
		Value: hooks.AuthoredContextObservationPatch{},
	},
	"WorktreePreCreatePayload": {
		Name:  "WorktreePreCreatePayload",
		Value: hooks.WorktreePreCreatePayload{},
	},
	"WorktreePreRemovePayload": {
		Name:  "WorktreePreRemovePayload",
		Value: hooks.WorktreePreRemovePayload{},
	},
	"WorktreeObservationPayload": {
		Name:  "WorktreeObservationPayload",
		Value: hooks.WorktreeObservationPayload{},
	},
	"WorktreeControlPatch": {
		Name:  "WorktreeControlPatch",
		Value: hooks.WorktreeControlPatch{},
	},
	"WorktreeObservationPatch": {
		Name:  "WorktreeObservationPatch",
		Value: hooks.WorktreeObservationPatch{},
	},
	sdkTurnPayloadValue:          {Name: sdkTurnPayloadValue, Value: hooks.TurnPayload{}},
	"TurnStartPayload":           {Name: "TurnStartPayload", Value: hooks.TurnStartPayload{}},
	"TurnDeliveryCheckedPayload": {Name: "TurnDeliveryCheckedPayload", Value: hooks.TurnDeliveryCheckedPayload{}},
	"TurnEndPayload":             {Name: "TurnEndPayload", Value: hooks.TurnEndPayload{}},
	sdkTurnPatchValue:            {Name: sdkTurnPatchValue, Value: hooks.TurnPatch{}},
	"TurnStartPatch":             {Name: "TurnStartPatch", Value: hooks.TurnStartPatch{}},
	"TurnEndPatch":               {Name: "TurnEndPatch", Value: hooks.TurnEndPatch{}},
	sdkMessagePayloadValue:       {Name: sdkMessagePayloadValue, Value: hooks.MessagePayload{}},
	"MessageStartPayload":        {Name: "MessageStartPayload", Value: hooks.MessageStartPayload{}},
	"MessageDeltaPayload":        {Name: "MessageDeltaPayload", Value: hooks.MessageDeltaPayload{}},
	"MessageEndPayload":          {Name: "MessageEndPayload", Value: hooks.MessageEndPayload{}},
	sdkSessionMessagePersistedPayloadValue: {
		Name:  sdkSessionMessagePersistedPayloadValue,
		Value: hooks.SessionMessagePersistedPayload{},
	},
	sdkMessagePatchValue:         {Name: sdkMessagePatchValue, Value: hooks.MessagePatch{}},
	"MessageStartPatch":          {Name: "MessageStartPatch", Value: hooks.MessageStartPatch{}},
	"MessageDeltaPatch":          {Name: "MessageDeltaPatch", Value: hooks.MessageDeltaPatch{}},
	"MessageEndPatch":            {Name: "MessageEndPatch", Value: hooks.MessageEndPatch{}},
	sdkToolPreCallPayloadValue:   {Name: sdkToolPreCallPayloadValue, Value: hooks.ToolPreCallPayload{}},
	sdkToolPostCallPayloadValue:  {Name: sdkToolPostCallPayloadValue, Value: hooks.ToolPostCallPayload{}},
	sdkToolPostErrorPayloadValue: {Name: sdkToolPostErrorPayloadValue, Value: hooks.ToolPostErrorPayload{}},
	sdkToolCallPatchValue:        {Name: sdkToolCallPatchValue, Value: hooks.ToolCallPatch{}},
	sdkToolResultPatchValue:      {Name: sdkToolResultPatchValue, Value: hooks.ToolResultPatch{}},
	"ToolPostErrorPatch":         {Name: "ToolPostErrorPatch", Value: hooks.ToolPostErrorPatch{}},
	sdkPermissionRequestPayloadValue: {
		Name:  sdkPermissionRequestPayloadValue,
		Value: hooks.PermissionRequestPayload{},
	},
	sdkPermissionResolutionPayloadValue: {
		Name:  sdkPermissionResolutionPayloadValue,
		Value: hooks.PermissionResolutionPayload{},
	},
	"ApprovalObservationPayload":     {Name: "ApprovalObservationPayload", Value: hooks.ApprovalObservationPayload{}},
	"ApprovalObservationPatch":       {Name: "ApprovalObservationPatch", Value: hooks.ApprovalObservationPatch{}},
	"OperationUncertainPayload":      {Name: "OperationUncertainPayload", Value: hooks.OperationUncertainPayload{}},
	"OperationUncertainPatch":        {Name: "OperationUncertainPatch", Value: hooks.OperationUncertainPatch{}},
	"PermissionReviewedPayload":      {Name: "PermissionReviewedPayload", Value: hooks.PermissionReviewedPayload{}},
	"PermissionReviewedPatch":        {Name: "PermissionReviewedPatch", Value: hooks.PermissionReviewedPatch{}},
	"PermissionResolvedPayload":      {Name: "PermissionResolvedPayload", Value: hooks.PermissionResolvedPayload{}},
	"PermissionDeniedPayload":        {Name: "PermissionDeniedPayload", Value: hooks.PermissionDeniedPayload{}},
	sdkPermissionRequestPatchValue:   {Name: sdkPermissionRequestPatchValue, Value: hooks.PermissionRequestPatch{}},
	"PermissionResolvedPatch":        {Name: "PermissionResolvedPatch", Value: hooks.PermissionResolvedPatch{}},
	"PermissionDeniedPatch":          {Name: "PermissionDeniedPatch", Value: hooks.PermissionDeniedPatch{}},
	sdkContextCompactionPayloadValue: {Name: sdkContextCompactionPayloadValue, Value: hooks.ContextCompactionPayload{}},
	"ContextPreCompactPayload":       {Name: "ContextPreCompactPayload", Value: hooks.ContextPreCompactPayload{}},
	"ContextPostCompactPayload":      {Name: "ContextPostCompactPayload", Value: hooks.ContextPostCompactPayload{}},
	sdkContextCompactionPatchValue:   {Name: sdkContextCompactionPatchValue, Value: hooks.ContextCompactionPatch{}},
	"ContextPreCompactPatch":         {Name: "ContextPreCompactPatch", Value: hooks.ContextPreCompactPatch{}},
	"ContextPostCompactPatch":        {Name: "ContextPostCompactPatch", Value: hooks.ContextPostCompactPatch{}},
	sdkAutonomyObservationPatchValue: {
		Name:  sdkAutonomyObservationPatchValue,
		Value: hooks.AutonomyObservationPatch{},
	},
	sdkCoordinatorContextValue: {Name: sdkCoordinatorContextValue, Value: hooks.CoordinatorContext{}},
	sdkCoordinatorPreSpawnPayloadValue: {
		Name:  sdkCoordinatorPreSpawnPayloadValue,
		Value: hooks.CoordinatorPreSpawnPayload{},
	},
	sdkCoordinatorLifecyclePayloadValue: {
		Name:  sdkCoordinatorLifecyclePayloadValue,
		Value: hooks.CoordinatorLifecyclePayload{},
	},
	"CoordinatorSpawnedPayload": {
		Name:  "CoordinatorSpawnedPayload",
		Value: hooks.CoordinatorSpawnedPayload{},
	},
	"CoordinatorDecisionPayload": {
		Name:  "CoordinatorDecisionPayload",
		Value: hooks.CoordinatorDecisionPayload{},
	},
	"CoordinatorStoppedPayload": {
		Name:  "CoordinatorStoppedPayload",
		Value: hooks.CoordinatorStoppedPayload{},
	},
	"CoordinatorFailedPayload": {
		Name:  "CoordinatorFailedPayload",
		Value: hooks.CoordinatorFailedPayload{},
	},
	sdkCoordinatorSpawnPatchValue: {Name: sdkCoordinatorSpawnPatchValue, Value: hooks.CoordinatorSpawnPatch{}},
	"CoordinatorObservationPatch": {Name: "CoordinatorObservationPatch", Value: hooks.CoordinatorObservationPatch{}},
	sdkLoopContextValue:           {Name: sdkLoopContextValue, Value: hooks.LoopContext{}},
	sdkLoopExecutionClaimContextValue: {
		Name:  sdkLoopExecutionClaimContextValue,
		Value: hooks.LoopExecutionClaimContext{},
	},
	sdkLoopExecutionClaimCriteriaValue: {
		Name:  sdkLoopExecutionClaimCriteriaValue,
		Value: hooks.LoopExecutionClaimCriteria{},
	},
	sdkLoopExecutionEnqueuedPayloadValue: {
		Name:  sdkLoopExecutionEnqueuedPayloadValue,
		Value: hooks.LoopExecutionEnqueuedPayload{},
	},
	sdkLoopExecutionPreClaimPayloadValue: {
		Name:  sdkLoopExecutionPreClaimPayloadValue,
		Value: hooks.LoopExecutionPreClaimPayload{},
	},
	sdkLoopExecutionPreClaimPatchValue: {
		Name:  sdkLoopExecutionPreClaimPatchValue,
		Value: hooks.LoopExecutionPreClaimPatch{},
	},
	sdkLoopExecutionClaimedPayloadValue: {
		Name:  sdkLoopExecutionClaimedPayloadValue,
		Value: hooks.LoopExecutionClaimedPayload{},
	},
	sdkLoopExecutionLeaseExtendedPayloadValue: {
		Name:  sdkLoopExecutionLeaseExtendedPayloadValue,
		Value: hooks.LoopExecutionLeaseExtendedPayload{},
	},
	sdkLoopExecutionLeaseExpiredPayloadValue: {
		Name:  sdkLoopExecutionLeaseExpiredPayloadValue,
		Value: hooks.LoopExecutionLeaseExpiredPayload{},
	},
	sdkLoopExecutionLeaseRecoveredPayloadValue: {
		Name:  sdkLoopExecutionLeaseRecoveredPayloadValue,
		Value: hooks.LoopExecutionLeaseRecoveredPayload{},
	},
	sdkLoopExecutionReleasedPayloadValue: {
		Name:  sdkLoopExecutionReleasedPayloadValue,
		Value: hooks.LoopExecutionReleasedPayload{},
	},
	sdkLoopExecutionTerminalPayloadValue: {
		Name:  sdkLoopExecutionTerminalPayloadValue,
		Value: hooks.LoopExecutionTerminalPayload{},
	},
	sdkLoopLifecyclePayloadValue: {Name: sdkLoopLifecyclePayloadValue, Value: hooks.LoopLifecyclePayload{}},
	sdkLoopStartedPayloadValue:   {Name: sdkLoopStartedPayloadValue, Value: hooks.LoopStartedPayload{}},
	sdkLoopTerminalPayloadValue:  {Name: sdkLoopTerminalPayloadValue, Value: hooks.LoopTerminalPayload{}},
	sdkLoopGenerationPrePayloadValue: {
		Name:  sdkLoopGenerationPrePayloadValue,
		Value: hooks.LoopGenerationPrePayload{},
	},
	sdkLoopGenerationPostPayloadValue: {
		Name:  sdkLoopGenerationPostPayloadValue,
		Value: hooks.LoopGenerationPostPayload{},
	},
	sdkLoopGatePrePayloadValue: {
		Name:  sdkLoopGatePrePayloadValue,
		Value: hooks.LoopGatePrePayload{},
	},
	sdkLoopGatePostPayloadValue: {
		Name:  sdkLoopGatePostPayloadValue,
		Value: hooks.LoopGatePostPayload{},
	},
	sdkLoopNodeTerminalPayloadValue: {
		Name:  sdkLoopNodeTerminalPayloadValue,
		Value: hooks.LoopNodeTerminalPayload{},
	},
	sdkLoopControlPatchValue: {Name: sdkLoopControlPatchValue, Value: hooks.LoopControlPatch{}},
	sdkLoopGenerationPrePatchValue: {
		Name:  sdkLoopGenerationPrePatchValue,
		Value: hooks.LoopGenerationPrePatch{},
	},
	sdkLoopGatePrePatchValue:     {Name: sdkLoopGatePrePatchValue, Value: hooks.LoopGatePrePatch{}},
	sdkLoopObservationPatchValue: {Name: sdkLoopObservationPatchValue, Value: hooks.LoopObservationPatch{}},
	sdkTaskContextValue:          {Name: sdkTaskContextValue, Value: hooks.TaskContext{}},
	sdkTaskBlockedPayloadValue: {
		Name:  sdkTaskBlockedPayloadValue,
		Value: hooks.TaskBlockedPayload{},
	},
	sdkTaskUnblockedPayloadValue: {
		Name:  sdkTaskUnblockedPayloadValue,
		Value: hooks.TaskUnblockedPayload{},
	},
	sdkTaskNeedsAttentionPayloadValue: {
		Name:  sdkTaskNeedsAttentionPayloadValue,
		Value: hooks.TaskNeedsAttentionPayload{},
	},
	sdkTaskRecoveredPayloadValue:     {Name: sdkTaskRecoveredPayloadValue, Value: hooks.TaskRecoveredPayload{}},
	sdkTaskStatusChangedPayloadValue: {Name: sdkTaskStatusChangedPayloadValue, Value: hooks.TaskStatusChangedPayload{}},
	sdkTaskObservationPatchValue:     {Name: sdkTaskObservationPatchValue, Value: hooks.TaskObservationPatch{}},
	sdkPermissionSetValue:            {Name: sdkPermissionSetValue, Value: hooks.PermissionSet{}},
	sdkSpawnContextValue:             {Name: sdkSpawnContextValue, Value: hooks.SpawnContext{}},
	sdkSpawnPreCreatePayloadValue: {
		Name:  sdkSpawnPreCreatePayloadValue,
		Value: hooks.SpawnPreCreatePayload{},
	},
	sdkSpawnLifecyclePayloadValue: {
		Name:  sdkSpawnLifecyclePayloadValue,
		Value: hooks.SpawnLifecyclePayload{},
	},
	"SpawnCreatedPayload": {
		Name:  "SpawnCreatedPayload",
		Value: hooks.SpawnCreatedPayload{},
	},
	"SpawnParentStoppedPayload": {
		Name:  "SpawnParentStoppedPayload",
		Value: hooks.SpawnParentStoppedPayload{},
	},
	"SpawnTTLExpiredPayload": {
		Name:  "SpawnTTLExpiredPayload",
		Value: hooks.SpawnTTLExpiredPayload{},
	},
	"SpawnReapedPayload": {
		Name:  "SpawnReapedPayload",
		Value: hooks.SpawnReapedPayload{},
	},
	sdkSpawnCreatePatchValue: {Name: sdkSpawnCreatePatchValue, Value: hooks.SpawnCreatePatch{}},
	"SpawnObservationPatch":  {Name: "SpawnObservationPatch", Value: hooks.SpawnObservationPatch{}},
	sdkAutonomyMatcherValue:  {Name: sdkAutonomyMatcherValue, Value: hooks.AutonomyMatcher{}},
}, windowManagerNamedHookTypes(), terminalNamedHookTypes())

func namedHookType(name string) (NamedType, error) {
	namedType, ok := namedHookTypes[name]
	if !ok {
		return NamedType{}, fmt.Errorf("unknown hook contract type %q", name)
	}
	return namedType, nil
}

func mergeNamedHookTypes(base map[string]NamedType, overlays ...map[string]NamedType) map[string]NamedType {
	for _, overlay := range overlays {
		maps.Copy(base, overlay)
	}
	return base
}
