package session

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func newMoveGateFixture(
	t *testing.T,
	role, phase string,
	live bool,
	options ...Option,
) (*harness, *Session, *globaldb.GlobalDB) {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, append([]Option{WithSessionCatalog(db), WithSessionInputQueueStore(db)}, options...)...)
	registerManagerInputQueueWorkspace(t, db, h)
	target := createSession(t, h)
	if !live {
		if err := h.manager.Stop(t.Context(), target.ID); err != nil {
			t.Fatal(err)
		}
	}
	if role == store.MoveRoleSource && (phase == store.MoveMoved || phase == store.MoveCommitted) && !live {
		if _, err := h.manager.Archive(t.Context(), h.workspaceID, target.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.InsertSessionMove(t.Context(), &store.SessionMove{
		MoveID: "mv_fixture", Protocol: remoteproto.SessionMoveProtocol, SessionID: target.ID,
		WorkspaceID: h.workspaceID, Role: role, Phase: phase, TargetComputerName: "devbox",
		DecisionToken: "receipt-fixture",
	}); err != nil {
		t.Fatal(err)
	}
	return h, target, db
}

func TestManagerMoveWriteGate(t *testing.T) {
	t.Parallel()
	for _, state := range []struct {
		name, role, phase, code string
	}{
		{"Should refuse writes to a moved source", store.MoveRoleSource, store.MoveMoved, "session_moved"},
		{"Should refuse writes to a committed source", store.MoveRoleSource, store.MoveCommitted, "session_moved"},
		{"Should refuse writes to a freezing source", store.MoveRoleSource, store.MoveFreezing, "session_move_in_progress"},
		{"Should refuse writes to an exporting source", store.MoveRoleSource, store.MoveExporting, "session_move_in_progress"},
		{"Should refuse writes to a prepared target", store.MoveRoleTarget, store.MovePrepared, "session_move_in_progress"},
		{"Should refuse writes to a preparing target", store.MoveRoleTarget, store.MovePreparing, "session_move_in_progress"},
	} {
		t.Run(state.name, func(t *testing.T) {
			t.Parallel()
			h, target, _ := newMoveGateFixture(t, state.role, state.phase, false)
			ctx, id, workspace := t.Context(), target.ID, h.workspaceID
			m := h.manager
			for _, entry := range []struct {
				name string
				call func() error
			}{
				{"Should refuse prompt", func() error { _, err := m.Prompt(ctx, id, "message"); return err }},
				{"Should refuse resume", func() error { _, err := m.Resume(ctx, id); return err }},
				{"Should refuse unarchive", func() error { _, err := m.Unarchive(ctx, workspace, id); return err }},
				{"Should refuse continue", func() error {
					_, err := m.ContinueSession(ctx, ContinueSessionOpts{
						SourceSessionID: id, WorkspaceID: workspace, AgentName: "coder", IdempotencyKey: "continue",
					})
					return err
				}},
				{"Should refuse rewind", func() error {
					_, err := m.RewindConversation(ctx, id, ConversationRewindOptions{
						MessageID: "message-1", IdempotencyKey: "rewind",
					})
					return err
				}},
				{"Should refuse spawn", func() error { _, err := m.Spawn(ctx, &SpawnOpts{ParentSessionID: id}); return err }},
				{"Should refuse opening a side chat", func() error {
					_, err := m.OpenSide(ctx, OpenSideOpts{
						SourceSessionID: id, WorkspaceID: workspace, Message: "question", IdempotencyKey: "side",
					})
					return err
				}},
				{"Should refuse runtime changes", func() error { _, err := m.ClearRuntimeSelection(ctx, id, 0); return err }},
				{"Should refuse binding", func() error { _, err := m.ChangeWorktreeBinding(ctx, id, "wt_new", nil); return err }},
				{"Should refuse unbinding", func() error { _, err := m.ChangeWorktreeBinding(ctx, id, "", nil); return err }},
				{"Should refuse Later", func() error { _, err := m.MoveToLater(ctx, workspace, id, LaterRequest{}); return err }},
				{"Should refuse resume from Later", func() error { _, err := m.ResumeFromLater(ctx, workspace, id, false); return err }},
				{"Should refuse compaction", func() error { _, _, err := m.RequestCompaction(ctx, id); return err }},
				{"Should refuse agent command invocation", func() error {
					_, err := m.RequestAgentCommand(ctx, id, AgentCommandRequest{
						Name:              "deploy",
						AllowUnadvertised: true,
						Caller:            PromptCaller{Kind: "human", ID: "operator", Source: "http"},
					})
					return err
				}},
				{"Should refuse queue replace", func() error { _, err := m.ReplacePendingInput(ctx, id, "entry", ReplacePendingInputOpts{}); return err }},
				{"Should refuse queue promote", func() error {
					_, err := m.PromotePendingInputToSteer(ctx, id, "entry", PromotePendingInputOpts{})
					return err
				}},
				{"Should refuse queue cancel", func() error { _, err := m.CancelQueuedPrompt(ctx, id, "entry"); return err }},
				{"Should refuse queue clear", func() error {
					_, err := m.ClearPendingInputs(ctx, id, PromptCaller{Kind: "operator", ID: "op", Source: "cli"})
					return err
				}},
				{"Should refuse move to profile", func() error {
					_, err := m.MoveToProfile(ctx, MoveToProfileOpts{SessionID: id, TargetProfileID: "other"})
					return err
				}},
				{"Should refuse Goal start", func() error {
					_, err := m.SendPrompt(ctx, id, SendPromptOpts{Message: "/goal set objective", AllowCommands: true})
					return err
				}},
				{"Should refuse task claims and second moves at their admission seam", func() error {
					_, unlock, err := m.GuardSessionMoveWrite(ctx, id)
					if unlock != nil {
						unlock()
					}
					return err
				}},
				{"Should refuse archive", func() error { _, err := m.Archive(ctx, workspace, id); return err }},
			} {
				t.Run(entry.name, func(t *testing.T) {
					t.Parallel()
					err := entry.call()
					if MoveErrorCode(err) != state.code {
						t.Fatalf("error = %v, want %s", err, state.code)
					}
					if state.code == "session_moved" {
						moved, ok := errors.AsType[*ErrSessionMoved](err)
						if !ok || moved.Computer != "devbox" {
							t.Fatalf("moved location = %#v, want devbox", moved)
						}
					}
				})
			}
			if state.role == store.MoveRoleTarget {
				if _, err := m.ForkSession(ctx, ForkSessionOpts{
					SourceSessionID: id, WorkspaceID: workspace, IdempotencyKey: "fork",
				}); !errors.Is(err, ErrSessionMoveInProgress) {
					t.Fatalf("prepared fork error = %v", err)
				}
			}
			if _, err := m.History(ctx, id, store.EventQuery{}); err != nil {
				t.Fatalf("History rejected a stopped session: %v", err)
			}
		})
	}
}

func TestManagerMoveQueueDispatch(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{store.MoveMoved, store.MoveCommitted, store.MoveFreezing, store.MoveExporting} {
		t.Run("Should keep queued input untouched in "+phase, func(t *testing.T) {
			t.Parallel()
			h, target, _ := newMoveGateFixture(t, store.MoveRoleSource, phase, true)
			ctx := t.Context()
			_, _, err := h.manager.inputQueue.Enqueue(
				ctx,
				inputqueue.InputRequest{SessionID: target.ID, Text: "kept in queue"},
			)
			if err != nil {
				t.Fatal(err)
			}
			h.manager.startNextQueuedInputPrompt(target.ID)
			inputs, err := h.manager.inputQueue.List(ctx, target.ID)
			if err != nil || len(inputs) != 1 || inputs[0].Status != store.SessionInputQueueStatusQueued ||
				len(managerPromptCalls(h)) != 0 {
				t.Fatalf("gated queue = %#v, prompt calls = %d, error = %v", inputs, len(managerPromptCalls(h)), err)
			}
		})
	}
}

func TestManagerMoveDeleteAndStop(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the move receipt after deleting transcript and metadata", func(t *testing.T) {
		t.Parallel()
		h, target, db := newMoveGateFixture(t, store.MoveRoleSource, store.MoveMoved, false)
		ctx := t.Context()
		for _, path := range []string{target.DBPath(), filepath.Join(filepath.Dir(target.DBPath()), "meta.json")} {
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.manager.Delete(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{target.DBPath(), filepath.Join(filepath.Dir(target.DBPath()), "meta.json")} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("deleted session file %s: %v", path, err)
			}
		}
		receipt, found, err := db.SessionMove(ctx, "mv_fixture")
		if err != nil || !found || receipt.DecisionToken != "receipt-fixture" {
			t.Fatalf("retained move receipt = %#v, %t, %v", receipt, found, err)
		}
	})
	t.Run("Should refuse delete during export", func(t *testing.T) {
		t.Parallel()
		h, target, _ := newMoveGateFixture(t, store.MoveRoleSource, store.MoveExporting, false)
		if err := h.manager.Delete(t.Context(), target.ID); !errors.Is(err, ErrSessionMoveInProgress) {
			t.Fatalf("delete exporting session = %v", err)
		}
	})
	t.Run("Should cancel a pending move before stopping its session", func(t *testing.T) {
		t.Parallel()
		h, target, _ := newMoveGateFixture(t, store.MoveRoleSource, store.MovePending, true)
		var canceled string
		h.manager.SetPendingMoveStop(func(_ context.Context, move store.SessionMove) error {
			canceled = move.MoveID
			return nil
		})
		if err := h.manager.Stop(t.Context(), target.ID); err != nil || canceled != "mv_fixture" {
			t.Fatalf("stop pending session = %v, canceled move = %q", err, canceled)
		}
	})
}

