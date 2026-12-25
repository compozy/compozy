package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

// ReconcileDerivedSessionEvents re-emits session.derived for committed derived children
// whose ledger row is missing (ADR-007: a crash between the child's commit and the event
// write). The receipt's immutable outcome is the payload source; a child that already has
// the event, lost its derivation (cleared conversation), or has no matching receipt is
// skipped. So is a child that was created before retainedSince: retention removed its event, and
// nothing was lost. A zero retainedSince means that no retention runs. It runs at boot before new
// work is admitted and returns the re-emitted count.
func (m *Manager) ReconcileDerivedSessionEvents(
	ctx context.Context, infos []*Info, retainedSince time.Time,
) (int, error) {
	if m == nil {
		return 0, errors.New("session: manager is required")
	}
	if ctx == nil {
		return 0, errors.New("session: derived event reconciliation context is required")
	}
	if m.eventLedger == nil {
		return 0, nil
	}
	derivations, ok := m.creationStore.(store.SessionDerivationStore)
	if !ok || derivations == nil {
		return 0, nil
	}
	derived := make([]*Info, 0)
	for _, info := range infos {
		if info != nil && info.Derivation != nil && info.Derivation.Kind.Derivation() {
			derived = append(derived, info)
		}
	}
	if len(derived) == 0 {
		return 0, nil
	}
	recorded, err := m.recordedDerivedSessions(ctx)
	if err != nil {
		return 0, err
	}
	emitted := 0
	var failures []error
	for _, info := range derived {
		if err := ctx.Err(); err != nil {
			return emitted, fmt.Errorf("session: derived event reconciliation canceled: %w", err)
		}
		if _, found := recorded[info.ID]; !found && !info.CreatedAt.Before(retainedSince) {
			reemitted, err := m.reconcileDerivedSessionEvent(ctx, derivations, info)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			if reemitted {
				emitted++
			}
		}
		if err := m.recoverSideFirstPrompt(ctx, derivations, info); err != nil {
			failures = append(failures, err)
		}
	}
	return emitted, errors.Join(failures...)
}

// recordedDerivedSessions returns the sessions that have a session.derived row. One ledger read
// serves every child, because the ledger can be large and each start checks all retained sessions.
func (m *Manager) recordedDerivedSessions(ctx context.Context) (map[string]struct{}, error) {
	rows, err := m.eventLedger.ListEventSummaries(ctx, store.EventSummaryQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.SessionDerived,
	})
	if err != nil {
		return nil, fmt.Errorf("session: read session.derived events: %w", err)
	}
	recorded := make(map[string]struct{}, len(rows))
	for index := range rows {
		recorded[rows[index].SessionID] = struct{}{}
	}
	return recorded, nil
}

// reconcileDerivedSessionEvent re-emits the missing event of one derived child.
func (m *Manager) reconcileDerivedSessionEvent(
	ctx context.Context,
	derivations store.SessionDerivationStore,
	info *Info,
) (bool, error) {
	key := strings.TrimSpace(info.Derivation.IdempotencyKey)
	if key == "" {
		return false, nil
	}
	receipt, found, err := derivations.SessionDerivationReceipt(ctx, info.WorkspaceID, key, info.ProfileID)
	if err != nil {
		return false, fmt.Errorf("session: read derive receipt for %q: %w", info.ID, err)
	}
	if !found || receipt.ChildSessionID != info.ID {
		return false, nil
	}
	// The event belongs to the creation of the child, not to this start of the daemon.
	if err := m.writeSessionDerivedEvent(
		ctx, info, *info.Derivation, receipt.Outcome, info.CreatedAt,
	); err != nil {
		return false, err
	}
	return true, nil
}
