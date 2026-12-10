//go:build integration

package demoseed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func TestSeed(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve hook order when local-day offsets are still in the future", func(t *testing.T) {
		t.Parallel()

		clock := newTimeline(time.Date(2026, 7, 27, 8, 0, 0, 0, time.UTC))
		hooks := hookDispatchSummaries(clock)
		if len(hooks) < 2 {
			t.Fatalf("hookDispatchSummaries() returned %d hooks, want at least 2", len(hooks))
		}
		for index := 1; index < len(hooks); index++ {
			if !hooks[index-1].At.Before(hooks[index].At) {
				t.Fatalf("hook timestamps[%d:%d] = %s then %s, want strict order",
					index-1, index, hooks[index-1].At, hooks[index].At)
			}
		}
		if hooks[len(hooks)-1].At.After(clock.Now()) {
			t.Fatalf("latest hook timestamp = %s, want no later than %s", hooks[len(hooks)-1].At, clock.Now())
		}
	})

	t.Run("Should reject a conflicting project before deleting any other project", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		now := time.Date(2026, 7, 27, 20, 0, 0, 0, time.UTC)
		homeDir := filepath.Join(t.TempDir(), "home")
		first, err := Seed(ctx, Options{HomeDir: homeDir, Now: now})
		if err != nil {
			t.Fatalf("Seed(first) error = %v", err)
		}
		// The docs project is cleaned last, so without validation the others would already be gone.
		docsRoot := filepath.Join(homeDir, "workspaces", "northstar-pay", workspaceKeyDocs)
		if err := writeSeedMarker(docsRoot, "someone-elses-project"); err != nil {
			t.Fatalf("writeSeedMarker() error = %v", err)
		}
		_, err = Seed(ctx, Options{HomeDir: homeDir, Replace: true, Now: now})
		if err == nil || !strings.Contains(err.Error(), "does not match") {
			t.Fatalf("Seed(replace) error = %v, want the marker conflict", err)
		}
		db, err := globaldb.OpenGlobalDB(ctx, first.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		defer func() {
			if err := db.Close(context.WithoutCancel(ctx)); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		}()
		if _, err := db.GetWorkspace(ctx, first.WorkspaceIDs[0]); err != nil {
			t.Fatalf("GetWorkspace(first project) after refused replace error = %v", err)
		}
	})

	t.Run("Should roll back only the captures created by a failed write", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		captures := filepath.Join(root, "captures")
		if err := os.Mkdir(captures, 0o755); err != nil {
			t.Fatal(err)
		}
		revised := filepath.Join(captures, "pix-revised.png")
		if err := os.WriteFile(revised, []byte("operator file"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := finishProjectFiles(t.Context(), root, workspaceKeyCheckout)
		if !errors.Is(err, os.ErrExist) {
			t.Fatalf("finishProjectFiles() error = %v, want an existing destination", err)
		}
		if _, err := os.Stat(filepath.Join(captures, "pix-baseline.png")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(baseline) error = %v, want the partial batch removed", err)
		}
		raw, err := os.ReadFile(revised)
		if err != nil || string(raw) != "operator file" {
			t.Fatalf("ReadFile(revised) = %q, %v, want the original content", raw, err)
		}
	})

	for _, fixture := range []struct{ key, file string }{
		{workspaceKeyRisk, riskAlertsFeed},
		{workspaceKeyCheckout, "captures/pix-baseline.png"},
	} {
		t.Run("Should preserve an unowned project file in "+fixture.key, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			now := time.Date(2026, 7, 27, 20, 0, 0, 0, time.UTC)
			homeDir := filepath.Join(t.TempDir(), "home")
			if _, err := Seed(ctx, Options{HomeDir: homeDir, Now: now}); err != nil {
				t.Fatalf("Seed(first) error = %v", err)
			}
			root := filepath.Join(homeDir, "workspaces", "northstar-pay", fixture.key)
			marker, err := readSeedMarker(root)
			if err != nil {
				t.Fatalf("readSeedMarker() error = %v", err)
			}
			marker.Manifest = slices.DeleteFunc(marker.Manifest, func(path string) bool { return path == fixture.file })
			raw, err := json.Marshal(marker)
			if err != nil {
				t.Fatalf("Marshal(marker) error = %v", err)
			}
			if err := os.WriteFile(
				filepath.Join(root, filepath.FromSlash(seedMarkerRelative)),
				raw,
				0o600,
			); err != nil {
				t.Fatalf("WriteFile(marker) error = %v", err)
			}
			_, err = Seed(ctx, Options{HomeDir: homeDir, Replace: true, Now: now})
			if err == nil || !strings.Contains(err.Error(), "unowned project file") {
				t.Fatalf("Seed(replace) error = %v, want the unowned project file refusal", err)
			}
		})
	}

	t.Run("Should persist one coherent scenario and replace it without duplication", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		now := time.Date(2026, 7, 27, 20, 0, 0, 0, time.UTC)
		homeDir := filepath.Join(t.TempDir(), "home")

		first, err := Seed(ctx, Options{HomeDir: homeDir, Now: now})
		if err != nil {
			t.Fatalf("Seed(first) error = %v", err)
		}
		wantExecutions := len(scenarioLoopExecutions(newTimeline(now)))
		if first.Counts.Workspaces != 6 || first.Counts.Sessions != len(first.SessionIDs) ||
			first.Counts.LoopExecutions != wantExecutions ||
			first.Counts.GoalTurns != 2 ||
			first.Counts.Worktrees != 2 {
			t.Fatalf("Seed(first).Counts = %#v, want the complete multi-surface scenario", first.Counts)
		}
		obsoleteFixture := filepath.Join(first.WorkspaceRoot, "obsolete-seed-fixture.md")
		if err := os.WriteFile(obsoleteFixture, []byte("obsolete\n"), 0o644); err != nil {
			t.Fatalf("WriteFile(obsolete fixture) error = %v", err)
		}
		if err := writeSeedMarker(first.WorkspaceRoot, workspaceKeyLaunch); err != nil {
			t.Fatalf("writeSeedMarker(obsolete fixture) error = %v", err)
		}

		if _, err := Seed(ctx, Options{HomeDir: homeDir, Now: now}); !errors.Is(err, ErrScenarioExists) {
			t.Fatalf("Seed(repeat without replace) error = %v, want ErrScenarioExists", err)
		}
		replaced, err := Seed(ctx, Options{HomeDir: homeDir, Replace: true, Now: now.Add(time.Hour)})
		if err != nil {
			t.Fatalf("Seed(replace) error = %v", err)
		}
		checkout := filepath.Join(homeDir, "workspaces", "northstar-pay", workspaceKeyCheckout)
		for _, name := range []string{"pix-baseline.png", "pix-revised.png", "pix-route-incident.png",
			"pix-route-replay.png", "pix-ledger.png", "pix-gates.png"} {
			raw, err := os.ReadFile(filepath.Join(checkout, "captures", name))
			if err != nil {
				t.Fatalf("ReadFile(%s) error = %v", name, err)
			}
			if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
				t.Fatalf("Decode(%s) after replace error = %v", name, err)
			}
		}
		if replaced.WorkspaceID != first.WorkspaceID {
			t.Fatalf("Seed(replace).WorkspaceID = %q, want stable %q", replaced.WorkspaceID, first.WorkspaceID)
		}
		if _, err := os.Stat(obsoleteFixture); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(obsolete fixture) error = %v, want removed by the seed manifest", err)
		}
		replacedAgain, err := Seed(ctx, Options{HomeDir: homeDir, Replace: true, Now: now.Add(2 * time.Hour)})
		if err != nil {
			t.Fatalf("Seed(second replace) error = %v", err)
		}
		if replacedAgain.WorkspaceID != first.WorkspaceID || replacedAgain.Counts != first.Counts {
			t.Fatalf(
				"Seed(second replace) = {workspace: %q, counts: %#v}, want {%q, %#v}",
				replacedAgain.WorkspaceID,
				replacedAgain.Counts,
				first.WorkspaceID,
				first.Counts,
			)
		}

		paths, err := config.ResolveHomePathsFrom(homeDir)
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
			defer cancel()
			if err := db.Close(closeCtx); err != nil {
				t.Errorf("GlobalDB.Close() error = %v", err)
			}
		})

		assertWorkspaceRecords(t, ctx, db, replacedAgain)
		assertLoopExecutionStory(t, ctx, db, replacedAgain.WorkspaceID, replacedAgain.WorkspaceIDs[1])

		assertAutomationStory(t, ctx, db)
		assertLaunchTranscript(t, ctx, paths, replacedAgain.WorkspaceID)
		assertLoopDefinition(t, replacedAgain.WorkspaceRoot)
		assertCompleteSeedSurfaces(t, ctx, db, paths, replacedAgain)
	})

	t.Run("Should resolve an existing workspace through a filesystem alias", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		root := t.TempDir()
		realRoot := filepath.Join(root, "real-workspace")
		if err := os.Mkdir(realRoot, 0o755); err != nil {
			t.Fatalf("Mkdir(real workspace) error = %v", err)
		}
		aliasRoot := filepath.Join(root, "alias-workspace")
		if err := os.Symlink(realRoot, aliasRoot); err != nil {
			t.Fatalf("Symlink(workspace alias) error = %v", err)
		}
		identity, err := compozyworkspace.EnsureIdentity(ctx, realRoot)
		if err != nil {
			t.Fatalf("EnsureIdentity(real workspace) error = %v", err)
		}
		db, err := globaldb.OpenGlobalDB(ctx, filepath.Join(root, "compozy.db"))
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			closeCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
			defer cancel()
			if err := db.Close(closeCtx); err != nil {
				t.Errorf("GlobalDB.Close() error = %v", err)
			}
		})
		workspace := compozyworkspace.Workspace{
			ID: identity.WorkspaceID, Name: "Alias workspace", RootDir: realRoot,
			CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		}
		if err := db.InsertWorkspace(ctx, workspace); err != nil {
			t.Fatalf("InsertWorkspace() error = %v", err)
		}

		resolved, err := lookupExistingWorkspace(ctx, db, workspace.Name, aliasRoot)
		if err != nil {
			t.Fatalf("lookupExistingWorkspace(alias) error = %v", err)
		}
		if resolved.ID != workspace.ID {
			t.Fatalf("lookupExistingWorkspace(alias).ID = %q, want %q", resolved.ID, workspace.ID)
		}
	})

	t.Run("Should refuse to replace an unowned workspace root", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		now := time.Date(2026, 7, 27, 20, 0, 0, 0, time.UTC)
		homeDir := filepath.Join(t.TempDir(), "home")
		story := scenarioWorkspaces(newTimeline(now))[0]
		workspaceRoot := filepath.Join(homeDir, filepath.FromSlash(story.Relative))
		if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(unowned workspace) error = %v", err)
		}
		sentinel := filepath.Join(workspaceRoot, "operator-owned.txt")
		if err := os.WriteFile(sentinel, []byte("keep\n"), 0o644); err != nil {
			t.Fatalf("WriteFile(sentinel) error = %v", err)
		}

		if _, err := Seed(ctx, Options{HomeDir: homeDir, Replace: true, Now: now}); err == nil ||
			!strings.Contains(err.Error(), "refusing to replace unowned workspace root") {
			t.Fatalf("Seed(replace unowned workspace) error = %v, want ownership refusal", err)
		}
		if contents, err := os.ReadFile(sentinel); err != nil || string(contents) != "keep\n" {
			t.Fatalf("ReadFile(sentinel) = %q, %v; want preserved content", contents, err)
		}
	})
}