func TestManagerMoveCatalogVisibility(t *testing.T) {
	t.Parallel()
	t.Run("Should hide the prepared session before paging, search, and board totals", func(t *testing.T) {
		t.Parallel()
		h, target, _ := newMoveGateFixture(t, store.MoveRoleTarget, store.MovePrepared, false)
		ctx := t.Context()
		show := createSession(t, h)
		if err := h.manager.Stop(ctx, show.ID); err != nil {
			t.Fatal(err)
		}
		visible, err := h.manager.ListAll(ctx)
		if err != nil || len(visible) != 1 || visible[0].ID != show.ID {
			t.Fatalf("ListAll = %#v, %v", visible, err)
		}
		for _, query := range []ListQuery{
			{}, {Search: "session"}, {Columns: []string{"done"}},
		} {
			query.WorkspaceID = h.workspaceID
			query.ReadScope = store.ReadScope{ProfileID: store.DefaultProfileID}
			query.Limit = 1
			page, err := h.manager.ListPage(ctx, query)
			if err != nil || len(page.Sessions) != 1 || page.Sessions[0].ID != show.ID || page.Total != 1 ||
				page.HasMore {
				t.Fatalf("prepared list page = %#v, %v", page, err)
			}
		}
		info, err := h.manager.Status(ctx, target.ID)
		if err != nil || info.ComputerMove == nil || info.ComputerMove.Phase != store.MovePrepared {
			t.Fatalf("prepared move status = %#v, %v", info, err)
		}
	})
}

