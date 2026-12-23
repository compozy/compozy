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
	q := sqlcgen.New(exec)
	checkID := occurrenceID
	if len(checkIDs) > 0 {
		checkID = checkIDs[0]
	}
	instance, err := q.GetAgentInstance(ctx, instanceID)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "sighting", "error", err)
		return
	}
	for _, poll := range sources {
		if !poll.Polled || poll.Err != nil {
			continue
		}
		ref := poll.Ref.Kind
		if ref == "" {
			ref = "script:" + poll.Ref.Script
		}
		origin := cases.Origin{
			Kind:          "heartbeat_source",
			Label:         poll.Ref.ID,
			ProfileID:     instance.ProfileID,
			WorkspaceID:   instance.WorkspaceID,
			SourceID:      poll.Ref.ID,
			SourceRef:     ref,
			AgentInstance: instanceID,
		}
		keys := make([]string, 0, len(poll.Result.Items))
		for _, item := range poll.Result.Items {
			keys = append(keys, item.Key)
			caseID := ""
			caseSavepoint(ctx, exec, "sighting", &caseID, item.Key, now, func() error {
				var err error
				caseID, err = recordCaseSighting(
					ctx,
					q,
					origin,
					cases.SignalSighting{
						Key:        item.Key,
						CaseKey:    item.CaseKey,
						Resolved:   item.Status == "resolved",
						Title:      item.Title,
						Summary:    item.Summary,
						URL:        item.URL,
						Attributes: item.Attributes,
					},
					now,
					occurrenceID,
				)
				return err
			})
			if caseID == "" && checkID != "" && item.Status != "resolved" {
				if err := RaiseHeartbeatSourceItemsMissing(ctx, exec, instanceID, checkID, poll.Ref.ID, 1); err != nil {
					slog.WarnContext(
						ctx,
						"case source missing items update failed",
						"instance_id",
						instanceID,
						"source_id",
						poll.Ref.ID,
						"error",
						err,
					)
				}
			}
		}
		if !poll.Result.More {
			encoded, err := json.Marshal(keys)
			if err != nil {
				slog.WarnContext(ctx, "case absence keys encoding failed", "error", err)
				continue
			}
			ids, err := q.ListCaseSourceCases(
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
				continue
			}
			for _, caseID := range ids {
				caseSavepoint(ctx, exec, "absence", &caseID, poll.Ref.ID, now, func() error {
					return q.MarkOneCaseSignalsAbsent(
						ctx,
						sqlcgen.MarkOneCaseSignalsAbsentParams{CaseID: caseID, PresentKeys: string(encoded)},
					)
				})
			}
		}
	}
}

