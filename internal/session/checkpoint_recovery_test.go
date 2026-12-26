package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

func TestCheckpointRecoveryTarget(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a replacement checkout at the same path before preview or commit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "original checkout")
		point := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		checkpointWrite(t, root, "tracked.txt", "before restore")
		preview := checkpointPreviewFor(t, h.manager, s.ID, point.MessageID)
		if !preview.FileRestoreEligible || preview.RestorePlanDigest == "" {
			t.Fatalf("initial preview = %+v", preview)
		}
		req := checkpointRestoreRequest(preview, "original")
		if err := os.Rename(root, filepath.Join(t.TempDir(), "original")); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		initIsolationCheckout(t, root)
		checkpointWrite(t, root, "tracked.txt", "before restore")
		replaced := checkpointPreviewFor(t, h.manager, s.ID, point.MessageID)
		if replaced.FileRestoreEligible || replaced.RestorePlanDigest != "" ||
			replaced.FileRestoreIneligibleReason != "checkout_mismatch" {
			t.Fatalf("replacement preview = %+v", replaced)
		}
		if _, err := h.manager.RewindConversation(ctx, s.ID, req); !errors.Is(err, ErrRewindCheckoutMismatch) {
			t.Fatalf("replacement commit = %v", err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "before restore")
	})
	t.Run("Should refuse a file plan when the original checkpoint has no directory identity", func(t *testing.T) {
		t.Parallel()
		h, s, _ := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "missing identity")
		point := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
		cp, err := h.manager.checkpoint(t.Context(), s.ID, point.MessageID)
		if err != nil {
			t.Fatal(err)
		}
		cp.CheckoutIdentityJSON = ""
		if _, err := h.manager.previewFilePlan(t.Context(), cp); !errors.Is(err, ErrRewindCheckoutUnavailable) {
			t.Fatalf("unbound checkpoint = %v", err)
		}
	})
	t.Run("Should cancel identity inspection before probing a missing checkout", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := checkoutIdentity(ctx, filepath.Join(t.TempDir(), "missing")); !errors.Is(err, context.Canceled) {
			t.Fatalf("identity probe = %v", err)
		}
	})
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
				p.RecoveryCheckoutRoot != want || (p.RecoveryToken != "") != (want != "") {
				t.Fatalf("blocked preview = %+v, want root %q", p, want)
			}
			_, err := m.RewindConversation(ctx, s.ID, req)
			refusal, ok := errors.AsType[*RewindError](err)
			if !ok || !errors.Is(err, ErrRewindRecoveryIncomplete) ||
				refusal.Details["recovery_checkout_root"] != want || refusal.Details["recovery_token"] != p.RecoveryToken {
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

func checkpointJournalFixture(t *testing.T, h *harness, s *Session, key string) store.CheckoutRecovery {
	t.Helper()
	point := checkpointPage(t, h.manager, s.ID, 1).Checkpoints[0]
	cp, err := h.manager.checkpoint(t.Context(), s.ID, point.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	checkpointWrite(t, h.workspace, "tracked.txt", "before restore")
	plan, err := h.manager.previewFilePlan(t.Context(), cp)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := checkoutIdentity(t.Context(), cp.CheckoutRoot)
	if err != nil {
		t.Fatal(err)
	}
	row := store.CheckoutRecovery{
		SourceMessageID:        cp.MessageID,
		CheckoutIdentity:       identity,
		CreatedDirectoriesJSON: "[]",
		SessionID:              s.ID,
		WorkspaceID:            s.WorkspaceID,
		Profile:                s.Info().ProfileID,
		IdempotencyKey:         key,
		RequestHash:            strings.Repeat("a", 64),
		CheckoutRoot:           cp.CheckoutRoot,
		BaselineTreeOID:        cp.BaselineTreeOID,
		PreRestoreTreeOID:      plan.CurrentTreeOID,
		SafetyRef:              sessioncheckpoint.RecoveryRef(s.ID, key),
		Phase:                  "prepared",
		PlannedPathsJSON:       `["tracked.txt"]`,
		AppliedPathsJSON:       "[]",
		CreatedAt:              time.Now().UTC(),
	}
	if err := h.manager.checkpoints.shadow.PinTree(
		t.Context(),
		row.CheckoutRoot,
		row.SafetyRef,
		row.PreRestoreTreeOID,
	); err != nil {
		t.Fatal(err)
	}
	return row
}

func mustRecoveryToken(t *testing.T, rows ...store.CheckoutRecovery) string {
	t.Helper()
	token, err := recoveryToken(rows)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestCheckpointInspectionEvidence(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve both safety pins when a second failure invalidates the inspection", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "inspect")
		first := checkpointJournalFixture(t, h, s, "b")
		first.Phase = checkoutRecoveryIncomplete
		m := h.manager
		if err := m.persistRecovery(ctx, &first); err != nil {
			t.Fatal(err)
		}
		preview := checkpointPreviewFor(t, m, s.ID, first.SourceMessageID)
		if len(preview.RecoveryToken) != 64 {
			t.Fatalf("inspection token = %q", preview.RecoveryToken)
		}
		ack := func(token string) (CheckoutRecoveryResult, error) {
			return m.RecoverCheckoutRewind(ctx, first.WorkspaceID, first.Profile, root, token, true)
		}
		if _, err := ack(""); !errors.Is(err, ErrValidation) {
			t.Fatalf("missing token = %v", err)
		}
		second := checkpointJournalFixture(t, h, s, "a")
		second.Phase = checkoutRecoveryIncomplete
		if err := m.persistRecovery(ctx, &second); err != nil {
			t.Fatal(err)
		}
		_, err := ack(preview.RecoveryToken)
		refusal, ok := errors.AsType[*RewindError](err)
		if !ok || !errors.Is(err, ErrRewindPlanChanged) {
			t.Fatalf("stale inspection = %v", err)
		}
		next := checkpointPreviewFor(t, m, s.ID, first.SourceMessageID)
		if next.RecoveryToken == preview.RecoveryToken || next.RecoveryToken != refusal.Details[recoveryTokenDetail] ||
			next.RecoveryToken != mustRecoveryToken(t, first, second) {
			t.Fatal("the replacement token did not bind both records in key order")
		}
		refs := checkpointShadowRefs(t, h)
		if !strings.Contains(refs, first.SafetyRef) || !strings.Contains(refs, second.SafetyRef) {
			t.Fatal("stale acknowledgment released a safety pin")
		}
		result, err := ack(next.RecoveryToken)
		if err != nil || result.AcknowledgedRecords != 2 || result.UnpinnedRefs != 2 ||
			!slices.Equal(result.AcknowledgedRecoveryIDs, []string{"a", "b"}) {
			t.Fatalf("receipt = %+v, %v", result, err)
		}
	})
}

type changedAfterIntent struct {
	store.CheckoutRecoveryRepository
}

func (r changedAfterIntent) SaveCheckoutRecovery(ctx context.Context, row store.CheckoutRecovery) error {
	if err := r.CheckoutRecoveryRepository.SaveCheckoutRecovery(ctx, row); err != nil {
		return err
	}
	if row.Phase == checkoutRecoveryPrepared && row.PendingPath != "" {
		return os.WriteFile(filepath.Join(row.CheckoutRoot, row.PendingPath), []byte("uncertain"), 0o600)
	}
	return nil
}

type editedAfterRestore struct {
	store.CheckoutRecoveryRepository
}

func (r editedAfterRestore) SaveCheckoutRecovery(ctx context.Context, row store.CheckoutRecovery) error {
	if err := r.CheckoutRecoveryRepository.SaveCheckoutRecovery(ctx, row); err != nil {
		return err
	}
	if row.Phase == checkoutRecoveryRestored {
		return os.WriteFile(filepath.Join(row.CheckoutRoot, "tracked.txt"), []byte("later edit"), 0o600)
	}
	return nil
}

func TestDelayedCheckpointCompensation(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve an edit after publication and keep the conversation intact", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "keep this turn")
		m := h.manager
		point := checkpointPage(t, m, s.ID, 1).Checkpoints[0]
		checkpointWrite(t, root, "tracked.txt", "before restore")
		before := checkpointPreviewFor(t, m, s.ID, point.MessageID)
		req := checkpointRestoreRequest(before, "edit-after-restore")
		m.checkpoints.recovery = editedAfterRestore{m.checkpoints.recovery}
		if _, err := m.RewindConversation(ctx, s.ID, req); !errors.Is(err, ErrRewindRecoveryIncomplete) {
			t.Fatalf("restore after a concurrent edit = %v", err)
		}
		requireCheckpointFile(t, root, "tracked.txt", "later edit")
		after := checkpointPreviewFor(t, m, s.ID, point.MessageID)
		if after.TranscriptEpoch != before.TranscriptEpoch ||
			after.FileRestoreIneligibleReason != "recovery_incomplete" ||
			after.RecoveryToken == "" {
			t.Fatalf("preview after a concurrent edit = %+v", after)
		}
		row, found, err := m.checkpoints.recovery.CheckoutRecovery(ctx, s.ID, req.IdempotencyKey)
		if err != nil || !found || row.Phase != checkoutRecoveryIncomplete || row.ReleasePending ||
			!strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) {
			t.Fatalf("pending inspection = %+v, %v", row, err)
		}
		if _, committed, err := m.rewindReceipt(
			ctx,
			s.ID,
			req.IdempotencyKey,
			row.RequestHash,
		); err != nil ||
			committed {
			t.Fatalf("rewind receipt committed = %t, error = %v", committed, err)
		}
	})

	t.Run(
		"Should preserve a new edit and permit a fresh preview when verification fails after intent",
		func(t *testing.T) {
			t.Parallel()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "edit after intent")
			ctx := t.Context()
			m := h.manager
			row := checkpointJournalFixture(t, h, s, "pending-write")
			if err := m.persistRecovery(ctx, &row); err != nil {
				t.Fatal(err)
			}
			m.checkpoints.recovery = changedAfterIntent{m.checkpoints.recovery}
			release, err := m.checkpoints.shadow.AcquireCheckoutLock(ctx, root)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			err = m.applyJournalPaths(ctx, &row, []string{"tracked.txt"}, row.SourceMessageID)
			if !errors.Is(err, ErrRewindPlanChanged) {
				t.Fatalf("changed plan = %v", err)
			}
			stored, found, err := m.checkpoints.recovery.CheckoutRecovery(ctx, row.SessionID, row.IdempotencyKey)
			if err != nil || !found || stored.PendingPath != "" || stored.Phase != checkoutRecoveryRolledBack {
				t.Fatalf("pending recovery = %+v, %v", stored, err)
			}
			requireCheckpointFile(t, root, "tracked.txt", "uncertain")
		},
	)
	t.Run("Should retain the intent and safety pin after an ambiguous publication failure", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, _ := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "ambiguous write")
		row := checkpointJournalFixture(t, h, s, "ambiguous")
		row.PendingPath = "tracked.txt"
		m := h.manager
		if err := m.persistRecovery(ctx, &row); err != nil {
			t.Fatal(err)
		}
		failure := &sessioncheckpoint.ApplyError{Err: errors.New("unknown publication result")}
		err := m.compensateFailedChange(ctx, &row, row.PendingPath, failure)
		if !errors.Is(err, ErrRewindRecoveryIncomplete) || row.PendingPath != "tracked.txt" {
			t.Fatalf("pending path = %q, error = %v", row.PendingPath, err)
		}
		assertRecoveryPhase(t, m, row, checkoutRecoveryIncomplete)
		if !strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) {
			t.Fatal("lost recovery pin")
		}
	})
	for _, tc := range []struct {
		name           string
		replace, write bool
	}{
		{"a replacement checkout at the same path", true, false},
		{"an intervening writer from the same session", false, true},
		{"unavailable checkout history", false, false},
	} {
		t.Run("Should preserve the safety pin after "+tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "preserve")
			row := checkpointJournalFixture(t, h, s, "restore")
			row.Phase, row.AppliedPathsJSON = checkoutRecoveryRestored, row.PlannedPathsJSON
			m := h.manager
			if err := m.persistRecovery(ctx, &row); err != nil {
				t.Fatal(err)
			}
			if err := m.Stop(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			switch {
			case tc.replace:
				if err := os.Rename(root, filepath.Join(t.TempDir(), "original")); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(root, 0o700); err != nil {
					t.Fatal(err)
				}
				initIsolationCheckout(t, root)
			case tc.write:
				if err := m.checkpoints.history.RecordCheckoutActivity(ctx, store.CheckoutActivity{
					SessionID: s.ID, CheckoutRoot: row.CheckoutRoot, LastTurnAt: row.CreatedAt.Add(time.Second),
				}); err != nil {
					t.Fatal(err)
				}
			default:
				m.checkpoints.history = nil
			}
			checkpointWrite(t, root, "tracked.txt", "initial\n")
			if err := m.reconcileCheckout(ctx, row); !errors.Is(err, ErrRewindRecoveryIncomplete) {
				t.Fatalf("recovery = %v", err)
			}
			requireCheckpointFile(t, root, "tracked.txt", "initial\n")
			assertRecoveryPhase(t, m, row, checkoutRecoveryIncomplete)
			if !strings.Contains(checkpointShadowRefs(t, h), row.SafetyRef) {
				t.Fatal("lost recovery pin")
			}
		})
	}
}

