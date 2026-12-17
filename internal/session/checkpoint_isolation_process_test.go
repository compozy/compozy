package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/sessionprocess"
	"github.com/compozy/compozy/internal/testutil"
)

func TestCheckoutProcessIsolation(t *testing.T) {
	t.Parallel()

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

	t.Run("Should admit live ACP during preview and refuse its orphan before file writes", func(t *testing.T) {
		t.Parallel()
		h := newIsolationHarness(t)
		initIsolationCheckout(t, h.workspace)
		target := createSession(t, h.harness)
		ctx := testutil.Context(t)
		pid := target.Info().Liveness.SubprocessPID
		owner := sessionprocess.Owner{SessionID: target.ID, Live: true, LeaderPID: pid}
		snapshot := sessionprocess.Snapshot{Supported: true, Processes: []sessionprocess.Process{
			{Owner: owner, ScannedProcess: procutil.ScannedProcess{PID: pid, CWD: target.CWD}},
			{Owner: owner, Kind: "tool", ScannedProcess: procutil.ScannedProcess{PID: pid + 1, CWD: target.CWD}},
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
