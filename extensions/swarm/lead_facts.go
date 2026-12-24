package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// recordLeadFacts derives the lead row from the stored state of the swarm. It runs in the transaction that
// changes that state. A late change of an older swarm of the same lead writes nothing.
func recordLeadFacts(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO lead_facts
			(lead_session_id, swarm_id, outcome, open_left, revision, published_revision)
		SELECT s.lead_session_id, s.id, CASE WHEN s.state = 'finished' THEN COALESCE(s.outcome, 'finished') END,
			(SELECT COUNT(*) FROM swarm_left l
				WHERE l.swarm_id = s.id AND l.handled_at IS NULL AND s.state = 'finished'), 1, 0
		FROM swarms s WHERE s.id = ? AND s.id = (
			SELECT newest.id FROM swarms newest
			WHERE newest.lead_session_id = s.lead_session_id AND newest.state <> 'starting'
			ORDER BY newest.created_at DESC, newest.rowid DESC LIMIT 1)
		ON CONFLICT (lead_session_id) DO UPDATE SET swarm_id = excluded.swarm_id, outcome = excluded.outcome,
			open_left = excluded.open_left, revision = lead_facts.revision + 1`, id)
	if err != nil {
		return fmt.Errorf("swarm %s: record lead facts: %w", id, err)
	}
	return nil
}

// claimLeadFacts gives the lead row to a swarm that opens. The committed start annotation already has no
// outcome, so the host needs no other update.
func claimLeadFacts(ctx context.Context, tx *sql.Tx, id string) error {
	if err := recordLeadFacts(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE lead_facts SET published_revision = revision WHERE swarm_id = ?", id)
	if err != nil {
		return fmt.Errorf("swarm %s: claim lead facts: %w", id, err)
	}
	return nil
}

// publishPendingLeadFacts sends the pending rows of one swarm, or of the workspace, and reports whether a row
// needs the normal retry delay. Only the reconciliation goroutine calls it, so the sends for one session are in
// sequence. An archived lead keeps its row until it is active again, and that change starts a reconciliation.
// A lead that this swarm does not own has no such change, so its row needs the retry.
func (p *provider) publishPendingLeadFacts(
	ctx context.Context, c call, id string, catalog map[string]contracts.AnnotatedSessionSummary,
) bool {
	if c.db.readOnly {
		return true
	}
	pending, err := pendingLeadFacts(ctx, c.db, id)
	if err != nil {
		slog.WarnContext(ctx, "Could not read pending Swarm lead facts", "workspace_id", c.workspace, "error", err)
		return false
	}
	allPublished := true
	for _, fact := range pending {
		row, found := catalog[fact.leadSessionID]
		if !found || !isSwarmLead(fact.swarmID, row.Annotation) {
			allPublished = false
			continue
		}
		if row.Archived {
			continue
		}
		if err := publishLeadFacts(ctx, c, fact.leadSessionID); err != nil {
			slog.DebugContext(ctx, "Could not publish Swarm lead facts",
				"session_id", fact.leadSessionID, "swarm_id", fact.swarmID, "error", err)
			allPublished = false
		}
	}
	return allPublished
}

type leadFactOwner struct {
	leadSessionID, swarmID string
}

func pendingLeadFacts(ctx context.Context, db *swarmStore, id string) (owners []leadFactOwner, err error) {
	rows, err := db.QueryContext(ctx, `SELECT lead_session_id, swarm_id FROM lead_facts
		WHERE published_revision < revision AND (?1 = '' OR swarm_id = ?1) ORDER BY rowid`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var owner leadFactOwner
		if err := rows.Scan(&owner.leadSessionID, &owner.swarmID); err != nil {
			return nil, err
		}
		owners = append(owners, owner)
	}
	return owners, rows.Err()
}

// publishLeadFacts sends the newest committed row of one lead session. One goroutine owns all sends. A row that
// changes during a send stays pending, and the next pass of the loop sends its new revision.
func publishLeadFacts(ctx context.Context, c call, leadSessionID string) error {
	for {
		var swarmID, outcome string
		var left, revision int
		err := c.db.QueryRowContext(ctx, `SELECT swarm_id, COALESCE(outcome, ''), open_left, revision
			FROM lead_facts WHERE lead_session_id = ? AND published_revision < revision`, leadSessionID).
			Scan(&swarmID, &outcome, &left, &revision)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read lead facts of session %s: %w", leadSessionID, err)
		}
		if _, err := c.host.AnnotateSession(ctx, contracts.SessionsAnnotateParams{
			WorkspaceID: c.workspace, SessionID: leadSessionID, ExpectKey: &swarmID,
			Annotation: &contracts.SessionAnnotationPayload{
				Namespace: Name, Key: swarmID, Kind: roleLead, Name: roleLead, Outcome: outcome, Left: left,
			},
		}); err != nil {
			return fmt.Errorf("send lead facts of session %s: %w", leadSessionID, err)
		}
		if _, err := c.db.ExecContext(ctx, `UPDATE lead_facts SET published_revision = revision
			WHERE lead_session_id = ? AND swarm_id = ? AND revision = ?`, leadSessionID, swarmID, revision); err != nil {
			return fmt.Errorf("record published lead facts of session %s: %w", leadSessionID, err)
		}
	}
}
