package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

const (
	recoveryRootDetail  = "recovery_checkout_root"
	recoveryTokenDetail = "recovery_token"
)

type checkoutAvailability struct {
	recoveryRoot  string
	recoveryToken string
	visible       []CheckpointConflict
	hidden        bool
	reason        string
	err           error
}

func (m *Manager) fileAvailability(
	ctx context.Context,
	info *Info,
	cp store.SessionCheckpoint,
	access CheckpointAccess,
) checkoutAvailability {
	a := checkoutAvailability{visible: []CheckpointConflict{}}
	a.err = m.checkFileRestore(ctx, info, cp, access, &a)
	if e, ok := errors.AsType[*RewindError](a.err); ok {
		a.reason = strings.TrimPrefix(e.Code, "rewind_")
		a.recoveryRoot = e.Details[recoveryRootDetail]
		a.recoveryToken = e.Details[recoveryTokenDetail]
	} else if a.err != nil {
		a.err = ErrRewindFilesUnavailable
		a.reason = checkpointFilesUnavailable
	}
	if a.visible == nil {
		a.visible = []CheckpointConflict{}
	}
	if a.reason == checkpointFilesUnavailable && cp.UnavailableReason != "" {
		a.reason = cp.UnavailableReason
	}
	return a
}

func (m *Manager) checkFileRestore(
	ctx context.Context,
	info *Info,
	cp store.SessionCheckpoint,
	access CheckpointAccess,
	a *checkoutAvailability,
) error {
	if m.checkpoints == nil || m.checkpoints.recovery == nil || cp.FileState != checkpointFileReady ||
		cp.BaselineTreeOID == "" ||
		cp.CheckoutRoot == "" ||
		cp.Rewound ||
		info.WorkspaceID == "" {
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
	if _, err := verifiedCheckpointIdentity(ctx, root, cp.CheckoutIdentityJSON); err != nil {
		return err
	}
	pending, err := m.checkpoints.recovery.PendingCheckoutRecoveries(ctx)
	if err != nil {
		return ErrRewindRecoveryIncomplete
	}
	if err := blockingCheckoutRecovery(pending, info, root, access); err != nil {
		return err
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

// Only expose a root that the caller can acknowledge exactly. A mixed
// set of blockers requires inspection outside the rewind flow.
func blockingCheckoutRecovery(rows []store.CheckoutRecovery, info *Info, root string, access CheckpointAccess) error {
	var blocked []store.CheckoutRecovery
	for _, row := range rows {
		if !CheckoutPathsOverlap(root, row.CheckoutRoot) {
			continue
		}
		if access.DenyFileRead || row.CheckoutRoot != root || row.Phase != checkoutRecoveryIncomplete ||
			row.WorkspaceID != info.WorkspaceID || row.Profile != info.ProfileID ||
			row.SafetyRef != sessioncheckpoint.RecoveryRef(row.SessionID, row.IdempotencyKey) {
			return ErrRewindRecoveryIncomplete
		}
		blocked = append(blocked, row)
	}
	if len(blocked) == 0 {
		return nil
	}
	token, err := recoveryToken(blocked)
	if err != nil {
		return ErrRewindRecoveryIncomplete
	}
	refusal := *ErrRewindRecoveryIncomplete
	refusal.Details = map[string]string{recoveryRootDetail: root, recoveryTokenDetail: token}
	return &refusal
}

func (m *Manager) preflightRestore(ctx context.Context, id, mid string, opts ConversationRewindOptions) error {
	info, err := m.Status(ctx, id)
	if err != nil {
		return err
	}
	cp, err := m.checkpoint(ctx, id, mid)
	if err != nil {
		return err
	}
	if err := m.fileAvailability(ctx, info, cp, opts.Access).err; err != nil {
		return err
	}
	plan, err := m.previewFilePlan(ctx, cp)
	if err != nil {
		return err
	}
	if plan.Digest != opts.ExpectedRestorePlanDigest {
		return ErrRewindPlanChanged
	}
	return nil
}

func (m *Manager) previewFilePlan(
	ctx context.Context,
	cp store.SessionCheckpoint,
) (sessioncheckpoint.RestorePlan, error) {
	ctx, cancel := context.WithTimeout(ctx, m.checkpoints.settings.Load().CaptureTimeout)
	defer cancel()
	release, err := m.checkpoints.shadow.AcquireCheckoutLock(ctx, cp.CheckoutRoot)
	if err != nil {
		return sessioncheckpoint.RestorePlan{}, err
	}
	defer release()
	return m.restorePlanLocked(ctx, cp)
}

func (m *Manager) restorePlanLocked(
	ctx context.Context,
	cp store.SessionCheckpoint,
) (sessioncheckpoint.RestorePlan, error) {
	var rules []string
	skipped, err := m.checkpoints.shadow.ReadSkippedPaths(ctx, cp.CheckoutRoot, cp.SkippedPathsJSON)
	if err != nil ||
		json.Unmarshal([]byte(cp.BaselineIgnoreRulesJSON), &rules) != nil {
		return sessioncheckpoint.RestorePlan{}, ErrRewindSkippedPathConflict
	}
	opts := checkpointOptions(m.checkpoints.settings.Load())
	plan, err := m.checkpoints.shadow.DiffWorkingTreeToBaseline(
		ctx,
		cp.CheckoutRoot,
		cp.BaselineTreeOID,
		cp.HeadSHA,
		skipped,
		rules,
		opts,
	)
	if plan.SkippedConflict != "" || errors.Is(err, sessioncheckpoint.ErrSkippedPathConflict) {
		return plan, ErrRewindSkippedPathConflict
	}
	if err != nil || plan.Digest == "" {
		return plan, ErrRewindFilesUnavailable
	}
	if _, err := verifiedCheckpointIdentity(ctx, cp.CheckoutRoot, cp.CheckoutIdentityJSON); err != nil {
		return sessioncheckpoint.RestorePlan{}, err
	}
	return plan, nil
}

func (m *Manager) commitCheckpointRewind(
	ctx context.Context,
	id string,
	cut store.ConversationRewindRequest,
	opts ConversationRewindOptions,
) (store.ConversationRewindResult, error) {
	if !opts.RestoreFiles {
		execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		return m.commitConversationRewind(execCtx, id, cut, nil)
	}
	var zero store.ConversationRewindResult
	cp, err := m.checkpoint(ctx, id, cut.MessageID)
	if err != nil {
		return zero, err
	}
	if cp.FileState != checkpointFileReady || cp.CheckoutRoot == "" || m.checkpoints == nil {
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
	return m.applyRewindPlan(ctx, info, plan, cut, cp.CheckoutIdentityJSON)
}

func (m *Manager) applyRewindPlan(
	ctx context.Context,
	info *Info,
	plan sessioncheckpoint.RestorePlan,
	cut store.ConversationRewindRequest,
	identityJSON string,
) (store.ConversationRewindResult, error) {
	var zero store.ConversationRewindResult
	execCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	ref := sessioncheckpoint.RecoveryRef(info.ID, cut.IdempotencyKey)
	paths := rewindJournalPaths(plan.Diff.Files)
	identity, err := verifiedCheckpointIdentity(ctx, plan.CheckoutRoot, identityJSON)
	if err != nil {
		return zero, err
	}
	row := store.CheckoutRecovery{
		CheckoutIdentity:       identity,
		SourceMessageID:        cut.MessageID,
		CreatedDirectoriesJSON: "[]",
		IdempotencyKey:         cut.IdempotencyKey,
		RequestHash:            cut.RequestHash,
		SessionID:              info.ID,
		WorkspaceID:            info.WorkspaceID,
		Profile:                info.ProfileID,
		CheckoutRoot:           plan.CheckoutRoot,
		BaselineTreeOID:        plan.BaselineTreeOID,
		PreRestoreTreeOID:      plan.CurrentTreeOID,
		SafetyRef:              ref,
		Phase:                  checkoutRecoveryPrepared,
		PlannedPathsJSON:       checkpointStrings(paths),
		AppliedPathsJSON:       "[]",
		CreatedAt:              m.now().UTC(),
	}
	if err := m.prepareRewindJournal(execCtx, &row); err != nil {
		return zero, err
	}
	if err := m.applyJournalPaths(execCtx, &row, paths, cut.MessageID); err != nil {
		return zero, err
	}
	if _, err := verifiedCheckpointIdentity(execCtx, plan.CheckoutRoot, identityJSON); err != nil {
		m.logRewindFailure(ctx, &row, "verify_checkout", err)
		return zero, m.requireCheckoutInspection(execCtx, &row)
	}
	stored, err := m.commitConversationRewind(execCtx, info.ID, cut, &plan)
	if errors.Is(err, ErrRewindRecoveryIncomplete) {
		// A concurrent edit makes an automatic rollback unsafe. Keep the safety pin.
		m.logRewindFailure(ctx, &row, "verify_restored_paths", err)
		return zero, m.requireCheckoutInspection(execCtx, &row)
	}
	recoveryCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer stop()
	if errors.Is(err, ErrRewindOutcomeUnknown) {
		m.logRewindFailure(ctx, &row, "unknown_commit", err)
		// Keep files_restored and its safety pin until the writer settles.
		return zero, ErrRewindOutcomeUnknown
	}
	if err != nil {
		receipt, committed, readErr := m.confirmRewindCommit(recoveryCtx, row)
		if readErr != nil {
			m.logRewindFailure(ctx, &row, "confirm_commit", readErr)
			return zero, ErrRewindOutcomeUnknown
		}
		if !committed {
			m.logRewindFailure(ctx, &row, "commit", err)
			return zero, restoreFailedError(m.compensateRewind(ctx, &row) == nil)
		}
		stored = receipt
	}
	if _, err := m.finishCheckoutRecovery(recoveryCtx, &row, checkoutRecoveryCommitted); err != nil {
		// The receipt already proves the cut. Startup will settle the pending journal.
		m.logger.WarnContext(ctx, "session.rewind.journal_pending", "session_id", row.SessionID, "error", err)
	}
	return stored, nil
}

func (m *Manager) prepareRewindJournal(ctx context.Context, row *store.CheckoutRecovery) error {
	old, found, err := m.checkpoints.recovery.CheckoutRecovery(ctx, row.SessionID, row.IdempotencyKey)
	if err != nil {
		m.logRewindFailure(ctx, row, "read_journal", err)
		return ErrRewindRecoveryIncomplete
	}
	if found &&
		(old.SessionID != row.SessionID || old.RequestHash != row.RequestHash || old.Phase != checkoutRecoveryRolledBack) {
		return store.ErrConversationRewindIdempotencyConflict
	}
	if err := m.checkpoints.shadow.PinTree(ctx, row.CheckoutRoot, row.SafetyRef, row.PreRestoreTreeOID); err != nil {
		m.logRewindFailure(ctx, row, "pin_tree", err)
		return restoreFailedError(true)
	}
	if err := m.persistRecovery(ctx, row); err != nil {
		// An uncertain journal write must keep its pin.
		m.logRewindFailure(ctx, row, "prepare_journal", err)
		return restoreFailedError(false)
	}
	return nil
}

func rewindJournalPaths(files []sessioncheckpoint.FileChange) []string {
	paths := make([]string, len(files))
	for i := range files {
		paths[i] = files[i].Path
	}
	return paths
}

func (m *Manager) applyJournalPaths(
	ctx context.Context,
	row *store.CheckoutRecovery,
	paths []string,
	messageID string,
) error {
	applied := make([]string, 0, len(paths))
	var created []string
	for _, path := range paths {
		err := m.checkpoints.shadow.ApplyChange(
			ctx,
			row.CheckoutRoot,
			row.PreRestoreTreeOID,
			row.BaselineTreeOID,
			path,
			sessioncheckpoint.ApplyHooks{
				Intent: func() error {
					row.PendingPath = path
					if err := m.persistRecovery(ctx, row); err != nil {
						row.PendingPath = "" // Apply stops before publication if the intent fails.
						return err
					}
					current, err := checkoutIdentity(ctx, row.CheckoutRoot)
					if err != nil || current != row.CheckoutIdentity {
						return ErrRewindCheckoutMismatch
					}
					return nil
				},
				CreatedDirectory: func(directory string) {
					created = append(created, directory)
					row.CreatedDirectoriesJSON = checkpointStrings(created)
				},
				Complete: func() error {
					applied = append(applied, path)
					row.AppliedPathsJSON = checkpointStrings(applied)
					row.PendingPath = ""
					return m.persistRecovery(ctx, row)
				},
			},
		)
		if err != nil {
			rolledBack := m.compensateFailedChange(ctx, row, path, err) == nil
			m.logger.WarnContext(
				ctx,
				"session.rewind.file_restore_failed",
				"session_id",
				row.SessionID,
				"target_message_id",
				messageID,
				"cause", rewindFailureReason(err),
				"rolled_back",
				rolledBack,
				"safety_ref",
				row.SafetyRef,
			)
			if rolledBack && errors.Is(err, sessioncheckpoint.ErrPreimageChanged) {
				return ErrRewindPlanChanged
			}
			if rolledBack && errors.Is(err, sessioncheckpoint.ErrSkippedPathConflict) {
				return ErrRewindSkippedPathConflict
			}
			return restoreFailedError(rolledBack)
		}
	}
	row.Phase = checkoutRecoveryRestored
	if err := m.persistRecovery(ctx, row); err != nil {
		m.logRewindFailure(ctx, row, "record_restore", err)
		return restoreFailedError(m.compensateRewind(ctx, row) == nil)
	}
	return nil
}

func rewindFailureReason(err error) string {
	switch {
	case errors.Is(err, sessioncheckpoint.ErrPreimageChanged):
		return "preimage_changed"
	case errors.Is(err, sessioncheckpoint.ErrSkippedPathConflict):
		return "skipped_path_conflict"
	case errors.Is(err, sessioncheckpoint.ErrUnreadableRecoveryRef):
		return "recovery_ref_unreadable"
	default:
		return diagnostics.FailureReason(err)
	}
}

func (m *Manager) compensateFailedChange(
	ctx context.Context,
	row *store.CheckoutRecovery,
	path string,
	err error,
) error {
	// A syscall error alone cannot prove that the file still has its original contents.
	if failure, ok := errors.AsType[*sessioncheckpoint.ApplyError](err); ok && failure.NotPublished &&
		row.PendingPath == path {
		row.PendingPath = ""
	}
	return m.compensateRewind(ctx, row)
}
