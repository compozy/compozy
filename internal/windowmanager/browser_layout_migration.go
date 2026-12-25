package windowmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

var ErrBrowserLayoutDeferred = errors.New("browser layout migration requires all workspace and tab homes")

const browserLayoutDomain = "window_manager"

// MigrateBrowserLayout runs in the second boot pass under the repository partition lock.
func MigrateBrowserLayout(
	ctx context.Context,
	store clientstate.Service,
	profileID string,
	workspaceID WorkspaceID,
	lookup BrowserHomeLookup,
) (int, error) {
	ws := clientstate.WorkspaceID(workspaceID)
	marker := statekeys.BrowserLayout(profileID)
	if _, err := store.Get(ctx, ws, browserLayoutDomain, marker); err == nil {
		return 0, nil
	} else if !errors.Is(err, clientstate.ErrNotFound) {
		return 0, fmt.Errorf("read Browser layout marker: %w", err)
	}

	entry, err := store.Get(ctx, ws, browserLayoutDomain, statekeys.Snapshot(profileID))
	if err != nil && !errors.Is(err, clientstate.ErrNotFound) {
		return 0, fmt.Errorf("read Browser layout: %w", err)
	}
	var ops []clientstate.Op
	removed := 0
	if err == nil {
		ops, removed, err = browserLayoutOps(entry, profileID, workspaceID, lookup)
		if err != nil {
			return 0, err
		}
	}
	ops = append(ops, clientstate.Op{Kind: clientstate.OpPut, Key: marker, Value: []byte(`{"version":1}`)})
	if _, err := store.Apply(ctx, ws, browserLayoutDomain, ops, clientstate.ApplyOptions{
		Origin: "window-manager.browser.migrate",
	}); err != nil {
		return 0, fmt.Errorf("save Browser layout: %w", err)
	}
	return removed, nil
}

func browserLayoutOps(
	entry clientstate.Entry,
	profileID string,
	workspaceID WorkspaceID,
	lookup BrowserHomeLookup,
) ([]clientstate.Op, int, error) {
	// The repository owns earlier snapshot versions and their separate upgrade notices.
	var snapshot Snapshot
	if err := decodeSnapshotJSON(entry.Value, &snapshot); err != nil {
		return nil, 0, fmt.Errorf("decode Browser layout: %w", err)
	}
	if snapshot.WorkspaceID != workspaceID {
		return nil, 0, fmt.Errorf("saved Browser layout belongs to another workspace: %w", ErrInvalidTopology)
	}
	if err := ValidateSnapshot(snapshot); err != nil {
		return nil, 0, fmt.Errorf("validate saved Browser layout: %w", err)
	}
	removed, changed, err := migrateBrowserWindows(&snapshot, lookup)
	if err != nil {
		return nil, 0, err
	}
	ops := []clientstate.Op{{
		Kind: clientstate.OpCopy, Key: statekeys.BrowserLayoutBackup(profileID),
		SourceKey: entry.Key, SourceRev: entry.Rev,
	}}
	if !changed {
		return ops, 0, nil
	}
	snapshot.Revision, err = NextTopologyRevision(snapshot.Revision)
	if err != nil {
		return nil, 0, fmt.Errorf("advance Browser layout revision: %w", err)
	}
	if err := ValidateSnapshot(snapshot); err != nil {
		return nil, 0, fmt.Errorf("validate migrated Browser layout: %w", err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, 0, fmt.Errorf("encode Browser layout: %w", err)
	}
	ops = append(ops, clientstate.Op{Kind: clientstate.OpPut, Key: entry.Key, Value: encoded, IfRev: entry.Rev})
	return ops, removed, nil
}
