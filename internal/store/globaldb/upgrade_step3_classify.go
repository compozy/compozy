package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

type stagedExecutionRow struct {
	RunID            string
	ProfileID        string
	WorkspaceID      string
	LoopRunID        string
	Kind             string
	Generation       sql.NullInt64
	NodeID           sql.NullString
	ItemIndex        sql.NullInt64
	CellEpoch        sql.NullInt64
	GoalControlEpoch sql.NullInt64
	Priority         string
	MaxAttempts      int64
	MetadataJSON     sql.NullString
	ClaimToken       sql.NullString
}

type stagedCellStateRow struct {
	LoopRunID    string
	Generation   int64
	NodeID       string
	ItemIndex    int64
	Label        string
	MetadataJSON sql.NullString
	UpdatedAt    string
}

type stagedRetirementRow struct {
	SubjectKind    string
	SubjectID      string
	ProfileID      string
	WorkspaceID    string
	Disposition    string
	Reason         string
	RetiredAt      string
	PreviousStatus string
}

type stagedNodeQuarantineRow struct {
	LoopRunID           string
	WorkspaceID         string
	Generation          int64
	NodeID              string
	ItemIndex           int64
	IsControlPrimary    int
	QuarantineEntryJSON string
	EventID             string
	EventSeq            int64
	EventPayloadJSON    string
	At                  string
}

type stagedNodePauseRow struct {
	LoopRunID        string
	NodeID           string
	PauseActorKind   string
	PauseActorID     string
	PauseReason      string
	PauseRequestedAt string
	UpdatedAt        string
}

type stagedNodePauseCell struct {
	LoopRunID  string
	Generation int64
	NodeID     string
	ItemIndex  int64
}

type stagedRunPauseRow struct {
	LoopRunID   string
	PauseReason string
	ActorKind   string
	ActorID     string
	RequestedAt string
}

type step3Classifier struct {
	ctx             context.Context
	now             string
	snap            *upgradeSourceSnapshot
	baseline        *loopSubstrateBaseline
	executions      []stagedExecutionRow
	copiedIDs       map[string]bool
	activeCoord     map[string]bool
	activeCell      map[string]bool
	cellStates      map[string]stagedCellStateRow
	retirements     []stagedRetirementRow
	nodeQuarantines map[string]*stagedNodeQuarantineRow
	controlPrimary  map[string]bool
	nodePauses      map[string]stagedNodePauseRow
	nodePauseCells  map[string]stagedNodePauseCell
	runPauses       map[string]stagedRunPauseRow
	tasksWithRuns   map[string]bool
}

func executeLoopSubstratePreMigrationStep3(
	ctx context.Context,
	copyDB *sql.DB,
	homeDir, _ string,
) (*UpgradeStep3Baseline, error) {
	status, err := store.Status(ctx, copyDB, MigrationStream())
	if err != nil {
		return nil, fmt.Errorf("globaldb: inspect migration version in Step 3: %w", err)
	}
	if status.Version != loopSubstrateMigrationVersion-1 {
		return &UpgradeStep3Baseline{}, nil
	}
	now := store.FormatTimestamp(time.Now().UTC())
	baseline, err := captureLoopSubstrateBaseline(ctx, copyDB, now)
	if err != nil {
		return nil, err
	}
	snap, err := loadUpgradeSourceSnapshot(ctx, copyDB, now)
	if err != nil {
		return nil, err
	}

	classifier := &step3Classifier{
		ctx:             ctx,
		now:             now,
		snap:            snap,
		baseline:        baseline,
		copiedIDs:       make(map[string]bool),
		activeCoord:     make(map[string]bool),
		activeCell:      make(map[string]bool),
		cellStates:      make(map[string]stagedCellStateRow),
		nodeQuarantines: make(map[string]*stagedNodeQuarantineRow),
		controlPrimary:  make(map[string]bool),
		nodePauses:      make(map[string]stagedNodePauseRow),
		nodePauseCells:  make(map[string]stagedNodePauseCell),
		runPauses:       make(map[string]stagedRunPauseRow),
		tasksWithRuns:   make(map[string]bool),
	}
	if err := classifier.classifyAll(); err != nil {
		return nil, err
	}

	workspaceRoots := make([]string, 0, len(snap.workspaces))
	for _, rootDir := range snap.workspaces {
		workspaceRoots = append(workspaceRoots, rootDir)
	}
	preClaimSources := detectRetiredPreClaimHooks(homeDir, workspaceRoots)
	baseline.PreClaimHookCount = len(preClaimSources)
	baseline.PreClaimHookSources = preClaimSources
	for _, source := range preClaimSources {
		slog.WarnContext(
			ctx,
			"retired.reference_ignored",
			"owner", source,
			"event", upgradeRetiredPreClaimEvent,
			"replacement", "loop.execution.pre_claim",
		)
	}

	if err := classifier.persistContextTables(ctx, copyDB); err != nil {
		return nil, err
	}
	slog.InfoContext(
		ctx,
		"upgrade.migration.step",
		"step", upgradeStepClassify,
		"total_task_runs", baseline.TotalTaskRuns,
		"copied_executions", baseline.CopiedExecutions,
		"quarantined_runs", baseline.QuarantinedRuns,
		"retired_open_runs", baseline.RetiredOpenRuns,
		"copied_cell_states", baseline.CopiedCellStates,
		"pre_claim_hooks", baseline.PreClaimHookCount,
	)
	return &UpgradeStep3Baseline{Data: baseline}, nil
}

