package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ source.ApprovalReader = (*InstanceRepo)(nil)
var errSourceCAS = errors.New("heartbeat source changed during collection")

func sourceText(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
func (r *InstanceRepo) ApprovedHash(ctx context.Context, profile, dir, name string) (string, error) {
	hash, err := r.readQueries.GetHeartbeatScriptApproval(
		ctx,
		sqlcgen.GetHeartbeatScriptApprovalParams{ProfileID: profile, DefinitionDir: dir, ScriptName: name},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash, err
}
func (r *InstanceRepo) ApproveScript(ctx context.Context, profile, dir, name, hash, via string, now time.Time) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.ApproveHeartbeatScript",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.ApproveHeartbeatScript(
				ctx,
				sqlcgen.ApproveHeartbeatScriptParams{
					ProfileID:     profile,
					DefinitionDir: dir,
					ScriptName:    name,
					Sha256:        hash,
					ApprovedAt:    store.FormatTimestamp(now),
					ApprovedVia:   via,
				},
			)
		},
	)
}
func (r *InstanceRepo) RevokeScript(ctx context.Context, profile, dir, name string) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.RevokeHeartbeatScript",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.RevokeHeartbeatScript(
				ctx,
				sqlcgen.RevokeHeartbeatScriptParams{ProfileID: profile, DefinitionDir: dir, ScriptName: name},
			)
		},
	)
}

func (r *InstanceRepo) SourceStates(
	ctx context.Context,
	id string,
	refs []source.Ref,
	dry bool,
	now time.Time,
) ([]heartbeat.SourceState, error) {
	out := make([]heartbeat.SourceState, 0, len(refs))
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		digest, err := ref.Digest()
		if err != nil {
			return nil, err
		}
		ids = append(ids, ref.ID)
		if !dry {
			if err := r.executeWriteQuery(
				ctx,
				"globaldb.ResolveHeartbeatSource",
				func(ctx context.Context, queries *sqlcgen.Queries) error {
					return queries.ResolveHeartbeatSource(
						ctx,
						sqlcgen.ResolveHeartbeatSourceParams{
							InstanceID: id,
							SourceID:   ref.ID,
							RefDigest:  digest,
							UpdatedAt:  store.FormatTimestamp(now),
						},
					)
				},
			); err != nil {
				return nil, err
			}
		}
		row, err := r.readQueries.GetHeartbeatSource(
			ctx,
			sqlcgen.GetHeartbeatSourceParams{InstanceID: id, SourceID: ref.ID},
		)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		state := heartbeat.SourceState{ID: ref.ID, RefDigest: digest}
		if err == nil && row.RefDigest == digest {
			state.LastPolledAt = row.LastPolledAt.String
			state.LastSuccessAt = row.LastSuccessAt.String
			state.LastItemCount = row.LastItemCount
			state.Generation = row.StateGeneration
			if row.CommittedState.Valid {
				state.State = jsontext.Value(row.CommittedState.String)
			}
			state.FailureStreak = row.FailureStreak
			if row.NextPollAt.Valid && row.NextPollAt.String != "" {
				state.NextPollAt, err = store.ParseTimestamp(row.NextPollAt.String)
				if err != nil {
					return nil, err
				}
			}
			if row.LastErrorCode.String != "" {
				state.Error = source.Failure(row.LastErrorCode.String, row.LastErrorDetail.String)
			}
		}
		out = append(out, state)
	}
	if !dry {
		data, err := json.Marshal(ids)
		if err != nil {
			return nil, err
		}
		if err := r.deleteRemovedHeartbeatSources(ctx, id, string(data)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *InstanceRepo) SourcePollStatus(
	ctx context.Context,
	id string,
	p heartbeat.PolledSource,
	now, next time.Time,
) error {
	nextPoll := sql.NullString{}
	if !next.IsZero() {
		nextPoll = sourceText(store.FormatTimestamp(next))
	}
	code, detail := "", ""
	if p.Err != nil {
		code, detail = string(p.Err.Code), p.Err.Detail
	} else {
		// A detail without an error code carries warnings; older readers ignore it.
		warnings := []string{}
		for _, item := range p.Result.Items {
			warnings = append(warnings, item.Warnings...)
		}
		slices.Sort(warnings)
		warnings = slices.Compact(warnings)
		if len(warnings) > 0 {
			data, err := json.Marshal(warnings)
			if err != nil {
				return err
			}
			detail = string(data)
		}
	}
	return r.executeWriteQuery(
		ctx,
		"globaldb.UpdateHeartbeatSourceStatus",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.UpdateHeartbeatSourceStatus(
				ctx,
				sqlcgen.UpdateHeartbeatSourceStatusParams{
					InstanceID:  id,
					SourceID:    p.Ref.ID,
					RefDigest:   p.RefDigest,
					Now:         sourceText(store.FormatTimestamp(now)),
					ErrorCode:   sourceText(code),
					ErrorDetail: sourceText(detail),
					ItemCount:   int64(len(p.Result.Items)),
					Streak:      p.FailureStreak,
					NextPoll:    nextPoll,
				},
			)
		},
	)
}
func (r *InstanceRepo) DeferWake(ctx context.Context, id, expected string, until time.Time) (bool, error) {
	n, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"globaldb.DeferInstanceSourceWake",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.DeferInstanceSourceWake(
				ctx,
				sqlcgen.DeferInstanceSourceWakeParams{
					InstanceID:  id,
					ExpectedDue: expected,
					NextWake:    store.FormatTimestamp(until),
				},
			)
		},
	)
	return n == 1, err
}

