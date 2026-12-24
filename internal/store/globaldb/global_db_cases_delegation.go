package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// caseAdmission is the data that only an admission knows. A failed write keeps it for its repair. Recovery of
// older rows cannot reconstruct it.
type caseAdmission struct {
	PriorSubagentID string
	SignalKeys      []string
	// OnlyCase limits a repair to the case whose write failed. The other cases had their own write.
	OnlyCase string
}

// caseDelegation is one delegation being written into every case of its caller.
type caseDelegation struct {
	q           *sqlcgen.Queries
	row         *sqlcgen.SessionSubagent
	admission   caseAdmission
	attribution cases.Attribution
}

func recordCaseDelegation(
	ctx context.Context,
	exec globalSQLExecutor,
	row *sqlcgen.SessionSubagent,
	admission caseAdmission,
) []string {
	if row.Origin != caseKindDelegated {
		return nil
	}
	d := &caseDelegation{q: sqlcgen.New(exec), row: row, admission: admission}
	callers, err := d.q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: row.ParentSessionID, TurnID: row.ParentTurnID},
	)
	if err != nil {
		warnCaseDelegation(ctx, err)
		return nil
	}
	keys, byCaller, err := d.callerSignals(ctx, callers)
	if err != nil {
		d.recordUnread(ctx, exec, callers, err)
		return nil
	}
	d.attribution = cases.Attribute(
		cases.AttributionInput{
			SignalKeys:     admission.SignalKeys,
			PickKeys:       keys,
			CallerKeys:     keys,
			Title:          row.Title,
			IdempotencyKey: row.IdempotencyKey,
		},
	)
	// Only named signals are kept. An inference repeats itself in the repair.
	admission.SignalKeys = nil
	if d.attribution.Rule == cases.RuleSignalKeys {
		admission.SignalKeys = d.attribution.Keys
	}
	writeCtx := withCaseMissingAdmission(ctx, admission)
	var warnings []string
	for _, key := range d.attribution.UnknownKeys {
		key = source.SanitizeText(key, 200)
		slog.WarnContext(ctx, "signal_keys entry ignored", caseSignalKeyField, key, "subagent_id", row.ID)
		warnings = append(warnings, fmt.Sprintf("signal_keys: %s is not in this proposal and was ignored", key))
	}
	for index := range callers {
		caller := &callers[index]
		if admission.OnlyCase != "" && caller.CaseID != admission.OnlyCase {
			continue
		}
		selected := d.selected(byCaller[caller.ID])
		if len(selected) == 0 {
			continue
		}
		caseID := caller.CaseID
		now, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
		if err != nil {
			warnCaseDelegation(ctx, err)
			continue
		}
		caseSavepoint(writeCtx, exec, caseTransitionDelegation, &caseID, row.ID, now, func() error {
			return d.write(ctx, caller, caseID, selected)
		})
	}
	return warnings
}

// recordUnread leaves a missing write in each case of the caller, so that a repair repeats the delegation with
// the signals that it named.
func (d *caseDelegation) recordUnread(
	ctx context.Context,
	exec globalSQLExecutor,
	callers []sqlcgen.CaseAttempt,
	cause error,
) {
	now, err := time.Parse(time.RFC3339Nano, d.row.CreatedAt)
	if err != nil {
		warnCaseDelegation(ctx, errors.Join(cause, err))
		return
	}
	writeCtx := withCaseMissingAdmission(ctx, d.admission)
	for index := range callers {
		caseID := callers[index].CaseID
		if d.admission.OnlyCase != "" && caseID != d.admission.OnlyCase {
			continue
		}
		caseSavepoint(writeCtx, exec, caseTransitionDelegation, &caseID, d.row.ID, now, func() error { return cause })
	}
}

func warnCaseDelegation(ctx context.Context, err error) {
	warnCaseRead(ctx, "case ledger write failed", "transition", caseTransitionDelegation, "error", err)
}

// callerSignals lists the signals each caller attempt was working on.
func (d *caseDelegation) callerSignals(
	ctx context.Context,
	callers []sqlcgen.CaseAttempt,
) ([]string, map[string][]sqlcgen.CaseSignal, error) {
	keys := []string{}
	byCaller := map[string][]sqlcgen.CaseSignal{}
	for index := range callers {
		caller := &callers[index]
		signals, err := d.q.ListCaseSignals(ctx, caller.CaseID)
		if err != nil {
			return nil, nil, err
		}
		links, err := d.q.ListCaseAttemptSignals(ctx, caller.CaseID)
		if err != nil {
			return nil, nil, err
		}
		for i := range signals {
			signal := &signals[i]
			if slices.ContainsFunc(links, func(link sqlcgen.CaseAttemptSignal) bool {
				return link.AttemptID == caller.ID && link.SignalID == signal.ID
			}) {
				keys = append(keys, signal.SignalKey)
				byCaller[caller.ID] = append(byCaller[caller.ID], *signal)
			}
		}
	}
	return keys, byCaller, nil
}

