package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/firsttask"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type FirstTaskRepo struct{ *repoBase }

var _ firsttask.Store = (*FirstTaskRepo)(nil)

func (g *GlobalDB) FirstTasks() *FirstTaskRepo {
	return &FirstTaskRepo{newRepoBase(g.db, g.readDB, g.now, &g.closed)}
}

func firstTaskRun(row *sqlcgen.FirstTaskRun, err error) (firsttask.Run, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return firsttask.Run{}, firsttask.ErrNotFound
	}
	if err != nil {
		return firsttask.Run{}, err
	}
	var paths []string
	if err := json.Unmarshal([]byte(row.ReadsJson), &paths); err != nil {
		return firsttask.Run{}, err
	}
	return firsttask.Run{Reads: paths, ID: row.ID, Profile: row.ProfileID, Workspace: row.WorkspaceID.String,
		TaskID: row.TaskID, Provider: row.Provider, Model: row.Model, State: row.State,
		Result: row.Result, FailureCode: row.FailureCode}, nil
}

func (r *FirstTaskRepo) Get(ctx context.Context, profile, workspace, id string) (firsttask.Run, error) {
	row, err := r.readQueries.GetFirstTask(ctx, sqlcgen.GetFirstTaskParams{
		ProfileID: profile, WorkspaceID: store.SQLNullString(workspace), ID: id,
	})
	return firstTaskRun(&row, err)
}

func (r *FirstTaskRepo) Find(ctx context.Context, profile, workspace, key string) (firsttask.Run, error) {
	row, err := r.readQueries.FindFirstTask(ctx, sqlcgen.FindFirstTaskParams{ProfileID: profile, IdempotencyKey: key})
	if errors.Is(err, sql.ErrNoRows) {
		row, err = r.readQueries.ActiveFirstTask(ctx, profile)
	}
	run, err := firstTaskRun(&row, err)
	if err != nil {
		return firsttask.Run{}, err
	}
	if run.Workspace != workspace {
		return firsttask.Run{}, firsttask.ErrActive
	}
	if row.IdempotencyKey != key {
		return run, firsttask.ErrActive
	}
	return run, nil
}

func (r *FirstTaskRepo) Insert(ctx context.Context, run *firsttask.Run, key string) error {
	paths, err := json.Marshal(run.Reads)
	if err != nil {
		return err
	}
	return r.executeWriteQuery(ctx, "globaldb.InsertFirstTask", func(ctx context.Context, q *sqlcgen.Queries) error {
		n, err := q.InsertFirstTask(ctx, sqlcgen.InsertFirstTaskParams{
			ID:             run.ID,
			ProfileID:      run.Profile,
			WorkspaceID:    store.SQLNullString(run.Workspace),
			TaskID:         run.TaskID,
			Provider:       run.Provider,
			Model:          run.Model,
			ReadsJson:      string(paths),
			IdempotencyKey: key,
			CreatedAt:      store.FormatTimestamp(r.now()),
		})
		if err == nil && n != 1 {
			return firsttask.ErrActive
		}
		return err
	})
}

func (r *FirstTaskRepo) Finish(ctx context.Context, run *firsttask.Run) error {
	return r.executeWriteQuery(ctx, "globaldb.FinishFirstTask", func(ctx context.Context, q *sqlcgen.Queries) error {
		_, err := q.FinishFirstTask(ctx, sqlcgen.FinishFirstTaskParams{
			ID:          run.ID,
			ProfileID:   run.Profile,
			WorkspaceID: store.SQLNullString(run.Workspace),
			State:       run.State,
			Result:      run.Result,
			FailureCode: run.FailureCode,
			FinishedAt:  sql.NullString{String: store.FormatTimestamp(r.now()), Valid: true},
		})
		return err
	})
}

func (r *FirstTaskRepo) Interrupt(ctx context.Context) error {
	return r.executeWriteQuery(
		ctx,
		"globaldb.InterruptFirstTasks",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.InterruptFirstTasks(ctx, sql.NullString{String: store.FormatTimestamp(r.now()), Valid: true})
		},
	)
}