func TestManagerMovedMonitorWake(t *testing.T) {
	t.Parallel()
	t.Run("Should log the receipt id when dropping a moved session wake", func(t *testing.T) {
		t.Parallel()
		logs := newCaptureLogHandler()
		h, target, _ := newMoveGateFixture(t, store.MoveRoleSource, store.MoveMoved, false, WithLogger(slog.New(logs)))
		_, release, err := h.manager.GuardMonitorMoveWake(t.Context(), target.ID)
		if release != nil {
			release()
		}
		moved, ok := errors.AsType[*ErrSessionMoved](err)
		if !ok || moved.MoveID != "mv_fixture" {
			t.Fatalf("move wake refusal = %v", err)
		}
		record, found := logs.FindByMessage("session: monitor wake dropped after move")
		if !found || record.Attrs["move_id"] != "mv_fixture" {
			t.Fatalf("move wake log = %#v", record)
		}
	})
}

// Invariant: boot preserves the durable checkpoint and does not resume a gated source.
// Owner: session manager; canonical move-gate suite.
func TestManagerMoveBootResume(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{store.MoveMoved, store.MoveCommitted, store.MoveFreezing, store.MoveExporting} {
		t.Run("Should preserve the restart checkpoint without resuming a source in "+phase, func(t *testing.T) {
			t.Parallel()
			db := openManagerInputQueueStore(t)
			h := newHarness(
				t,
				WithSessionCatalog(db),
				WithSessionInputQueueStore(db),
				WithSessionPromptAdmissionStore(db),
				WithDaemonShutdownTurnGrace(daemonShutdownTurnTerminalGrace),
			)
			registerManagerInputQueueWorkspace(t, db, h)
			target := createSession(t, h)
			ctx := t.Context()
			h.driver.promptHook = restartPromptUntilProcessExit(t)
			stream, err := h.manager.Prompt(ctx, target.ID, "interrupted move fixture")
			if err != nil {
				t.Fatal(err)
			}
			if err := h.manager.PrepareDaemonShutdown(ctx, true); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.StopWithCause(ctx, target.ID, CauseShutdown, "daemon restart"); err != nil {
				t.Fatal(err)
			}
			collectEvents(t, stream)
			meta, err := h.manager.readMetaWithContext(ctx, target.ID)
			if err != nil {
				t.Fatal(err)
			}
			checkpoint, found, err := h.manager.pendingRestartCheckpoint(ctx, &meta)
			if err != nil || !found || checkpoint.TurnID == "" {
				t.Fatalf("expected pending restart checkpoint, got %#v, %t, %v", checkpoint, found, err)
			}
			if err := db.InsertSessionMove(ctx, &store.SessionMove{
				MoveID: "mv_boot", Protocol: remoteproto.SessionMoveProtocol, SessionID: target.ID,
				Role: store.MoveRoleSource, Phase: phase,
			}); err != nil {
				t.Fatal(err)
			}
			if resumed, err := h.manager.ResumeInterruptedSession(ctx, target.ID); resumed || err != nil {
				t.Fatalf("restart continuation = %t, %v", resumed, err)
			}
			maintained, found, err := h.manager.pendingRestartCheckpoint(ctx, &meta)
			if err != nil || !found || maintained.TurnID != checkpoint.TurnID {
				t.Fatalf("restart checkpoint changed during move: %#v, %t, %v", maintained, found, err)
			}
			if _, live := h.manager.Get(target.ID); live {
				t.Fatal("boot resumed a gated source")
			}
		})
	}
}