func assertRecoveryPhase(t *testing.T, m *Manager, row store.CheckoutRecovery, phase string) {
	t.Helper()
	current, found, err := m.checkpoints.recovery.CheckoutRecovery(t.Context(), row.SessionID, row.IdempotencyKey)
	if err != nil || !found || current.Phase != phase {
		t.Fatalf("recovery = %+v, %v", current, err)
	}
}

type recoveryPinSaveFailure struct {
	store.CheckoutRecoveryRepository
}

func (r recoveryPinSaveFailure) SaveCheckoutRecovery(ctx context.Context, row store.CheckoutRecovery) error {
	if !row.ReleasePending && row.Phase == checkoutRecoveryRolledBack {
		return errors.New("cannot record release")
	}
	return r.CheckoutRecoveryRepository.SaveCheckoutRecovery(ctx, row)
}

func TestCheckpointCleanupRetry(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should report pending cleanup if the release record fails and defer busy checkout cleanup",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, s, root := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "safety")
			row := checkpointJournalFixture(t, h, s, "cleanup")
			row.Phase = checkoutRecoveryIncomplete
			m := h.manager
			repo := m.checkpoints.recovery
			m.checkpoints.recovery = recoveryPinSaveFailure{repo}
			if err := m.persistRecovery(ctx, &row); err != nil {
				t.Fatal(err)
			}
			token := mustRecoveryToken(t, row)
			result, err := m.RecoverCheckoutRewind(ctx, row.WorkspaceID, row.Profile, root, token, true)
			if err != nil || result.PendingCleanupRefs != 1 || result.UnpinnedRefs != 1 {
				t.Fatalf("failed save = %+v, %v", result, err)
			}
			m.checkpoints.recovery = repo
			release, err := m.checkpoints.reservations.EnterShared(ctx, root)
			if err != nil {
				t.Fatal(err)
			}
			retryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			err = m.retryRecoveryPins(retryCtx)
			release()
			pending, readErr := repo.PendingCheckoutRefReleases(ctx)
			if err != nil || readErr != nil || len(pending) != 1 {
				t.Fatalf("busy cleanup = %+v, %v, %v", pending, err, readErr)
			}
			if err := m.retryRecoveryPins(ctx); err != nil {
				t.Fatal(err)
			}
			pending, err = repo.PendingCheckoutRefReleases(ctx)
			if err != nil || len(pending) != 0 {
				t.Fatalf("pending after retry = %+v, %v", pending, err)
			}
		},
	)
}

