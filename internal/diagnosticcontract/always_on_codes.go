package diagnosticcontract

const (
	CodeAgentMoveUnfinished      = "agent_move_unfinished"
	CodeAutomationPrecheckFailed = "automation_precheck_failed"
	CodeNativeAppPermission      = "native_app_permission"
)

var alwaysOnDiagnosticCodeSpecs = []DiagnosticCodeSpec{
	{Code: CodeAgentMoveUnfinished, Category: CategoryDaemon},
	{Code: CodeAutomationPrecheckFailed, Category: CategoryTask},
	{Code: CodeNativeAppPermission, Category: CategoryDaemon},
}
