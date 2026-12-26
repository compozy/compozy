package session

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/sessioncheckpoint"
	"github.com/compozy/compozy/internal/store"
)

const (
	checkoutRecoveryPrepared   = "prepared"
	checkoutRecoveryRestored   = "files_restored"
	checkoutRecoveryCommitted  = "committed"
	checkoutRecoveryRolledBack = "rolled_back"
	checkoutRecoveryIncomplete = "recovery_incomplete"
)

func (m *Manager) persistRecovery(ctx context.Context, row *store.CheckoutRecovery) error {
	row.UpdatedAt = m.now().UTC()
	return m.checkpoints.recovery.SaveCheckoutRecovery(ctx, *row)
}

func (m *Manager) finishCheckoutRecovery(ctx context.Context, row *store.CheckoutRecovery, phase string) (bool, error) {
	before := row.Phase
	row.Phase = phase
	row.PendingPath = ""
	row.LastError = ""
	row.ReleasePending = true
	if err := m.persistRecovery(ctx, row); err != nil {
		return false, err
	}
	m.logger.InfoContext(
		ctx,
		"session.rewind.recovery_reconciled",
		"session_id",
		row.SessionID,
		"from_phase",
		before,
		"to_phase",
		phase,
	)
	// Persist the terminal phase first. A failed release is cleanup work,
	// and cannot change a committed receipt or a confirmed rollback.
	removed, err := m.releaseRecoveryPin(ctx, row)
	if err != nil {
		m.logger.WarnContext(ctx, "session.rewind.pin_release_pending", "session_id", row.SessionID, "error", err)
	}
	return removed, nil
}

func (m *Manager) markRecoveryIncomplete(ctx context.Context, row *store.CheckoutRecovery) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	row.Phase = checkoutRecoveryIncomplete
	row.LastError = "The checkout requires inspection."
	if err := m.persistRecovery(ctx, row); err != nil {
		m.logger.ErrorContext(
			ctx,
			"session.rewind.recovery_incomplete",
			"session_id",
			row.SessionID,
			"reason",
			"journal_unavailable",
			"cause", diagnostics.FailureReason(err),
		)
		return ErrRewindRecoveryIncomplete
	}
	return nil
}

// A persisted inspection flag still blocks restoration. Preserve any journal error for the caller.
func (m *Manager) requireCheckoutInspection(ctx context.Context, row *store.CheckoutRecovery) error {
	if err := m.markRecoveryIncomplete(ctx, row); err != nil {
		return fmt.Errorf("session: persist inspection requirement: %w", err)
	}
	return ErrRewindRecoveryIncomplete
}

func (m *Manager) logRewindFailure(ctx context.Context, row *store.CheckoutRecovery, step string, err error) {
	m.logger.WarnContext(ctx, "session.rewind.failed", "session_id", row.SessionID, "phase", row.Phase,
		"step", step, "cause", rewindFailureReason(err))
}

func (m *Manager) compensateRewind(ctx context.Context, row *store.CheckoutRecovery) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	identity, err := checkoutIdentity(ctx, row.CheckoutRoot)
	if err != nil {
		m.logRewindFailure(ctx, row, "rollback_identity", err)
		return m.requireCheckoutInspection(ctx, row)
	}
	var paths, directories []string
	if identity != row.CheckoutIdentity || row.PendingPath != "" ||
		json.Unmarshal([]byte(row.AppliedPathsJSON), &paths) != nil ||
		json.Unmarshal([]byte(row.CreatedDirectoriesJSON), &directories) != nil {
		return m.requireCheckoutInspection(ctx, row)
	}
	for _, path := range slices.Backward(paths) {
		if err := m.checkpoints.shadow.ApplyChange(
			ctx,
			row.CheckoutRoot,
			row.BaselineTreeOID,
			row.PreRestoreTreeOID,
			path,
			sessioncheckpoint.ApplyHooks{},
		); err != nil {
			m.logRewindFailure(ctx, row, "rollback_file", err)
			return m.requireCheckoutInspection(ctx, row)
		}
	}
	if err := sessioncheckpoint.RemoveCreatedDirectories(ctx, row.CheckoutRoot, directories); err != nil {
		m.logRewindFailure(ctx, row, "rollback_directories", err)
		return m.requireCheckoutInspection(ctx, row)
	}
	if _, err := m.finishCheckoutRecovery(ctx, row, checkoutRecoveryRolledBack); err != nil {
		m.logRewindFailure(ctx, row, "record_rollback", err)
		return ErrRewindRecoveryIncomplete
	}
	return nil
}

