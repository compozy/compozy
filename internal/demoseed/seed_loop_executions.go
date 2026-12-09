package demoseed

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	loopLaunchDoneRunID       = "loopr_northstar_launch_readiness_done"
	loopDocsDoneRunID         = "loopr_northstar_docs_freshness_done"
	loopDocsNoopRunID         = "loopr_northstar_docs_freshness_noop"
	loopLaunchStalledRunID    = "loopr_northstar_launch_readiness_stalled"
	loopSettlementBlockedID   = "loopr_northstar_settlement_blocked"
	loopMarketCanceledRunID   = "loopr_northstar_market_rollout_canceled"
	loopMarketDoneRunID       = "loopr_northstar_market_rollout_done"
	execLaunchAssessID        = "exec_northstar_launch_assess"
	execQuarantineAttempt1ID  = "exec_northstar_quarantine_a1"
	execQuarantineAttempt2ID  = "exec_northstar_quarantine_a2"
	execQuarantineAttempt3ID  = "exec_northstar_quarantine_a3"
	execPostmortemGoalID      = "exec_northstar_postmortem_goal"
	demoExecutionOriginDaemon = "loop-runner"
)

type loopExecutionStory struct {
	ID                  string
	WorkspaceKey        string
	LoopRunID           string
	Kind                execution.Kind
	Generation          int64
	NodeID              string
	ItemIndex           int64
	Attempt             int64
	CellEpoch           int64
	GoalControlEpoch    int64
	Status              execution.Status
	PreviousExecutionID string
	SessionID           string
	Priority            execution.Priority
	ResultJSON          string
	Error               string
	TokensUsed          int64
	StartedAt           time.Time
	EndedAt             time.Time
}

func scenarioLoopExecutions(clock timeline) []loopExecutionStory {
	today := todayLoopExecutions(clock)
	return append(today, historicalLoopExecutions(clock)...)
}

func todayLoopExecutions(clock timeline) []loopExecutionStory {
	launchStart := clock.hoursAgo(5)
	quarantineStart := clock.hoursMinutesAgo(5, 30)
	approvalStart := clock.hoursMinutesAgo(1, 40)

	return []loopExecutionStory{
		{
			ID: "exec_northstar_launch_coord", WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopLaunchDoneRunID, Kind: execution.KindCoordinator,
			Attempt: 1, Status: execution.StatusCompleted, Priority: execution.PriorityHigh,
			ResultJSON: `{"decision":"complete","market":"BR"}`, TokensUsed: 1240,
			StartedAt: launchStart, EndedAt: launchStart.Add(9 * time.Minute),
		},
		{
			ID: execLaunchAssessID, WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopLaunchDoneRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeAssess, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, SessionID: sessionLaunchDecisionID,
			Priority:   execution.PriorityHigh,
			ResultJSON: `{"market":"BR","recommendation":"25% canary","hold":"MX"}`, TokensUsed: 17180,
			StartedAt: launchStart.Add(30 * time.Second), EndedAt: launchStart.Add(6 * time.Minute),
		},
		{
			ID: "exec_northstar_quarantine_lane0", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopFailedRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeBuildBundle, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, Priority: execution.PriorityMedium,
			ResultJSON: `{"bundle":"d-1001"}`, TokensUsed: 3200,
			StartedAt: quarantineStart.Add(2 * time.Minute), EndedAt: quarantineStart.Add(5 * time.Minute),
		},
		{
			ID: execQuarantineAttempt1ID, WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopFailedRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeBuildBundle, ItemIndex: 2, Attempt: 1,
			Status: execution.StatusFailed, Priority: execution.PriorityHigh,
			Error: partnerTimeoutCause + " after 30s", TokensUsed: 5400,
			StartedAt: quarantineStart.Add(2 * time.Minute), EndedAt: quarantineStart.Add(6 * time.Minute),
		},
		{
			ID: execQuarantineAttempt2ID, WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopFailedRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeBuildBundle, ItemIndex: 2, Attempt: 2,
			PreviousExecutionID: execQuarantineAttempt1ID, Status: execution.StatusFailed,
			Priority: execution.PriorityHigh, Error: partnerTimeoutCause + " after 30s", TokensUsed: 5900,
			StartedAt: quarantineStart.Add(10 * time.Minute), EndedAt: quarantineStart.Add(15 * time.Minute),
		},
		{
			ID: execQuarantineAttempt3ID, WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopFailedRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeBuildBundle, ItemIndex: 2, Attempt: 3,
			PreviousExecutionID: execQuarantineAttempt2ID, Status: execution.StatusNeedsAttention,
			SessionID: sessionSettlementWorkerID, Priority: execution.PriorityUrgent,
			Error: "evidence payload failed its declared schema", TokensUsed: 7240,
			StartedAt: quarantineStart.Add(21 * time.Minute), EndedAt: quarantineStart.Add(29 * time.Minute),
		},
		{
			ID: "exec_northstar_settlement_audit", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopApprovalRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeAudit, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, SessionID: sessionPartnerReplayID,
			Priority:   execution.PriorityHigh,
			ResultJSON: `{"batches":47,"drift":0.0,"gap":"14:08-14:30 UTC"}`, TokensUsed: 23880,
			StartedAt: approvalStart.Add(5 * time.Minute), EndedAt: approvalStart.Add(52 * time.Minute),
		},
	}
}

