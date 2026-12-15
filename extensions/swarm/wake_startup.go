package swarm

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	reconcileInterval     = 30 * time.Second
	quiescentReconcileTTL = 10 * time.Minute
)

type backgroundSwarm struct {
	workspace, swarm string
}

type backgroundWork struct {
	mu      sync.Mutex
	notices map[backgroundSwarm]map[string]*sdk.SessionChangedNotification
	panels  map[string]struct{}
}

func (w *backgroundWork) refresh(workspace string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.panels == nil {
		w.panels = make(map[string]struct{})
	}
	w.panels[workspace] = struct{}{}
}

func (w *backgroundWork) drain() (map[backgroundSwarm]map[string]*sdk.SessionChangedNotification, map[string]struct{}) {
	w.mu.Lock()
	defer w.mu.Unlock()
	notices, panels := w.notices, w.panels
	w.notices, w.panels = nil, nil
	return notices, panels
}

func (p *provider) queueSessionChange(frame *sdk.SessionChangedNotification) {
	if frame.Annotation.Namespace != Name || frame.WorkspaceID == "" || frame.Annotation.Key == "" {
		return
	}
	p.markWorkspaceActive(frame.WorkspaceID)
	w := &p.background
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.notices == nil {
		w.notices = make(map[backgroundSwarm]map[string]*sdk.SessionChangedNotification)
	}
	key := backgroundSwarm{workspace: frame.WorkspaceID, swarm: frame.Annotation.Key}
	if w.notices[key] == nil {
		w.notices[key] = make(map[string]*sdk.SessionChangedNotification)
	}
	last := w.notices[key][frame.SessionID]
	// A later generic catalog event must not erase an explicit stop before it is applied.
	if last == nil || last.StoppedBy != stopActorHuman ||
		frame.StoppedBy == stopActorHuman && frame.StopSeq >= last.StopSeq {
		notice := *frame
		w.notices[key][frame.SessionID] = &notice
	}
}

func (p *provider) runReconciliation(ctx context.Context, host *sdk.HostAPI) error {
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()
	queued := time.NewTicker(p.stores.limits().frameDebounce)
	defer queued.Stop()
	p.reconcileStoredWorkspaces(ctx, host)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			p.reconcileStoredWorkspaces(ctx, host)
		case <-queued.C:
			p.runBackgroundBatch(ctx, host)
		}
	}
}

func (p *provider) runBackgroundBatch(ctx context.Context, host sessionHost) {
	notices, panels := p.background.drain()
	if panels == nil {
		panels = make(map[string]struct{})
	}
	for key, swarm := range notices {
		frames := slices.Collect(maps.Values(swarm))
		p.checkWorkspace(ctx, key.workspace, host, frames...)
		panels[key.workspace] = struct{}{}
	}
	for workspace := range panels {
		p.checkPanels(ctx, workspace, host)
	}
}

func (p *provider) reconcileStoredWorkspaces(ctx context.Context, host sessionHost) {
	root := p.stores.paths.ExtensionDataRoot
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.WarnContext(ctx, "Could not list swarm stores", "error", err)
		}
		return
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		workspace, ok := strings.CutPrefix(entry.Name(), Name+"@ws-")
		if !entry.IsDir() || !ok {
			continue
		}
		workspace, ok = strings.CutSuffix(workspace, "@pf-"+p.stores.profile)
		if !ok || workspace == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, entry.Name(), databaseName)); err != nil {
			continue
		}
		now := p.now()
		if p.shouldSkipQuiescentWorkspace(ctx, workspace, now) {
			continue
		}
		catalog, quiescentCandidate, err := p.checkWorkspaceWithCatalog(ctx, workspace, host, now)
		if err == nil && catalog != nil {
			allBadgesOK := p.checkPanelsWithCatalog(ctx, workspace, host, catalog)
			if quiescentCandidate && allBadgesOK && !p.hasOpenPanelView(workspace) {
				p.markWorkspaceQuiescent(workspace, now)
			}
		} else {
			p.queuePanelRefresh(workspace)
		}
	}
}

func (p *provider) now() time.Time {
	if p.nowFunc != nil {
		return p.nowFunc()
	}
	return time.Now()
}

func (p *provider) markWorkspaceActive(workspace string) {
	p.quiescentMu.Lock()
	delete(p.quiescentWorkspaces, workspace)
	p.quiescentMu.Unlock()
}

func (p *provider) markWorkspaceQuiescent(workspace string, now time.Time) {
	p.quiescentMu.Lock()
	if p.quiescentWorkspaces == nil {
		p.quiescentWorkspaces = make(map[string]time.Time)
	}
	p.quiescentWorkspaces[workspace] = now
	p.quiescentMu.Unlock()
}

func (p *provider) shouldSkipQuiescentWorkspace(ctx context.Context, workspace string, now time.Time) bool {
	p.quiescentMu.Lock()
	quiescentSince, ok := p.quiescentWorkspaces[workspace]
	p.quiescentMu.Unlock()
	if !ok || now.Sub(quiescentSince) >= quiescentReconcileTTL {
		return false
	}
	if p.hasOpenPanelView(workspace) {
		return false
	}
	db, err := p.stores.open(ctx, workspace)
	if err != nil || db.readOnly {
		return false
	}
	active, err := workspaceHasActiveWork(ctx, db)
	return err == nil && !active
}

func (p *provider) checkWorkspace(
	ctx context.Context, workspace string, host sessionHost, frames ...*sdk.SessionChangedNotification,
) {
	// checkWorkspaceWithCatalog logs reconciliation errors directly.
	if _, _, err := p.checkWorkspaceWithCatalog(ctx, workspace, host, p.now(), frames...); err != nil {
		return
	}
}

func (p *provider) checkWorkspaceWithCatalog(
	ctx context.Context, workspace string, host sessionHost, now time.Time, frames ...*sdk.SessionChangedNotification,
) (map[string]contracts.AnnotatedSessionSummary, bool, error) {
	check, cancel := context.WithTimeout(ctx, reconcileInterval)
	catalog, quiescent, err := p.reconcileWorkspaceWithCatalog(check, workspace, host, now, frames...)
	cancel()
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "Could not reconcile swarms", "workspace_id", workspace, "error", err)
	}
	return catalog, quiescent, err
}

func (p *provider) checkPanels(ctx context.Context, workspace string, host sessionHost) {
	p.checkPanelsWithCatalog(ctx, workspace, host, nil)
}

func (p *provider) checkPanelsWithCatalog(
	ctx context.Context, workspace string, host sessionHost, catalog map[string]contracts.AnnotatedSessionSummary,
) bool {
	check, cancel := context.WithTimeout(ctx, reconcileInterval)
	defer cancel()
	return p.refreshPanelsWithCatalog(check, workspace, host, catalog)
}
