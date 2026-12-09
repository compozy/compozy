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

type copiedPreviousRunRef struct {
	RunID         string
	PreviousRunID string
}

type stagedTranslatedTerminalCommand struct {
	RunID      string
	IntentJSON string
}

type step3Classifier struct {
	ctx               context.Context
	now               string
	tx                *sql.Tx
	snap              *upgradeSourceSnapshot
	baseline          *loopSubstrateBaseline
	executions        []stagedExecutionRow
	terminalCommands  []stagedTranslatedTerminalCommand
	copiedIDs         map[string]bool
	copiedPrevRefs    []copiedPreviousRunRef
	activeCoord       map[string]bool
	activeCell        map[string]bool
	cellStates        map[string]stagedCellStateRow
	retirements       []stagedRetirementRow
	nodeQuarantines   map[string]*stagedNodeQuarantineRow
	controlPrimary    map[string]bool
	nodePauses        map[string]stagedNodePauseRow
	nodePauseCells    map[string]stagedNodePauseCell
	runPauses         map[string]stagedRunPauseRow
	tasksWithRuns     map[string]bool
	allocatedEventIDs map[string]bool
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

	workspaceSpecs := make([]upgradeWorkspaceRootSpec, 0, len(snap.workspaces))
	for _, spec := range snap.workspaces {
		workspaceSpecs = append(workspaceSpecs, spec)
	}
	preClaimCount, preClaimSources := detectRetiredPreClaimHooks(homeDir, workspaceSpecs)
	baseline.PreClaimHookCount = preClaimCount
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

	classifier := &step3Classifier{
		ctx:               ctx,
		now:               now,
		snap:              snap,
		baseline:          baseline,
		copiedIDs:         make(map[string]bool),
		activeCoord:       make(map[string]bool),
		activeCell:        make(map[string]bool),
		cellStates:        make(map[string]stagedCellStateRow),
		nodeQuarantines:   make(map[string]*stagedNodeQuarantineRow),
		controlPrimary:    make(map[string]bool),
		nodePauses:        make(map[string]stagedNodePauseRow),
		nodePauseCells:    make(map[string]stagedNodePauseCell),
		runPauses:         make(map[string]stagedRunPauseRow),
		tasksWithRuns:     make(map[string]bool),
		allocatedEventIDs: make(map[string]bool),
	}
	if err := classifier.classifyAndPersistContextTables(ctx, copyDB); err != nil {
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

func (c *step3Classifier) classifyTaskRunsBatched(ctx context.Context, tx *sql.Tx) error {
	var cursor upgradeTaskRunBatchCursor
	for {
		batch, next, err := loadUpgradeTaskRunBatch(ctx, tx, cursor, upgradeTaskRunBatchSize)
		if err != nil {
			return err
		}
		for i := range batch {
			run := batch[i]
			c.tasksWithRuns[run.TaskID] = true
			if err := c.classifyTaskRun(run); err != nil {
				return err
			}
		}
		if err := c.flushBatchExecutionAndRetirementRows(ctx, tx); err != nil {
			return err
		}
		if len(batch) < upgradeTaskRunBatchSize {
			break
		}
		cursor = next
	}
	c.logDanglingPreviousRuns()
	c.classifyParkedCellTasks()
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

	var stagedCmd *stagedTranslatedTerminalCommand
	if legacyCmd, hasCmd := c.snap.terminalCommands[run.ID]; hasCmd {
		canonicalIntent, cmdErr := translateAndValidateLegacyTerminalCommand(
			&legacyCmd, loopRun.ID, loopRun.ProfileID, loopRun.WorkspaceID,
		)
		if cmdErr != nil {
			c.quarantineRun(
				run, loopRun, task, true, fallbackCell,
				upgradeQuarantineReasonUnclassified, "invalid_terminal_command",
			)
			return nil
		}
		stagedCmd = &stagedTranslatedTerminalCommand{RunID: run.ID, IntentJSON: canonicalIntent}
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
	if stagedCmd != nil {
		c.terminalCommands = append(c.terminalCommands, *stagedCmd)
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
			upgradeLoopRunIDField, loopRun.ID,
			"designation_group_id", run.DesignationGroupID,
		)
	}
	if run.SessionID.Valid && strings.TrimSpace(run.SessionID.String) != "" &&
		!c.snap.sessions[run.SessionID.String] {
		slog.WarnContext(
			c.ctx, upgradeDanglingReferenceEvent,
			"kind", "session_id", "run_id", run.ID, "session_id", run.SessionID.String,
		)
	}
	if run.PreviousRunID.Valid && strings.TrimSpace(run.PreviousRunID.String) != "" {
		c.copiedPrevRefs = append(c.copiedPrevRefs, copiedPreviousRunRef{
			RunID:         run.ID,
			PreviousRunID: run.PreviousRunID.String,
		})
	}
	c.copiedIDs[run.ID] = true
	c.baseline.CopiedExecutions++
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
