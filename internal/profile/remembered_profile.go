package profile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// SettleRememberedProfile completes the lifecycle operation that still reserves the
// installation's remembered profile, when that operation can complete without the daemon
// runtime.
//
// The daemon applies the remembered profile's config layer at boot, and that layer lives
// in the profile's directory. A rename a crash left between the database update and the
// filesystem move keeps the layer under the previous directory name, so the boot would
// read the profile's config from the wrong directory. Settling the operation here moves
// the directory to its final name first, so the layer the boot applies is the one the
// operator wrote.
//
// The operation settles here only when its journaled steps touch the profile directory
// alone. An operation that also owes a desktop purge, a terminal journal sweep or a tool
// artifact sweep needs the runtime the daemon wires after boot, and stays with the
// recovery that runs then. A failed operation stays too: it needs an explicit retry.
func (m *Manager) SettleRememberedProfile(ctx context.Context) error {
	if ctx == nil {
		return errors.New("profile: settle remembered profile context is required")
	}
	m.opMu.Lock()
	defer m.opMu.Unlock()

	remembered, found, err := m.rememberedSelection(ctx, Lens{Kind: SelectionLensGlobal})
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	op, found, err := m.pendingOperation(ctx, remembered.ID)
	if err != nil {
		return err
	}
	if !found {
		return nil
	}
	settleable, err := m.settleableOperation(ctx, op)
	if err != nil {
		return err
	}
	if !settleable {
		return nil
	}
	return m.finalizeOperation(ctx, op.ID, true)
}

// pendingOperation returns the unfinished lifecycle operation that reserves one profile.
// The oldest reservation wins, matching the availability check that guards the profile.
func (m *Manager) pendingOperation(ctx context.Context, profileID string) (LifecycleOp, bool, error) {
	var opID string
	err := m.store.ReadDB().QueryRowContext(
		ctx,
		`SELECT id FROM profile_lifecycle_ops
		 WHERE profile_id = ? AND status <> 'done' ORDER BY created_at LIMIT 1`,
		profileID,
	).Scan(&opID)
	if errors.Is(err, sql.ErrNoRows) {
		return LifecycleOp{}, false, nil
	}
	if err != nil {
		return LifecycleOp{}, false, fmt.Errorf("profile: read pending operation for %q: %w", profileID, err)
	}
	op, err := m.getOperation(ctx, opID)
	if err != nil {
		return LifecycleOp{}, false, err
	}
	return op, true, nil
}

// settleableOperation reports whether an operation can complete before the daemon wires
// its runtime dependencies.
//
// Every journaled step must touch the profile directory alone. The archive and delete
// operations also owe a desktop purge, a terminal journal sweep and a tool artifact
// sweep, which need the runtime the daemon wires later. A failed operation needs an
// explicit retry, not a boot that settles it.
func (m *Manager) settleableOperation(ctx context.Context, op LifecycleOp) (bool, error) {
	if op.Status != opStatusApplied && op.Status != opStatusFinalizing {
		return false, nil
	}
	steps, err := m.pendingSteps(ctx, op.ID)
	if err != nil {
		return false, err
	}
	for _, step := range steps {
		if !settleableLifecycleStep(step.Action) {
			return false, nil
		}
	}
	return true, nil
}

// settleableLifecycleStep reports whether a journaled step touches only the profile
// directory, so it can complete before the daemon wires its runtime dependencies.
func settleableLifecycleStep(action string) bool {
	switch action {
	case stepMkdirProfile, stepWriteDeclaredSeed, stepRenameProfile:
		return true
	default:
		return false
	}
}
