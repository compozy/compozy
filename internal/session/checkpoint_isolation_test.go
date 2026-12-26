package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func emptyCheckoutProcesses(context.Context) (sessionprocess.Snapshot, error) {
	return sessionprocess.Snapshot{Supported: true}, nil
}

func newIsolationHarness(t *testing.T) *profileMoveHarness {
	t.Helper()
	h := newProfileMoveHarness(t)
	WithSessionCheckpoints(CheckpointDependencies{
		Config: h.cfg.Session.Checkpoints, History: h.db, Recovery: h.db, LiveProcesses: emptyCheckoutProcesses,
	})(h.manager)
	return h
}

func archiveCheckoutSubagent(t *testing.T, h *profileMoveHarness, child *Info) {
	t.Helper()
	registerSubagentDeleteTree(t, h, child)
	if _, _, err := h.db.FinalizeSubagent(t.Context(), store.SubagentFinalize{
		ID: child.ID, Status: store.SubagentStatusCompleted, SettledAt: child.UpdatedAt,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.manager.Archive(t.Context(), h.workspaceID, child.ID); err != nil {
		t.Fatal(err)
	}
}

func initIsolationCheckout(t *testing.T, root string) {
	t.Helper()
	checkpointGit(t, root, "init", "--quiet")
	// Pin an empty excludes file so the operator's global Git config cannot change capture results.
	checkpointWrite(t, root, ".git/test-excludes", "")
	checkpointGit(t, root, "config", "core.excludesFile", filepath.Join(root, ".git", "test-excludes"))
	checkpointWrite(t, root, "tracked.txt", "initial\n")
	checkpointGit(t, root, "add", "tracked.txt")
	checkpointGit(t, root, "-c", "user.name=Checkpoint", "-c", "user.email=test@example.com",
		"-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "initial")
}

func requireCheckoutConflict(t *testing.T, m *Manager, sid, root string, since time.Time, want string) {
	t.Helper()
	conflicts, hidden, err := m.checkCheckoutIsolation(t.Context(), sid, root, since, CheckpointAccess{
		CanReadSession: func(string) bool { return true },
	})
	if err != nil || hidden {
		t.Fatalf("unexpected hidden conflict or failure, hidden = %t, error = %v", hidden, err)
	}
	if want == "" && len(conflicts) == 0 {
		return
	}
	if want == "" || len(conflicts) != 1 || conflicts[0].SessionID != want {
		t.Fatalf("checkout conflicts = %+v, want %q", conflicts, want)
	}
}

func TestCheckpointIsolation(t *testing.T) {
	t.Parallel()
	t.Run("Should isolate a dedicated checkout and unrelated subdirectories", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		root := h.workspace
		for _, name := range []string{"src", "docs"} {
			if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		create := func(cwd, worktree string) *Session {
			t.Helper()
			s, err := h.manager.Create(t.Context(), &CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Worktree: worktree, CWD: cwd,
			})
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		src := create("src", "")
		since := src.Info().CreatedAt
		requireCheckoutConflict(t, h.manager, src.ID, src.CWD, since, "")
		create("docs", "")
		isolated := create("", h.worktrees.add(t, store.DefaultProfileID))
		requireCheckoutConflict(t, h.manager, isolated.ID, isolated.CWD, since, "")
		requireCheckoutConflict(t, h.manager, src.ID, src.CWD, since, "")
		parent := create("", "")
		requireCheckoutConflict(t, h.manager, src.ID, src.CWD, since, parent.ID)
	})

	t.Run("Should refresh archive status independently of cached checkout metadata", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		target := createSession(t, h.harness)
		other := createSession(t, h.harness)
		ctx := t.Context()
		if err := h.manager.Stop(ctx, other.ID); err != nil {
			t.Fatal(err)
		}
		since := h.manager.now().Add(time.Second)
		requireCheckoutConflict(t, h.manager, target.ID, target.CWD, since, other.ID)
		if _, err := h.manager.Archive(ctx, h.workspaceID, other.ID); err != nil {
			t.Fatal(err)
		}
		h.manager.forgetInventoryMetadata(other.ID)
		reads := 0
		h.manager.readSessionMeta = func(path string) (store.SessionMeta, error) {
			if filepath.Base(filepath.Dir(path)) == other.ID {
				reads++
			}
			return store.ReadSessionMeta(path)
		}
		requireCheckoutConflict(t, h.manager, target.ID, target.CWD, since, "")
		requireCheckoutConflict(t, h.manager, target.ID, target.CWD, since, "")
		if reads != 1 {
			t.Fatalf("metadata reads for an unchanged session = %d, want 1", reads)
		}
		if err := h.db.RecordCheckoutActivity(ctx, store.CheckoutActivity{
			SessionID: other.ID, CheckoutRoot: target.CWD, LastTurnAt: since,
		}); err != nil {
			t.Fatal(err)
		}
		requireCheckoutConflict(t, h.manager, target.ID, target.CWD, since, other.ID)
	})

	t.Run("Should match a symlinked checkout and an active descendant", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		alias := filepath.Join(t.TempDir(), "alias")
		if err := os.Symlink(h.workspace, alias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		parent := createSession(t, h.harness)
		since := parent.Info().CreatedAt
		requireCheckoutConflict(t, h.manager, parent.ID, alias, since, "")
		dir := filepath.Join(h.workspace, "nested")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		sibling, err := h.manager.Create(t.Context(), &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, CWD: dir,
		})
		if err != nil {
			t.Fatal(err)
		}
		requireCheckoutConflict(t, h.manager, parent.ID, alias, since, sibling.ID)
	})

	t.Run("Should distinguish a finished subagent write from a later read-only interval", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		parent := createSession(t, h.harness)
		writer := h.stoppedSource(t, "", parent.ID, store.SubagentSpawnRole)
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, parent.CreatedAt, writer.ID)
		archiveCheckoutSubagent(t, h, writer)
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, parent.CreatedAt, writer.ID)
		later := h.manager.now().Add(time.Second)
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, later, "")
		if err := h.db.RecordCheckoutActivity(t.Context(), store.CheckoutActivity{
			SessionID: writer.ID, CheckoutRoot: parent.CWD, LastTurnAt: later, ReadOnlyProven: true,
		}); err != nil {
			t.Fatal(err)
		}
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, later, "")
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, parent.CreatedAt, writer.ID)
		h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
			return sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{{
				Owner: sessionprocess.Owner{SessionID: writer.ID},
				CWD:   parent.CWD,
			}}}, nil
		}
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, later, writer.ID)
	})

	t.Run("Should retain a stopped writer through archive and rebind", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		parent := createSession(t, h.harness)
		writer := createSession(t, h.harness)
		since := parent.Info().CreatedAt
		finish, err := h.manager.beginCheckoutTurn(t.Context(), writer.ID, writer.CWD)
		if err != nil {
			t.Fatal(err)
		}
		finish()
		if err := h.manager.Stop(t.Context(), writer.ID); err != nil {
			t.Fatal(err)
		}
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, since, writer.ID)
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, writer.ID); err != nil {
			t.Fatal(err)
		}
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, since, writer.ID)
		if _, err := h.manager.Unarchive(t.Context(), h.workspaceID, writer.ID); err != nil {
			t.Fatal(err)
		}
		id := h.worktrees.add(t, store.DefaultProfileID)
		if _, err := h.manager.ChangeWorktreeBinding(t.Context(), writer.ID, id, nil); err != nil {
			t.Fatal(err)
		}
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, since, writer.ID)
		requireCheckoutConflict(t, h.manager, parent.ID, parent.CWD, h.manager.now().Add(time.Second), "")
	})

	t.Run(
		"Should refuse a retained process in a previous checkout without disclosing its deleted owner",
		func(t *testing.T) {
			t.Parallel()
			h := newIsolationHarness(t)
			target := createSession(t, h.harness)
			h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
				return sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{{
					Owner: sessionprocess.Owner{SessionID: "deleted"},
					CWD:   target.CWD,
				}}}, nil
			}
			got, hidden, err := h.manager.checkCheckoutIsolation(
				t.Context(),
				target.ID,
				target.CWD,
				target.CreatedAt,
				CheckpointAccess{},
			)
			if err != nil || !hidden || len(got) != 0 {
				t.Fatalf("deleted owner conflicts = %+v, hidden = %t, error = %v", got, hidden, err)
			}
		},
	)

	t.Run(
		"Should require the same workspace, profile and caller authorization for each disclosure",
		func(t *testing.T) {
			t.Parallel()
			h := newIsolationHarness(t)
			foreign, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			foreign.ID, foreign.WorkspaceID, foreign.Name = "ws-nested", "ws-nested", "nested"
			foreign.RootDir = filepath.Join(h.workspace, "nested")
			if err := os.Mkdir(foreign.RootDir, 0o700); err != nil {
				t.Fatal(err)
			}
			h.resolver.upsert(&foreign)
			if err := h.db.InsertWorkspace(t.Context(), workspacepkg.Workspace{
				ID:        foreign.ID,
				RootDir:   foreign.RootDir,
				Name:      foreign.Name,
				CreatedAt: h.manager.now(),
				UpdatedAt: h.manager.now(),
			}); err != nil {
				t.Fatal(err)
			}
			target := createSession(t, h.harness)
			local := createSession(t, h.harness)
			nested, err := h.manager.Create(t.Context(), &CreateOpts{AgentName: "coder", Workspace: foreign.ID})
			if err != nil {
				t.Fatal(err)
			}
			other, err := h.manager.Create(t.Context(), &CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, ProfileID: profileMoveTargetID, Name: "private",
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, authorized := range []bool{false, true} {
				got, hidden, err := h.manager.checkCheckoutIsolation(
					t.Context(),
					target.ID,
					target.CWD,
					target.CreatedAt,
					CheckpointAccess{CanReadSession: func(id string) bool {
						if id == other.ID || id == nested.ID {
							t.Fatal("a foreign session reached the caller's authorization callback")
						}
						return authorized
					}},
				)
				if err != nil || !hidden || (authorized && (len(got) != 1 || got[0].SessionID != local.ID)) ||
					(!authorized && len(got) != 0) {
					t.Fatalf("conflicts = %+v, hidden = %t, error = %v", got, hidden, err)
				}
			}
		},
	)
}

