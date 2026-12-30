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
	owner, err := q.GetCaseOwner(ctx, row.ProfileID)
	if err != nil {
		return snapshot, err
	}
	snapshot.Summary.Owner = cases.Owner{
		ProfileID:    row.ProfileID,
		ProfileName:  owner.Name,
		ProfileColor: owner.Color,
		ProfileIcon:  owner.Icon,
		ProfileEmoji: owner.Emoji,
	}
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
	signalKeys, err := loadCaseSignals(ctx, q, &snapshot)
	if err != nil {
		return snapshot, err
	}
	attempts, err := loadCaseAttempts(ctx, q, &snapshot, signalKeys)
	if err != nil {
		return snapshot, err
	}
	if err := loadCaseBatch(ctx, q, &snapshot); err != nil {
		return snapshot, err
	}
	facts, err := q.ListCaseFacts(ctx, id)
	if err != nil {
		return snapshot, err
	}
	links, err := q.ListCasePullRequestLinks(ctx, id)
	if err != nil {
		return snapshot, err
	}
	err = applyCaseFacts(&snapshot, facts, signalKeys, newCasePullRequestHistory(attempts, links))
	return snapshot, err
}

// loadCaseSignals fills the origin signals and returns each signal id with its key.
func loadCaseSignals(ctx context.Context, q *sqlcgen.Queries, snapshot *cases.Snapshot) (map[string]string, error) {
	id := snapshot.Summary.ID
	signals, err := q.ListCaseSignals(ctx, id)
	if err != nil {
		return nil, err
	}
	keys, err := q.ListCaseKeys(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(keys) > 0 {
		snapshot.Summary.CaseKey = keys[0].Key
		snapshot.Summary.KeyEvidence = keys[0].KeyKind
	}
	signalKeys := map[string]string{}
	for index := range signals {
		signal := &signals[index]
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
	return signalKeys, nil
}

func applyCaseFacts(
	snapshot *cases.Snapshot,
	facts []sqlcgen.CaseFact,
	signalKeys map[string]string,
	history *casePullRequestHistory,
) error {
	repaired, err := repairedCaseWrites(facts)
	if err != nil {
		return err
	}
	retired, err := retiredCaseStatements(facts)
	if err != nil {
		return err
	}
	// Individual events precede a repair of the same observation, irrespective of their random IDs.
	history.indexIndividualOutcomes(facts)
	var grouped []cases.OutcomeRecord
	flush := func() {
		for _, outcome := range grouped {
			history.append(snapshot, outcome)
		}
		grouped = grouped[:0]
	}
	for index := range facts {
		fact := &facts[index]
		if len(grouped) > 0 && grouped[0].At != fact.At {
			flush()
		}
		switch fact.Kind {
		case caseFactJournalCleared:
			applyCaseJournalGap(snapshot, fact)
		case "proposed", caseFactStallDetected, caseFactStallCleared, caseFactWithdrawn:
			applyCaseLedgerEvent(snapshot, fact)
		case caseFactRejected:
			applyCaseLedgerEvent(snapshot, fact)
			if !retired[fact.ID] {
				applyCaseRejection(snapshot, fact)
			}
		case globalDBOutcomeKey:
			outcome, err := caseOutcomeRecord(fact, signalKeys[fact.SignalID.String], history.details)
			if err != nil {
				return err
			}
			outcome.Retired = retired[fact.ID]
			if len(history.links[fact.ID]) > 0 {
				grouped = append(grouped, outcome)
			} else {
				history.append(snapshot, outcome)
			}
		case caseFactSignalSeen:
			snapshot.Sightings = append(
				snapshot.Sightings,
				cases.SightingRecord{SignalKey: signalKeys[fact.SignalID.String], At: fact.At},
			)
		case caseFactWriteMissing:
			if !repaired[fact.ID] {
				snapshot.Gaps = append(snapshot.Gaps, cases.Gap{ID: fact.ID, Kind: "not_recorded", At: fact.At})
			}
		}
	}
	flush()
	return nil
}

func repairedCaseWrites(facts []sqlcgen.CaseFact) (map[string]bool, error) {
	repaired := map[string]bool{}
	for index := range facts {
		if facts[index].Kind != caseFactWriteRepaired {
			continue
		}
		var detail struct {
			MissingID string `json:"missing_id"`
		}
		if err := json.Unmarshal([]byte(facts[index].Detail), &detail); err != nil {
			return nil, err
		}
		repaired[detail.MissingID] = true
	}
	return repaired, nil
}

func applyCaseJournalGap(snapshot *cases.Snapshot, fact *sqlcgen.CaseFact) {
	gapID := caseJournalPrefix + fact.AttemptID.String
	found := false
	for i := range snapshot.Gaps {
		if snapshot.Gaps[i].ID == gapID {
			snapshot.Gaps[i].At = fact.At
			found = true
		}
	}
	if !found {
		snapshot.Gaps = append(snapshot.Gaps, cases.Gap{
			ID: gapID, Kind: caseFactJournalCleared, At: fact.At,
			Between: []string{"", fact.AttemptID.String},
		})
	}
}

// applyCaseLedgerEvent maps a stored fact kind to the public event kind.
func applyCaseLedgerEvent(snapshot *cases.Snapshot, fact *sqlcgen.CaseFact) {
	kind := fact.Kind
	switch kind {
	case caseFactStallDetected:
		kind = caseStatusStalled
		applyCaseStallSince(snapshot, *fact)
	case caseFactStallCleared:
		kind = "resumed"
	case caseFactRejected:
		kind = globalDBOutcomeRejected
	case caseFactWithdrawn:
		kind = "withdrawn"
	}
	snapshot.Events = append(snapshot.Events, caseFactEvent(*fact, kind))
}

// applyCaseRejection marks the attempt whose agent stated that it refuses the task.
func applyCaseRejection(snapshot *cases.Snapshot, fact *sqlcgen.CaseFact) {
	for i := range snapshot.Attempts {
		if snapshot.Attempts[i].ID == fact.AttemptID.String {
			snapshot.Attempts[i].Stated = &cases.Stated{
				Kind: cases.StatementRejected, By: fact.StatedBy, At: fact.At, Note: fact.Note,
			}
		}
	}
}

func baseCaseOutcome(fact *sqlcgen.CaseFact, signalKey string) cases.OutcomeRecord {
	record := cases.OutcomeRecord{
		ID:        fact.ID,
		SignalID:  fact.SignalID.String,
		SignalKey: signalKey,
		Kind:      fact.OutcomeKind,
		Strength:  int(fact.Strength),
		Label:     fact.Label,
		URL:       fact.Url,
		At:        fact.At,
		AttemptID: fact.AttemptID.String,
		Note:      fact.Note,
		StatedBy:  fact.StatedBy,
		Evidence:  caseEvidenceRecorded,
	}
	return record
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

func (r *CaseRepo) SaveSummary(
	ctx context.Context,
	id string,
	s *cases.Summary,
	basis cases.SummaryBasis,
) error {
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
		SummarizedRevision: basis.Revision,
		Revision:           basis.Revision,
		ObservedAt:         basis.ObservedAt,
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
			q := sqlcgen.New(tx)
			// A reader can see the change of the case before its summary, so a list filter still
			// hid the case then. A summary that moves such a value is a change of its own.
			moved, err := q.ForgetCaseListChange(ctx, sqlcgen.ForgetCaseListChangeParams{
				ID:            id,
				Revision:      params.Revision,
				Worked:        params.Worked,
				State:         params.State,
				NeedsOperator: params.NeedsOperator,
				OutcomeKind:   params.OutcomeKind,
				LastAgent:     params.LastAgent,
				UpdatedAt:     s.UpdatedAt,
			})
			if err != nil {
				return err
			}
			if err := q.SaveCaseSummary(ctx, params); err != nil {
				return err
			}
			if moved == 0 {
				return nil
			}
			return q.InsertCaseChange(ctx, id)
		},
	)
}

func (r *CaseRepo) Sweep(ctx context.Context, before time.Time, limit int) (int, error) {
	var count int64
	err := store.ExecuteWriteOperation(ctx, r.db, "sweep cases", func(ctx context.Context, tx *store.WriteTx) error {
		var err error
		params := sqlcgen.SweepCasesParams{
			ClosedBefore: sql.NullString{String: store.FormatTimestamp(before), Valid: true},
			BatchLimit:   int64(limit),
		}
		count, err = sqlcgen.New(tx).SweepCases(ctx, params)
		return err
	})
	return int(count), err
}
