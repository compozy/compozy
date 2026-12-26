package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// SetCredentialDecisionCommitSignal observes decisions made outside the credential engine.
func (g *SessionRepo) SetCredentialDecisionCommitSignal(signal func(context.Context, credential.Change)) {
	h := g.outboxSignals
	h.mu.Lock()
	defer h.mu.Unlock()
	h.credentialDecision = signal
}

func (h *outboxSignalHub) observesCredentialDecisions() bool {
	if h == nil {
		return false
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.credentialDecision != nil
}

type sessionDecisions struct {
	pending []sqlcgen.PendingSessionCredentialsRow
	changes []credential.Change
}

// withSessionEndTransaction tracks requests for operations that know their session IDs before the write.
func (g *SessionRepo) withSessionEndTransaction(
	ctx context.Context,
	action string,
	ids []string,
	run func(globalSQLExecutor) error,
) error {
	return g.withImmediateTransaction(ctx, action, func(exec globalSQLExecutor) error {
		if err := captureSessionCredentials(ctx, exec, ids...); err != nil {
			return err
		}
		return run(exec)
	})
}

// Capture pending requests for case summaries and optional hooks before a deletion can cascade.
func captureSessionCredentials(ctx context.Context, exec globalSQLExecutor, ids ...string) error {
	tx, ok := exec.(*outboxSignalExecutor)
	if !ok || len(ids) == 0 {
		return nil
	}
	encoded, err := subagentIDsJSON(ids)
	if err != nil {
		return err
	}
	rows, err := sqlcgen.New(tx).PendingSessionCredentials(ctx, encoded)
	if err != nil {
		return err
	}
	tx.decisions.pending = append(tx.decisions.pending, rows...)
	return nil
}

// Read the trigger's result under the same writer lock. A repeated stop or a restart
// can leave the request pending. A deleted request has no row to read.
func (tx *outboxSignalExecutor) collectSessionDecisions(ctx context.Context, now time.Time) error {
	q := sqlcgen.New(tx)
	notify := tx.signals.observesCredentialDecisions()
	changed := make(map[string]bool)
	for _, row := range tx.decisions.pending {
		status, err := q.SessionCredentialDecision(ctx, row.RequestID)
		if errors.Is(err, sql.ErrNoRows) {
			status = credential.RequestCanceled
			if now.Unix() >= row.ExpiresAt {
				status = credential.RequestExpired
			}
		} else if err != nil {
			return err
		}
		if status == credential.RequestPending {
			continue
		}
		if !changed[row.SessionID] {
			recordCaseCredentialChange(ctx, tx, row.SessionID, now)
			changed[row.SessionID] = true
		}
		if !notify {
			continue
		}
		request := credential.Request{
			RequestID: row.RequestID, ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID,
			SessionID: row.SessionID, Status: status,
		}
		if err := json.Unmarshal([]byte(row.FieldsJson), &request.Fields); err != nil {
			return err
		}
		tx.decisions.changes = append(tx.decisions.changes, credential.Change{Request: &request})
	}
	return nil
}

func (h *outboxSignalHub) publishCredentialDecisions(ctx context.Context, changes []credential.Change) {
	if h == nil || len(changes) == 0 {
		return
	}
	h.mu.RLock()
	signal := h.credentialDecision
	h.mu.RUnlock()
	if signal != nil {
		for _, change := range changes {
			signal(ctx, change)
		}
	}
}
