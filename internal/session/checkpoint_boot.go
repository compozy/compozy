package session

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/compozy/compozy/internal/store"
)

// CheckpointResumeFilter applies to one boot. A zero value permits all sessions.
type CheckpointResumeFilter struct {
	roots    map[string]bool
	sessions map[string]bool
}

func (f *CheckpointResumeFilter) blockCheckout(root, sessionID string) {
	// Periodic garbage collection has no restart admission to filter.
	if f == nil {
		return
	}
	if !filepath.IsAbs(root) {
		// A damaged path must not silently admit its session.
		if f.sessions == nil {
			f.sessions = make(map[string]bool)
		}
		f.sessions[sessionID] = true
		return
	}
	if f.roots == nil {
		f.roots = make(map[string]bool)
	}
	f.roots[root] = true
}

func (f *CheckpointResumeFilter) blocks(ctx context.Context, m *Manager, id string) bool {
	if f.sessions[id] {
		return true
	}
	if len(f.roots) == 0 {
		return false
	}
	root, err := m.sessionCheckoutRoot(ctx, id)
	if err != nil {
		// Only this session lacks proof of isolation.
		return true
	}
	for other := range f.roots {
		if CheckoutPathsOverlap(root, other) {
			return true
		}
	}
	return false
}

func (m *Manager) sessionCheckoutRoot(ctx context.Context, id string) (string, error) {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil {
		return "", err
	}
	return checkoutPath(meta.CWDValue())
}

// RecoverCheckpointRewinds returns nil only if the journal cannot identify affected checkouts.
// A partial recovery returns both its errors and the filter for the remaining boot work.
func (m *Manager) RecoverCheckpointRewinds(ctx context.Context) (*CheckpointResumeFilter, error) {
	blocked := &CheckpointResumeFilter{sessions: make(map[string]bool)}
	if m.checkpoints == nil {
		return blocked, nil
	}
	var rows []store.CheckoutRecovery
	if repo := m.checkpoints.recovery; repo != nil {
		var err error
		rows, err = repo.PendingCheckoutRecoveries(ctx)
		if err != nil {
			return nil, err
		}
	}
	var failures []error
	if err := m.reconcileCheckoutWriters(ctx, blocked); err != nil {
		failures = append(failures, err)
	}
	for _, row := range rows {
		if row.Phase == checkoutRecoveryIncomplete {
			blocked.blockCheckout(row.CheckoutRoot, row.SessionID)
			continue
		}
		if err := m.reconcileCheckout(ctx, row); err != nil {
			blocked.blockCheckout(row.CheckoutRoot, row.SessionID)
			failures = append(failures, err)
		}
	}
	// Include cleanup attempts for pins released by this reconciliation.
	if err := m.retryRecoveryPins(ctx, blocked); err != nil {
		failures = append(failures, err)
	}
	err := m.visitCheckpointSessions(ctx, func(ctx context.Context, id string) error {
		if blocked.blocks(ctx, m, id) {
			return nil
		}
		_, err := m.reconcilePendingRewind(ctx, id)
		if err != nil {
			blocked.sessions[id] = true
			if root, readErr := m.sessionCheckoutRoot(ctx, id); readErr == nil {
				blocked.blockCheckout(root, id)
			}
		}
		return err
	})
	return blocked, errors.Join(err, errors.Join(failures...))
}
