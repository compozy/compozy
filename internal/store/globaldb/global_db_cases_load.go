package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type CaseRepo struct{ *repoBase }

func (g *GlobalDB) Cases() *CaseRepo {
	return &CaseRepo{repoBase: newRepoBase(g.db, g.readDB, g.now, &g.closed)}
}

func (g *GlobalDB) CaseLedger() cases.Ledger { return g.Cases() }

func (r *CaseRepo) Load(ctx context.Context, id string) (snapshot cases.Snapshot, err error) {
	tx, err := r.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return snapshot, err
	}
	defer func() {
		rollbackErr := tx.Rollback()
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	snapshot, err = loadCaseSnapshot(ctx, sqlcgen.New(tx), id)
	if err != nil {
		return snapshot, err
	}
	return snapshot, tx.Commit()
}

func loadCaseSnapshot(ctx context.Context, q *sqlcgen.Queries, id string) (snapshot cases.Snapshot, err error) {
	row, err := q.GetCase(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return snapshot, cases.ErrNotFound
	}
	if err != nil {
		return snapshot, err
	}
	snapshot.Summary = caseSummary(row)
	snapshot.Origin = cases.Origin{
		Kind:          row.OriginKind,
		Label:         row.OriginLabel,
		ProfileID:     row.ProfileID,
		WorkspaceID:   row.WorkspaceID,
		SourceID:      row.SourceID,
		SourceRef:     row.SourceRef,
		AgentInstance: row.InstanceID,
	}
	snapshot.Revision = row.Revision
	signals, err := q.ListCaseSignals(ctx, id)
	if err != nil {
		return snapshot, err
	}
	keys, err := q.ListCaseKeys(ctx, id)
	if err != nil {
		return snapshot, err
	}
	if len(keys) > 0 {
		snapshot.Summary.CaseKey = keys[0].Key
		snapshot.Summary.KeyEvidence = keys[0].KeyKind
	}
	signalKeys := map[string]string{}
	for _, signal := range signals {
		signalKeys[signal.ID] = signal.SignalKey
		snapshot.Summary.Origin.Signals = append(
			snapshot.Summary.Origin.Signals,
			cases.Signal{
				Key:         signal.SignalKey,
				Title:       signal.Title,
				Summary:     signal.Summary,
				URL:         signal.Url,
				Attributes:  jsontext.Value(signal.Attributes),
				FirstSeenAt: signal.FirstSeenAt,
				LastSeenAt:  signal.LastSeenAt,
			},
		)
	}
	snapshot.Summary.SignalsTotal = len(signals)
	if err = loadCaseAttempts(ctx, q, &snapshot, signalKeys); err != nil {
		return snapshot, err
	}
	if err = loadCaseBatch(ctx, q, &snapshot); err != nil {
		return snapshot, err
	}
	facts, err := q.ListCaseFacts(ctx, id)
	if err != nil {
		return snapshot, err
	}
	repaired := map[string]bool{}
	for _, fact := range facts {
		if fact.Kind == "write_repaired" {
			var detail struct {
				MissingID string `json:"missing_id"`
			}
			if err = json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
				return snapshot, err
			}
			repaired[detail.MissingID] = true
		}
	}
	for _, fact := range facts {
		switch fact.Kind {
		case "journal_cleared":
			gapID := "journal_" + fact.AttemptID.String
			found := false
			for i := range snapshot.Gaps {
				if snapshot.Gaps[i].ID == gapID {
					snapshot.Gaps[i].At = fact.At
					found = true
				}
			}
			if !found {
				snapshot.Gaps = append(snapshot.Gaps, cases.Gap{ID: gapID, Kind: "journal_cleared", At: fact.At})
			}
		case "proposed", "stall_detected", "stall_cleared", "attempt_rejected", "outcome_withdrawn":
			kind := fact.Kind
			switch kind {
			case "stall_detected":
				kind = "stalled"
				applyCaseStallSince(&snapshot, fact)
			case "stall_cleared":
				kind = "resumed"
			case "attempt_rejected":
				kind = "rejected"
			case "outcome_withdrawn":
				kind = "withdrawn"
			}
			snapshot.Events = append(snapshot.Events, caseFactEvent(fact, kind))
		case "outcome":
			outcome := cases.OutcomeRecord{
				ID:        fact.ID,
				SignalID:  fact.SignalID.String,
				SignalKey: signalKeys[fact.SignalID.String],
				Outcome: cases.Outcome{
					Kind:      fact.OutcomeKind,
					Strength:  int(fact.Strength),
					Label:     fact.Label,
					URL:       fact.Url,
					At:        fact.At,
					AttemptID: fact.AttemptID.String,
					Note:      fact.Note,
					StatedBy:  fact.StatedBy,
					Evidence:  "recorded",
				},
			}
			if fact.OutcomeKind == "pull_request" {
				var detail struct {
					Artifact *cases.Artifact `json:"artifact"`
					Evidence string          `json:"evidence"`
				}
				if err = json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
					return snapshot, err
				}
				outcome.Artifact = detail.Artifact
				if detail.Evidence != "" {
					outcome.Evidence = detail.Evidence
				}
			}
			snapshot.Outcomes = append(snapshot.Outcomes, outcome)
		case "signal_seen":
			snapshot.Sightings = append(
				snapshot.Sightings,
				cases.SightingRecord{SignalKey: signalKeys[fact.SignalID.String], At: fact.At},
			)
		case "write_missing":
			if !repaired[fact.ID] {
				snapshot.Gaps = append(snapshot.Gaps, cases.Gap{ID: fact.ID, Kind: "not_recorded", At: fact.At})
			}
		}
	}
	return snapshot, nil
}

