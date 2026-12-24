package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/telemetry"
)

// caseSightingBatch is one check's polled sources on their way into the ledger.
type caseSightingBatch struct {
	exec         *store.WriteTx
	q            *sqlcgen.Queries
	instance     sqlcgen.AgentInstance
	instanceID   string
	occurrenceID string
	checkID      string
	now          time.Time
}

func recordCaseSightings(
	ctx context.Context,
	exec *store.WriteTx,
	instanceID, occurrenceID string,
	sources []heartbeat.PolledSource,
	now time.Time,
	checkIDs ...string,
) {
	if len(sources) == 0 {
		return
	}
	batch := &caseSightingBatch{
		exec:         exec,
		q:            sqlcgen.New(exec),
		instanceID:   instanceID,
		occurrenceID: occurrenceID,
		checkID:      occurrenceID,
		now:          now,
	}
	if len(checkIDs) > 0 {
		batch.checkID = checkIDs[0]
	}
	var err error
	batch.instance, err = batch.q.GetAgentInstance(ctx, instanceID)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "sighting", "error", err)
		return
	}
	for index := range sources {
		if poll := &sources[index]; poll.Polled && poll.Err == nil {
			batch.record(ctx, poll)
		}
	}
}

func (b *caseSightingBatch) record(ctx context.Context, poll *heartbeat.PolledSource) {
	ref := poll.Ref.Kind
	if ref == "" {
		ref = "script:" + poll.Ref.Script
	}
	origin := cases.Origin{
		Kind:          caseOriginHeartbeatSource,
		Label:         poll.Ref.ID,
		ProfileID:     b.instance.ProfileID,
		WorkspaceID:   b.instance.WorkspaceID,
		SourceID:      poll.Ref.ID,
		SourceRef:     ref,
		AgentInstance: b.instanceID,
	}
	keys := make([]string, 0, len(poll.Result.Items))
	for index := range poll.Result.Items {
		item := &poll.Result.Items[index]
		keys = append(keys, item.Key)
		caseID := ""
		caseSavepoint(ctx, b.exec, "sighting", &caseID, item.Key, b.now, func() error {
			var err error
			caseID, err = recordCaseSighting(
				ctx,
				b.q,
				origin,
				cases.SignalSighting{
					Key:        item.Key,
					CaseKey:    item.CaseKey,
					Resolved:   item.Status == caseStatusResolved,
					Title:      item.Title,
					Summary:    item.Summary,
					URL:        item.URL,
					Attributes: item.Attributes,
				},
				b.now,
				b.occurrenceID,
			)
			return err
		})
		if caseID == "" && b.checkID != "" && item.Status != caseStatusResolved {
			b.raiseMissing(ctx, poll.Ref.ID)
		}
	}
	if !poll.Result.More {
		b.markAbsent(ctx, origin, keys)
	}
}

func (b *caseSightingBatch) raiseMissing(ctx context.Context, sourceID string) {
	err := RaiseHeartbeatSourceItemsMissing(ctx, b.exec, b.instanceID, b.checkID, sourceID, 1)
	if err != nil {
		slog.WarnContext(
			ctx,
			"case source missing items update failed",
			"instance_id",
			b.instanceID,
			"source_id",
			sourceID,
			"error",
			err,
		)
	}
}

func (b *caseSightingBatch) markAbsent(ctx context.Context, origin cases.Origin, keys []string) {
	encoded, err := json.Marshal(keys)
	if err != nil {
		slog.WarnContext(ctx, "case absence keys encoding failed", "error", err)
		return
	}
	ids, err := b.q.ListCaseSourceCases(
		ctx,
		sqlcgen.ListCaseSourceCasesParams{
			ProfileID:   origin.ProfileID,
			WorkspaceID: origin.WorkspaceID,
			OriginKind:  origin.Kind,
			SourceID:    origin.SourceID,
			SourceRef:   origin.SourceRef,
			PresentKeys: string(encoded),
		},
	)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "absence", "error", err)
		return
	}
	for _, caseID := range ids {
		caseSavepoint(ctx, b.exec, "absence", &caseID, origin.SourceID, b.now, func() error {
			return b.q.MarkOneCaseSignalsAbsent(
				ctx,
				sqlcgen.MarkOneCaseSignalsAbsentParams{CaseID: caseID, PresentKeys: string(encoded)},
			)
		})
	}
}

// caseSighting carries what resolving one item's identity decided.
type caseSighting struct {
	origin      cases.Origin
	item        cases.SignalSighting
	alias       sqlcgen.GetCaseAliasParams
	caseID      string
	stamp       string
	explicit    *cases.CaseRef
	decision    cases.Decision
	conflict    bool
	newConflict bool
}