func (c *step3Classifier) classifyAll() error {
	for _, run := range c.snap.taskRuns {
		c.tasksWithRuns[run.TaskID] = true
		if err := c.classifyTaskRun(run); err != nil {
			return err
		}
	}
	c.logDanglingLogicalReferences()
	c.classifyParkedCellTasks()
	c.baseline.CopiedExecutions = int64(len(c.executions))
	c.baseline.CopiedCellStates = int64(len(c.cellStates))
	c.baseline.AppendedQuarantineEvts = int64(len(c.nodeQuarantines))
	for id, entry := range c.baseline.SessionQueueRowIDs {
		if entry.InitialExecutionID != "" && c.copiedIDs[entry.InitialExecutionID] {
			entry.BoundToCopiedLoopExec = true
			c.baseline.SessionQueueRowIDs[id] = entry
		}
	}
	return nil
}

func (c *step3Classifier) classifyTaskRun(run upgradeTaskRunRow) error {
	loopRunID := strings.TrimSpace(run.LoopRunID.String)
	if !run.LoopRunID.Valid || loopRunID == "" {
		return c.classifyNonLoopRun(run)
	}
	loopRun, hasLoop := c.snap.loopRuns[loopRunID]
	if !hasLoop {
		c.quarantineRun(run, upgradeLoopRunRow{}, upgradeTaskRow{}, false, upgradeCellIdentity{},
			upgradeQuarantineReasonUnclassified, "missing_loop_run")
		return nil
	}
	c.baseline.PerLoopTokenSums[loopRunID] += run.TokensUsed
	task, hasTask := c.snap.tasks[run.TaskID]
	cell, metaObj, metaErr := parseUpgradeCellIdentity(run.MetadataJSON)
	fallbackCell := resolveFallbackUpgradeCell(cell, task, hasTask)
	if !hasTask {
		c.quarantineRun(run, loopRun, upgradeTaskRow{}, true, fallbackCell,
			upgradeQuarantineReasonUnclassified, "missing_parent_task")
		return nil
	}
	if reason := c.validateRunRow(run, loopRun, task, metaErr); reason != "" {
		c.quarantineRun(run, loopRun, task, true, fallbackCell, upgradeQuarantineReasonUnclassified, reason)
		return nil
	}

	isOpen := isOpenExecutionStatus(run.Status)
	kind, gen, nodeID, itemIdx, cellEpoch, goalEpoch, kindReason := classifyExecutionKindAndCell(run, cell, isOpen)
	if kindReason != "" {
		c.quarantineRun(run, loopRun, task, true, fallbackCell, upgradeQuarantineReasonUnclassified, kindReason)
		return nil
	}

	mapToNodePause, mapToRunPause, quarantined := c.evaluateOpenLoopExecution(
		run, loopRun, task, kind, gen, nodeID, itemIdx, fallbackCell, isOpen,
	)
	if quarantined {
		return nil
	}

	rewrittenMeta, err := rewriteNonTerminalResumeMetadata(normalizeNullableJSON(run.MetadataJSON), metaObj, isOpen)
	if err != nil {
		c.quarantineRun(run, loopRun, task, true, fallbackCell,
			upgradeQuarantineReasonUnclassified, "metadata_rewrite_failed")
		return nil
	}
	c.stageCopiedLoopExecution(
		run, loopRun, task, kind, gen, nodeID, itemIdx, cellEpoch, goalEpoch,
		rewrittenMeta, isOpen, mapToNodePause, mapToRunPause,
	)
	return nil
}

