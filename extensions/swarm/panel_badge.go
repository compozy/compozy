package swarm

import (
	"context"
	"log/slog"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func (p *provider) refreshPanels(ctx context.Context, workspace string, host sessionHost) {
	db, err := p.stores.open(ctx, workspace)
	if err != nil {
		slog.DebugContext(ctx, "Could not open Swarm panel store", "workspace_id", workspace, "error", err)
		return
	}
	c := call{
		db:        db,
		host:      pacedHost{sessionHost: host, budget: &db.hostBudget, background: true},
		workspace: workspace,
	}
	catalog, err := annotatedSessions(ctx, c, "")
	if err == nil {
		p.refreshPanelBadges(ctx, c, catalog)
	}
	p.refreshPanelViews(ctx, workspace, catalog)
}

func (p *provider) refreshPanelBadges(
	ctx context.Context, c call, catalog map[string]contracts.AnnotatedSessionSummary,
) {
	projected := make(map[string]statusResult)
	for sessionID, row := range catalog {
		if row.Archived || row.Annotation.Namespace != Name || row.Annotation.Key == "" {
			continue
		}
		r, exists := projected[row.Annotation.Key]
		if !exists {
			var err error
			r, err = readStatus(ctx, c.db, row.Annotation.Key)
			if err != nil {
				continue
			}
			r.applySessionActivity(catalog)
			r.Counts.NeedsOperator = operatorAttention(r).count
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
		p.publishPanelBadge(ctx, c, params)
	}
}

func firstSwarmForLead(ctx context.Context, db *swarmStore, sessionID string) bool {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM swarms
		WHERE lead_session_id = ? AND state <> 'starting'`, sessionID).Scan(&count)
	return err == nil && count == 1
}

// Reconciliation owns the cache. An unsuccessful publication is retried on the next refresh.
func (p *provider) publishPanelBadge(ctx context.Context, c call, params contracts.PanelsBadgeParams) {
	if p.panelBadges[params.SessionID] == params {
		return
	}
	err := c.host.Request(ctx, sdk.HostAPIMethod(contracts.HostAPIMethodPanelsBadge), params, &contracts.EmptyResult{})
	if err != nil {
		slog.DebugContext(ctx, "Could not publish Swarm badge", "session_id", params.SessionID, "error", err)
		return
	}
	if p.panelBadges == nil {
		p.panelBadges = make(map[string]contracts.PanelsBadgeParams)
	}
	p.panelBadges[params.SessionID] = params
}
