package globaldb

import (
	"context"
	"encoding/json"

	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) RecordToolContent(ctx context.Context, sessionID string, result contentscan.Result) error {
	if result.Rule == "" && len(result.Digests) == 0 {
		return nil
	}
	if err := r.checkReady(ctx, "record tool content"); err != nil {
		return err
	}
	digests, err := json.Marshal(result.Digests)
	if err != nil {
		return err
	}
	return r.executeWriteQuery(ctx, "record tool content", func(ctx context.Context, q *sqlcgen.Queries) error {
		if result.Rule != "" {
			if err := q.AddSessionContentMark(
				ctx,
				sqlcgen.AddSessionContentMarkParams{SessionID: sessionID, Rule: result.Rule},
			); err != nil {
				return err
			}
		}
		if len(result.Digests) == 0 {
			return nil
		}
		return q.AddSessionResultURLs(
			ctx,
			sqlcgen.AddSessionResultURLsParams{SessionID: sessionID, Digests: string(digests)},
		)
	})
}

func (r *InstanceRepo) ContentFacts(ctx context.Context, sessionID, digest string) (marked, knownURL bool, err error) {
	if err := r.checkReady(ctx, "read session content facts"); err != nil {
		return false, false, err
	}
	row, err := r.readQueries.SessionContentFacts(
		ctx,
		sqlcgen.SessionContentFactsParams{SessionID: sessionID, Digest: digest},
	)
	return row.Marked != 0, row.KnownUrl != 0, err
}

func (r *InstanceRepo) ClearContentMark(ctx context.Context, sessionID string) error {
	if err := r.checkReady(ctx, "clear session content mark"); err != nil {
		return err
	}
	return r.executeWriteQuery(ctx, "clear session content mark", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.ClearSessionContentMark(ctx, sessionID)
	})
}