func resolveFallbackUpgradeCell(
	cell upgradeCellIdentity,
	task upgradeTaskRow,
	hasTask bool,
) upgradeCellIdentity {
	if cell.HasCell || !hasTask {
		return cell
	}
	if taskCell, _, err := parseUpgradeCellIdentity(task.MetadataJSON); err == nil && taskCell.HasCell {
		return taskCell
	}
	return cell
}

func (c *step3Classifier) evaluateOpenLoopExecution(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
	kind string,
	gen sql.NullInt64,
	nodeID sql.NullString,
	itemIdx sql.NullInt64,
	fallbackCell upgradeCellIdentity,
	isOpen bool,
) (bool, bool, bool) {
	if !isOpen {
		return false, false, false
	}
	gateReason, nodePause, runPause := evaluateOpenTaskGate(task, run.RunKind, c.snap.tasks, c.snap.gates)
	if gateReason != "" {
		c.quarantineRun(run, loopRun, task, true, fallbackCell, upgradeQuarantineReasonTaskGate, gateReason)
		return false, false, true
	}
	if kind == upgradeRunKindCoordinator {
		if c.activeCoord[loopRun.ID] {
			c.quarantineRun(run, loopRun, task, true, fallbackCell,
				upgradeQuarantineReasonUnclassified, "duplicate_active_coordinator")
			return false, false, true
		}
		c.activeCoord[loopRun.ID] = true
		return nodePause, runPause, false
	}
	if gen.Valid && nodeID.Valid && itemIdx.Valid {
		cellKey := fmt.Sprintf("%s\x00%d\x00%s\x00%d", loopRun.ID, gen.Int64, nodeID.String, itemIdx.Int64)
		if c.activeCell[cellKey] {
			c.quarantineRun(run, loopRun, task, true, fallbackCell,
				upgradeQuarantineReasonUnclassified, "duplicate_active_cell")
			return false, false, true
		}
		c.activeCell[cellKey] = true
	}
	return nodePause, runPause, false
}

func (c *step3Classifier) stageCopiedLoopExecution(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
	kind string,
	gen sql.NullInt64,
	nodeID sql.NullString,
	itemIdx sql.NullInt64,
	cellEpoch sql.NullInt64,
	goalEpoch sql.NullInt64,
	rewrittenMeta sql.NullString,
	isOpen bool,
	mapToNodePause bool,
	mapToRunPause bool,
) {
	claimToken := sql.NullString{}
	if isOpen && run.ClaimToken.Valid {
		claimToken = run.ClaimToken
	}
	if mapToNodePause && nodeID.Valid && gen.Valid && itemIdx.Valid {
		c.recordNodePause(loopRun.ID, gen.Int64, nodeID.String, itemIdx.Int64, task)
	}
	if mapToRunPause {
		c.recordRunPause(loopRun.ID, "task_pause_migrated", "daemon", "upgrade")
	}
	if strings.TrimSpace(run.DesignationGroupID) != "" {
		slog.WarnContext(
			c.ctx,
			upgradeDanglingReferenceEvent,
			"kind", "designation_group_id",
			"run_id", run.ID,
			"loop_run_id", loopRun.ID,
			"designation_group_id", run.DesignationGroupID,
		)
	}
	c.copiedIDs[run.ID] = true
	c.executions = append(c.executions, stagedExecutionRow{
		RunID:            run.ID,
		ProfileID:        loopRun.ProfileID,
		WorkspaceID:      loopRun.WorkspaceID,
		LoopRunID:        loopRun.ID,
		Kind:             kind,
		Generation:       gen,
		NodeID:           nodeID,
		ItemIndex:        itemIdx,
		CellEpoch:        cellEpoch,
		GoalControlEpoch: goalEpoch,
		Priority:         normalizeUpgradePriority(task.Priority),
		MaxAttempts:      normalizeUpgradeMaxAttempts(task.MaxAttempts),
		MetadataJSON:     rewrittenMeta,
		ClaimToken:       claimToken,
	})
}

