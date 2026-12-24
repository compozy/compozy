package swarm

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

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
	history    map[panelHistoryPage][]contracts.PanelFilter
	catalogs   swarmCatalogs
	background bool
}

type panelHistoryPage struct {
	locale  panelLanguage
	session string
	offset  int
}

func newPanelRefresh() *panelRefresh {
	return &panelRefresh{
		selections: make(map[panelSwarmSelection]string),
		sources:    make(map[string]panelRefreshSource),
		history:    make(map[panelHistoryPage][]contracts.PanelFilter),
	}
}

func (r *panelRefresh) base(
	ctx context.Context, c call, sessionID, requestedSwarm string, historyOffset int, locale panelLanguage,
) (panelRefreshSource, []contracts.PanelFilter, error) {
	key := panelSwarmSelection{session: sessionID, swarm: requestedSwarm}
	id, ok := r.selections[key]
	if !ok {
		resolved, err := selectPanelSwarm(ctx, c.db, sessionID, requestedSwarm)
		if err != nil {
			return panelRefreshSource{}, nil, fmt.Errorf("select Swarm panel history: %w", err)
		}
		id = resolved
		r.selections[key] = id
	}
	source, ok := r.sources[id]
	if !ok {
		loaded, err := r.loadSource(ctx, c, id)
		if err != nil {
			return panelRefreshSource{}, nil, fmt.Errorf("read Swarm panel source: %w", err)
		}
		source = loaded
		r.sources[id] = source
	}
	page := panelHistoryPage{session: sessionID, offset: historyOffset, locale: locale}
	history, ok := r.history[page]
	if !ok {
		loaded, err := panelHistory(ctx, c.db, sessionID, historyOffset, locale)
		if err != nil {
			return panelRefreshSource{}, nil, fmt.Errorf("page recent swarms: %w", err)
		}
		history = loaded
		r.history[page] = history
	}
	return source, history, nil
}

func (r *panelRefresh) loadSource(ctx context.Context, c call, id string) (panelRefreshSource, error) {
	status, err := readStatus(ctx, c.db, id)
	if err != nil {
		return panelRefreshSource{}, err
	}
	if status.run, err = loadRunFacts(ctx, c.db, &status, time.Now()); err != nil {
		return panelRefreshSource{}, err
	}
	if status.State == stateFinished {
		if status.memberUsage == nil && !status.ReadOnly {
			// Older snapshots can have a frozen total without a member breakdown.
			historical, err := readFinishedUsage(ctx, c, id)
			if err == nil {
				status.memberUsage = historical.reported
			} else {
				slog.WarnContext(ctx, "Could not recover finished Swarm member usage", "swarm_id", id, "error", err)
			}
		}
		return panelRefreshSource{status: status, usage: status.memberUsage}, nil
	}
	catalog := r.catalogs.find(id)
	if catalog == nil {
		catalog, err = annotatedSessions(ctx, c, id)
		if err != nil {
			return panelRefreshSource{}, err
		}
	}
	status.applySessionActivity(catalog)
	var usage usageCheck
	if r.background {
		usage, err = c.db.panelUsage.read(ctx, c, id, catalog)
	} else {
		usage, err = readSwarmUsage(ctx, c, id)
	}
	if err != nil && ctx.Err() != nil {
		return panelRefreshSource{}, ctx.Err()
	}
	if err != nil {
		// The last stored usage stays on the panel. It is a minimum, because the use does not decrease.
		slog.WarnContext(ctx, "Could not read Swarm usage for the panel", "swarm_id", id, "error", err)
		status.Usage.Complete, status.usageUnknown = false, true
		return panelRefreshSource{status: status, catalog: catalog, usage: status.memberUsage}, nil
	}
	status.Usage = usageForStatus(usage, status.Members)
	return panelRefreshSource{status: status, catalog: catalog, usage: usage.reported}, nil
}

type panelUsageSample struct {
	turns   string
	checked time.Time
	usage   usageCheck
}

type panelUsageCache struct {
	mu      sync.Mutex
	bySwarm map[string]panelUsageSample
}

func (cache *panelUsageCache) read(
	ctx context.Context, c call, id string, catalog map[string]contracts.AnnotatedSessionSummary,
) (usageCheck, error) {
	var ended []string
	for _, session := range catalog {
		if session.Annotation.Key == id && session.Turn != nil && session.Turn.State != turnStateRunning {
			ended = append(ended, session.ID+"\x00"+session.Turn.ID+"\x00"+session.Turn.State)
		}
	}
	slices.Sort(ended)
	turns := strings.Join(ended, "\n")
	now := time.Now()
	cache.mu.Lock()
	last, found := cache.bySwarm[id]
	cache.mu.Unlock()
	if found && last.turns == turns && now.Sub(last.checked) < reconcileInterval {
		return last.usage, nil
	}
	usage, err := readSwarmUsage(ctx, c, id)
	if err == nil {
		cache.mu.Lock()
		if cache.bySwarm == nil {
			cache.bySwarm = make(map[string]panelUsageSample)
		}
		cache.bySwarm[id] = panelUsageSample{turns: turns, checked: now, usage: usage}
		cache.mu.Unlock()
	}
	return usage, err
}