func TestCheckpointChildEvidence(t *testing.T) {
	t.Parallel()
	for _, kind := range []store.LineageKind{store.LineageKindSide, store.LineageKindSpawn} {
		t.Run("Should require affirmative interval evidence for "+string(kind), func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			since := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
			target := checkoutOwner{info: &Info{ID: "parent", WorkspaceID: "ws"}, cwd: root}
			lineage := &store.SessionLineage{Kind: kind, ParentSessionID: target.info.ID}
			if kind == store.LineageKindSpawn {
				lineage.SpawnRole = store.SubagentSpawnRole
			}
			child := checkoutOwner{
				info: &Info{ID: "child", WorkspaceID: "ws", State: StateStopped, Lineage: lineage},
				cwd:  root,
			}
			assertConflict := func(want bool, history []store.CheckoutActivity, processes map[string]bool) {
				t.Helper()
				if got := child.conflictsWith(target, root, since, history, processes); got != want {
					t.Fatalf("conflict = %t, want %t, history = %+v, processes = %+v", got, want, history, processes)
				}
			}
			assertConflict(true, nil, nil)
			history := []store.CheckoutActivity{
				{SessionID: "child", CheckoutRoot: root, LastTurnAt: since.Add(-time.Second)},
			}
			assertConflict(false, history, nil)
			history[0].LastTurnAt = since
			history[0].ReadOnlyProven = true
			assertConflict(false, history, nil)
			child.info.State = StateActive
			child.info.Prompting = true
			assertConflict(true, history, nil)
			child.info.Prompting = false
			assertConflict(false, history, nil)
			child.info.State = StateStopped
			child.info.ArchivedAt = &since
			assertConflict(true, history, map[string]bool{"child": false})
			assertConflict(false, history, nil)
			child.info.ArchivedAt = nil
			history[0].ReadOnlyProven = false
			assertConflict(true, history, nil)
			child.info.ArchivedAt = &since
			assertConflict(true, history, nil)
			child.cwd = t.TempDir()
			assertConflict(true, history, nil)
		})
	}
	t.Run("Should ignore a verdict-only title child without an open writer", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		since := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		target := checkoutOwner{info: &Info{ID: "parent", WorkspaceID: "ws"}, cwd: root}
		title := checkoutOwner{info: &Info{
			ID: "title", WorkspaceID: "ws", State: StateStopped, VerdictOnly: true,
			Lineage: &store.SessionLineage{
				Kind: store.LineageKindSpawn, ParentSessionID: target.info.ID, SpawnRole: SpawnRoleAutoTitle,
			},
		}, cwd: root}
		history := []store.CheckoutActivity{
			{SessionID: "title", CheckoutRoot: root, LastTurnAt: since.Add(time.Second), ReadOnlyProven: true},
		}
		if title.conflictsWith(target, root, since, history, nil) {
			t.Fatal("a stopped verdict-only child blocked the file restore")
		}
		title.info.State = StateActive
		if title.conflictsWith(target, root, since, history, map[string]bool{"title": true}) {
			t.Fatal("a live verdict-only process blocked the file restore")
		}
		history[0].WriterOpen = true
		if !title.conflictsWith(target, root, since, history, nil) {
			t.Fatal("an open writer did not block the file restore")
		}
	})
}