func recordCaseSighting(
	ctx context.Context,
	q *sqlcgen.Queries,
	origin cases.Origin,
	item cases.SignalSighting,
	now time.Time,
	occurrenceIDs ...string,
) (string, error) {
	alias := sqlcgen.GetCaseAliasParams{
		ProfileID:   origin.ProfileID,
		WorkspaceID: origin.WorkspaceID,
		OriginKind:  origin.Kind,
		SourceID:    origin.SourceID,
		SourceRef:   origin.SourceRef,
		KeyKind:     "signal_key",
		Key:         item.Key,
	}
	caseID, err := q.GetCaseAlias(ctx, alias)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var bySignal, byExplicit *cases.CaseRef
	if err == nil {
		bySignal = &cases.CaseRef{ID: caseID}
	}
	if item.Resolved && bySignal == nil {
		return "", nil
	}
	if item.CaseKey != "" {
		explicitAlias := alias
		explicitAlias.KeyKind, explicitAlias.Key = "explicit", item.CaseKey
		id, lookupErr := q.GetCaseAlias(ctx, explicitAlias)
		if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
			return caseID, lookupErr
		}
		if lookupErr == nil {
			byExplicit = &cases.CaseRef{ID: id}
		}
	}
	decision, identityErr := cases.ResolveIdentity(byExplicit, bySignal)
	if identityErr != nil {
		slog.WarnContext(ctx, "case key conflict", "case_id", decision.CaseID)
		if err := q.WarnHeartbeatSourceCaseConflict(ctx, sqlcgen.WarnHeartbeatSourceCaseConflictParams{
			InstanceID: origin.AgentInstance, SourceID: origin.SourceID,
		}); err != nil {
			return decision.CaseID, err
		}
	}
	caseID = decision.CaseID
	stamp := store.FormatTimestamp(now)
	newConflict := false
	if identityErr != nil {
		sum := sha256.Sum256([]byte(caseID + "\x00" + item.Key + "\x00" + item.CaseKey))
		id := fmt.Sprintf("fact_%x", sum[:12])
		count, err := q.CaseFactCount(ctx, id)
		if err != nil {
			return caseID, err
		}
		newConflict = count == 0
		if err := q.InsertCaseFact(
			ctx,
			sqlcgen.InsertCaseFactParams{ID: id, CaseID: caseID, Kind: "key_conflict", At: stamp, Detail: "{}"},
		); err != nil {
			return caseID, err
		}
	}
	if decision.Create {
		caseID, err = store.NewID("case")
		if err != nil {
			return "", err
		}
		if err = q.InsertCase(
			ctx,
			sqlcgen.InsertCaseParams{
				ID:          caseID,
				ProfileID:   origin.ProfileID,
				WorkspaceID: origin.WorkspaceID,
				OriginKind:  origin.Kind,
				OriginLabel: origin.Label,
				SourceID:    origin.SourceID,
				SourceRef:   origin.SourceRef,
				InstanceID:  origin.AgentInstance,
				Title:       source.SanitizeText(item.Title, 200),
				OpenedAt:    stamp,
				UpdatedAt:   stamp,
			},
		); err != nil {
			return caseID, err
		}
	}
	if err = q.InsertCaseAlias(
		ctx,
		sqlcgen.InsertCaseAliasParams{
			ProfileID:   alias.ProfileID,
			WorkspaceID: alias.WorkspaceID,
			OriginKind:  alias.OriginKind,
			SourceID:    alias.SourceID,
			SourceRef:   alias.SourceRef,
			KeyKind:     alias.KeyKind,
			Key:         alias.Key,
			CaseID:      caseID,
		},
	); err != nil {
		return caseID, err
	}
	if item.CaseKey != "" && decision.AttachExplicit && identityErr == nil {
		if err = q.InsertCaseAlias(
			ctx,
			sqlcgen.InsertCaseAliasParams{
				ProfileID:   alias.ProfileID,
				WorkspaceID: alias.WorkspaceID,
				OriginKind:  alias.OriginKind,
				SourceID:    alias.SourceID,
				SourceRef:   alias.SourceRef,
				KeyKind:     "explicit",
				Key:         item.CaseKey,
				CaseID:      caseID,
			},
		); err != nil {
			return caseID, err
		}
	}
	if item.Resolved {
		if err := recordCaseSourceResolution(ctx, q, caseID, item.Key, now); err != nil {
			return caseID, err
		}
		if newConflict || (decision.AttachExplicit && item.CaseKey != "" && byExplicit == nil) {
			return caseID, q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: stamp})
		}
		return caseID, nil
	}
	previous, err := q.GetCaseSignal(ctx, sqlcgen.GetCaseSignalParams{CaseID: caseID, SignalKey: item.Key})
	newSignal := errors.Is(err, sql.ErrNoRows)
	if err != nil && !newSignal {
		return caseID, err
	}
	signalID := previous.ID
	if newSignal {
		signalID, err = store.NewID("signal")
		if err != nil {
			return caseID, err
		}
	}
	attributes := string(item.Attributes)
	if attributes == "" {
		attributes = "{}"
	}
	title := source.SanitizeText(item.Title, 200)
	summary := source.SanitizeText(item.Summary, 2000)
	occurrence := newSignal || previous.Present == 0 || previous.Status == "resolved"
	changed := occurrence || previous.Title != title || previous.Summary != summary || previous.Url != item.URL ||
		previous.Attributes != attributes
	if err = q.UpsertCaseSignal(
		ctx,
		sqlcgen.UpsertCaseSignalParams{
			ID:          signalID,
			CaseID:      caseID,
			SignalKey:   item.Key,
			Title:       title,
			Summary:     summary,
			Url:         item.URL,
			Attributes:  attributes,
			FirstSeenAt: stamp,
			LastSeenAt:  stamp,
		},
	); err != nil {
		return caseID, err
	}
	if occurrence {
		var requestKey sql.NullString
		if len(occurrenceIDs) > 0 && occurrenceIDs[0] != "" {
			requestKey = sql.NullString{String: occurrenceIDs[0], Valid: true}
		}
		id, err := store.NewID("fact")
		if err != nil {
			return caseID, err
		}
		if err = q.InsertCaseFact(
			ctx,
			sqlcgen.InsertCaseFactParams{
				ID:         id,
				CaseID:     caseID,
				SignalID:   sql.NullString{String: signalID, Valid: true},
				Kind:       "signal_seen",
				RequestKey: requestKey,
				At:         stamp,
				Detail:     "{}",
			},
		); err != nil {
			return caseID, err
		}
	}
	if changed || newConflict || (decision.AttachExplicit && item.CaseKey != "" && byExplicit == nil) {
		return caseID, q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: stamp})
	}
	return caseID, nil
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
	id, idErr := store.NewID("fact")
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
	if missingErr := sqlcgen.New(exec).
		InsertCaseFact(ctx, sqlcgen.InsertCaseFactParams{ID: id, CaseID: *caseID, Kind: "write_missing", At: store.FormatTimestamp(now), Detail: string(detail)}); missingErr != nil {
		slog.WarnContext(ctx, "case missing record failed", "case_id", *caseID, "error", missingErr)
	}
	if dirtyErr := sqlcgen.New(exec).
		MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: *caseID, UpdatedAt: store.FormatTimestamp(now)}); dirtyErr != nil {
		slog.WarnContext(ctx, "case missing record summary invalidation failed", "case_id", *caseID, "error", dirtyErr)
	}
}
