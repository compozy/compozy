package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

type checkoutAvailability struct {
	visible []CheckpointConflict
	hidden  bool
	reason  string
	err     error
}

func (m *Manager) fileAvailability(ctx context.Context, info *Info, cp store.SessionCheckpoint, access CheckpointAccess) checkoutAvailability {
	a := checkoutAvailability{visible: []CheckpointConflict{}}
	a.err = m.checkFileRestore(ctx, info, cp, access, &a)
	if e, ok := errors.AsType[*RewindError](a.err); ok {
		a.reason = strings.TrimPrefix(e.Code, "rewind_")
	} else if a.err != nil {
		a.err = ErrRewindFilesUnavailable
		a.reason = "files_unavailable"
	}
	if a.visible == nil {
		a.visible = []CheckpointConflict{}
	}
	if a.reason == "files_unavailable" && cp.UnavailableReason != "" {
		a.reason = cp.UnavailableReason
	}
	return a
}

func (m *Manager) checkFileRestore(ctx context.Context, info *Info, cp store.SessionCheckpoint, access CheckpointAccess, a *checkoutAvailability) error {
	if m.checkpoints == nil || m.checkpoints.recovery == nil || cp.FileState != "ready" || cp.BaselineTreeOID == "" ||
		cp.CheckoutRoot == "" || cp.Rewound || info.WorkspaceID == "" {
		return ErrRewindFilesUnavailable
	}
	meta, err := m.readSessionMetaReadOnly(ctx, info.ID)
	if err != nil {
		return err
	}
	root, err := fileutil.CanonicalExistingDirectoryExact(meta.CWDValue())
	if err != nil {
		return ErrRewindCheckoutUnavailable
	}
	if root != cp.CheckoutRoot {
		return ErrRewindCheckoutMismatch
	}
	pending, err := m.checkpoints.recovery.PendingCheckoutRecoveries(ctx)
	if err != nil {
		return ErrRewindRecoveryIncomplete
	}
	for _, row := range pending {
		if CheckoutPathsOverlap(root, row.CheckoutRoot) {
			return ErrRewindRecoveryIncomplete
		}
	}
	a.visible, a.hidden, err = m.checkCheckoutIsolation(ctx, info.ID, root, cp.CreatedAt, access)
	if err != nil {
		a.hidden = true
		a.visible = nil
	}
	if len(a.visible) > 0 || a.hidden {
		return sharedCheckoutError(len(a.visible), a.hidden)
	}
	return nil
}

func (m *Manager) preflightRestore(ctx context.Context, id, mid string, access CheckpointAccess) error {
	info, err := m.Status(ctx, id)
	if err != nil {
		return err
	}
	cp, err := m.checkpoint(ctx, id, mid)
	if err != nil {
		return err
	}
	return m.fileAvailability(ctx, info, cp, access).err
}

func (m *Manager) previewFilePlan(ctx context.Context, cp store.SessionCheckpoint) (sessioncheckpoint.RestorePlan, error) {
	ctx, cancel := context.WithTimeout(ctx, m.checkpoints.settings.Load().CaptureTimeout)
	defer cancel()
	release, err := m.checkpoints.shadow.AcquireCheckoutLock(ctx, cp.CheckoutRoot)
	if err != nil {
		return sessioncheckpoint.RestorePlan{}, err
	}
	defer release()
	return m.restorePlanLocked(ctx, cp)
}

func (m *Manager) restorePlanLocked(ctx context.Context, cp store.SessionCheckpoint) (sessioncheckpoint.RestorePlan, error) {
	var skipped, rules []string
	if json.Unmarshal([]byte(cp.SkippedPathsJSON), &skipped) != nil || json.Unmarshal([]byte(cp.BaselineIgnoreRulesJSON), &rules) != nil {
		return sessioncheckpoint.RestorePlan{}, ErrRewindSkippedPathConflict
	}
	opts := checkpointOptions(m.checkpoints.settings.Load())
	plan, err := m.checkpoints.shadow.DiffWorkingTreeToBaseline(ctx, cp.CheckoutRoot, cp.BaselineTreeOID, skipped, rules, opts)
	if plan.SkippedConflict != "" || errors.Is(err, sessioncheckpoint.ErrSkippedPathConflict) {
		return plan, ErrRewindSkippedPathConflict
	}
	if err != nil || plan.Digest == "" {
		return plan, ErrRewindFilesUnavailable
	}
	return plan, nil
}