func TestRecoveryReceiptRemoval(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"clear", "delete"} {
		t.Run("Should keep compensation available after an aborted "+operation, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h, s, _ := newCheckpointHarness(t)
			stopCheckpointHarness(t, h, s.ID)
			checkpointPrompts(t, h, s.ID, "keep receipt")
			row := checkpointJournalFixture(t, h, s, "abort-"+operation)
			m := h.manager
			if err := m.persistRecovery(ctx, &row); err != nil {
				t.Fatal(err)
			}
			if err := m.Stop(ctx, s.ID); err != nil {
				t.Fatal(err)
			}
			if operation == "clear" {
				open := m.openStore
				failure := errors.New("cannot open replacement database")
				m.openStore = func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) { return nil, failure }
				_, err := m.ClearConversation(ctx, s.ID)
				m.openStore = open
				if !errors.Is(err, failure) {
					t.Fatalf("clear failure = %v", err)
				}
			} else {
				staged, err := m.stageSessionDirectoryDelete(ctx, s.ID, s.Info())
				if err != nil {
					t.Fatal(err)
				}
				if err := m.rollbackStagedSessionDeletes(ctx, []stagedSessionDelete{staged}); err != nil {
					t.Fatal(err)
				}
			}
			assertRecoveryPhase(t, m, row, checkoutRecoveryPrepared)
			if err := m.reconcileCheckout(ctx, row); err != nil {
				t.Fatal(err)
			}
			assertRecoveryPhase(t, m, row, checkoutRecoveryRolledBack)
		})
	}
}

func TestCheckoutRecoveryLockCancellation(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the journal phase when the checkout lock times out", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, s, root := newCheckpointHarness(t)
		stopCheckpointHarness(t, h, s.ID)
		checkpointPrompts(t, h, s.ID, "lock")
		row := checkpointJournalFixture(t, h, s, "timeout")
		m := h.manager
		if err := m.persistRecovery(ctx, &row); err != nil {
			t.Fatal(err)
		}
		release, err := m.checkpoints.shadow.AcquireCheckoutLock(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		limited, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		err = m.reconcileCheckout(limited, row)
		release()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("checkout wait = %v", err)
		}
		assertRecoveryPhase(t, m, row, checkoutRecoveryPrepared)
		if err := m.reconcileCheckout(ctx, row); err != nil {
			t.Fatal(err)
		}
		assertRecoveryPhase(t, m, row, checkoutRecoveryRolledBack)
	})
}
