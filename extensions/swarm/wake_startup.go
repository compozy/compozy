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

func (p *provider) startBackgroundChecks(ctx context.Context, host *sdk.HostAPI, _ sdk.ExtensionSession) error {
	if err := p.visitSwarmWorkspaces(ctx, func(workspace string) {
		p.checkSpendAndLog(ctx, workspace, host)
		if err := p.recoverWorkspaceWakes(ctx, workspace, host); err != nil {
			slog.WarnContext(ctx, "Could not recover swarm wakes", "workspace_id", workspace, "error", err)
		}
	}); err != nil {
		return err
	}
	ticker := time.NewTicker(spendCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			err := p.visitSwarmWorkspaces(ctx, func(workspace string) {
				p.checkSpendAndLog(ctx, workspace, host)
			})
			if err != nil {
				slog.WarnContext(ctx, "Could not list workspaces for swarm spend checks", "error", err)
			}
		}
	}
}

func (p *provider) checkSpendAndLog(ctx context.Context, workspace string, host sessionHost) {
	if err := p.checkWorkspaceSpend(ctx, workspace, host); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "Could not check swarm spend", "workspace_id", workspace, "error", err)
	}
}

func (p *provider) visitSwarmWorkspaces(ctx context.Context, visit func(string)) error {
	root := p.stores.paths.ExtensionDataRoot
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil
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
		visit(workspace)
	}
	return nil
}

func (p *provider) recoverWorkspaceWakes(ctx context.Context, workspace string, host sessionHost) error {
	db, err := p.stores.open(ctx, workspace)
	if err != nil || db.readOnly {
		return err
	}
	ids, err := swarmIDsWithWakeNotices(ctx, db)
	if err != nil {
		return err
	}
	c := call{db: db, host: host, workspace: workspace}
	var result error
	for _, id := range ids {
		result = errors.Join(result, sendWakeNotice(ctx, c, id, time.Now()))
	}
	return result
}

func swarmIDsWithWakeNotices(ctx context.Context, db *swarmStore) (ids []string, err error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT o.swarm_id FROM outbox o JOIN swarms s ON s.id = o.swarm_id
		WHERE s.state = 'open' AND o.reason IN ('mention','report')
			AND o.state IN ('lost','refused') AND o.notice_batched = 0
		UNION SELECT n.swarm_id FROM wake_notices n JOIN swarms s ON s.id = n.swarm_id
		WHERE n.sent = 0 AND s.state = 'open'`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
