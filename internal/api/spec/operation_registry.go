package spec

import "sync"

var operationRegistry = sync.OnceValue(buildOperationRegistry)

func buildOperationRegistry() []OperationSpec {
	groups := [][]OperationSpec{
		registryResourceOperations(),
		registryVaultOperations(),
		registryToolOperations(),
		registryToolsetOperations(),
		registryAgentOperations(),
		registryRolesOperations(),
		registryAutomationOperations(),
		registryOnboardingOperations(),
		registryAgentImportOperations(),
		registryFirstTaskOperations(),
		registryFilesystemOperations(),
		accountOperations(),
		remoteHostOperations(),
		agentReachOperations(),
		remoteBrowserOperations(),
		ingressOperations(),
		migrationNoticeOperations(),
		caseOperations(),
		computerOperations(),
		registryExtensionOperations(),
		registryHookOperations(),
		registryAgentRuntimeOperations(),
		registryLogOperations(),
		registrySupportOperations(),
		registrySessionOperations(),
		registrySessionLayoutOperations(),
		registryWorkspaceLayoutOperations(),
		registrySubagentOperations(),
		sessionMonitorOperations(),
		sessionProcessOperations(),
		registrySchedulerAndObserveOperations(),
		registrySkillOperations(),
		registrySettingsOperations(),
		registrySettingsFeatureOperations(),
		registryProfileOperations(),
		registryWorkspaceOperations(),
		registryProjectFileOperations(),
		registryProjectFileBytesOperations(),
		registryFilePreviewOperations(),
		registryProjectSearchOperations(),
		registryProjectChangeOperations(),
		registryWorktreeOperations(),
	}
	operations := make([]OperationSpec, 0)
	for _, group := range groups {
		operations = append(operations, group...)
	}
	return append(operations, supplementalOperationSpecs()...)
}