func checkoutRewindRequest(t *testing.T, h *harness, target *Session) ConversationRewindOptions {
	t.Helper()
	ctx := testutil.Context(t)
	for _, prompt := range []string{"keep this request", "discard this request"} {
		stream, err := h.manager.Prompt(ctx, target.ID, prompt)
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
	}
	if err := os.WriteFile(filepath.Join(target.CWD, "after-checkpoint.txt"), []byte("new work"), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := h.manager.TranscriptPage(ctx, target.ID, transcript.PageQuery{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	var message string
	for _, entry := range page.Entries {
		if transcript.UIMessageText(entry.Message) == "discard this request" {
			message = entry.Message.ID
			break
		}
	}
	if message == "" {
		t.Fatal("the second user message is missing")
	}
	preview, err := h.manager.PreviewRewind(ctx, target.ID, PreviewRewindOptions{MessageID: message})
	if err != nil || !preview.FileRestoreEligible || preview.RestorePlanDigest == "" {
		t.Fatalf("isolated preview = %+v, error = %v", preview, err)
	}
	return ConversationRewindOptions{
		MessageID: message, IdempotencyKey: "restore-files", RestoreFiles: true,
		ExpectedRestorePlanDigest: preview.RestorePlanDigest, ExpectedEpoch: preview.TranscriptEpoch,
		ExpectedGeneration: preview.Generation, ExpectedMaxSequence: preview.MaxSequence,
	}
}

func TestCheckpointIsolationRewind(t *testing.T) {
	t.Parallel()

	t.Run("Should omit a hidden owner from list, preview and commit errors", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		target := createSession(t, h.harness)
		ctx := testutil.Context(t)
		opts := checkoutRewindRequest(t, h.harness, target)
		sibling, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Name: "confidential owner", ProfileID: profileMoveTargetID,
		})
		if err != nil {
			t.Fatal(err)
		}
		opts.Access = CheckpointAccess{CanReadSession: func(string) bool { return true }}
		list, err := h.manager.ListCheckpoints(ctx, target.ID, ListCheckpointsOptions{Access: opts.Access})
		if err != nil || list.FileRestoreEligible || list.FileRestoreIneligibleReason != "shared_workspace" ||
			len(list.ConflictingSessions) != 0 || !list.HasHiddenConflicts {
			t.Fatalf("shared list = %+v, error = %v", list, err)
		}
		preview, err := h.manager.PreviewRewind(ctx, target.ID, PreviewRewindOptions{
			MessageID: opts.MessageID, Access: opts.Access,
		})
		if err != nil || preview.FileRestoreEligible || preview.FileRestoreIneligibleReason != "shared_workspace" ||
			len(preview.ConflictingSessions) != 0 || !preview.HasHiddenConflicts || preview.DiscardedMessages == 0 {
			t.Fatalf("shared preview = %+v, error = %v", preview, err)
		}
		_, err = h.manager.RewindConversation(ctx, target.ID, opts)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || refusal.Code != "rewind_shared_workspace" || refusal.Details["has_hidden_conflicts"] != "true" ||
			refusal.Details["visible_conflict_count"] != "0" {
			t.Fatalf("shared checkout error = %#v", err)
		}
		for _, field := range []string{sibling.ID, sibling.Info().Name} {
			if strings.Contains(err.Error(), field) {
				t.Fatalf("shared checkout error exposed %q", field)
			}
			for _, value := range refusal.Details {
				if strings.Contains(value, field) {
					t.Fatalf("shared checkout details exposed %q", field)
				}
			}
		}
		opts.RestoreFiles = false
		opts.ExpectedRestorePlanDigest = ""
		opts.IdempotencyKey = "conversation-only"
		result, err := h.manager.RewindConversation(ctx, target.ID, opts)
		if err != nil || result.DraftText != "discard this request" || result.FilesRestored {
			t.Fatalf("conversation-only rewind = %+v, error = %v", result, err)
		}
		if _, err := os.Stat(filepath.Join(target.CWD, "after-checkpoint.txt")); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("Should finalize a stopped conversation with its missing binding and staged replay", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		id := h.worktrees.add(t, store.DefaultProfileID)
		wt, ok := h.worktrees.get(id)
		if !ok {
			t.Fatal("worktree is missing")
		}
		initIsolationCheckout(t, wt.root)
		ctx := testutil.Context(t)
		target, err := h.manager.Create(ctx, &CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Worktree: id})
		if err != nil {
			t.Fatal(err)
		}
		opts := checkoutRewindRequest(t, h.harness, target)
		if err := os.Rename(wt.root, wt.root+"-offline"); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.RewindConversation(ctx, target.ID, opts); !errors.Is(err, ErrRewindCheckoutUnavailable) {
			t.Fatalf("missing checkout error = %v", err)
		}
		opts.IdempotencyKey = "missing-worktree"
		opts.RestoreFiles = false
		opts.ExpectedRestorePlanDigest = ""
		result, err := h.manager.RewindConversation(ctx, target.ID, opts)
		if err != nil || result.DraftText != "discard this request" || result.FilesRestored {
			t.Fatalf("conversation-only rewind = %+v, error = %v", result, err)
		}
		meta := readMeta(t, target.MetaPath())
		if State(meta.State) != StateStopped || meta.WorktreeIDValue() != id ||
			result.Session.Info().State != StateStopped {
			t.Fatalf(
				"binding = %q, state = %s, result = %+v",
				meta.WorktreeIDValue(),
				meta.State,
				result.Session.Info(),
			)
		}
		retry, err := h.manager.RewindConversation(ctx, target.ID, opts)
		if err != nil || !retry.Replayed || retry.Generation != result.Generation ||
			retry.MaxSequence != result.MaxSequence {
			t.Fatalf("finalized replay = %+v, error = %v", retry, err)
		}
		if err := os.Rename(wt.root+"-offline", wt.root); err != nil {
			t.Fatal(err)
		}
		if _, err := h.manager.Resume(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
		stream, err := h.manager.Prompt(ctx, target.ID, "resume after restore")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, stream)
		replay := h.driver.promptCalls[len(h.driver.promptCalls)-1].Message
		if !strings.Contains(replay, "keep this request") || strings.Contains(replay, "discard this request") {
			t.Fatalf("unexpected replay after worktree recovery = %q", replay)
		}
	})
}
