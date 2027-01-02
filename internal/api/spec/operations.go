package spec

import (
	"cmp"
	"slices"
)

// Operations returns the complete transport-neutral operation registry.
func Operations() []OperationSpec {
	ops := cloneOperationSpecs(operationRegistry())
	ops = append(ops, agentInstanceOperations()...)
	ops = append(ops, appTokenOperations()...)
	ops = append(ops, openAPIDocumentOperation())
	ops = append(ops, runtimeStatusOperations()...)
	ops = append(ops, scheduledRestartOperations()...)
	ops = append(ops, restartReportOperations()...)
	ops = append(ops, sessionAdmissionOperations()...)
	ops = append(ops, sessionComputerMoveOperations()...)
	ops = append(ops, agentDefinitionMutationOperations()...)
	ops = append(ops, agentCatalogOperations()...)
	ops = append(ops, sessionTranscriptOperations()...)
	ops = append(ops, sessionComponentOperations()...)
	ops = append(ops, sessionComponentLiveOperations()...)
	ops = append(ops, sessionNavigationOperations()...)
	ops = append(ops, sessionTraceOperations()...)
	ops = append(ops, sessionSearchOperations()...)
	ops = append(ops, sessionSearchIndexOperations()...)
	ops = append(ops, attentionNotificationOperations()...)
	ops = append(ops, authoredContextOperations()...)
	ops = append(ops, agentMemoryOperations()...)
	ops = append(ops, append(loopsOperations(), goalOperations()...)...)
	ops = applyLoopAutomationContract(ops)
	ops = append(ops, modelCatalogOperations()...)
	ops = append(ops, providerProxyOperations()...)
	ops = append(ops, providerUsageOperations()...)
	ops = append(ops, marketplaceOperations()...)
	ops = append(ops, settingsMCPAuthOperations()...)
	ops = append(ops, checkSettingsMCPOperationSpec(), setSettingsMCPServerEnabledOperationSpec())
	ops = append(ops, projectDeclarationOperations()...)
	ops = append(ops, settingsMCPApprovalOperations()...)
	ops = append(ops, providerOperations()...)
	ops = append(ops, providerAdapterOperations()...)
	ops = append(ops, windowManagerOperations()...)
	ops = append(ops, browserOperations()...)
	ops = append(ops, credentialOperations()...)
	ops = append(ops, terminalOperations()...)
	ops = append(ops, catalogAggregateOperations()...)
	ops = append(ops, cmdPaletteOperations()...)
	ops = append(ops, sessionPanelOperations()...)
	ops = append(ops, extensionAssetOperation())
	ops = append(ops, sessionToolGrantOperations()...)
	ops = append(ops, voiceOperations()...)

	ops = applyToolArtifactContract(ops)
	ops = applyAgentIdentityContract(ops)
	ops = applySessionProfileContract(ops)
	slices.SortStableFunc(ops, func(a, b OperationSpec) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Method, b.Method))
	})

	return ops
}