func historicalLoopExecutions(clock timeline) []loopExecutionStory {
	recent := recentHistoricalLoopExecutions(clock)
	return append(recent, olderHistoricalLoopExecutions(clock)...)
}

func recentHistoricalLoopExecutions(clock timeline) []loopExecutionStory {
	ratchetStart := clock.daysHoursAgo(3, 4)
	releaseStart := clock.daysHoursAgo(3, 9)
	docsNoopStart := clock.daysAgo(2)

	return []loopExecutionStory{
		{
			ID: "exec_northstar_docs_noop", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopDocsNoopRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeFlagStale, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, Priority: execution.PriorityLow,
			ResultJSON: `{"stale_pages":0}`, TokensUsed: 910,
			StartedAt: docsNoopStart.Add(time.Minute), EndedAt: docsNoopStart.Add(4 * time.Minute),
		},
		{
			ID: "exec_northstar_market_gen1", WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopMarketDoneRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeReviewMarket, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, Priority: execution.PriorityMedium,
			ResultJSON: `{"market":"BR","score":0.62}`, TokensUsed: 24100,
			StartedAt: ratchetStart.Add(2 * time.Minute), EndedAt: ratchetStart.Add(28 * time.Minute),
		},
		{
			ID: "exec_northstar_market_gen2", WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopMarketDoneRunID, Kind: execution.KindWorker,
			Generation: 2, NodeID: nodeReviewMarket, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, Priority: execution.PriorityMedium,
			ResultJSON: `{"market":"BR","score":0.81}`, TokensUsed: 29800,
			StartedAt: ratchetStart.Add(42 * time.Minute), EndedAt: ratchetStart.Add(69 * time.Minute),
		},
		{
			ID: "exec_northstar_market_gen3", WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopMarketDoneRunID, Kind: execution.KindWorker,
			Generation: 3, NodeID: nodeReviewMarket, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, Priority: execution.PriorityMedium,
			ResultJSON: `{"market":"BR","score":0.94}`, TokensUsed: 30310,
			StartedAt: ratchetStart.Add(82 * time.Minute), EndedAt: ratchetStart.Add(110 * time.Minute),
		},
		{
			ID: "exec_northstar_release_readiness", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopReleaseChildRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeAssess, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, SessionID: sessionReleaseTrainID,
			Priority: execution.PriorityMedium, ResultJSON: `{"candidate":"rc-2026.11.2","ready":true}`,
			TokensUsed: 15900,
			StartedAt:  releaseStart.Add(5 * time.Minute), EndedAt: releaseStart.Add(11 * time.Minute),
		},
		{
			ID: "exec_northstar_release_settlement", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopReleaseSettlementChildRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeAudit, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, Priority: execution.PriorityMedium,
			ResultJSON: `{"partner":"mercadox","drift":0.0}`, TokensUsed: 12980,
			StartedAt: releaseStart.Add(14 * time.Minute), EndedAt: releaseStart.Add(20 * time.Minute),
		},
	}
}