func (d *caseDelegation) selected(signals []sqlcgen.CaseSignal) []sqlcgen.CaseSignal {
	selected := []sqlcgen.CaseSignal{}
	for index := range signals {
		if slices.Contains(d.attribution.Keys, signals[index].SignalKey) {
			selected = append(selected, signals[index])
		}
	}
	return selected
}

func (d *caseDelegation) write(
	ctx context.Context,
	caller *sqlcgen.CaseAttempt,
	caseID string,
	selected []sqlcgen.CaseSignal,
) error {
	id := caseDelegatedPrefix + d.row.ID + "_" + caseID
	_, existingErr := d.q.GetCaseAttempt(ctx, id)
	if existingErr == nil {
		return nil
	}
	if !errors.Is(existingErr, sql.ErrNoRows) {
		return existingErr
	}
	if err := d.insert(ctx, caller, id, caseID); err != nil {
		return err
	}
	for index := range selected {
		if err := d.q.InsertCaseAttemptSignal(
			ctx,
			sqlcgen.InsertCaseAttemptSignalParams{
				AttemptID: id,
				SignalID:  selected[index].ID,
				Evidence:  d.attribution.Evidence,
				Rule:      d.attribution.Rule,
			},
		); err != nil {
			return err
		}
	}
	if err := d.linkPrior(ctx, id, caseID); err != nil {
		return err
	}
	return d.q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: d.row.CreatedAt})
}

func (d *caseDelegation) insert(ctx context.Context, caller *sqlcgen.CaseAttempt, id, caseID string) error {
	return d.q.InsertCaseAttempt(
		ctx,
		sqlcgen.InsertCaseAttemptParams{
			ID:              id,
			CaseID:          caseID,
			Kind:            caseKindDelegated,
			CallerAttemptID: sql.NullString{String: caller.ID, Valid: true},
			CallerSessionID: d.row.ParentSessionID,
			SessionID:       d.row.ChildSessionID.String,
			ProfileID:       caller.ProfileID,
			WorkspaceID:     d.row.WorkspaceID,
			WholeSession:    1,
			SubagentID:      d.row.ID,
			AgentName:       d.row.RuntimeAgent,
			Role:            d.row.Role,
			Title:           d.row.Title,
			Shared:          boolInt64(d.attribution.Shared),
			LastStatus:      d.row.Status,
			StartedAt:       d.row.CreatedAt,
			EndedAt:         d.row.SettledAt.String,
		},
	)
}

// linkPrior connects a repeat delegation to the attempt it replaces on the same case.
func (d *caseDelegation) linkPrior(ctx context.Context, id, caseID string) error {
	if d.admission.PriorSubagentID == "" {
		return nil
	}
	previous := caseDelegatedPrefix + d.admission.PriorSubagentID + "_" + caseID
	_, err := d.q.GetCaseAttempt(ctx, previous)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return d.q.SetCaseAttemptPrior(
		ctx,
		sqlcgen.SetCaseAttemptPriorParams{ID: id, PriorAttemptID: sql.NullString{String: previous, Valid: true}},
	)
}

func recordCaseChild(ctx context.Context, exec globalSQLExecutor, id, childID string, at time.Time) {
	q := sqlcgen.New(exec)
	ids, err := q.ListCasesBySubagent(ctx, id)
	if err != nil {
		warnCaseRead(ctx, "case ledger write failed", "transition", caseTransitionChildLink, "error", err)
		return
	}
	for _, caseID := range ids {
		caseSavepoint(ctx, exec, caseTransitionChildLink, &caseID, id, at, func() error {
			previous, err := q.GetCaseAttempt(ctx, caseDelegatedPrefix+id+"_"+caseID)
			if err != nil {
				return err
			}
			if previous.SessionID == childID {
				return nil
			}
			if err := q.LinkCaseChild(
				ctx,
				sqlcgen.LinkCaseChildParams{SessionID: childID, SubagentID: id, CaseID: caseID},
			); err != nil {
				return err
			}
			// The delegation gave the time of this work. A repair can add the link long after it.
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: ""})
		})
	}
}

// SubagentTracked reports whether a delegation is an attempt of a case.
func (r *CaseRepo) SubagentTracked(ctx context.Context, subagentID string) (bool, error) {
	ids, err := r.readQueries.ListCasesBySubagent(ctx, subagentID)
	return len(ids) > 0, err
}

// AdmissionTracked reports whether a queued input is an attempt of a case.
func (r *CaseRepo) AdmissionTracked(ctx context.Context, admissionID string) (bool, error) {
	ids, err := r.readQueries.ListCasesByAdmission(ctx, admissionID)
	return len(ids) > 0, err
}
