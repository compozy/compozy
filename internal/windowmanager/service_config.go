package windowmanager

import (
	"context"
	"fmt"
)

// lifecycleRepairCommand marks the private commands that remove references to deleted entities.
type lifecycleRepairCommand interface {
	Command
	lifecycleRepair()
}

func isLifecycleRepair(command Command) bool {
	_, repair := command.(lifecycleRepairCommand)
	return repair
}

// commandDefaults reads the project configuration only for commands that lay out windows. A repair
// must also finish when the project folder is gone or its configuration is not valid.
func (m *Manager) commandDefaults(ctx context.Context, workspaceID WorkspaceID, command Command) (Config, error) {
	if isLifecycleRepair(command) {
		return m.defaultConfig(), nil
	}
	return m.resolveWorkspaceDefaults(ctx, workspaceID)
}

func (m *Manager) resolveWorkspaceDefaults(
	ctx context.Context,
	workspaceID WorkspaceID,
) (Config, error) {
	defaults := m.defaultConfig()
	if m.workspaceConfig == nil {
		return defaults, nil
	}
	resolved, err := m.workspaceConfig.ResolveWindowManagerConfig(ctx, workspaceID, defaults)
	if err != nil {
		return Config{}, fmt.Errorf("resolve workspace window manager config %q: %w", workspaceID, err)
	}
	canonical, err := canonicalConfig(resolved)
	if err != nil {
		return Config{}, fmt.Errorf("validate workspace window manager config %q: %w", workspaceID, err)
	}
	return canonical, nil
}
