package swarm

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
)

const reconcileInterval = 30 * time.Second

func (p *provider) sessionChanged(
	_ context.Context, _ sdk.ExtensionContext, frame sdk.SessionChangedNotification,
) error {
	if frame.Annotation.Namespace == Name && frame.WorkspaceID != "" {
		select {
		case p.changes <- frame:
		default:
			// The periodic check repairs dropped notifications.
		}
	}
	return nil
}

func (p *provider) runReconciliation(ctx context.Context, host *sdk.HostAPI, _ sdk.ExtensionSession) error {
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()
	requests := time.NewTicker(reconcileRequestInterval)
	defer requests.Stop()
	background := reconcileHost{sessionHost: host, permits: requests.C}
	p.reconcileStoredWorkspaces(ctx, background)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			p.reconcileStoredWorkspaces(ctx, background)
		case frame := <-p.changes:
			p.checkWorkspace(ctx, frame.WorkspaceID, background, &frame)
		case workspace := <-p.panelChanges:
			p.checkPanels(ctx, workspace, background)
		}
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
		p.checkWorkspace(ctx, workspace, host, nil)
	}
}

func (p *provider) checkWorkspace(
	ctx context.Context, workspace string, host sessionHost, frame *sdk.SessionChangedNotification,
) {
	check, cancel := context.WithTimeout(ctx, reconcileInterval)
	err := p.reconcileWorkspace(check, workspace, host, time.Now(), frame)
	cancel()
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "Could not reconcile swarms", "workspace_id", workspace, "error", err)
	}
	p.checkPanels(ctx, workspace, host)
}

func (p *provider) checkPanels(ctx context.Context, workspace string, host sessionHost) {
	check, cancel := context.WithTimeout(ctx, reconcileInterval)
	defer cancel()
	p.refreshPanels(check, workspace, host)
}
