package session

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestCheckpointRecoveryTarget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		change func(*store.CheckoutRecovery)
	}{
		{"an exact incomplete journal", nil},
		{"a nested checkout", func(r *store.CheckoutRecovery) { r.CheckoutRoot = filepath.Join(r.CheckoutRoot, "sub") }},
		{"a parent checkout", func(r *store.CheckoutRecovery) { r.CheckoutRoot = filepath.Dir(r.CheckoutRoot) }},
		{"a different workspace", func(r *store.CheckoutRecovery) { r.WorkspaceID = "other" }},
		{"a different profile", func(r *store.CheckoutRecovery) { r.Profile = "other" }},
		{"a prepared journal", func(r *store.CheckoutRecovery) { r.Phase = checkoutRecoveryPrepared }},
		{"an unsettled receipt", func(r *store.CheckoutRecovery) { r.Phase = checkoutRecoveryRestored }},
		{"a mismatched safety ref", func(r *store.CheckoutRecovery) { r.SafetyRef += "-other" }},
	} {
		t.Run("Should restrict the recovery target for "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, s, _ := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "restore this checkpoint")
			m := h.manager
			row := checkpointJournalFixture(t, h, s, "blocked")
			point := checkpointPage(t, m, s.ID, 1).Checkpoints[0]
			req := checkpointRestoreRequest(checkpointPreviewFor(t, m, s.ID, point.MessageID), "retry")
			row.Phase = checkoutRecoveryIncomplete
			want := row.CheckoutRoot
			if tc.change != nil {
				tc.change(&row)
				want = ""
			}
			if err := m.persistRecovery(ctx, &row); err != nil {
				t.Fatal(err)
			}
			p := checkpointPreviewFor(t, m, s.ID, point.MessageID)
			if p.FileRestoreEligible || p.FileRestoreIneligibleReason != "recovery_incomplete" ||
				p.RecoveryCheckoutRoot != want {
				t.Fatalf("blocked preview = %+v, want root %q", p, want)
			}
			_, err := m.RewindConversation(ctx, s.ID, req)
			refusal, ok := errors.AsType[*RewindError](err)
			if !ok || !errors.Is(err, ErrRewindRecoveryIncomplete) ||
				refusal.Details["recovery_checkout_root"] != want {
				t.Fatalf("blocked restore = %+v, want root %q", refusal, want)
			}
			req.Access.DenyFileRead = true
			_, err = m.RewindConversation(ctx, s.ID, req)
			refusal, ok = errors.AsType[*RewindError](err)
			if !ok || !errors.Is(err, ErrRewindRecoveryIncomplete) || len(refusal.Details) != 0 {
				t.Fatalf("restore without file read access = %+v", refusal)
			}
		})
	}
}