func caseSummary(row sqlcgen.Case) cases.Summary {
	s := cases.Summary{
		ID:            row.ID,
		Title:         row.Title,
		State:         row.State,
		Worked:        row.Worked != 0,
		NeedsOperator: row.NeedsOperator != 0,
		OpenedAt:      row.OpenedAt,
		UpdatedAt:     row.UpdatedAt,
		ClosedAt:      row.ClosedAt.String,
		Origin: cases.CaseOrigin{
			Kind:            row.OriginKind,
			Label:           row.OriginLabel,
			SourceID:        row.SourceID,
			SourceRef:       row.SourceRef,
			AgentInstanceID: row.InstanceID,
			Accessible:      true,
			Signals:         []cases.Signal{},
		},
		WorkspaceIDs: []string{},
		MainPath:     []string{},
		PathKind:     "last_tried",
	}
	s.Counts = cases.Counts{
		Sessions:        int(row.Sessions),
		Attempts:        int(row.Attempts),
		Failures:        int(row.Failures),
		Retries:         int(row.Retries),
		Again:           int(row.Again),
		Stalls:          int(row.Stalls),
		WaitingOperator: int(row.WaitingOperator),
		Gaps:            int(row.Gaps),
	}
	if row.LastAgent != "" {
		s.LastAgent = &cases.AgentRef{AgentName: row.LastAgent, Role: row.LastAgentRole}
	}
	return s
}

func (r *CaseRepo) Dirty(ctx context.Context, limit int) ([]string, error) {
	return r.readQueries.ListDirtyCases(ctx, int64(limit))
}

func (r *CaseRepo) SaveSummary(ctx context.Context, id string, s cases.Summary, basedOn int64) error {
	params := sqlcgen.SaveCaseSummaryParams{
		ID:                 id,
		State:              s.State,
		Worked:             boolInt64(s.Worked),
		NeedsOperator:      boolInt64(s.NeedsOperator),
		Sessions:           int64(s.Counts.Sessions),
		Attempts:           int64(s.Counts.Attempts),
		Failures:           int64(s.Counts.Failures),
		Retries:            int64(s.Counts.Retries),
		Again:              int64(s.Counts.Again),
		Stalls:             int64(s.Counts.Stalls),
		WaitingOperator:    int64(s.Counts.WaitingOperator),
		Gaps:               int64(s.Counts.Gaps),
		ClosedAt:           sql.NullString{String: s.ClosedAt, Valid: s.ClosedAt != ""},
		SummarizedRevision: basedOn,
		Revision:           basedOn,
		UpdatedAt:          s.UpdatedAt,
	}
	if s.LastAgent != nil {
		params.LastAgent = s.LastAgent.AgentName
		params.LastAgentRole = s.LastAgent.Role
	}
	if s.Outcome != nil {
		params.OutcomeKind = s.Outcome.Kind
	}
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"save case summary",
		func(ctx context.Context, tx *store.WriteTx) error {
			return sqlcgen.New(tx).SaveCaseSummary(ctx, params)
		},
	)
}

func (r *CaseRepo) Sweep(ctx context.Context, before time.Time, limit int) (int, error) {
	var count int64
	err := store.ExecuteWriteOperation(ctx, r.db, "sweep cases", func(ctx context.Context, tx *store.WriteTx) error {
		var err error
		count, err = sqlcgen.New(tx).
			SweepCases(ctx, sqlcgen.SweepCasesParams{ClosedBefore: sql.NullString{String: store.FormatTimestamp(before), Valid: true}, BatchLimit: int64(limit)})
		return err
	})
	return int(count), err
}
