package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

var _ toolspkg.CheckInRecorder = checkInToolRecorder{}

func (r *InstanceRepo) Begin(
	ctx context.Context,
	a toolspkg.CheckInAttempt,
	p toolspkg.CheckInPolicy,
) (toolspkg.CheckInDecision, error) {
	var decision toolspkg.CheckInDecision
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"begin check-in tool call",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			counts, err := q.CountCheckInToolCalls(ctx, p.OccurrenceID)
			if err != nil {
				return err
			}
			decision = toolspkg.CheckInDecision{
				Seq:     int(counts.Total) + 1,
				Allowed: a.DenyReason == "",
				Reason:  a.DenyReason,
			}
			if counts.Total >= int64(p.MaxToolCalls) ||
				decision.Allowed && a.Access == toolspkg.AccessWrite && counts.Writes >= int64(p.MaxWriteCalls) {
				decision.Allowed = false
				decision.Reason = string(toolspkg.ReasonCheckInToolBudgetExhausted)
			}
			outcome, choice, effect := runtimeStatusRunning, "allowed", "maybe"
			if a.Access == toolspkg.AccessRead {
				effect = checkInEffectNone
			}
			if !decision.Allowed {
				outcome, choice, effect = checkInDecisionDenied, checkInDecisionDenied, checkInEffectNone
			}
			backend := "native"
			if a.Backend == toolspkg.BackendMCP {
				backend = "mcp"
			}
			matched, err := json.Marshal(a.MatchedReadIDs)
			if err != nil {
				return err
			}
			now := store.FormatTimestamp(r.now())
			return q.InsertCheckInToolCall(
				ctx,
				sqlcgen.InsertCheckInToolCallParams{
					InstanceID:   p.InstanceID,
					OccurrenceID: p.OccurrenceID,
					Seq:          int64(decision.Seq),
					ToolID:       string(a.ToolID),
					Backend:      backend,
					McpServer:    sourceText(a.MCPServer),
					Access:       string(a.Access),
					Decision:     choice,
					DenyReason:   sourceText(decision.Reason),
					Outcome:      outcome,
					Effect:       effect,
					InputDigest:  a.InputDigest,
					ArgsPreview:  sourceText(a.ArgsPreview), MatchedReadIds: string(matched),
					CreatedAt: now,
					UpdatedAt: now,
				},
			)
		},
	)
	return decision, err
}

func (r *InstanceRepo) FinishToolCall(
	ctx context.Context,
	occurrence string,
	seq int,
	outcome, code string,
	d time.Duration,
) error {
	effect := "maybe"
	if outcome == "ok" {
		effect = "done"
	}
	if outcome == checkInDecisionDenied {
		effect = checkInEffectNone
	}
	return r.executeWriteQuery(ctx, "finish check-in tool call", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.FinishCheckInToolCall(
			ctx,
			sqlcgen.FinishCheckInToolCallParams{
				Outcome:      outcome,
				Effect:       effect,
				ErrorCode:    sourceText(code),
				DurationMs:   sql.NullInt64{Int64: d.Milliseconds(), Valid: true},
				UpdatedAt:    store.FormatTimestamp(r.now()),
				OccurrenceID: occurrence,
				Seq:          int64(seq),
			},
		)
	})
}
func (r *InstanceRepo) ApprovedAuthority(ctx context.Context, profile, dir string) (string, error) {
	value, err := r.mcpProjectionQueries(ctx).GetHeartbeatAuthorityApproval(
		ctx,
		sqlcgen.GetHeartbeatAuthorityApprovalParams{ProfileID: profile, DefinitionDir: dir},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}
func (r *InstanceRepo) ApproveAuthority(ctx context.Context, profile, dir, hash, via string, now time.Time) error {
	return r.executeWriteQuery(ctx, "approve heartbeat authority", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.ApproveHeartbeatAuthority(
			ctx,
			sqlcgen.ApproveHeartbeatAuthorityParams{
				ProfileID:     profile,
				DefinitionDir: dir,
				Sha256:        hash,
				ApprovedAt:    store.FormatTimestamp(now),
				ApprovedVia:   via,
			},
		)
	})
}
func (r *InstanceRepo) RevokeAuthority(ctx context.Context, profile, dir string) error {
	return r.executeWriteQuery(ctx, "revoke heartbeat authority", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.RevokeHeartbeatAuthority(
			ctx,
			sqlcgen.RevokeHeartbeatAuthorityParams{ProfileID: profile, DefinitionDir: dir},
		)
	})
}

type checkInToolRecorder struct{ repo *InstanceRepo }

func (r checkInToolRecorder) Begin(
	ctx context.Context,
	a toolspkg.CheckInAttempt,
	p toolspkg.CheckInPolicy,
) (toolspkg.CheckInDecision, error) {
	return r.repo.Begin(ctx, a, p)
}