func (c *step3Classifier) classifyNonLoopRun(run upgradeTaskRunRow) error {
	if !isOpenNonLoopRunStatus(run.Status) {
		c.baseline.TerminalNonLoopRuns++
		return nil
	}
	task, hasTask := c.snap.tasks[run.TaskID]
	profileID := ""
	workspaceID := normalizeUpgradeWorkspace(run.WorkspaceID)
	if hasTask {
		profileID = task.ProfileID
		if workspaceID == "" {
			workspaceID = normalizeUpgradeWorkspace(task.WorkspaceID)
		}
	}
	c.baseline.RetiredOpenRuns++
	c.retirements = append(c.retirements, stagedRetirementRow{
		SubjectKind:    "task_run",
		SubjectID:      run.ID,
		ProfileID:      profileID,
		WorkspaceID:    workspaceID,
		Disposition:    upgradeDispositionRetired,
		Reason:         "non_loop_task_run",
		RetiredAt:      c.now,
		PreviousStatus: run.Status,
	})
	return nil
}

func (c *step3Classifier) validateRunRow(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
	metaErr error,
) string {
	if reason := c.validateRunScope(run, loopRun, task); reason != "" {
		return reason
	}
	return c.validateRunFields(run, loopRun, metaErr)
}

func (c *step3Classifier) validateRunScope(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	task upgradeTaskRow,
) string {
	if strings.TrimSpace(run.ID) == "" {
		return "empty_run_id"
	}
	if !c.snap.profiles[loopRun.ProfileID] {
		return "missing_profile"
	}
	if task.ProfileID != loopRun.ProfileID {
		return "profile_scope_mismatch"
	}
	if normalizeUpgradeWorkspace(task.WorkspaceID) != loopRun.WorkspaceID ||
		normalizeUpgradeWorkspace(run.WorkspaceID) != loopRun.WorkspaceID {
		return "workspace_scope_mismatch"
	}
	if loopRun.WorkspaceID != "" {
		if _, exists := c.snap.workspaces[loopRun.WorkspaceID]; !exists {
			return "missing_workspace"
		}
	}
	return ""
}

func (c *step3Classifier) validateRunFields(
	run upgradeTaskRunRow,
	loopRun upgradeLoopRunRow,
	metaErr error,
) string {
	if !isValidExecutionStatus(run.Status) {
		return "invalid_status"
	}
	if run.Attempt <= 0 || run.RecoveryCount < 0 || run.TokensUsed < 0 {
		return "invalid_counters"
	}
	if run.FailureKind != "" && run.FailureKind != "operator_forced" {
		return "invalid_failure_kind"
	}
	if run.ClaimedByKind.Valid != run.ClaimedByRef.Valid {
		return "invalid_claimed_by"
	}
	if run.ClaimedByKind.Valid && !isValidActorKind(run.ClaimedByKind.String) {
		return "invalid_claimed_by_kind"
	}
	if !isValidOriginKind(run.OriginKind) {
		return "invalid_origin_kind"
	}
	if run.Status == "queued" && run.SessionID.Valid {
		return "queued_with_session"
	}
	if !isValidWorktreeMode(run.ResolvedWorktreeMode) ||
		(run.ResolvedWorktreeMode == "ref") != (run.ResolvedWorktreeRef != "") {
		return "invalid_worktree_state"
	}
	if run.WorktreeID.Valid && !c.snap.worktrees[loopRun.WorkspaceID+"\x00"+run.WorktreeID.String] {
		return "invalid_worktree_reference"
	}
	if metaErr != nil {
		return "invalid_metadata_json"
	}
	return ""
}
