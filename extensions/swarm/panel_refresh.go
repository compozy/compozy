package swarm

import (
	"context"

	"github.com/compozy/compozy/sdk/go/contracts"
)

type panelSwarmSelection struct {
	session string
	swarm   string
}

type panelRefreshSource struct {
	status  statusResult
	catalog map[string]contracts.AnnotatedSessionSummary
	usage   map[string]contracts.SessionUsage
}

// panelRefresh shares read-only source data across the views of one workspace refresh.
// Each view still renders and owns its own tree, filters, pagination, and selected history.
type panelRefresh struct {
	selections map[panelSwarmSelection]string
	sources    map[string]panelRefreshSource
	history    map[string][]contracts.PanelFilter
}

func newPanelRefresh() *panelRefresh {
	return &panelRefresh{
		selections: make(map[panelSwarmSelection]string),
		sources:    make(map[string]panelRefreshSource),
		history:    make(map[string][]contracts.PanelFilter),
	}
}

func (r *panelRefresh) base(
	ctx context.Context, c call, sessionID, requestedSwarm string,
) (panelRefreshSource, []contracts.PanelFilter, error) {
	key := panelSwarmSelection{session: sessionID, swarm: requestedSwarm}
	id, ok := r.selections[key]
	if !ok {
		resolved, err := selectPanelSwarm(ctx, c.db, sessionID, requestedSwarm)
		if err != nil {
			return panelRefreshSource{}, nil, err
		}
		id = resolved
		r.selections[key] = id
	}
	source, ok := r.sources[id]
	if !ok {
		loaded, err := loadPanelRefreshSource(ctx, c, id)
		if err != nil {
			return panelRefreshSource{}, nil, err
		}
		source = loaded
		r.sources[id] = source
	}
	history, ok := r.history[sessionID]
	if !ok {
		loaded, err := panelHistory(ctx, c.db, sessionID)
		if err != nil {
			return panelRefreshSource{}, nil, err
		}
		history = loaded
		r.history[sessionID] = history
	}
	return source, history, nil
}

func loadPanelRefreshSource(ctx context.Context, c call, id string) (panelRefreshSource, error) {
	status, err := readStatus(ctx, c.db, id)
	if err != nil {
		return panelRefreshSource{}, err
	}
	var catalog map[string]contracts.AnnotatedSessionSummary
	if status.State != stateFinished {
		catalog, err = annotatedSessions(ctx, c, id)
		if err != nil {
			return panelRefreshSource{}, err
		}
		status.applySessionActivity(catalog)
	}
	usage, err := readSwarmUsage(ctx, c, id)
	if err != nil && ctx.Err() != nil {
		return panelRefreshSource{}, ctx.Err()
	}
	status.Usage = usageForStatus(usage, status.Members)
	return panelRefreshSource{status: status, catalog: catalog, usage: usage.reported}, nil
}
