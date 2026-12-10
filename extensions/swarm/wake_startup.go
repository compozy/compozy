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
)

const reconcileInterval = 30 * time.Second
const backgroundDebounce = 200 * time.Millisecond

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
		copy := *frame
		w.notices[key][frame.SessionID] = &copy
	}
}

func (p *provider) runReconciliation(ctx context.Context, host *sdk.HostAPI) error {
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()
	queued := time.NewTicker(backgroundDebounce)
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
		p.checkWorkspace(ctx, workspace, host)
		p.queuePanelRefresh(workspace)
	}
}

func (p *provider) checkWorkspace(
	ctx context.Context, workspace string, host sessionHost, frames ...*sdk.SessionChangedNotification,
) {
	check, cancel := context.WithTimeout(ctx, reconcileInterval)
	err := p.reconcileWorkspace(check, workspace, host, time.Now(), frames...)
	cancel()
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "Could not reconcile swarms", "workspace_id", workspace, "error", err)
	}
}

func (p *provider) checkPanels(ctx context.Context, workspace string, host sessionHost) {
	check, cancel := context.WithTimeout(ctx, reconcileInterval)
	defer cancel()
	p.refreshPanels(check, workspace, host)
}
