package core

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (api *AgentInstanceAPI) readCatalog(
	ctx context.Context, ids []string, details bool,
) ([]store.SessionInstanceProjection, error) {
	if api.ReadCatalog != nil {
		return api.ReadCatalog(ctx, ids, details)
	}
	reader, ok := api.Store.(interface {
		InstanceCatalog(context.Context, []string, bool) ([]store.SessionInstanceProjection, error)
	})
	if !ok {
		return nil, errors.New("api: the instance catalog is unavailable")
	}
	return reader.InstanceCatalog(ctx, ids, details)
}

// CatalogPage hydrates the final page and its ancestors in one batch, including multi-row pins.
func (api *AgentInstanceAPI) CatalogPage(
	ctx context.Context, pager SessionPageManager, query *session.ListQuery,
) (session.ListPage, error) {
	page, err := pager.ListPage(ctx, *query)
	if err != nil {
		return page, err
	}
	return api.hydratePage(ctx, query, page)
}

func (api *AgentInstanceAPI) hydratePage(
	ctx context.Context, query *session.ListQuery, page session.ListPage,
) (session.ListPage, error) {
	if len(query.InstanceSignals) == 0 {
		return page, nil
	}
	mains := make(map[string][]*session.Info)
	for _, rows := range [][]*session.Info{page.Sessions, page.Ancestors} {
		for _, row := range rows {
			if row == nil || row.InstanceID == "" ||
				query.InstanceSignals.Match(
					row.ID,
					row.InstanceID,
					row.ProfileID,
					row.WorkspaceID,
					row.AgentName,
				) == nil {
				continue
			}
			mains[row.InstanceID] = append(mains[row.InstanceID], row)
		}
	}
	if len(mains) == 0 {
		return page, nil
	}
	items, err := api.readCatalog(ctx, slices.Collect(maps.Keys(mains)), true)
	if err != nil {
		return session.ListPage{}, err
	}
	for _, item := range items {
		for _, row := range mains[item.Summary.InstanceID] {
			if row.ID == item.MainID && row.ProfileID == item.Signal.ProfileID &&
				row.WorkspaceID == item.Signal.WorkspaceID && row.AgentName == item.Signal.AgentName {
				row.InstanceSummary = &item.Summary
			}
		}
	}
	return page, nil
}
