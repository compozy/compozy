package tools

const (
	// ToolIDLoopList lists Loop definitions available in a workspace.
	ToolIDLoopList ToolID = "compozy__loop_list"
	// ToolIDLoopInspect reads one Loop definition and authoring contract.
	ToolIDLoopInspect ToolID = "compozy__loop_inspect"
	// ToolIDLoopValidate lints and compiles one Loop definition without saving it.
	ToolIDLoopValidate ToolID = "compozy__loop_validate"
	// ToolIDLoopCreate creates or forks one Loop definition.
	ToolIDLoopCreate ToolID = "compozy__loop_create"
	// ToolIDLoopRun starts or dry-runs one Loop.
	ToolIDLoopRun ToolID = "compozy__loop_run"
	// ToolIDLoopStatus reads one Loop run status.
	ToolIDLoopStatus ToolID = "compozy__loop_status"
	// ToolIDLoopRuns lists workspace-scoped Loop runs.
	ToolIDLoopRuns ToolID = "compozy__loop_runs"
	// ToolIDLoopExecutions lists Loop execution attempts.
	ToolIDLoopExecutions ToolID = "compozy__loop_executions"
	// ToolIDLoopExecutionResult reads one byte page of a Loop execution result.
	ToolIDLoopExecutionResult ToolID = "compozy__loop_execution_result"
	// ToolIDLoopTurns lists one Loop run's total-order Goal turn audit.
	ToolIDLoopTurns ToolID = "compozy__loop_turns"
	// ToolIDLoopCancel immediately terminalizes one Loop run and stops its owned sessions.
	ToolIDLoopCancel ToolID = "compozy__loop_cancel"
	// ToolIDLoopNodes lists workspace-scoped Loop node state.
	ToolIDLoopNodes ToolID = "compozy__loop_nodes"
	// ToolIDLoopNodePause parks one authored Loop node.
	ToolIDLoopNodePause ToolID = "compozy__loop_node_pause"
	// ToolIDLoopNodeResume releases one authored Loop node or manual wait.
	ToolIDLoopNodeResume ToolID = "compozy__loop_node_resume"
	// ToolIDLoopNodeCancel immediately fences one Loop node and stops its owned sessions.
	ToolIDLoopNodeCancel ToolID = "compozy__loop_node_cancel"
	// ToolIDLoopNodeRequeue clears one Loop node quarantine.
	ToolIDLoopNodeRequeue ToolID = "compozy__loop_node_requeue"
	// ToolIDLoopNodesRequeue clears quarantined nodes matching one reason in bulk.
	ToolIDLoopNodesRequeue ToolID = "compozy__loop_nodes_requeue"
	// ToolIDLoopNodesCancel cancels quarantined nodes matching one reason in bulk.
	ToolIDLoopNodesCancel ToolID = "compozy__loop_nodes_cancel"
	// ToolIDLoopNodesAmend amends quarantined watch nodes matching one reason in bulk.
	ToolIDLoopNodesAmend ToolID = "compozy__loop_nodes_amend"
	// ToolIDLoopPause pauses one running Loop at a generation boundary.
	ToolIDLoopPause ToolID = "compozy__loop_pause"
	// ToolIDLoopResume resumes one paused Loop run.
	ToolIDLoopResume ToolID = "compozy__loop_resume"
	// ToolIDLoopConfigure writes per-loop runtime config overrides.
	ToolIDLoopConfigure ToolID = "compozy__loop_configure"
	// ToolIDLoopApprove applies one human-gate decision.
	ToolIDLoopApprove ToolID = "compozy__loop_approve"
	// ToolIDLoopRequests lists human requests.
	ToolIDLoopRequests ToolID = "compozy__loop_requests"
	// ToolIDLoopRequest reads one human request in full.
	ToolIDLoopRequest ToolID = "compozy__loop_request"
	// ToolIDLoopRespond answers one human request.
	ToolIDLoopRespond ToolID = "compozy__loop_respond"
	// ToolIDLoopNodeAmend appends one effective-output amendment.
	ToolIDLoopNodeAmend ToolID = "compozy__loop_node_amend"
	// ToolIDLoopDiff compares generations or same-loop runs.
	ToolIDLoopDiff ToolID = "compozy__loop_diff"
	// ToolIDLoopRerun reopens execution from one settled node.
	ToolIDLoopRerun ToolID = "compozy__loop_rerun"
	// ToolIDLoopFork creates a linked run from one historical generation.
	ToolIDLoopFork ToolID = "compozy__loop_fork"
	// ToolIDLoopDelete deletes one user-authored Loop definition.
	ToolIDLoopDelete ToolID = "compozy__loop_delete"
	// ToolsetIDLoops groups Loop authoring, execution, and run-management tools.
	ToolsetIDLoops ToolsetID = "compozy__loops"
)