func assertCompleteSeedSurfaces(
	t *testing.T,
	ctx context.Context,
	db *globaldb.GlobalDB,
	paths config.HomePaths,
	result Result,
) {
	t.Helper()
	if len(result.WorkspaceIDs) != 6 {
		t.Fatalf("WorkspaceIDs = %#v, want six workspaces", result.WorkspaceIDs)
	}
	var runCount int
	readScope := store.ReadScope{ProfileID: store.DefaultProfileID}
	for _, workspaceID := range result.WorkspaceIDs {
		runs, err := db.ListLoopRuns(ctx, looppkg.RunListQuery{
			ReadScope: readScope, WorkspaceID: looppkg.WorkspaceID(workspaceID), Limit: 100,
		})
		if err != nil {
			t.Fatalf("ListLoopRuns(%q) error = %v", workspaceID, err)
		}
		for _, run := range runs {
			if !run.Historical || len(run.Inputs) == 0 {
				t.Fatalf("seeded Loop run %q = %#v, want historical with resolved inputs", run.ID, run)
			}
		}
		runCount += len(runs)
		live := true
		liveRuns, err := db.ListLoopRuns(ctx, looppkg.RunListQuery{
			ReadScope: readScope, WorkspaceID: looppkg.WorkspaceID(workspaceID), Live: &live, Limit: 100,
		})
		if err != nil {
			t.Fatalf("ListLoopRuns(live, %q) error = %v", workspaceID, err)
		}
		if len(liveRuns) != 0 {
			t.Fatalf("ListLoopRuns(live, %q) = %#v, want no historical rows", workspaceID, liveRuns)
		}
	}
	if runCount != result.Counts.LoopRuns {
		t.Fatalf("persisted Loop runs = %d, want count %d", runCount, result.Counts.LoopRuns)
	}
	turns, err := db.ListGoalTurns(ctx, goal.TurnQuery{
		WorkspaceID: looppkg.WorkspaceID(result.WorkspaceID), LoopRunID: loopGoalRunID, Limit: 20,
	})
	if err != nil {
		t.Fatalf("ListGoalTurns() error = %v", err)
	}
	if len(turns.Turns) != 2 {
		t.Fatalf("ListGoalTurns() returned %d turns, want 2: %#v", len(turns.Turns), turns)
	}
	for index, turn := range turns.Turns {
		if turn.SessionID != sessionIncidentReviewID {
			t.Fatalf(
				"ListGoalTurns().Turns[%d].SessionID = %q, want %q",
				index,
				turn.SessionID,
				sessionIncidentReviewID,
			)
		}
	}
	worktrees, err := db.WorktreeStore().List(ctx, result.WorkspaceIDs[1])
	if err != nil {
		t.Fatalf("WorktreeStore.List() error = %v", err)
	}
	if len(worktrees) != len(seedWorktreeFixtures()) {
		t.Fatalf("WorktreeStore.List() = %#v, want every seeded Git worktree", worktrees)
	}
	for index := range worktrees {
		if worktrees[index].State != worktree.StateReady {
			t.Fatalf("worktree %q state = %s, want ready", worktrees[index].Name, worktrees[index].State)
		}
		if _, err := os.Stat(worktrees[index].Path); err != nil {
			t.Fatalf("Stat(seed worktree) error = %v", err)
		}
	}
	assertExportRenameBinding(t, ctx, db, paths, result.WorkspaceIDs[1], worktrees)
	meta, err := store.ReadSessionMeta(store.SessionMetaFile(filepath.Join(paths.SessionsDir, sessionRollbackDrillID)))
	if err != nil {
		t.Fatalf("ReadSessionMeta(checkout engineer) error = %v", err)
	}
	if meta.EffectivePermissionsValue() != approveAll {
		t.Fatalf("checkout engineer permissions = %q, want %q", meta.EffectivePermissionsValue(), approveAll)
	}
}

