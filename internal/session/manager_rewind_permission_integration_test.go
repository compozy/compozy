//go:build integration && !windows

package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/kballard/go-shellquote"
)

func TestManagerRewindPendingPermission(t *testing.T) {
	t.Parallel()
	t.Run("Should cancel a pending approval before committing the selected cut", func(t *testing.T) {
		t.Parallel()
		catalog := openManagerInputQueueStore(t)
		effect := filepath.Join(t.TempDir(), "executed")
		command := shellquote.Join(
			"env",
			"COMPOZY_TEST_PERMISSION_PROVIDER=1",
			"COMPOZY_TEST_PERMISSION_FORCE=0",
			"COMPOZY_TEST_PERMISSION_EFFECT="+effect,
		) + " " + sessionStopHelperCommand(
			t,
		)
		driver := newIntegrationACPDriver(
			acp.WithPermissionTimeout(time.Minute),
			acp.WithStopTimeout(100*time.Millisecond),
		)
		h := newRealACPIntegrationHarness(
			t,
			command,
			WithSessionCatalog(catalog),
			WithDriver(NewACPDriverAdapter(driver)),
		)
		registerManagerInputQueueWorkspace(t, catalog, h)
		cleanupTestManager(t, h.manager)
		s, err := h.manager.Create(
			t.Context(),
			&CreateOpts{AgentName: "coder", Workspace: h.workspaceID, Permissions: config.PermissionModeApproveReads},
		)
		if err != nil {
			t.Fatal(err)
		}
		out, err := h.manager.Prompt(t.Context(), s.ID, "request permission")
		if err != nil {
			t.Fatal(err)
		}
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			for range out {
			}
		}()
		waitForCondition(t, "pending provider decision", func() bool {
			rows, err := catalog.ListPendingInteractions(
				t.Context(),
				s.ID,
				[]string{store.PendingInteractionStatusPending},
			)
			if err != nil {
				t.Fatal(err)
			}
			return len(rows) == 1
		})
		cp := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		p := checkpointPreviewFor(t, h.manager, s.ID, cp.MessageID)
		if !p.HasOpenDecision || !p.ActiveTurnRunning || p.ActiveTurnID == "" {
			t.Fatalf("open decision = %+v", p)
		}
		req := checkpointRequest(p, "stop-pending")
		req.StopIfRunning, req.ExpectedTurnID = true, p.ActiveTurnID
		result, err := h.manager.RewindConversation(t.Context(), s.ID, req)
		if err != nil || !result.StoppedActiveTurn || result.Session.Info().State != StateActive {
			t.Fatalf("stop and rewind = %+v, %v", result, err)
		}
		select {
		case <-drained:
		case <-time.After(5 * time.Second):
			t.Fatal("old provider stream remained open")
		}
		if _, err := os.Stat(effect); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the operation executed: %v", err)
		}
		rows, err := catalog.ListPendingInteractions(
			t.Context(),
			s.ID,
			[]string{store.PendingInteractionStatusCanceled},
		)
		if err != nil || len(rows) != 1 {
			t.Fatalf("canceled permissions = %+v, %v", rows, err)
		}
		checkpointPage(t, h.manager, s.ID, 0)
	})
}