func (m *Manager) confirmRewindCommit(
	ctx context.Context,
	row store.CheckoutRecovery,
) (receipt store.ConversationRewindResult, found bool, retErr error) {
	recorder, cleanup, err := m.openMutationRecorder(ctx, row.SessionID)
	if err != nil {
		return receipt, false, err
	}
	defer func() { retErr = errors.Join(retErr, cleanup()) }()
	repo, ok := recorder.(store.CheckpointRepository)
	if !ok {
		return receipt, false, errTranscriptProjectionUnavailable
	}
	if err := repo.RewindBarrier(ctx); err != nil {
		return receipt, false, err
	}
	reader, ok := recorder.(store.ConversationRewindReader)
	if !ok {
		return receipt, false, errTranscriptProjectionUnavailable
	}
	return reader.ConversationRewindReceipt(ctx, row.IdempotencyKey, row.RequestHash)
}

func (m *Manager) reconcileCheckout(ctx context.Context, row store.CheckoutRecovery) error {
	ctx, release, err := m.guardMove(ctx, row.SessionID, moveWrite)
	if err != nil {
		return err
	}
	defer release()
	ctx, unlock, err := m.lockConversationOperation(ctx, row.SessionID)
	if err != nil {
		return err
	}
	defer unlock()
	return m.reconcileCheckoutLocked(ctx, row)
}

func (m *Manager) reconcileCheckoutLocked(ctx context.Context, row store.CheckoutRecovery) error {
	leave, err := m.checkpoints.reservations.ReserveExclusive(ctx, row.CheckoutRoot)
	if err != nil {
		return err
	}
	defer leave()
	current, found, err := m.checkpoints.recovery.CheckoutRecovery(ctx, row.SessionID, row.IdempotencyKey)
	if err != nil {
		return err
	}
	if !found || current.Phase == checkoutRecoveryCommitted || current.Phase == checkoutRecoveryRolledBack {
		return nil
	}
	if current.Phase == checkoutRecoveryIncomplete || current.CheckoutRoot != row.CheckoutRoot ||
		current.RequestHash != row.RequestHash {
		return ErrRewindRecoveryIncomplete
	}
	row = current
	_, committed, err := m.confirmRewindCommit(ctx, row)
	if errors.Is(err, ErrSessionNotFound) {
		// A committed deletion no longer has a receipt to prove the outcome.
		return m.requireCheckoutInspection(ctx, &row)
	}
	if err != nil {
		return ErrRewindOutcomeUnknown
	}
	if committed {
		_, err = m.finishCheckoutRecovery(ctx, &row, checkoutRecoveryCommitted)
		return err
	}
	releaseGit, err := m.checkpoints.shadow.AcquireCheckoutLock(ctx, row.CheckoutRoot)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return m.requireCheckoutInspection(ctx, &row)
	}
	defer releaseGit()
	if !m.canCompensateLater(ctx, row) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.requireCheckoutInspection(ctx, &row)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.compensateRewind(ctx, &row)
}