func (m *Manager) commitCheckpointRewind(ctx context.Context, id string, cut store.ConversationRewindRequest, opts ConversationRewindOptions) (store.ConversationRewindResult, error) {
	if !opts.RestoreFiles {
		execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		return m.commitConversationRewind(execCtx, id, cut)
	}
	var zero store.ConversationRewindResult
	cp, err := m.checkpoint(ctx, id, cut.MessageID)
	if err != nil {
		return zero, err
	}
	if cp.FileState != "ready" || cp.CheckoutRoot == "" || m.checkpoints == nil {
		return zero, ErrRewindFilesUnavailable
	}
	release, err := m.checkpoints.reservations.ReserveExclusive(ctx, cp.CheckoutRoot)
	if err != nil {
		return zero, err
	}
	defer release()
	unlock, err := m.checkpoints.shadow.AcquireCheckoutLock(ctx, cp.CheckoutRoot)
	if err != nil {
		return zero, ErrRewindCheckoutUnavailable
	}
	defer unlock()
	info, err := m.Status(ctx, id)
	if err != nil {
		return zero, err
	}
	if err := m.fileAvailability(ctx, info, cp, opts.Access).err; err != nil {
		return zero, err
	}
	plan, err := m.restorePlanLocked(ctx, cp)
	if err != nil {
		return zero, err
	}
	if plan.Digest != opts.ExpectedRestorePlanDigest {
		return zero, ErrRewindPlanChanged
	}
	files, err := json.Marshal(plan.Diff.Files)
	if err != nil {
		return zero, err
	}
	if len(plan.Diff.Files) == 0 {
		files = []byte("[]")
	}
	cut.RestorePlanDigest, cut.FilesRestored, cut.RestoredFilesJSON = plan.Digest, true, string(files)
	return m.applyRewindPlan(ctx, info, plan, cut)
}

func (m *Manager) applyRewindPlan(ctx context.Context, info *Info, plan sessioncheckpoint.RestorePlan, cut store.ConversationRewindRequest) (store.ConversationRewindResult, error) {
	var zero store.ConversationRewindResult
	execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	shadow, journal := m.checkpoints.shadow, m.checkpoints.recovery
	ref := sessioncheckpoint.RecoveryRef(info.ID, cut.IdempotencyKey)
	paths := make([]string, 0, len(plan.Diff.Files))
	for _, f := range plan.Diff.Files {
		paths = append(paths, f.Path)
	}
	row := store.CheckoutRecovery{IdempotencyKey: cut.IdempotencyKey, RequestHash: cut.RequestHash, SessionID: info.ID, WorkspaceID: info.WorkspaceID,
		Profile: info.ProfileID, CheckoutRoot: plan.CheckoutRoot, BaselineTreeOID: plan.BaselineTreeOID, PreRestoreTreeOID: plan.CurrentTreeOID, SafetyRef: ref,
		Phase: "prepared", PlannedPathsJSON: checkpointStrings(paths), AppliedPathsJSON: "[]", CreatedAt: m.now().UTC()}
	old, found, err := journal.CheckoutRecovery(execCtx, cut.IdempotencyKey)
	if err != nil {
		return zero, ErrRewindRecoveryIncomplete
	}
	if found && (old.SessionID != info.ID || old.RequestHash != cut.RequestHash || old.Phase != "rolled_back") {
		return zero, store.ErrConversationRewindIdempotencyConflict
	}
	if err := shadow.PinTree(execCtx, row.CheckoutRoot, ref, row.PreRestoreTreeOID); err != nil {
		return zero, restoreFailedError(true)
	}
	if err := m.persistRecovery(execCtx, &row); err != nil {
		// An uncertain journal write must keep its pin.
		return zero, restoreFailedError(false)
	}
	applied := make([]string, 0, len(paths))
	for _, path := range paths {
		err := shadow.ApplyChange(execCtx, row.CheckoutRoot, row.PreRestoreTreeOID, row.BaselineTreeOID, path, sessioncheckpoint.ApplyHooks{
			Intent: func() error {
				row.PendingPath = path
				return m.persistRecovery(execCtx, &row)
			},
			Complete: func() error {
				applied = append(applied, path)
				row.AppliedPathsJSON = checkpointStrings(applied)
				row.PendingPath = ""
				return m.persistRecovery(execCtx, &row)
			},
		})
		if err != nil {
			row.PendingPath = ""
			rolledBack := m.compensateRewind(ctx, &row)
			m.logger.WarnContext(ctx, "session.rewind.file_restore_failed", "session_id", info.ID, "target_message_id", cut.MessageID, "rolled_back", rolledBack, "safety_ref", ref)
			if rolledBack && errors.Is(err, sessioncheckpoint.ErrPreimageChanged) {
				return zero, ErrRewindPlanChanged
			}
			if rolledBack && errors.Is(err, sessioncheckpoint.ErrSkippedPathConflict) {
				return zero, ErrRewindSkippedPathConflict
			}
			return zero, restoreFailedError(rolledBack)
		}
	}
	row.Phase = "files_restored"
	if err := m.persistRecovery(execCtx, &row); err != nil {
		return zero, restoreFailedError(m.compensateRewind(ctx, &row))
	}
	stored, err := m.commitConversationRewind(execCtx, info.ID, cut)
	recoveryCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer stop()
	if errors.Is(err, ErrRewindRecoveryIncomplete) {
		m.markRecoveryIncomplete(recoveryCtx, &row)
		return zero, ErrRewindRecoveryIncomplete
	}
	if err != nil {
		receipt, committed, readErr := m.confirmRewindCommit(recoveryCtx, row)
		if readErr != nil {
			m.markRecoveryIncomplete(recoveryCtx, &row)
			return zero, ErrRewindRecoveryIncomplete
		}
		if !committed {
			return zero, restoreFailedError(m.compensateRewind(ctx, &row))
		}
		stored = receipt
	}
	if err := m.finishCheckoutRecovery(recoveryCtx, &row, "committed"); err != nil {
		return zero, ErrRewindRecoveryIncomplete
	}
	return stored, nil
}
