package session

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestCheckoutProcessIsolation(t *testing.T) {
	t.Parallel()

	t.Run("Should ignore an unrelated process in the parent directory only", func(t *testing.T) {
		t.Parallel()
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		writer := store.CheckoutWriter{SessionID: "source", CheckoutRoot: root}
		processes := []sessionprocess.Process{{CWD: filepath.Dir(root)}}
		if _, hidden := checkoutProcessOwners(
			root,
			checkoutOwner{},
			processes,
		); hidden ||
			writerHasProcess(writer, processes) {
			t.Fatal("a parent directory process blocked this checkout")
		}
		processes[0].Owner.SessionID = writer.SessionID
		if !writerHasProcess(writer, processes) {
			t.Fatal("a known writer escaped recovery after it changed directory")
		}
		for _, cwd := range []string{"", root, filepath.Join(root, "child")} {
			processes[0] = sessionprocess.Process{CWD: cwd}
			if _, hidden := checkoutProcessOwners(
				root,
				checkoutOwner{},
				processes,
			); !hidden ||
				!writerHasProcess(writer, processes) {
				t.Fatalf("unresolved or overlapping process in %q did not block recovery", cwd)
			}
		}
	})

	t.Run("Should distinguish an unrelated parent process from a retained target process", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		target := createSession(t, h.harness)
		var process sessionprocess.Process
		process.CWD = filepath.Dir(target.CWD)
		h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
			return sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{process}}, nil
		}
		opts := checkoutRewindRequest(t, h.harness, target)
		process.Owner.SessionID = target.ID
		preview := checkpointPreviewFor(t, h.manager, target.ID, opts.MessageID)
		if preview.FileRestoreEligible || !preview.HasHiddenConflicts || len(preview.ConflictingSessions) != 0 {
			t.Fatalf("retained parent process preview = %+v", preview)
		}
		_, err := h.manager.RewindConversation(t.Context(), target.ID, opts)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || refusal.Code != "rewind_shared_workspace" || target.Info().State != StateActive {
			t.Fatalf("retained parent process did not block before stop: %v", err)
		}
		requireCheckpointFile(t, target.CWD, "after-checkpoint.txt", "new work")
	})

	t.Run("Should retain the process scan failure in the daemon log only", func(t *testing.T) {
		t.Parallel()
		var log strings.Builder
		m := &Manager{logger: slog.New(slog.NewTextHandler(&log, nil)), checkpoints: &checkpointServices{
			liveProcesses: func(context.Context) (sessionprocess.Snapshot, error) {
				return sessionprocess.Snapshot{}, context.DeadlineExceeded
			},
		}}
		owners, hidden := m.checkoutProcesses(t.Context(), t.TempDir(), checkoutOwner{})
		if len(owners) != 0 || !hidden || !strings.Contains(log.String(), context.DeadlineExceeded.Error()) {
			t.Fatalf("owners = %v, hidden = %t, log = %q", owners, hidden, log.String())
		}
		if _, err := m.scanCheckoutProcesses(t.Context()); !errors.Is(err, context.DeadlineExceeded) ||
			!strings.Contains(err.Error(), "scan checkout processes") {
			t.Fatalf("process scan cause = %v", err)
		}
		m.checkpoints.liveProcesses = emptyCheckoutProcesses
		if snapshot, err := m.scanCheckoutProcesses(t.Context()); err != nil || !snapshot.Supported {
			t.Fatalf("successful scan = %+v, %v", snapshot, err)
		}
	})

	t.Run("Should hide triage owners before and after stop even with read access", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		ctx := testutil.Context(t)
		target := createSession(t, h.harness)
		triage, err := h.manager.Create(ctx, &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeTriage,
		})
		if err != nil {
			t.Fatal(err)
		}
		assertHidden := func() {
			t.Helper()
			access := CheckpointAccess{CanReadSession: func(id string) bool {
				t.Fatalf("triage owner %q reached the caller", id)
				return true
			}}
			conflicts, hidden, err := h.manager.checkCheckoutIsolation(
				ctx,
				target.ID,
				target.CWD,
				target.CreatedAt,
				access,
			)
			if err != nil || !hidden || len(conflicts) != 0 {
				t.Fatalf("triage conflicts = %+v, hidden = %t, error = %v", conflicts, hidden, err)
			}
		}
		assertHidden()
		if err := h.manager.Stop(ctx, triage.ID); err != nil {
			t.Fatal(err)
		}
		assertHidden()
	})

	t.Run("Should refuse restore when the process scan is incomplete", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		target := createSession(t, h.harness)
		opts := checkoutRewindRequest(t, h.harness, target)
		h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
			return sessionprocess.Snapshot{Supported: true, Incomplete: true}, nil
		}
		preview := checkpointPreviewFor(t, h.manager, target.ID, opts.MessageID)
		if preview.FileRestoreEligible || !preview.HasHiddenConflicts || len(preview.ConflictingSessions) != 0 {
			t.Fatalf("incomplete preview = %+v", preview)
		}
		_, err := h.manager.RewindConversation(t.Context(), target.ID, opts)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || refusal.Code != "rewind_shared_workspace" || refusal.Details["has_hidden_conflicts"] != "true" {
			t.Fatalf("incomplete restore = %v", err)
		}
		if target.Info().State != StateActive {
			t.Fatal("the incomplete scan stopped the active session")
		}
		requireCheckpointFile(t, target.CWD, "after-checkpoint.txt", "new work")
	})

	t.Run("Should refuse an external watcher without disclosing process details", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		target := createSession(t, h.harness)
		ctx := testutil.Context(t)
		watcher := sessionprocess.Process{PID: 7654321, CWD: t.TempDir(), Command: "private-watcher"}
		h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
			return sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{watcher}}, nil
		}
		opts := checkoutRewindRequest(t, h.harness, target)
		watcher.CWD = filepath.Join(target.CWD, "watcher")
		if err := os.Mkdir(watcher.CWD, 0o700); err != nil {
			t.Fatal(err)
		}
		preview, err := h.manager.PreviewRewind(ctx, target.ID, PreviewRewindOptions{MessageID: opts.MessageID})
		if err != nil || preview.FileRestoreEligible || preview.FileRestoreIneligibleReason != "shared_workspace" ||
			!preview.HasHiddenConflicts || len(preview.ConflictingSessions) != 0 {
			t.Fatalf("external watcher preview = %+v, error = %v", preview, err)
		}
		_, err = h.manager.RewindConversation(ctx, target.ID, opts)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || refusal.Code != "rewind_shared_workspace" || refusal.Details["has_hidden_conflicts"] != "true" ||
			refusal.Details["visible_conflict_count"] != "0" {
			t.Fatalf("external watcher refusal = %#v", err)
		}
		for _, private := range []string{watcher.CWD, watcher.Command, "7654321"} {
			if strings.Contains(err.Error(), private) {
				t.Fatalf("restore error exposed %q", private)
			}
			for _, detail := range refusal.Details {
				if strings.Contains(detail, private) {
					t.Fatalf("restore details exposed %q", private)
				}
			}
		}
		if target.Info().State != StateActive {
			t.Fatal("the refusal stopped the active session")
		}
		requireCheckpointFile(t, target.CWD, "after-checkpoint.txt", "new work")
	})

	t.Run("Should admit live ACP during preview and refuse its orphan before file writes", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		target := createSession(t, h.harness)
		ctx := testutil.Context(t)
		pid := target.Info().Liveness.SubprocessPID
		owner := sessionprocess.Owner{SessionID: target.ID, Live: true, LeaderPID: pid}
		snapshot := sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{
			{Owner: owner, PID: pid, CWD: target.CWD},
			{Owner: owner, Kind: "tool", PID: pid + 1, CWD: target.CWD},
		}}
		h.manager.checkpoints.liveProcesses = func(context.Context) (sessionprocess.Snapshot, error) {
			return snapshot, nil
		}
		opts := checkoutRewindRequest(t, h.harness, target)
		snapshot.Processes[1].Kind = "background"
		preview, err := h.manager.PreviewRewind(ctx, target.ID, PreviewRewindOptions{MessageID: opts.MessageID})
		if err != nil || preview.FileRestoreEligible || !preview.HasHiddenConflicts {
			t.Fatalf("preview with retained process = %+v, error = %v", preview, err)
		}
		snapshot.Processes[1].Kind = "tool"
		_, err = h.manager.RewindConversation(ctx, target.ID, opts)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || refusal.Code != "rewind_shared_workspace" || refusal.Details["has_hidden_conflicts"] != "true" {
			t.Fatalf("orphan refusal = %v", err)
		}
		if target.Info().State != StateStopped {
			t.Fatal("restore refused the live ACP process before Stop")
		}
		if _, err := os.Stat(filepath.Join(target.CWD, "after-checkpoint.txt")); err != nil {
			t.Fatal(err)
		}
	})
}
