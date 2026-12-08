package globaldb

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

type upgradeFixtureStableV084 struct {
	upgradeFixtureHome
	AgentMDPath             string
	ActiveDefDigest         string
	WatchDefDigest          string
	GoalBindingWitness      upgradeFixtureGoalBindingWitness
	GoalWitnessDigest       string
	ArchiveTables           []string
	ExpectedLoopTokens      map[string]int64
	RetiredHookSessionID    string
	CoordinatorSessionID    string
	WatchRunID              string
	GoalRunID               string
	PausedRunID             string
	QuarantinedRunID        string
	DeathResumeRunID        string
	MetadataLessCoordRunIDs []string
	TerminalCommandIDs      []string
}

// buildUpgradeFixtureStableV084 materializes Fixture 1 (stable v0.8.4 at schema
// 00236) inside homeDir: compozy.db, bound compozy.db.telemetry.db, clientstate
// window snapshots, config.toml, AGENT.md, and session metadata/hook ledgers.
func buildUpgradeFixtureStableV084(t *testing.T, homeDir string) upgradeFixtureStableV084 {
	t.Helper()

	wsAlphaRoot := filepath.Join(homeDir, "projects", "alpha")
	wsBetaRoot := filepath.Join(homeDir, "projects", "beta")
	for _, dir := range []string{homeDir, wsAlphaRoot, wsBetaRoot} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create stable v0.8.4 fixture dir %q: %v", dir, err)
		}
	}

	configPath := filepath.Join(homeDir, "config.toml")
	writeUpgradeFixtureFile(t, configPath, loadUpgradeFixtureAsset(t, "stable_v084_config.toml"), 0o600)

	agentMDPath := filepath.Join(homeDir, "agents", "legacy-worker", "AGENT.md")
	writeUpgradeFixtureFile(t, agentMDPath, loadUpgradeFixtureAsset(t, "stable_v084_agent.md"), 0o600)

	witness := upgradeFixtureGoalBindingWitness{
		WorkspaceID:                    "ws-alpha",
		LoopRunID:                      "lr-goal-active",
		Handle:                         "goal:primary",
		CheckpointGeneration:           1,
		CheckpointNodeID:               "converge",
		CheckpointItemIndex:            0,
		ExpectedControlEpoch:           2,
		ExpectedCheckpointPhase:        "queued",
		ExpectedTaskRunID:              "run-goal-seg-active",
		ExpectedQueueEntryID:           "q-goal-prompt-2",
		ExpectedPromptID:               "goal-prompt-2",
		ExpectedCheckpointBindingEpoch: 1,
		ExpectedCheckpointSessionID:    "sess-goal-prev",
		ExpectedCheckpointHandle:       "goal:primary",
		ExpectedPromptAttempt:          1,
		ExpectedBindingEpoch:           1,
		ExpectedBindingAttemptID:       "bind-att-1",
		ExpectedBindingSessionID:       "sess-goal-prev",
		ExpectedBindingProfileRef:      "prof-ref-1",
		ExpectedBindingPolicyDigest:    "policy-dig-1",
		ExpectedBindingCreationDigest:  "create-dig-1",
		FailureCode:                    "provider_unavailable",
		PrepareSuccessor:               true,
		SuccessorBindingEpoch:          2,
		SuccessorBindingAttemptID:      "bind-att-2",
		SuccessorSessionID:             "sess-goal-active",
		CreationProfileRef:             "prof-ref-1",
		PolicySpecDigest:               "policy-dig-1",
		SuccessorCreationDigest:        "create-dig-2",
	}
	witnessDigest, err := witness.Digest()
	if err != nil {
		t.Fatalf("compute stable v0.8.4 Goal witness digest: %v", err)
	}

	activeDefJSON, activeDefDigest, activeDefBytes := canonicalUpgradeFixtureLoopSnapshot(
		t,
		"stable_v084_loop_definition_active.json",
	)
	watchDefJSON, watchDefDigest, watchDefBytes := canonicalUpgradeFixtureLoopSnapshot(
		t,
		"stable_v084_loop_definition_watch.json",
	)

	dbPath := filepath.Join(homeDir, GlobalDatabaseName)
	db := openUpgradeFixtureDB(t, dbPath, "00236_schema.sql", 236)
	execUpgradeFixtureSQL(t, db, "stable_v084_seed.sql", map[string]string{
		"__WS_ALPHA_ROOT__":       wsAlphaRoot,
		"__WS_BETA_ROOT__":        wsBetaRoot,
		"__ACTIVE_DEF_DIGEST__":   activeDefDigest,
		"__ACTIVE_DEF_JSON__":     activeDefJSON,
		"__ACTIVE_DEF_BYTES__":    strconv.Itoa(activeDefBytes),
		"__WATCH_DEF_DIGEST__":    watchDefDigest,
		"__WATCH_DEF_JSON__":      watchDefJSON,
		"__WATCH_DEF_BYTES__":     strconv.Itoa(watchDefBytes),
		"__GOAL_WITNESS_DIGEST__": witnessDigest,
	})

	telemetryPath := seedUpgradeFixtureTelemetryDB(t, db, dbPath, []upgradeFixtureTelemetryRow{
		{
			Seq:         1,
			ID:          "ev-v084-task-status",
			ProfileID:   store.DefaultProfileID,
			SessionID:   "sess-standalone-running",
			WorkspaceID: "ws-alpha",
			Type:        "task.status_changed",
			AgentName:   "coder",
			ContentJSON: `{"task_id":"task-standalone-in-progress","from_status":"ready","to_status":"in_progress"}`,
			TaskID:      "task-standalone-in-progress",
			RunID:       "run-standalone-running",
			Summary:     "Task moved to in_progress",
			Timestamp:   "2026-12-08T08:02:00Z",
			Provider:    "claude",
			Outcome:     "info",
		},
		{
			Seq:         2,
			ID:          "ev-v084-coord-spawn",
			ProfileID:   store.DefaultProfileID,
			SessionID:   "sess-coordinator-stored",
			WorkspaceID: "ws-alpha",
			Type:        "coordinator.spawned",
			AgentName:   "coordinator",
			ContentJSON: `{"workflow_id":"wf-fixture","coordinator_session_id":"sess-coordinator-stored"}`,
			Summary:     "Coordinator spawned for workflow",
			Timestamp:   "2026-12-08T08:10:00Z",
			Provider:    "claude",
			Outcome:     "info",
		},
		{
			Seq:         3,
			ID:          "ev-v084-session-created",
			ProfileID:   upgradeFixtureSecondaryProfileID,
			SessionID:   "sess-secondary-profile",
			WorkspaceID: "ws-beta",
			Type:        "session.created",
			AgentName:   "coder",
			ContentJSON: `{"workspace_id":"ws-beta"}`,
			Summary:     "Secondary profile session created",
			Timestamp:   "2026-12-08T09:15:00Z",
			Provider:    "claude",
			Outcome:     "info",
		},
	})
	closeUpgradeFixtureDB(t, db)

	clientStatePath := seedUpgradeFixtureClientState(t, homeDir, []upgradeFixtureClientStateEntry{
		{
			Partition: "ws-alpha",
			Domain:    "window_manager",
			Key:       statekeys.Snapshot(store.DefaultProfileID),
			Value:     buildUpgradeFixtureWindowSnapshot(t, "ws-alpha"),
		},
		{
			Partition: string(windowmanager.UserDesktopWorkspaceID),
			Domain:    "window_manager",
			Key:       statekeys.Snapshot(store.DefaultProfileID),
			Value:     buildUpgradeFixtureWindowSnapshot(t, string(windowmanager.UserDesktopWorkspaceID)),
		},
	})

	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-user-task-policy",
		"ws-alpha",
		store.DefaultProfileID,
		"coder",
		"user",
		"stopped",
	)
	seedUpgradeFixtureHistoricalHookRun(
		t,
		homeDir,
		"sess-user-task-policy",
		"ws-alpha",
		"legacy-task-blocked-audit",
		"task.blocked",
	)
	writeUpgradeFixtureSessionMeta(
		t,
		homeDir,
		"sess-coordinator-stored",
		"ws-alpha",
		store.DefaultProfileID,
		"coordinator",
		"coordinator",
		"stopped",
	)

	return upgradeFixtureStableV084{
		upgradeFixtureHome: upgradeFixtureHome{
			HomeDir:         homeDir,
			DBPath:          dbPath,
			TelemetryDBPath: telemetryPath,
			ClientStatePath: clientStatePath,
			ConfigPath:      configPath,
			SourceVersion:   236,
			Workspaces: map[string]string{
				"ws-alpha": wsAlphaRoot,
				"ws-beta":  wsBetaRoot,
			},
			Profiles: []string{store.DefaultProfileID, upgradeFixtureSecondaryProfileID},
		},
		AgentMDPath:        agentMDPath,
		ActiveDefDigest:    activeDefDigest,
		WatchDefDigest:     watchDefDigest,
		GoalBindingWitness: witness,
		GoalWitnessDigest:  witnessDigest,
		ArchiveTables: []string{
			"tasks",
			"task_runs",
			"task_run_idempotency",
			"task_run_required_capabilities",
			"task_run_preferred_capabilities",
			"task_run_starvation",
			"task_run_reviews",
			"task_blocks",
			"task_block_recurrences",
			"task_dependencies",
			"task_execution_profiles",
			"task_profile_agents",
			"task_profile_capabilities",
			"task_triage_state",
			"task_designation_rollups",
			"task_events",
			"task_run_terminal_commands",
		},
		ExpectedLoopTokens: map[string]int64{
			"lr-active":                  8000,
			"lr-node-states":             1200,
			"lr-paused":                  500,
			"lr-coord-queued-nometadata": 0,
			"lr-coord-leased-nometadata": 0,
			"lr-quarantined-tokens":      6000,
			"lr-watch-retired":           0,
			"lr-goal-active":             3200,
			"lr-beta-secondary":          750,
		},
		RetiredHookSessionID: "sess-user-task-policy",
		CoordinatorSessionID: "sess-coordinator-stored",
		WatchRunID:           "lr-watch-retired",
		GoalRunID:            "lr-goal-active",
		PausedRunID:          "lr-paused",
		QuarantinedRunID:     "lr-quarantined-tokens",
		DeathResumeRunID:     "run-loop-death-resume",
		MetadataLessCoordRunIDs: []string{
			"run-coord-queued-nometadata",
			"run-coord-leased-nometadata",
		},
		TerminalCommandIDs: []string{
			"cmd-loop-stop-req",
			"cmd-coord-queued-admitted",
			"cmd-standalone-beta-admitted",
		},
	}
}
