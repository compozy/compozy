package globaldb

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const sessionAnnotationBatchSize = 1000

var _ store.SessionAnnotationReader = (*SessionRepo)(nil)

type sessionAnnotationColumns struct {
	namespace, key, kind, name, outcome sql.NullString
	fold                                bool
	left                                int64
}

func annotationColumns(a *store.SessionAnnotation) sessionAnnotationColumns {
	if a == nil {
		return sessionAnnotationColumns{}
	}
	return sessionAnnotationColumns{
		namespace: sql.NullString{String: a.Namespace, Valid: true},
		key:       sql.NullString{String: a.Key, Valid: true},
		kind:      sql.NullString{String: a.Kind, Valid: true},
		name:      sql.NullString{String: a.Name, Valid: true},
		fold:      a.Fold,
		outcome:   nullableSessionString(a.Outcome),
		left:      int64(a.Left),
	}
}

func (c sessionAnnotationColumns) value() *store.SessionAnnotation {
	if !c.namespace.Valid {
		return nil
	}
	return &store.SessionAnnotation{
		Namespace: c.namespace.String, Key: c.key.String, Kind: c.kind.String, Name: c.name.String, Fold: c.fold,
		Outcome: c.outcome.String, Left: int(c.left),
	}
}

func applySessionRegistrationAnnotation(params *sqlcgen.UpsertSessionParams, info *store.SessionInfo) error {
	if err := info.Annotation.Validate(); err != nil {
		return err
	}
	if info.Annotation == nil && info.AnnotationIntent != "" {
		return fmt.Errorf("%w: creation intent requires an annotation", store.ErrSessionAnnotationInvalid)
	}
	columns := annotationColumns(info.Annotation)
	params.AnnotationNamespace = columns.namespace
	params.AnnotationKey = columns.key
	params.AnnotationKind = columns.kind
	params.AnnotationName = columns.name
	params.AnnotationFold = columns.fold
	params.AnnotationOutcome = columns.outcome
	params.AnnotationLeft = columns.left
	params.AnnotationIntent = nullableSessionString(info.AnnotationIntent)
	return nil
}

func (g *SessionRepo) CompareAndSetSessionAnnotation(ctx context.Context, update store.SessionAnnotationUpdate) error {
	if err := g.checkReady(ctx, "compare and set session annotation"); err != nil {
		return err
	}
	if err := update.Validate(); err != nil {
		return err
	}
	columns := annotationColumns(update.Annotation)
	params := sqlcgen.CompareAndSetSessionAnnotationParams{
		SessionID: update.SessionID, WorkspaceID: update.WorkspaceID, ProfileID: update.ProfileID,
		OwnerNamespace: sql.NullString{String: update.Namespace, Valid: true},
		ExpectedKey:    sql.NullString{String: update.ExpectedKey, Valid: update.ExpectedKey != ""},
		Namespace:      columns.namespace, Key: columns.key, Kind: columns.kind, Name: columns.name, Fold: columns.fold,
		Outcome: columns.outcome, LeftCount: columns.left,
	}
	affected, err := executeWriteQueryResult(
		ctx, g.repoBase, "globaldb.CompareAndSetSessionAnnotation",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.CompareAndSetSessionAnnotation(ctx, params)
		},
	)
	if err != nil {
		return fmt.Errorf("store: compare and set session annotation: %w", mapSessionAnnotationConstraint(err))
	}
	if affected == 0 {
		return store.ErrSessionAnnotationConflict
	}
	return nil
}

func (g *SessionRepo) SessionAnnotationsByIDs(
	ctx context.Context,
	ids []string,
) (map[string]store.SessionAnnotationEntry, error) {
	if err := g.checkReady(ctx, "read session annotations"); err != nil {
		return nil, err
	}
	result := make(map[string]store.SessionAnnotationEntry)
	for chunk := range slices.Chunk(ids, sessionAnnotationBatchSize) {
		rows, err := g.readQueries.ListSessionAnnotationsByIDs(ctx, chunk)
		if err != nil {
			return nil, fmt.Errorf("store: read session annotations: %w", err)
		}
		for _, row := range rows {
			value := store.SessionAnnotation{
				Namespace: row.AnnotationNamespace.String, Key: row.AnnotationKey.String,
				Kind: row.AnnotationKind.String, Name: row.AnnotationName.String, Fold: row.AnnotationFold,
				Outcome: row.AnnotationOutcome.String, Left: int(row.AnnotationLeft),
			}
			result[row.ID] = store.SessionAnnotationEntry{
				WorkspaceID: row.WorkspaceID, ProfileID: row.ProfileID, Annotation: value,
			}
		}
	}
	return result, nil
}

func appendSessionAnnotationFilter(
	where []string, args []any, filter *store.SessionAnnotationFilter,
) ([]string, []any) {
	if filter == nil {
		return where, args
	}
	clauses, values := store.BuildClauses(
		store.OpaqueStringClause("annotation_namespace", filter.Namespace),
		store.OpaqueStringClause("annotation_key", filter.Key),
	)
	return append(where, clauses...), append(args, values...)
}

func mapSessionAnnotationConstraint(err error) error {
	if isSQLiteUniqueConstraint(err) && strings.Contains(err.Error(), "sessions.annotation_namespace,") {
		return fmt.Errorf("%w: %w", store.ErrSessionAnnotationConflict, err)
	}
	return err
}

func (g *SessionRepo) CountLiveInstanceChildren(ctx context.Context, id string) (int64, error) {
	return g.readQueries.CountLiveInstanceChildren(ctx, id)
}

func (g *SessionRepo) ChildWorktreeOccupied(ctx context.Context, workspaceID, id string) (bool, error) {
	return g.readQueries.ChildWorktreeOccupied(ctx, sqlcgen.ChildWorktreeOccupiedParams{
		WorkspaceID: workspaceID, WorktreeID: sql.NullString{String: id, Valid: true},
	})
}
