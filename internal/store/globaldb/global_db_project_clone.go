package globaldb

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) ListProjectCloneKeys(ctx context.Context) ([]string, error) {
	if err := g.checkReady(ctx, "list project clones"); err != nil {
		return nil, err
	}
	return g.readQueries.ListProjectCloneKeys(ctx)
}

func (g *SessionRepo) ProjectClone(ctx context.Context, key string) (store.ProjectClone, bool, error) {
	if err := g.checkReady(ctx, "read project clone"); err != nil {
		return store.ProjectClone{}, false, err
	}
	row, err := g.readQueries.GetProjectClone(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ProjectClone{}, false, nil
	}
	if err != nil {
		return store.ProjectClone{}, false, err
	}
	return store.ProjectClone{
		RepositoryKey: row.RepositoryKey,
		CloneID:       row.CloneID,
		StagingPath:   row.StagingPath,
		FinalPath:     row.FinalPath,
		State:         row.State,
	}, true, nil
}

func (g *SessionRepo) StartProjectClone(ctx context.Context, row store.ProjectClone) error {
	if err := g.checkReady(ctx, "start project clone"); err != nil {
		return err
	}
	return g.executeWriteQuery(ctx, "globaldb.StartProjectClone", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.StartProjectClone(ctx, sqlcgen.StartProjectCloneParams{
			RepositoryKey: row.RepositoryKey,
			CloneID:       row.CloneID,
			StagingPath:   row.StagingPath,
			UpdatedAt:     store.FormatTimestamp(g.now()),
		})
	})
}

func (g *SessionRepo) CompleteProjectClone(ctx context.Context, row store.ProjectClone) error {
	if err := g.checkReady(ctx, "complete project clone"); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.CompleteProjectClone",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			changed, err := q.CompleteProjectClone(ctx, sqlcgen.CompleteProjectCloneParams{
				RepositoryKey: row.RepositoryKey,
				CloneID:       row.CloneID,
				FinalPath:     row.FinalPath,
				UpdatedAt:     store.FormatTimestamp(g.now()),
			})
			if err == nil && changed != 1 {
				return errors.New("the project clone record changed")
			}
			return err
		},
	)
}

func (g *SessionRepo) ForgetProjectClone(ctx context.Context, row store.ProjectClone) error {
	if err := g.checkReady(ctx, "forget project clone"); err != nil {
		return err
	}
	return g.executeWriteQuery(ctx, "globaldb.ForgetProjectClone", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.ForgetProjectClone(
			ctx,
			sqlcgen.ForgetProjectCloneParams{RepositoryKey: row.RepositoryKey, CloneID: row.CloneID},
		)
	})
}