func recordCaseSighting(
	ctx context.Context,
	q *sqlcgen.Queries,
	origin cases.Origin,
	item cases.SignalSighting,
	now time.Time,
	occurrenceIDs ...string,
) (string, error) {
	s := &caseSighting{origin: origin, item: item, stamp: store.FormatTimestamp(now)}
	known, err := s.resolve(ctx, q)
	if err != nil || !known {
		return s.caseID, err
	}
	if err := s.recordConflict(ctx, q); err != nil {
		return s.caseID, err
	}
	if err := s.openCase(ctx, q); err != nil {
		return s.caseID, err
	}
	if err := s.insertAliases(ctx, q); err != nil {
		return s.caseID, err
	}
	changed := false
	if item.Resolved {
		if err := recordCaseSourceResolution(ctx, q, s.caseID, item.Key, now); err != nil {
			return s.caseID, err
		}
	} else {
		occurrenceID := ""
		if len(occurrenceIDs) > 0 {
			occurrenceID = occurrenceIDs[0]
		}
		changed, err = s.upsertSignal(ctx, q, occurrenceID)
		if err != nil {
			return s.caseID, err
		}
	}
	if changed || s.newConflict || (s.decision.AttachExplicit && item.CaseKey != "" && s.explicit == nil) {
		return s.caseID, q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: s.caseID, UpdatedAt: s.stamp})
	}
	return s.caseID, nil
}

// resolve finds the case the item belongs to. It reports false when there is nothing to record.
func (s *caseSighting) resolve(ctx context.Context, q *sqlcgen.Queries) (bool, error) {
	s.alias = sqlcgen.GetCaseAliasParams{
		ProfileID:   s.origin.ProfileID,
		WorkspaceID: s.origin.WorkspaceID,
		OriginKind:  s.origin.Kind,
		SourceID:    s.origin.SourceID,
		SourceRef:   s.origin.SourceRef,
		KeyKind:     caseSignalKeyField,
		Key:         s.item.Key,
	}
	caseID, err := q.GetCaseAlias(ctx, s.alias)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var bySignal *cases.CaseRef
	if err == nil {
		bySignal = &cases.CaseRef{ID: caseID}
	}
	if s.item.Resolved && bySignal == nil {
		return false, nil
	}
	s.caseID = caseID
	if s.item.CaseKey != "" {
		explicitAlias := s.alias
		explicitAlias.KeyKind, explicitAlias.Key = "explicit", s.item.CaseKey
		id, lookupErr := q.GetCaseAlias(ctx, explicitAlias)
		if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
			return false, lookupErr
		}
		if lookupErr == nil {
			s.explicit = &cases.CaseRef{ID: id}
		}
	}
	decision, identityErr := cases.ResolveIdentity(s.explicit, bySignal)
	s.decision, s.conflict, s.caseID = decision, identityErr != nil, decision.CaseID
	return true, nil
}

func (s *caseSighting) recordConflict(ctx context.Context, q *sqlcgen.Queries) error {
	if !s.conflict {
		return nil
	}
	slog.WarnContext(ctx, "case key conflict", "case_id", s.caseID)
	if err := q.WarnHeartbeatSourceCaseConflict(ctx, sqlcgen.WarnHeartbeatSourceCaseConflictParams{
		InstanceID: s.origin.AgentInstance, SourceID: s.origin.SourceID,
	}); err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(s.caseID + "\x00" + s.item.Key + "\x00" + s.item.CaseKey))
	id := fmt.Sprintf("fact_%x", sum[:12])
	count, err := q.CaseFactCount(ctx, id)
	if err != nil {
		return err
	}
	s.newConflict = count == 0
	return q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{ID: id, CaseID: s.caseID, Kind: "key_conflict", At: s.stamp, Detail: "{}"},
	)
}

func (s *caseSighting) openCase(ctx context.Context, q *sqlcgen.Queries) error {
	if !s.decision.Create {
		return nil
	}
	id, err := store.NewID("case")
	if err != nil {
		s.caseID = ""
		return err
	}
	s.caseID = id
	return q.InsertCase(
		ctx,
		sqlcgen.InsertCaseParams{
			ID:          id,
			ProfileID:   s.origin.ProfileID,
			WorkspaceID: s.origin.WorkspaceID,
			OriginKind:  s.origin.Kind,
			OriginLabel: s.origin.Label,
			SourceID:    s.origin.SourceID,
			SourceRef:   s.origin.SourceRef,
			InstanceID:  s.origin.AgentInstance,
			Title:       source.SanitizeText(s.item.Title, 200),
			OpenedAt:    s.stamp,
			UpdatedAt:   s.stamp,
		},
	)
}

func (s *caseSighting) insertAliases(ctx context.Context, q *sqlcgen.Queries) error {
	params := sqlcgen.InsertCaseAliasParams{
		ProfileID:   s.alias.ProfileID,
		WorkspaceID: s.alias.WorkspaceID,
		OriginKind:  s.alias.OriginKind,
		SourceID:    s.alias.SourceID,
		SourceRef:   s.alias.SourceRef,
		KeyKind:     s.alias.KeyKind,
		Key:         s.alias.Key,
		CaseID:      s.caseID,
	}
	if err := q.InsertCaseAlias(ctx, params); err != nil {
		return err
	}
	if s.item.CaseKey == "" || !s.decision.AttachExplicit || s.conflict {
		return nil
	}
	params.KeyKind, params.Key = "explicit", s.item.CaseKey
	return q.InsertCaseAlias(ctx, params)
}