func bindHeartbeatSources(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, occurrence string,
	items []heartbeat.PolledSource,
	now time.Time,
	empty bool,
) error {
	if empty &&
		slices.ContainsFunc(
			items,
			func(p heartbeat.PolledSource) bool { return p.Result.OpenItemCount() > 0 || p.Result.More },
		) {
		return nil
	}
	for _, p := range items {
		if p.Err != nil {
			continue
		}
		state := sql.NullString{String: string(p.Result.State), Valid: len(p.Result.State) > 0}
		var n int64
		var err error
		if empty {
			if p.Result.OpenItemCount() > 0 || p.Result.More {
				continue
			}
			n, err = q.CommitEmptyHeartbeatSource(
				ctx,
				sqlcgen.CommitEmptyHeartbeatSourceParams{
					InstanceID: id,
					SourceID:   p.Ref.ID,
					RefDigest:  p.RefDigest,
					Generation: p.Generation,
					State:      state,
					Now:        sourceText(store.FormatTimestamp(now)),
				},
			)
		} else {
			n, err = q.BindHeartbeatSource(
				ctx,
				sqlcgen.BindHeartbeatSourceParams{
					InstanceID: id,
					SourceID:   p.Ref.ID,
					RefDigest:  p.RefDigest,
					Generation: p.Generation,
					State:      state,
					Occurrence: sourceText(occurrence),
					Now:        store.FormatTimestamp(now),
				},
			)
		}
		if err != nil {
			return err
		}
		if n != 1 {
			return errSourceCAS
		}
	}
	return nil
}

func finishHeartbeatSources(
	ctx context.Context, q *sqlcgen.Queries, req *heartbeat.FinishRequest, completed int,
) error {
	return q.FinishHeartbeatSources(
		ctx,
		sqlcgen.FinishHeartbeatSourcesParams{
			InstanceID: req.InstanceID,
			Occurrence: sourceText(req.OccurrenceID),
			Completed:  completed,
			Now:        store.FormatTimestamp(req.Now),
		},
	)
}

func (r *InstanceRepo) SourceStatuses(ctx context.Context, id string) ([]heartbeat.HeartbeatSourceStatus, error) {
	rows, err := r.readQueries.ListHeartbeatSources(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]heartbeat.HeartbeatSourceStatus, 0, len(rows))
	for _, row := range rows {
		status := heartbeat.HeartbeatSourceStatus{
			ID:            row.SourceID,
			Status:        "pending_first_poll",
			LastPolledAt:  row.LastPolledAt.String,
			LastSuccessAt: row.LastSuccessAt.String,
			LastItemCount: row.LastItemCount,
			FailureStreak: row.FailureStreak,
			NextPollAt:    row.NextPollAt.String,
		}
		if row.LastErrorCode.String != "" {
			status.Error = source.Failure(row.LastErrorCode.String, row.LastErrorDetail.String)
		} else if row.LastErrorDetail.String != "" {
			if err := json.Unmarshal([]byte(row.LastErrorDetail.String), &status.Warnings); err != nil {
				// One unreadable warning must not break the read of the whole instance.
				slog.WarnContext(ctx, "heartbeat source warnings unreadable",
					"instance_id", id, "source_id", row.SourceID, "error", err)
				status.Warnings = nil
			}
		}
		if status.LastPolledAt != "" {
			status.Status = heartbeat.SourceResultStatus(status.Error)
		}
		out = append(out, status)
	}
	return out, nil
}

func (r *InstanceRepo) ClearRemovedSources(ctx context.Context, id string) error {
	rows, err := r.readQueries.ListHeartbeatSources(ctx, id)
	if err != nil || len(rows) == 0 {
		return err
	}
	return r.deleteRemovedHeartbeatSources(ctx, id, "[]")
}

func (r *InstanceRepo) deleteRemovedHeartbeatSources(ctx context.Context, id, sourceIDs string) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.DeleteRemovedHeartbeatSources",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.DeleteRemovedHeartbeatSources(
				ctx,
				sqlcgen.DeleteRemovedHeartbeatSourcesParams{InstanceID: id, SourceIds: sourceIDs},
			)
		},
	)
}
