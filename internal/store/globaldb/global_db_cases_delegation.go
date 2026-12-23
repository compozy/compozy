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
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// caseAdmission is the data that only an admission knows. Repair and recovery cannot reconstruct it.
type caseAdmission struct {
	PriorSubagentID string
	SignalKeys      []string
}

func recordCaseDelegation(
	ctx context.Context,
	exec globalSQLExecutor,
	row sqlcgen.SessionSubagent,
	admission caseAdmission,
) (warnings []string) {
	if row.Origin != "delegated" {
		return
	}
	q := sqlcgen.New(exec)
	callers, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: row.ParentSessionID, TurnID: row.ParentTurnID},
	)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "delegation", "error", err)
		return
	}
	keys := []string{}
	byCaller := map[string][]sqlcgen.CaseSignal{}
	for _, caller := range callers {
		signals, err := q.ListCaseSignals(ctx, caller.CaseID)
		if err != nil {
			slog.WarnContext(ctx, "case ledger write failed", "transition", "delegation", "error", err)
			return
		}
		links, err := q.ListCaseAttemptSignals(ctx, caller.CaseID)
		if err != nil {
			slog.WarnContext(ctx, "case ledger write failed", "transition", "delegation", "error", err)
			return
		}
		for _, signal := range signals {
			if slices.ContainsFunc(links, func(link sqlcgen.CaseAttemptSignal) bool {
				return link.AttemptID == caller.ID && link.SignalID == signal.ID
			}) {
				keys = append(keys, signal.SignalKey)
				byCaller[caller.ID] = append(byCaller[caller.ID], signal)
			}
		}
	}
	attribution := cases.Attribute(
		cases.AttributionInput{
			SignalKeys:     admission.SignalKeys,
			PickKeys:       keys,
			CallerKeys:     keys,
			Title:          row.Title,
			IdempotencyKey: row.IdempotencyKey,
		},
	)
	for _, key := range attribution.UnknownKeys {
		key = source.SanitizeText(key, 200)
		slog.WarnContext(ctx, "signal_keys entry ignored", "signal_key", key, "subagent_id", row.ID)
		warnings = append(warnings, fmt.Sprintf("signal_keys: %s is not in this proposal and was ignored", key))
	}
	for _, caller := range callers {
		selected := []sqlcgen.CaseSignal{}
		for _, signal := range byCaller[caller.ID] {
			if slices.Contains(attribution.Keys, signal.SignalKey) {
				selected = append(selected, signal)
			}
		}
		if len(selected) == 0 {
			continue
		}
		caseID := caller.CaseID
		now, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
		if err != nil {
			slog.WarnContext(ctx, "case ledger write failed", "transition", "delegation", "error", err)
			continue
		}
		caseSavepoint(ctx, exec, "delegation", &caseID, row.ID, now, func() error {
			id := "delegated_" + row.ID + "_" + caseID
			_, existingErr := q.GetCaseAttempt(ctx, id)
			if existingErr == nil {
				return nil
			}
			if !errors.Is(existingErr, sql.ErrNoRows) {
				return existingErr
			}
			if err := q.InsertCaseAttempt(
				ctx,
				sqlcgen.InsertCaseAttemptParams{
					ID:              id,
					CaseID:          caseID,
					Kind:            "delegated",
					CallerAttemptID: sql.NullString{String: caller.ID, Valid: true},
					CallerSessionID: row.ParentSessionID,
					SessionID:       row.ChildSessionID.String,
					ProfileID:       caller.ProfileID,
					WorkspaceID:     row.WorkspaceID,
					WholeSession:    1,
					SubagentID:      row.ID,
					AgentName:       row.RuntimeAgent,
					Role:            row.Role,
					Title:           row.Title,
					Shared:          boolInt64(attribution.Shared),
					LastStatus:      row.Status,
					StartedAt:       row.CreatedAt,
					EndedAt:         row.SettledAt.String,
				},
			); err != nil {
				return err
			}
			for _, signal := range selected {
				if err := q.InsertCaseAttemptSignal(
					ctx,
					sqlcgen.InsertCaseAttemptSignalParams{
						AttemptID: id,
						SignalID:  signal.ID,
						Evidence:  attribution.Evidence,
						Rule:      attribution.Rule,
					},
				); err != nil {
					return err
				}
			}
			if admission.PriorSubagentID != "" {
				previous := "delegated_" + admission.PriorSubagentID + "_" + caseID
				if _, err := q.GetCaseAttempt(ctx, previous); err == nil {
					if err := q.SetCaseAttemptPrior(
						ctx,
						sqlcgen.SetCaseAttemptPriorParams{
							ID:             id,
							PriorAttemptID: sql.NullString{String: previous, Valid: true},
						},
					); err != nil {
						return err
					}
				} else if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			}
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: row.CreatedAt})
		})
	}
	return warnings
}

func recordCaseChild(ctx context.Context, exec globalSQLExecutor, id, childID string, at time.Time) {
	q := sqlcgen.New(exec)
	ids, err := q.ListCasesBySubagent(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "child_link", "error", err)
		return
	}
	for _, caseID := range ids {
		caseSavepoint(ctx, exec, "child_link", &caseID, id, at, func() error {
			previous, err := q.GetCaseAttempt(ctx, "delegated_"+id+"_"+caseID)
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
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(at)})
		})
	}
}