func assertWorkspaceRecords(t *testing.T, ctx context.Context, db *globaldb.GlobalDB, result Result) {
	t.Helper()
	workspaceRecord, err := db.GetWorkspace(ctx, result.WorkspaceID)
	if err != nil {
		t.Fatalf("GetWorkspace() error = %v", err)
	}
	if workspaceRecord.Name != launchWorkspaceName || workspaceRecord.DefaultAgent != "product-lead" {
		t.Fatalf("GetWorkspace() = %#v, want Northstar Pay with product-lead default", workspaceRecord)
	}
	sessions, err := db.ListSessions(ctx, store.SessionListQuery{
		ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
		WorkspaceID: result.WorkspaceID,
		SessionType: "user",
		Limit:       20,
	})
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if len(sessions) != 12 {
		t.Fatalf(
			"len(ListSessions()) = %d, want 12 launch sessions (scenario, board, tree root, always-on mains)",
			len(sessions),
		)
	}
	for _, sessionRecord := range sessions {
		wantState := "stopped"
		if sessionRecord.WorkspaceID != result.WorkspaceID || sessionRecord.State != wantState {
			t.Fatalf("session %q = %#v, want %s and workspace-scoped", sessionRecord.ID, sessionRecord, wantState)
		}
	}
}

func assertLoopExecutionStory(
	t *testing.T,
	ctx context.Context,
	db *globaldb.GlobalDB,
	launchWorkspaceID string,
	platformWorkspaceID string,
) {
	t.Helper()
	launchExecs, err := db.ListLoopRunExecutions(ctx, loopLaunchDoneRunID)
	if err != nil {
		t.Fatalf("ListLoopRunExecutions(%q) error = %v", loopLaunchDoneRunID, err)
	}
	if len(launchExecs) != 2 {
		t.Fatalf("len(ListLoopRunExecutions(%q)) = %d, want 2", loopLaunchDoneRunID, len(launchExecs))
	}
	assess, err := db.GetExecution(ctx, execLaunchAssessID)
	if err != nil {
		t.Fatalf("GetExecution(%q) error = %v", execLaunchAssessID, err)
	}
	if assess.WorkspaceID != launchWorkspaceID || assess.Status != execution.StatusCompleted ||
		assess.SessionID != sessionLaunchDecisionID || assess.Kind != execution.KindWorker {
		t.Fatalf("GetExecution(%q) = %#v, want completed launch worker bound to %q",
			execLaunchAssessID, assess, sessionLaunchDecisionID)
	}

	quarantineExecs, err := db.ListLoopRunExecutions(ctx, loopFailedRunID)
	if err != nil {
		t.Fatalf("ListLoopRunExecutions(%q) error = %v", loopFailedRunID, err)
	}
	if len(quarantineExecs) != 4 {
		t.Fatalf("len(ListLoopRunExecutions(%q)) = %d, want 4", loopFailedRunID, len(quarantineExecs))
	}
	quarantined, err := db.GetExecution(ctx, execQuarantineAttempt3ID)
	if err != nil {
		t.Fatalf("GetExecution(%q) error = %v", execQuarantineAttempt3ID, err)
	}
	if quarantined.WorkspaceID != platformWorkspaceID || quarantined.Status != execution.StatusNeedsAttention ||
		quarantined.Attempt != 3 || quarantined.PreviousExecutionID != execQuarantineAttempt2ID {
		t.Fatalf("GetExecution(%q) = %#v, want attempt 3 needs_attention linked to %q",
			execQuarantineAttempt3ID, quarantined, execQuarantineAttempt2ID)
	}

	goalExec, err := db.GetExecution(ctx, execPostmortemGoalID)
	if err != nil {
		t.Fatalf("GetExecution(%q) error = %v", execPostmortemGoalID, err)
	}
	if goalExec.Kind != execution.KindGoalSegment || goalExec.Status != execution.StatusFailed ||
		goalExec.SessionID != sessionIncidentReviewID ||
		goalExec.GoalControlEpoch == nil || *goalExec.GoalControlEpoch != 1 {
		t.Fatalf("GetExecution(%q) = %#v, want failed goal_segment epoch 1", execPostmortemGoalID, goalExec)
	}
	if goalExec.ClaimTokenHash != "" {
		t.Fatalf("seeded execution %q carried claim token hash %q, want empty",
			execPostmortemGoalID, goalExec.ClaimTokenHash)
	}
}

