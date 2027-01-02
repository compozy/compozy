package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ heartbeat.InstanceWakeStore = (*InstanceRepo)(nil)

const (
	instanceManualCheckSource = "instance_check"
	instanceResultSkipped     = "skipped"
)

func (r *InstanceRepo) WakeState(ctx context.Context, id string) (heartbeat.InstanceWakeState, error) {
	row, err := r.readQueries.GetInstanceWakeState(ctx, id)
	if err != nil {
		return heartbeat.InstanceWakeState{}, err
	}
	state := instanceWakeState(row)
	state.LatestTriageReason, err = r.readQueries.GetLatestTriageReason(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return state, err
	}
	state.LastReason, err = r.readQueries.GetInstanceWakeDiagnostic(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	return state, err
}
func (r *InstanceRepo) Due(ctx context.Context, now time.Time, limit int) ([]heartbeat.InstanceWakeState, error) {
	if limit < 1 {
		return nil, errors.New("wake due limit must be positive")
	}
	rows, err := r.readQueries.ListDueInstanceWakes(
		ctx,
		sqlcgen.ListDueInstanceWakesParams{
			Month:     agentinstance.BudgetMonth(now),
			Now:       store.FormatTimestamp(now),
			PageLimit: int64(limit),
		},
	)
	if err != nil {
		return nil, err
	}
	result := make([]heartbeat.InstanceWakeState, 0, len(rows))
	for _, row := range rows {
		result = append(result, instanceWakeState(row))
	}
	return result, nil
}
func (r *InstanceRepo) Inflight(ctx context.Context) ([]heartbeat.InstanceWakeState, error) {
	rows, err := r.readQueries.ListInflightInstanceWakes(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]heartbeat.InstanceWakeState, 0, len(rows))
	for _, row := range rows {
		result = append(result, instanceWakeState(row))
	}
	return result, nil
}
func (r *InstanceRepo) Admit(ctx context.Context, req heartbeat.AdmitRequest) (bool, error) {
	if err := validateWakeAdmission(&req); err != nil {
		return false, err
	}
	params := wakeAdmissionParams(&req)
	ids, err := json.Marshal(req.EventIDs)
	if err != nil {
		return false, err
	}
	admitted := false
	err = store.ExecuteWriteOperation(
		ctx,
		r.db,
		"admit instance wake",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			owner, err := q.GetAgentInstance(ctx, req.InstanceID)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := agentinstance.MoveError(owner.PauseReason, owner.MovedToComputerID); err != nil {
				return err
			}
			if ok, err := monthlyAdmission(ctx, q, owner.ProfileID, owner.ID, req.Now); err != nil || !ok {
				return err
			}
			uncertain, err := uncertainMonthlySpend(ctx, q, owner.ProfileID, owner.ID, req.Now)
			if err != nil || uncertain {
				return err
			}
			valid, err := validateInstanceEventBatch(ctx, q, req)
			if err != nil || !valid {
				return err
			}
			count, err := q.AdmitInstanceWake(ctx, params)
			if err != nil || count == 0 {
				return err
			}
			if err := bindHeartbeatSources(
				ctx,
				q,
				req.InstanceID,
				req.OccurrenceID,
				req.Sources,
				req.Now,
				false,
			); err != nil {
				return err
			}
			bound, err := q.RecordInstanceEventBatch(ctx, sqlcgen.RecordInstanceEventBatchParams{
				InstanceID:   req.InstanceID,
				OccurrenceID: sql.NullString{String: req.OccurrenceID, Valid: true},
				EventIds:     string(ids),
				Scheduled:    boolInt64(req.Scheduled),
			})
			if err != nil {
				return err
			}
			if req.Scheduled && bound != 1 {
				return errors.New("scheduled event admission lost its job")
			}
			recordHeartbeatSourceOutcomes(
				ctx,
				tx,
				req.InstanceID,
				req.OccurrenceID,
				req.Sources,
				req.Now,
				req.ExpiresAt,
			)
			recordCaseSightings(ctx, tx, req.InstanceID, req.OccurrenceID, req.Sources, req.Now)
			admitted = true
			return nil
		},
	)
	return admitted && err == nil, err
}
func (r *InstanceRepo) BindTriage(ctx context.Context, id, occurrence, sessionID string) (bool, error) {
	if id == "" || occurrence == "" || sessionID == "" {
		return false, errors.New("triage binding requires instance occurrence and session")
	}
	count, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"globaldb.BindInstanceTriage",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.BindInstanceTriage(
				ctx,
				sqlcgen.BindInstanceTriageParams{InstanceID: id, OccurrenceID: occurrence, SessionID: sessionID},
			)
		},
	)
	return count == 1, err
}
func (r *InstanceRepo) Skip(ctx context.Context, req heartbeat.SkipRequest) (bool, error) {
	if (!req.ManualCheck && !req.NextWakeAt.After(req.Now)) || !req.ExpiresAt.After(req.Now) {
		return false, errors.New("invalid wake skip schedule")
	}
	changed := false
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"skip instance wake",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			source := instanceManualCheckSource
			if !req.ManualCheck {
				source = "timer"
				count, err := q.SkipInstanceWake(
					ctx,
					sqlcgen.SkipInstanceWakeParams{
						Deferred: req.Deferred || len(req.Sources) > 0, InstanceID: req.InstanceID,
						ExpectedDue: req.ExpectedDue,
						Now:         store.FormatTimestamp(req.Now),
						NextWakeAt:  store.FormatTimestamp(req.NextWakeAt),
						EventWakeAt: store.FormatTimestamp(eventWakeAt(req)),
					},
				)
				if err != nil || count == 0 {
					return err
				}
			}

			if err := bindHeartbeatSources(ctx, q, req.InstanceID, "", req.Sources, req.Now, true); err != nil {
				return err
			}
			id, err := store.NewID("hwe")
			if err != nil {
				return err
			}
			if err := q.InsertInstanceWakeEvent(
				ctx,
				sqlcgen.InsertInstanceWakeEventParams{
					SourceOutcomesFailed: boolInt64(len(req.Sources) > 0),
					SourcesAsked: sql.NullInt64{
						Int64: int64(max(req.SourcesAsked, len(req.Sources))),
						Valid: true,
					},
					ID:               id,
					InstanceID:       req.InstanceID,
					Source:           source,
					Result:           instanceResultSkipped,
					ReadStatus:       instanceResultSkipped,
					UnsatisfiedReads: "[]",
					ReadEvidence:     "[]",
					Reason:           req.Reason,
					Detail:           req.Detail,
					CreatedAt:        store.FormatTimestamp(req.Now),
					ExpiresAt:        store.FormatTimestamp(req.ExpiresAt),
				},
			); err != nil {
				return err
			}
			recordHeartbeatSourceOutcomes(ctx, tx, req.InstanceID, id, req.Sources, req.Now, req.ExpiresAt)
			recordCaseSightings(ctx, tx, req.InstanceID, "", req.Sources, req.Now, id)
			changed = true
			return nil
		},
	)
	return changed, err
}

