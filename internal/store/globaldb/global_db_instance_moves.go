package globaldb

import (
	"context"
	"database/sql"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// json/v2 has no default form for the phase timeout of a journal.
var moveJournalJSON = stdjson.FormatDurationAsNano(true)

func (r *InstanceRepo) InsertMove(ctx context.Context, j *instancemove.Journal) error {
	data, err := json.Marshal(j, moveJournalJSON)
	if err != nil {
		return err
	}
	missing, err := json.Marshal(j.Missing)
	if err != nil {
		return err
	}
	now := r.now().UnixMicro()
	n, err := r.queries.InsertInstanceMove(ctx, sqlcgen.InsertInstanceMoveParams{
		MoveID: j.MoveID, Role: j.Role, InstanceID: j.InstanceID, ProfileID: j.Local().ProfileID,
		WorkspaceID: j.Local().WorkspaceID, Phase: j.Phase, Generation: j.Generation, Attempt: j.Attempt,
		Deadline: j.Deadline.UnixMicro(), SourceComputerID: j.Source.ComputerID, TargetComputerID: j.Target.ComputerID,
		PayloadDigest: j.Digest, DecisionToken: j.Token, ReceiptsJson: string(data), MissingJson: string(missing),
		CreatedAt: now, UpdatedAt: now,
	})
	return moveWriteResult(n, err)
}

func moveWriteResult(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return &instancemove.Refusal{Code: instancemove.InProgress}
	}
	return nil
}

func (r *InstanceRepo) SaveMove(ctx context.Context, j *instancemove.Journal) error {
	data, err := json.Marshal(j, moveJournalJSON)
	if err != nil {
		return err
	}
	return moveWriteResult(r.queries.SaveInstanceMove(ctx, sqlcgen.SaveInstanceMoveParams{
		MoveID: j.MoveID, DecisionToken: j.Token, Phase: j.Phase, Generation: j.Generation,
		Attempt: j.Attempt, Deadline: j.Deadline.UnixMicro(), PayloadDigest: j.Digest,
		ReceiptsJson: string(data), ErrorCode: j.Code, UpdatedAt: r.now().UnixMicro(),
	}))
}

func (r *InstanceRepo) ReadMove(ctx context.Context, id string) (*instancemove.Journal, error) {
	return decodeInstanceMove(r.readQueries.ReadInstanceMove(ctx, id))
}

func (r *InstanceRepo) PendingMove(ctx context.Context, id string) (*instancemove.Journal, error) {
	return decodeInstanceMove(r.readQueries.PendingInstanceMove(ctx, id))
}

func (r *InstanceRepo) OwnedMove(ctx context.Context, id string) (*instancemove.Journal, error) {
	return decodeInstanceMove(r.readQueries.OwnedInstanceMove(ctx, id))
}

func (r *InstanceRepo) OpenMoves(ctx context.Context) ([]string, error) {
	return r.readQueries.OpenInstanceMoves(ctx)
}

func (r *InstanceRepo) OwnedMoves(ctx context.Context) ([]string, error) {
	return r.readQueries.OwnedInstanceMoves(ctx)
}

func decodeInstanceMove(row sqlcgen.AgentInstanceMove, err error) (*instancemove.Journal, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, instancemove.ErrMissing
	}
	if err != nil {
		return nil, err
	}
	var j instancemove.Journal
	if err := json.Unmarshal([]byte(row.ReceiptsJson), &j, moveJournalJSON); err != nil {
		return nil, err
	}
	j.Token = row.DecisionToken
	j.Snapshot = instancemove.Snapshot{
		PreviousStateJSON:  row.PreviousStateJson,
		HeldAutomationJSON: row.HeldAutomationJson,
	}
	return &j, nil
}