// upsertSignal stores the seen signal and reports whether the case summary changed.
func (s *caseSighting) upsertSignal(ctx context.Context, q *sqlcgen.Queries, occurrenceID string) (bool, error) {
	previous, err := q.GetCaseSignal(ctx, sqlcgen.GetCaseSignalParams{CaseID: s.caseID, SignalKey: s.item.Key})
	newSignal := errors.Is(err, sql.ErrNoRows)
	if err != nil && !newSignal {
		return false, err
	}
	signalID := previous.ID
	if newSignal {
		signalID, err = store.NewID("signal")
		if err != nil {
			return false, err
		}
	}
	attributes := string(s.item.Attributes)
	if attributes == "" {
		attributes = "{}"
	}
	title := source.SanitizeText(s.item.Title, 200)
	summary := source.SanitizeText(s.item.Summary, 2000)
	occurrence := newSignal || previous.Present == 0 || previous.Status == caseStatusResolved
	changed := occurrence || previous.Title != title || previous.Summary != summary || previous.Url != s.item.URL ||
		previous.Attributes != attributes
	if err := q.UpsertCaseSignal(
		ctx,
		sqlcgen.UpsertCaseSignalParams{
			ID:          signalID,
			CaseID:      s.caseID,
			SignalKey:   s.item.Key,
			Title:       title,
			Summary:     summary,
			Url:         s.item.URL,
			Attributes:  attributes,
			FirstSeenAt: s.stamp,
			LastSeenAt:  s.stamp,
		},
	); err != nil {
		return false, err
	}
	if !occurrence {
		return changed, nil
	}
	return changed, s.insertSeenFact(ctx, q, signalID, occurrenceID)
}

func (s *caseSighting) insertSeenFact(
	ctx context.Context,
	q *sqlcgen.Queries,
	signalID, occurrenceID string,
) error {
	var requestKey sql.NullString
	if occurrenceID != "" {
		requestKey = sql.NullString{String: occurrenceID, Valid: true}
	}
	id, err := store.NewID(caseFactIDPrefix)
	if err != nil {
		return err
	}
	return q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:         id,
			CaseID:     s.caseID,
			SignalID:   sql.NullString{String: signalID, Valid: true},
			Kind:       caseFactSignalSeen,
			RequestKey: requestKey,
			At:         s.stamp,
			Detail:     "{}",
		},
	)
}

func caseSavepoint(
	ctx context.Context,
	exec globalSQLExecutor,
	transition string,
	caseID *string,
	sourceID string,
	now time.Time,
	write func() error,
) {
	if _, err := exec.ExecContext(ctx, "SAVEPOINT case_ledger"); err != nil {
		telemetry.RecordCaseWriteFailure(ctx, transition)
		slog.WarnContext(ctx, "case ledger savepoint failed", "transition", transition, "error", err)
		return
	}
	err := write()
	if err != nil {
		_, rollbackErr := exec.ExecContext(ctx, "ROLLBACK TO SAVEPOINT case_ledger")
		err = errors.Join(err, rollbackErr)
	}
	_, releaseErr := exec.ExecContext(ctx, "RELEASE SAVEPOINT case_ledger")
	err = errors.Join(err, releaseErr)
	if err == nil {
		return
	}
	if *caseID != "" {
		if _, lookupErr := sqlcgen.New(exec).GetCase(ctx, *caseID); errors.Is(lookupErr, sql.ErrNoRows) {
			*caseID = ""
		}
	}
	slog.WarnContext(ctx, "case ledger write failed", "transition", transition, "case_id", *caseID, "error", err)
	telemetry.RecordCaseWriteFailure(ctx, transition)
	if *caseID == "" {
		return
	}
	id, idErr := store.NewID(caseFactIDPrefix)
	if idErr != nil {
		slog.WarnContext(ctx, "case missing record failed", "error", idErr)
		return
	}
	detail, encodeErr := json.Marshal(struct {
		Transition string `json:"transition"`
		SourceID   string `json:"source_id"`
	}{transition, sourceID})
	if encodeErr != nil {
		slog.WarnContext(ctx, "case missing record failed", "error", encodeErr)
		return
	}
	missing := sqlcgen.InsertCaseFactParams{
		ID:     id,
		CaseID: *caseID,
		Kind:   "write_missing",
		At:     store.FormatTimestamp(now),
		Detail: string(detail),
	}
	if missingErr := sqlcgen.New(exec).InsertCaseFact(ctx, missing); missingErr != nil {
		slog.WarnContext(ctx, "case missing record failed", "case_id", *caseID, "error", missingErr)
	}
	if dirtyErr := sqlcgen.New(exec).
		MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: *caseID, UpdatedAt: store.FormatTimestamp(now)}); dirtyErr != nil {
		slog.WarnContext(ctx, "case missing record summary invalidation failed", "case_id", *caseID, "error", dirtyErr)
	}
}