// Bind an inspection to the exact journal records, independent of query order.
func recoveryToken(rows []store.CheckoutRecovery) (string, error) {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b store.CheckoutRecovery) int {
		return strings.Compare(a.IdempotencyKey, b.IdempotencyKey)
	})
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	for _, row := range rows {
		// A string array has an unambiguous encoding even when IDs contain separators.
		if err := encoder.Encode([]string{
			row.WorkspaceID, row.Profile, row.CheckoutRoot, row.CheckoutIdentity, row.SessionID,
			row.IdempotencyKey, row.RequestHash, row.PreRestoreTreeOID, row.BaselineTreeOID,
			row.SafetyRef, row.PendingPath, row.AppliedPathsJSON, row.CreatedDirectoriesJSON,
			store.FormatTimestamp(row.CreatedAt), store.FormatTimestamp(row.UpdatedAt),
		}); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

type CheckoutRecoveryResult struct {
	AcknowledgedRecoveryIDs []string
	AcknowledgedRecords     int
	UnpinnedRefs            int
	PendingCleanupRefs      int
}

// RecoverCheckoutRewind acknowledges an operator inspection. It never writes checkout files.
func (m *Manager) RecoverCheckoutRewind(
	ctx context.Context,
	workspaceID, profile, checkoutRoot, token string,
	acknowledge bool,
) (CheckoutRecoveryResult, error) {
	var result CheckoutRecoveryResult
	if !acknowledge || !filepath.IsAbs(checkoutRoot) || strings.TrimSpace(workspaceID) == "" {
		return result, fmt.Errorf("%w: specify the absolute checkout_root and set acknowledge to true", ErrValidation)
	}
	if strings.TrimSpace(token) == "" {
		return result, fmt.Errorf("%w: specify the recovery_token from the current preview", ErrValidation)
	}
	if m.checkpoints == nil || m.checkpoints.recovery == nil {
		return result, ErrRewindFilesUnavailable
	}
	root, err := checkoutPath(checkoutRoot)
	if err != nil {
		return result, ErrRewindCheckoutUnavailable
	}
	release, err := m.checkpoints.reservations.ReserveExclusive(ctx, root)
	if err != nil {
		return result, err
	}
	defer release()
	inspected, err := m.inspectedCheckoutRecoveries(ctx, workspaceID, profile, root, token)
	if err != nil {
		return result, err
	}
	for _, row := range inspected {
		removed, err := m.finishCheckoutRecovery(ctx, &row, checkoutRecoveryRolledBack)
		if err != nil {
			return result, ErrRewindRecoveryIncomplete
		}
		result.AcknowledgedRecords++
		result.AcknowledgedRecoveryIDs = append(result.AcknowledgedRecoveryIDs, row.IdempotencyKey)
		if removed {
			result.UnpinnedRefs++
		}
		if row.ReleasePending {
			result.PendingCleanupRefs++
		}
	}
	return result, nil
}

// Verify the entire set under the checkout reservation before releasing any pin.
func (m *Manager) inspectedCheckoutRecoveries(
	ctx context.Context, workspaceID, profile, root, token string,
) ([]store.CheckoutRecovery, error) {
	rows, err := m.checkpoints.recovery.PendingCheckoutRecoveries(ctx)
	if err != nil {
		return nil, ErrRewindRecoveryIncomplete
	}
	var inspected []store.CheckoutRecovery
	for _, row := range rows {
		if row.CheckoutRoot != root || row.Phase != checkoutRecoveryIncomplete || row.WorkspaceID != workspaceID ||
			row.Profile != profile {
			continue
		}
		if row.SafetyRef != sessioncheckpoint.RecoveryRef(row.SessionID, row.IdempotencyKey) {
			return nil, ErrRewindRecoveryIncomplete
		}
		inspected = append(inspected, row)
	}
	if len(inspected) == 0 {
		return nil, ErrSessionNotFound
	}
	current, err := recoveryToken(inspected)
	if err != nil {
		return nil, ErrRewindRecoveryIncomplete
	}
	if current != token {
		refusal := *ErrRewindPlanChanged
		refusal.Message = "The recovery records changed. Inspect the checkout again."
		refusal.Details = map[string]string{
			"refresh_preview": "true", recoveryRootDetail: root, recoveryTokenDetail: current,
		}
		return nil, &refusal
	}
	return inspected, nil
}

// Check the durable receipt before any restore admission check. If the first
// read raced an admitted writer, reconcile its journal and read again.
func (m *Manager) rewindRequestReceipt(
	ctx context.Context,
	request conversationRewindRequest,
) (store.ConversationRewindResult, bool, error) {
	id, key, hash := request.sessionID, request.idempotencyKey, request.requestHash
	receipt, found, err := m.rewindReceipt(ctx, id, key, hash)
	if err != nil || !request.options.RestoreFiles || m.checkpoints == nil || m.checkpoints.recovery == nil {
		return receipt, found, err
	}
	row, exists, err := m.checkpoints.recovery.CheckoutRecovery(ctx, id, key)
	if err != nil && !found {
		return receipt, false, ErrRewindOutcomeUnknown
	}
	if !exists || row.SessionID != id || row.RequestHash != hash {
		return receipt, found, nil
	}
	if row.Phase == checkoutRecoveryCommitted && !found {
		return receipt, false, ErrRewindOutcomeUnknown
	}
	if row.Phase != checkoutRecoveryRestored && row.Phase != checkoutRecoveryPrepared {
		return receipt, found, nil
	}
	if err := m.reconcileCheckoutLocked(ctx, row); err != nil {
		if found {
			// A durable receipt takes precedence over delayed journal cleanup.
			return receipt, true, nil
		}
		return receipt, false, ErrRewindOutcomeUnknown
	}
	if found {
		return receipt, true, nil
	}
	if _, err := m.reconcilePendingRewind(ctx, id); err != nil {
		return receipt, false, ErrRewindOutcomeUnknown
	}
	return m.rewindReceipt(ctx, id, key, hash)
}
