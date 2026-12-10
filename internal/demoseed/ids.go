package demoseed

const (
	launchWorkspaceName     = "launch-hq"
	launchWorkspaceRelative = "workspaces/northstar-pay/launch-hq"
	platformWorkspaceName   = "payments-platform"
	platformWorkspaceRelat  = "workspaces/northstar-pay/platform"
)

const (
	agentProductLead      = "product-lead"
	agentPlatformEngineer = "platform-engineer"
	agentComplianceReview = "compliance-review"
	agentSupportLead      = "support-lead"
	agentCheckoutEngineer = "checkout-engineer"
	agentFraudAnalyst     = "fraud-analyst"
	agentReleaseManager   = "release-manager"
	agentDocsSteward      = "docs-steward"
)

const (
	providerClaude = "claude"
	providerCodex  = "codex"
	modelClaude    = "claude-sonnet-5"
	modelCodex     = "gpt-5.6-sol"
	// modelClaudeOpus runs the bundled delivery agents.
	modelClaudeOpus = "claude-opus-5"
)

const (
	approveReads       = "approve-reads"
	approveAll         = "approve-all"
	toolLoopStatus     = "compozy__loop_status"
	toolLoopExecutions = "compozy__loop_executions"
	toolLoopExecResult = "compozy__loop_execution_result"
	// Orchestrating engineers delegate to subagents and wait on monitors.
	toolSubagentDelegate = "compozy__subagent_delegate"
	toolMonitorCreate    = "compozy__monitor_create"
	toolClarify          = "compozy__clarify"
	toolKindRead         = "read"
	toolKindEdit         = "edit"
	toolKindExecute      = "execute"
	toolKindSearch       = "search"
	toolKindOther        = "other"
)

// Tool names the session transcript renderers dispatch on.
const (
	toolBash      = "Bash"
	toolRead      = "Read"
	toolWrite     = "Write"
	toolEdit      = "Edit"
	toolGrep      = "Grep"
	toolTodoWrite = "TodoWrite"
)

const (
	operatorRef         = "operator:pedro"
	originWebRef        = "launch-console"
	categoryEngineering = "Engineering"
	categoryOperations  = "Operations"
	categoryRisk        = "Risk"
)

const (
	jsonTextKey         = "text"
	launchThreadID      = "thread_checkout_launch"
	launchAutomationID  = "job_northstar_canary_digest"
	launchAutomationRun = "autorun_northstar_canary_digest"
	digestAutomationID  = "job_northstar_settlement_watch"
	digestAutomationRun = "autorun_northstar_settlement_watch"
	worktreeID          = "wt_northstar_settlement_retry"
)

const (
	cellSucceeded   = "succeeded"
	cellRunning     = "running"
	cellPending     = "pending"
	cellWaiting     = "waiting"
	cellPaused      = "paused"
	cellPartial     = "partial"
	cellQuarantined = "quarantined"
	cellFailed      = "failed"
	cellCanceled    = "canceled"
)

const (
	loopLaunchReadiness             = "launch-readiness"
	loopMarketRollout               = "market-rollout-review"
	loopChargebackTriage            = "chargeback-triage"
	loopIncidentPostmort            = "incident-postmortem"
	loopReleaseTrain                = "release-train"
	loopDisputeSweep                = "dispute-evidence-sweep"
	loopSettlementAudit             = "partner-settlement-audit"
	loopDocsFreshness               = "docs-freshness"
	loopApprovalRunID               = "loopr_northstar_settlement_audit"
	loopWatchingRunID               = "loopr_northstar_chargeback_watch"
	loopRunningRunID                = "loopr_northstar_market_rollout"
	loopFailedRunID                 = "loopr_northstar_dispute_sweep_failed"
	loopGoalRunID                   = "loopr_northstar_incident_postmortem"
	loopReleaseParentRun            = "loopr_northstar_release_train"
	loopReleaseChildRunID           = "loopr_northstar_release_child"
	loopReleaseSettlementChildRunID = "loopr_northstar_release_settlement_child"
)

const (
	sessionPartnerReplayID    = "sess_northstar_partner_replay"
	sessionComplianceCopyID   = "sess_northstar_compliance_copy"
	sessionSupportHandoffID   = "sess_northstar_support_handoff"
	sessionLaunchDecisionID   = "sess_northstar_launch_decision"
	sessionFraudSweepID       = "sess_northstar_fraud_sweep"
	sessionRollbackDrillID    = "sess_northstar_rollback_drill"
	sessionSettlementRetryID  = "sess_northstar_settlement_retry"
	sessionSettlementWorkerID = "sess_northstar_settlement_worker"
	sessionReleaseTrainID     = "sess_northstar_release_train"
	sessionDocsRefreshID      = "sess_northstar_docs_refresh"
	sessionChargebackWatchID  = "sess_northstar_chargeback_watch"
	sessionIncidentReviewID   = "sess_northstar_incident_review"
)

var scenarioSessionIDs = []string{
	sessionPartnerReplayID,
	sessionComplianceCopyID,
	sessionSupportHandoffID,
	sessionLaunchDecisionID,
	sessionFraudSweepID,
	sessionRollbackDrillID,
	sessionSettlementRetryID,
	sessionSettlementWorkerID,
	sessionReleaseTrainID,
	sessionDocsRefreshID,
	sessionChargebackWatchID,
	sessionIncidentReviewID,
}
