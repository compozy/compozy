package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type caseMessageTarget struct {
	caseID   string
	callerID string
}

// Resolve turn ownership before taking the writer. A recipient can already have thousands of attempts.
func caseMessageTargets(
	ctx context.Context,
	q *sqlcgen.Queries,
	row *sqlcgen.SessionPromptAdmission,
) ([]caseMessageTarget, error) {
	var targets []caseMessageTarget
	seen := map[string]bool{}
	if row.State == store.SessionPromptAdmissionIndeterminate {
		attempts, err := q.ListCaseAdmissionAttempts(ctx, row.ID)
		if err != nil {
			return nil, err
		}
		for _, attempt := range attempts {
			if attempt.Kind == caseKindPrompted && !seen[attempt.CaseID] {
				seen[attempt.CaseID] = true
				targets = append(targets, caseMessageTarget{caseID: attempt.CaseID})
			}
		}
	}
	origin, ok := caseMessageSender(ctx, row)
	if !ok || row.State == store.SessionPromptAdmissionReserved {
		return targets, nil
	}
	message := caseMessage{row: row, origin: origin}
	callers, err := message.callers(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, caller := range callers {
		if !seen[caller.CaseID] {
			seen[caller.CaseID] = true
			targets = append(targets, caseMessageTarget{caseID: caller.CaseID, callerID: caller.ID})
		}
	}
	return targets, nil
}

func (b *caseBackfill) replayMessage(ctx context.Context, id string) error {
	row, err := b.repo.readQueries.GetCaseAdmission(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var targets []caseMessageTarget
	if err == nil {
		targets, err = caseMessageTargets(ctx, b.repo.readQueries, &row)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return b.writeTargets(ctx, id, len(targets), func(ctx context.Context, tx *store.WriteTx, i int) error {
		current, err := sqlcgen.New(tx).GetCaseAdmission(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		targets[i].replay(ctx, tx, &current, b.now)
		return nil
	})
}

func (target caseMessageTarget) replay(
	ctx context.Context,
	exec globalSQLExecutor,
	row *sqlcgen.SessionPromptAdmission,
	now time.Time,
) {
	q := sqlcgen.New(exec)
	if row.State == store.SessionPromptAdmissionReserved {
		return
	}
	if target.callerID == "" {
		caseSavepoint(ctx, exec, loopRunEventPayloadKeyMessage, &target.caseID, row.ID, now, func() error {
			a, err := q.GetCaseAttempt(ctx, "prompted_"+row.ID+"_"+target.caseID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			return endUndeliveredCaseMessage(ctx, q, row, &a)
		})
		return
	}
	origin, ok := caseMessageSender(ctx, row)
	if !ok {
		return
	}
	at, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		warnCaseRead(ctx, "case message time invalid", "error", err)
		return
	}
	message := caseMessage{row: row, origin: origin}
	message.target, err = q.GetCaseSession(ctx, row.SessionID)
	if err != nil {
		warnCaseRead(ctx, "case message target failed", "error", err)
		return
	}
	caseSavepoint(ctx, exec, loopRunEventPayloadKeyMessage, &target.caseID, row.ID, at, func() error {
		caller, err := q.GetCaseAttempt(ctx, target.callerID)
		if err != nil {
			return err
		}
		if caller.CaseID != target.caseID ||
			(caller.SessionID != origin.SessionID && caller.SessionID != row.SessionID) {
			return nil
		}
		return message.write(ctx, q, target.callerID, target.caseID)
	})
}

func prepareCaseMessageRepair(
	ctx context.Context,
	q *sqlcgen.Queries,
	fact *sqlcgen.CaseFact,
) (*caseMessageTarget, error) {
	var detail caseMissingDetail
	if err := json.Unmarshal(
		[]byte(fact.Detail),
		&detail,
	); err != nil ||
		detail.Transition != loopRunEventPayloadKeyMessage {
		return nil, nil
	}
	row, err := q.GetCaseAdmission(ctx, detail.SourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	replayCtx, trace := withCaseReplayTrace(ctx)
	target, err := caseMessageRepairTarget(replayCtx, q, &row, fact.CaseID)
	if trace.unreadable || errors.Is(err, sql.ErrNoRows) {
		// Retry inside the repair trace so an unreadable source cannot close the gap.
		return nil, nil
	}
	return target, err
}

func caseMessageRepairTarget(
	ctx context.Context,
	q *sqlcgen.Queries,
	row *sqlcgen.SessionPromptAdmission,
	caseID string,
) (*caseMessageTarget, error) {
	targets, err := caseMessageTargets(ctx, q, row)
	if err != nil {
		return nil, err
	}
	for _, target := range targets {
		if target.caseID == caseID {
			return &target, nil
		}
	}
	return &caseMessageTarget{}, nil
}