func (r checkInToolRecorder) Finish(
	ctx context.Context,
	occurrence string,
	seq int,
	outcome, code string,
	d time.Duration,
) error {
	return r.repo.FinishToolCall(ctx, occurrence, seq, outcome, code, d)
}
func (r *InstanceRepo) CheckInRecorder() toolspkg.CheckInRecorder { return checkInToolRecorder{r} }

func (r *InstanceRepo) CheckInToolCalls(
	ctx context.Context,
	instance, occurrence string,
) ([]agentinstance.CheckInToolCall, error) {
	return checkInToolCalls(ctx, r.readQueries, instance, occurrence)
}

func checkInToolCalls(
	ctx context.Context,
	q *sqlcgen.Queries,
	instance, occurrence string,
) ([]agentinstance.CheckInToolCall, error) {
	rows, err := q.ListCheckInToolCalls(
		ctx,
		sqlcgen.ListCheckInToolCallsParams{InstanceID: instance, OccurrenceID: occurrence},
	)
	if err != nil {
		return nil, err
	}
	result := make([]agentinstance.CheckInToolCall, 0, len(rows))
	for _, row := range rows {
		var ids []string
		if err := json.Unmarshal([]byte(row.MatchedReadIds), &ids); err != nil {
			return nil, err
		}
		result = append(
			result,
			agentinstance.CheckInToolCall{
				MatchedReadIDs: ids, Seq: row.Seq,
				ToolID:      row.ToolID,
				Backend:     row.Backend,
				MCPServer:   row.McpServer.String,
				Access:      row.Access,
				Decision:    row.Decision,
				DenyReason:  row.DenyReason.String,
				Outcome:     row.Outcome,
				Effect:      row.Effect,
				ErrorCode:   row.ErrorCode.String,
				InputDigest: row.InputDigest,
				ArgsPreview: row.ArgsPreview.String,
				DurationMS:  row.DurationMs.Int64,
			},
		)
	}
	return result, nil
}

func (r *InstanceRepo) SweepCheckInToolCalls(ctx context.Context, cutoff time.Time) error {
	return r.executeWriteQuery(ctx, "sweep check-in tool calls", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.SweepCheckInToolCalls(ctx, store.FormatTimestamp(cutoff))
	})
}

func (r *InstanceRepo) CheckInOccurrence(
	ctx context.Context,
	instance, occurrence string,
) (agentinstance.CheckIn, error) {
	row, err := r.readQueries.GetInstanceCheckInOccurrence(
		ctx,
		sqlcgen.GetInstanceCheckInOccurrenceParams{InstanceID: instance, OccurrenceID: occurrence},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return agentinstance.CheckIn{}, agentinstance.ErrNotFound
	}
	if err != nil {
		return agentinstance.CheckIn{}, err
	}
	audit, err := decodeReadAudit(row.ReadStatus, row.UnsatisfiedReads, row.ReadEvidence)
	if err != nil {
		return agentinstance.CheckIn{}, err
	}
	at, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return agentinstance.CheckIn{}, err
	}
	calls, err := r.CheckInToolCalls(ctx, instance, occurrence)
	if err != nil {
		return agentinstance.CheckIn{}, err
	}
	proposals, err := r.checkInProposals(ctx, instance, occurrence)
	if err != nil {
		return agentinstance.CheckIn{}, err
	}
	check := agentinstance.CheckIn{
		ReadAudit: audit, ID: row.ID,
		Proposals:    proposals,
		OccurrenceID: row.OccurrenceID,
		Result:       row.Result,
		Reason:       row.Reason,
		Detail:       row.Detail,
		CreatedAt:    at,
		ToolsStatus:  row.ToolsStatus,
		ToolCalls:    calls,
	}
	checks := []agentinstance.CheckIn{check}
	err = r.enrichCheckInSources(ctx, instance, checks)
	return checks[0], err
}

func (r *InstanceRepo) MarkAuthorityNotice(ctx context.Context, profile, dir, digest string) (bool, error) {
	var rows int64
	err := r.executeWriteQuery(
		ctx,
		"mark check-in authority notice",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			var err error
			rows, err = q.MarkHeartbeatAuthorityNotice(
				ctx,
				sqlcgen.MarkHeartbeatAuthorityNoticeParams{
					ProfileID:      profile,
					DefinitionDir:  dir,
					NotifiedSha256: digest,
				},
			)
			return err
		},
	)
	return rows == 1, err
}

func (r *InstanceRepo) CheckInSessionBinding(ctx context.Context, id string) (string, string, string, error) {
	if id == "" {
		return "", "", "", nil
	}
	row, err := r.mcpProjectionQueries(ctx).GetCheckInSessionBinding(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", nil
	}
	return row.InstanceID, row.OccurrenceID, row.Mode, err
}

func (r *InstanceRepo) AuthorityNoticeSent(ctx context.Context, profile, dir, digest string) (bool, error) {
	found, err := r.readQueries.AuthorityNoticeSent(
		ctx,
		sqlcgen.AuthorityNoticeSentParams{ProfileID: profile, DefinitionDir: dir, NotifiedSha256: digest},
	)
	return found > 0, err
}

const checkInEffectNone = "none"