func assertAutomationStory(t *testing.T, ctx context.Context, db *globaldb.GlobalDB) {
	t.Helper()
	run, err := db.GetRun(ctx, launchAutomationRun)
	if err != nil {
		t.Fatalf("GetRun() error = %v", err)
	}
	if run.Status != automation.RunCompleted || run.JobID != launchAutomationID || run.Attribution != "recorded" {
		t.Fatalf("GetRun() = %#v, want a recorded completed Brazil canary digest", run)
	}
}

func assertLaunchTranscript(t *testing.T, ctx context.Context, paths config.HomePaths, workspaceID string) {
	t.Helper()
	sessionID := sessionLaunchDecisionID
	reader, err := sessiondb.OpenSessionDBReadOnly(
		ctx,
		store.SessionDBOwner{SessionID: sessionID, WorkspaceID: workspaceID},
		store.SessionDBFile(filepath.Join(paths.SessionsDir, sessionID)),
	)
	if err != nil {
		t.Fatalf("OpenSessionDBReadOnly() error = %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
		defer cancel()
		if err := reader.Close(closeCtx); err != nil {
			t.Errorf("ReadOnlySessionDB.Close() error = %v", err)
		}
	})
	events, err := reader.Query(ctx, store.EventQuery{Limit: 20})
	if err != nil {
		t.Fatalf("ReadOnlySessionDB.Query() error = %v", err)
	}
	if len(events) != 11 {
		t.Fatalf("len(ReadOnlySessionDB.Query()) = %d, want 11", len(events))
	}
	var conclusion string
	for _, persisted := range events {
		event, err := transcript.UnmarshalAgentEvent(persisted.Content)
		if err != nil {
			t.Fatalf("UnmarshalAgentEvent(%q) error = %v", persisted.ID, err)
		}
		if event.Type == "agent_message" && strings.Contains(event.Text, "Recommend Brazil") {
			conclusion = event.Text
		}
	}
	if !strings.Contains(conclusion, "25%") || !strings.Contains(conclusion, "Hold Mexico") {
		t.Fatalf("launch conclusion = %q, want Brazil canary and Mexico hold", conclusion)
	}
}