func olderHistoricalLoopExecutions(clock timeline) []loopExecutionStory {
	docsDoneStart := clock.daysAgo(6)
	stalledStart := clock.daysAgo(8)
	canceledStart := clock.daysAgo(9)
	blockedStart := clock.daysAgo(11)
	goalStart := clock.daysAgo(13)

	return []loopExecutionStory{
		{
			ID: "exec_northstar_docs_done", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopDocsDoneRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeFlagStale, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCompleted, SessionID: sessionDocsRefreshID,
			Priority: execution.PriorityLow, ResultJSON: `{"stale_pages":2}`, TokensUsed: 4180,
			StartedAt: docsDoneStart.Add(time.Minute), EndedAt: docsDoneStart.Add(6 * time.Minute),
		},
		{
			ID: "exec_northstar_launch_stalled", WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopLaunchStalledRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeAssess, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusFailed, Priority: execution.PriorityHigh,
			Error: "no progress after retry window", TokensUsed: 26100,
			StartedAt: stalledStart.Add(time.Minute), EndedAt: stalledStart.Add(9 * time.Minute),
		},
		{
			ID: "exec_northstar_market_canceled", WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopMarketCanceledRunID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeSplitMarkets, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusCanceled, Priority: execution.PriorityMedium,
			Error: "canceled by operator", TokensUsed: 7400,
			StartedAt: canceledStart.Add(time.Minute), EndedAt: canceledStart.Add(5 * time.Minute),
		},
		{
			ID: "exec_northstar_settlement_blocked", WorkspaceKey: workspaceKeyPlatform,
			LoopRunID: loopSettlementBlockedID, Kind: execution.KindWorker,
			Generation: 1, NodeID: nodeAudit, ItemIndex: 0, Attempt: 1,
			Status: execution.StatusFailed, Priority: execution.PriorityHigh,
			Error: "partner replay gap 14:08-14:30 UTC", TokensUsed: 12300,
			StartedAt: blockedStart.Add(time.Minute), EndedAt: blockedStart.Add(8 * time.Minute),
		},
		{
			ID: execPostmortemGoalID, WorkspaceKey: workspaceKeyLaunch,
			LoopRunID: loopGoalRunID, Kind: execution.KindGoalSegment,
			Generation: 1, NodeID: nodeWritePostmortem, ItemIndex: 0, Attempt: 1,
			GoalControlEpoch: 1, Status: execution.StatusFailed, SessionID: sessionIncidentReviewID,
			Priority: execution.PriorityHigh,
			Error:    "iteration budget exhausted before mitigation owner confirmed", TokensUsed: 28640,
			StartedAt: goalStart.Add(2 * time.Minute), EndedAt: goalStart.Add(8 * time.Minute),
		},
	}
}

func seedLoopExecutions(
	ctx context.Context,
	db *globaldb.GlobalDB,
	state *scenario,
) (int, error) {
	stories := scenarioLoopExecutions(state.clock)
	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("demo seed: begin loop executions tx: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return
		}
	}()

	for i := range stories {
		story := &stories[i]
		record, err := state.recordFor(story.WorkspaceKey)
		if err != nil {
			return 0, err
		}
		if err := insertDemoLoopExecution(ctx, tx, record.ID, story); err != nil {
			return 0, fmt.Errorf("demo seed: insert loop execution %q: %w", story.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("demo seed: commit loop executions: %w", err)
	}
	committed = true
	return len(stories), nil
}

func insertDemoLoopExecution(
	ctx context.Context,
	tx *sql.Tx,
	workspaceID string,
	story *loopExecutionStory,
) error {
	var (
		generation       any
		nodeID           any
		itemIndex        any
		cellEpoch        any
		goalControlEpoch any
	)
	if story.Kind != execution.KindCoordinator {
		generation = story.Generation
		nodeID = story.NodeID
		itemIndex = story.ItemIndex
		cellEpoch = story.CellEpoch
		if story.Kind == execution.KindGoalSegment {
			goalControlEpoch = story.GoalControlEpoch
		}
	}

	var claimedByKind any
	var claimedByRef any
	var sessionID any
	if story.SessionID != "" {
		claimedByKind = string(actor.KindAgentSession)
		claimedByRef = story.SessionID
		sessionID = story.SessionID
	}

	queuedAt := story.StartedAt.Add(-20 * time.Second)
	claimedAt := story.StartedAt.Add(-10 * time.Second)

	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO loop_executions (
			id, profile_id, workspace_id, loop_run_id, kind,
			generation, node_id, item_index, attempt, cell_epoch, goal_control_epoch,
			status, max_attempts, previous_execution_id,
			claimed_by_kind, claimed_by_ref, session_id,
			origin_kind, origin_ref, priority,
			result_json, error, tokens_used,
			queued_at, claimed_at, started_at, ended_at
		) VALUES (
			?, ?, ?, ?, ?,
			?, ?, ?, ?, ?, ?,
			?, 3, ?,
			?, ?, ?,
			?, ?, ?,
			?, ?, ?,
			?, ?, ?, ?
		)`,
		story.ID, store.DefaultProfileID, workspaceID, story.LoopRunID, string(story.Kind),
		generation, nodeID, itemIndex, story.Attempt, cellEpoch, goalControlEpoch,
		string(story.Status), nullableString(story.PreviousExecutionID),
		claimedByKind, claimedByRef, sessionID,
		string(actor.OriginKindDaemon), demoExecutionOriginDaemon, string(story.Priority),
		nullableString(story.ResultJSON), nullableString(story.Error), story.TokensUsed,
		store.FormatTimestamp(queuedAt), store.FormatTimestamp(claimedAt),
		store.FormatTimestamp(story.StartedAt), store.FormatTimestamp(story.EndedAt),
	)
	return err
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
