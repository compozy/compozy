package globaldb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

var _ store.SessionCatalogAncestorReader = (*SessionRepo)(nil)

// SessionCatalogAncestors reads exact parent IDs within the supplied catalog scope and filters.
func (g *SessionRepo) SessionCatalogAncestors(
	ctx context.Context,
	query store.SessionCatalogPageQuery,
	ids []string,
) ([]store.SessionInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := g.checkReady(ctx, "read session catalog ancestors"); err != nil {
		return nil, err
	}
	query.After, query.Limit = nil, len(ids)
	if err := query.Validate(); err != nil {
		return nil, err
	}
	now := g.now()
	where, args, err := sessionCatalogPageFilters(query, store.FormatTimestamp(now))
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("store: encode session catalog ancestor IDs: %w", err)
	}
	where = append(where, "id IN (SELECT CAST(value AS TEXT) FROM json_each(?))")
	rows, err := querySessionCatalogRows(ctx, g.readDB, query, where, append(args, string(encoded)))
	if err != nil {
		return nil, err
	}
	clearExpiredSessionAttaches(rows, now)
	return rows, nil
}
