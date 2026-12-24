package swarm

import (
	"context"
	"log/slog"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const everySwarm = ""

// swarmCatalogs maps each swarm of one refresh to its session catalog. The everySwarm key
// covers the whole workspace. A nil catalog has not been read yet.
type swarmCatalogs map[string]map[string]contracts.AnnotatedSessionSummary

func (s swarmCatalogs) find(id string) map[string]contracts.AnnotatedSessionSummary {
	if catalog := s[everySwarm]; catalog != nil {
		return catalog
	}
	return s[id]
}

func (p *provider) refreshPanels(ctx context.Context, workspace string, host sessionHost) {
	p.refreshPanelsWithCatalogs(ctx, workspace, host, swarmCatalogs{everySwarm: nil})
}

func (p *provider) refreshPanelsWithCatalogs(
	ctx context.Context, workspace string, host sessionHost, catalogs swarmCatalogs,
) bool {
	db, err := p.stores.open(ctx, workspace)
	if err != nil {
		slog.DebugContext(ctx, "Could not open Swarm panel store", "workspace_id", workspace, "error", err)
		return false
	}
	c := call{
		db:        db,
		host:      pacedHost{sessionHost: host, budget: &db.hostBudget, background: true},
		workspace: workspace,
	}
	if catalog, whole := catalogs[everySwarm]; whole {
		catalogs = swarmCatalogs{everySwarm: catalog}
	}
	allBadgesPublished := true
	for id, catalog := range catalogs {
		if catalog == nil {
			catalog, err = annotatedSessions(ctx, c, id)
			if err != nil {
				allBadgesPublished = false
				continue
			}
			catalogs[id] = catalog
		}
		if !p.refreshPanelBadges(ctx, c, catalog) {
			allBadgesPublished = false
		}
	}
	p.refreshPanelViews(ctx, workspace, catalogs)
	allFactsPublished := true
	for id, catalog := range catalogs {
		if catalog != nil && !p.publishPendingLeadFacts(ctx, c, id, catalog) {
			allFactsPublished = false
		}
	}
	return allBadgesPublished && allFactsPublished
}

func (p *provider) refreshPanelBadges(
	ctx context.Context, c call, catalog map[string]contracts.AnnotatedSessionSummary,
) bool {
	projected := make(map[string]statusResult)
	allPublished := true
	for sessionID, row := range catalog {
		if row.Archived || row.Annotation.Namespace != Name || row.Annotation.Key == "" {
			continue
		}
		r, exists := projected[row.Annotation.Key]
		if !exists {
			var err error
			r, err = readStatus(ctx, c.db, row.Annotation.Key)
			if err != nil {
				allPublished = false
				continue
			}
			r.applySessionActivity(catalog)
			r.Counts.NeedsOperator = operatorAttention(&r).count
			projected[row.Annotation.Key] = r
		}
		params := contracts.PanelsBadgeParams{
			WorkspaceID: c.workspace, SessionID: sessionID, Panel: Name,
			Count: r.Counts.NeedsOperator, Tone: panelToneNeutral,
		}
		if params.Count > 0 {
			params.Tone = panelToneAttention
		}
		if row.Annotation.Kind == roleLead && r.State != stateFinished {
			params.OpenOnce = firstSwarmForLead(ctx, c.db, sessionID)
		}
		if !p.publishPanelBadge(ctx, c, publishedBadge{swarmID: row.Annotation.Key, params: params}) {
			allPublished = false
		}
	}
	return allPublished
}

func firstSwarmForLead(ctx context.Context, db *swarmStore, sessionID string) bool {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM swarms
		WHERE lead_session_id = ? AND state <> 'starting'`, sessionID).Scan(&count)
	return err == nil && count == 1
}

// publishedBadge has the swarm, because the host shows a badge only for the annotation that it was set for.
type publishedBadge struct {
	swarmID string
	params  contracts.PanelsBadgeParams
}

// Reconciliation owns the cache. An unsuccessful publication is retried on the next refresh.
func (p *provider) publishPanelBadge(ctx context.Context, c call, badge publishedBadge) bool {
	params := badge.params
	if p.panelBadges[params.SessionID] == badge {
		return true
	}
	err := c.host.Request(ctx, sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge), params, &contracts.EmptyResult{})
	if err != nil {
		slog.DebugContext(ctx, "Could not publish Swarm badge", "session_id", params.SessionID, "error", err)
		return false
	}
	if p.panelBadges == nil {
		p.panelBadges = make(map[string]publishedBadge)
	}
	p.panelBadges[params.SessionID] = badge
	return true
}
