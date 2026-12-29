//go:build integration && !windows

package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

// Stop the coordinator at a durable boundary. Recovery uses the same SQLite state as a fresh process.
func TestApprovalWakeRecoveryIntegration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		boundary  string
		decision  tools.ApprovalOutcome
		execution tools.ApprovalExecutionStatus
		sends     int
	}{
		{"before decision", tools.ApprovalApproved, tools.ApprovalCompleted, 1},
		{"after decision", tools.ApprovalApproved, tools.ApprovalCompleted, 1},
		{"after send", tools.ApprovalApproved, tools.ApprovalUncertain, 1},
		{"after result", tools.ApprovalApproved, tools.ApprovalCompleted, 1},
		{"after failure", tools.ApprovalApproved, tools.ApprovalFailed, 0},
		{"after refusal", tools.ApprovalDenied, "", 0},
		{"after cancellation", tools.ApprovalCanceled, "", 0},
		{"after expiry", tools.ApprovalTimedOut, "", 0},
	} {
		t.Run("Should deliver one result after restart "+tc.boundary+" [IT-003]", func(t *testing.T) {
			t.Parallel()
			h := newMailHarness(t)
			id := h.hold(t)
			ctx := tools.WithApprovalProfile(t.Context(), h.instance.ProfileID)
			if err := h.coordinator.Close(); err != nil {
				t.Fatal(err)
			}
			prepareApprovalRestart(t, ctx, h, id, tc.boundary, tc.decision)
			h.newCoordinator(t)
			if tc.boundary == "before decision" {
				if err := h.resolve(ctx, id); err != nil {
					t.Fatal(err)
				}
			}
			waitForRuntimeCondition(t, "durable approval wake", 30*time.Second, func() bool {
				row, err := h.db.GetApproval(ctx, id)
				return err == nil && row.WakeState == "done" && len(h.wakes(t, id)) > 0
			})
			if err := h.coordinator.Close(); err != nil {
				t.Fatal(err)
			}
			h.newCoordinator(t)
			if err := h.sessions.WaitForPromptDrains(ctx); err != nil {
				t.Fatal(err)
			}
			status, err := h.db.GetApproval(ctx, id)
			if err != nil || status.ApprovalStatus != tc.decision || status.ExecutionStatus != tc.execution ||
				status.WakeState != "done" ||
				status.WakeSessionID != h.instance.MainSessionID {
				t.Fatalf("recovered approval=%+v err=%v", status, err)
			}
			if got := len(h.mailbox.sent()); got != tc.sends {
				t.Fatalf("sends=%d want %d", got, tc.sends)
			}
			events := h.wakes(t, id)
			if len(events) != 1 {
				t.Fatalf("wakes=%d", len(events))
			}
			event, err := transcript.UnmarshalAgentEvent(events[0].Content)
			if err != nil || event.MessageIDValue() != "approval:"+id ||
				!strings.Contains(event.Text, string(tc.decision)) ||
				!strings.Contains(event.Text, string(tc.execution)) ||
				!strings.Contains(event.Text, mailOther) {
				t.Fatalf("wake=%+v err=%v", event, err)
			}
		})
	}
}

func prepareApprovalRestart(
	t *testing.T,
	ctx context.Context,
	h *mailHarness,
	id, boundary string,
	outcome tools.ApprovalOutcome,
) {
	t.Helper()
	if boundary == "before decision" {
		return
	}
	row, err := h.db.GetApproval(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if outcome == tools.ApprovalTimedOut {
		if _, err := h.db.ExpireApprovals(ctx, row.ExpiresAt); err != nil {
			t.Fatal(err)
		}
		return
	}
	resolution := tools.ApprovalResolution{Outcome: outcome, DecidedBy: "human"}
	if _, err := h.db.ResolveHeldApproval(ctx, id, resolution, time.Now()); err != nil {
		t.Fatal(err)
	}
	if boundary == "after failure" {
		if _, err := h.db.CompleteApprovalExecution(
			ctx,
			id,
			tools.ApprovalFailed,
			nil,
			json.RawMessage(`{"code":"approval_no_longer_valid"}`),
			time.Now(),
		); err != nil {
			t.Fatal(err)
		}
		return
	}
	if boundary != "after send" && boundary != "after result" {
		return
	}
	if err := h.db.ClaimHostedApproval(ctx, id, time.Now()); err != nil {
		t.Fatal(err)
	}
	var mail mailEnvelope
	if err := json.Unmarshal(row.Args, &mail); err != nil {
		t.Fatal(err)
	}
	h.mailbox.deliver(mail)
	if boundary == "after result" {
		if _, err := h.db.CompleteApprovalExecution(
			ctx,
			id,
			tools.ApprovalCompleted,
			json.RawMessage(`{"receipt":"mail-442"}`),
			nil,
			time.Now(),
		); err != nil {
			t.Fatal(err)
		}
	}
}