func assertLoopDefinition(t *testing.T, workspaceRoot string) {
	t.Helper()
	path := filepath.Join(
		workspaceRoot,
		config.DirName,
		config.LoopsDirName,
		loopLaunchReadiness,
		looppkg.DefinitionFileName,
	)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(Loop) error = %v", err)
	}
	definition, err := dsl.Parse(data)
	if err != nil {
		t.Fatalf("dsl.Parse(Loop) error = %v", err)
	}
	resolved, err := looppkg.NewCompiler().Compile(definition)
	if err != nil {
		t.Fatalf("Compiler.Compile(Loop) error = %v", err)
	}
	if resolved.Definition.Meta.Name != loopLaunchReadiness ||
		!strings.Contains(resolved.Definition.Contract.Goal, "rollout decision") {
		t.Fatalf("compiled Loop = %#v, want launch-readiness rollout contract", resolved.Definition)
	}
}

// assertExportRenameBinding keeps a resumed executor in its worktree, not the project checkout.
func assertExportRenameBinding(
	t *testing.T,
	ctx context.Context,
	db *globaldb.GlobalDB,
	paths config.HomePaths,
	workspaceID string,
	worktrees []worktree.Worktree,
) {
	t.Helper()
	path := ""
	for index := range worktrees {
		if worktrees[index].ID == exportRenameWorktreeID {
			path = worktrees[index].Path
		}
	}
	sessions, err := db.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceID, ID: sessionExportRenameID,
		Archive: store.SessionArchiveInclude,
	})
	if err != nil || len(sessions) != 1 || sessions[0].WorktreeID != exportRenameWorktreeID {
		t.Fatalf("export rename session = %#v, %v, want it bound to its worktree", sessions, err)
	}
	meta, err := store.ReadSessionMeta(store.SessionMetaFile(filepath.Join(paths.SessionsDir, sessionExportRenameID)))
	if err != nil {
		t.Fatalf("ReadSessionMeta(export rename) error = %v", err)
	}
	if meta.WorktreeIDValue() != exportRenameWorktreeID || meta.CWDValue() != path {
		t.Fatalf("export rename meta worktree=%q cwd=%q, want %q at %q",
			meta.WorktreeIDValue(), meta.CWDValue(), exportRenameWorktreeID, path)
	}
}