// eventWakeAt never delays a waiting event beyond the next ambient check.
func eventWakeAt(req heartbeat.SkipRequest) time.Time {
	if req.EventWakeAt.IsZero() || req.EventWakeAt.After(req.NextWakeAt) {
		return req.NextWakeAt
	}
	return req.EventWakeAt
}

func instanceWakeState(row sqlcgen.AgentInstanceWakeState) heartbeat.InstanceWakeState {
	return heartbeat.InstanceWakeState{
		UnattendedTurns:     row.UnattendedTurns,
		RotationDueSession:  row.RotationDueSession,
		InstanceID:          row.InstanceID,
		NextWakeAt:          row.NextWakeAt,
		LastWakeAt:          row.LastWakeAt,
		LastDigest:          row.LastDigest,
		LastDigestAt:        row.LastDigestAt,
		AutomationCursor:    row.AutomationCursor,
		OccurrenceID:        row.OccurrenceID,
		TriageSessionID:     row.TriageSessionID,
		OccurrenceStartedAt: row.OccurrenceStartedAt,
		QuietStreak:         row.QuietStreak,
		FailureStreak:       row.FailureStreak,
		Canceled:            row.OccurrenceCancelled != 0,
	}
}

func validateWakeAdmission(req *heartbeat.AdmitRequest) error {
	if req.InstanceID == "" || req.OccurrenceID == "" || req.Now.IsZero() || req.MaxConcurrent < 1 ||
		(!req.ManualCheck && !req.NextWakeAt.After(req.Now)) || len(req.EventIDs) > heartbeat.AutomationEventBatchLimit {
		return errors.New("invalid wake admission")
	}
	return nil
}

func wakeAdmissionParams(req *heartbeat.AdmitRequest) sqlcgen.AdmitInstanceWakeParams {
	manual := 0
	if req.ManualCheck {
		manual = 1
	}
	return sqlcgen.AdmitInstanceWakeParams{
		OccurrenceDay: req.Day, OccurrenceZone: req.TimeZone,
		SourceOutcomesFailed: boolInt64(len(req.Sources) > 0),
		SourcesAsked:         sql.NullInt64{Int64: int64(max(req.SourcesAsked, len(req.Sources))), Valid: true},
		ExpectedDue:          req.ExpectedDue,
		InstanceID:           req.InstanceID,
		OccurrenceID:         req.OccurrenceID,
		Now:                  store.FormatTimestamp(req.Now),
		NextWakeAt:           store.FormatTimestamp(req.NextWakeAt),
		ManualCheck:          manual,
		MaxConcurrent:        int64(req.MaxConcurrent),
	}
}
