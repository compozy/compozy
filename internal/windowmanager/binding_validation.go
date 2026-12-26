package windowmanager

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (m *Manager) validateCommandBindings(
	ctx context.Context,
	snapshot Snapshot,
	command Command,
	changes ChangeSet,
) error {
	if snapshot.WorkspaceID != GlobalDesktopWorkspaceID {
		return nil
	}
	switch command.(type) {
	case OpenWindowCommand, NavigateWindowCommand, ReopenCommand, ReplaceLayoutCommand:
	default:
		return nil
	}
	routes := []RouteIntent{}
	switch c := command.(type) {
	case OpenWindowCommand:
		routes = append(routes, c.Window.Route)
	case NavigateWindowCommand:
		routes = append(routes, c.Route)
	case ReplaceLayoutCommand:
		for _, window := range snapshot.Windows {
			routes = append(routes, window.Route)
			routes = append(routes, window.NavStack...)
		}
	}
	for _, id := range changes.WindowIDs {
		if window, ok := snapshot.Windows[id]; ok {
			routes = append(routes, window.Route)
			routes = append(routes, window.NavStack...)
		}
	}
	for _, route := range routes {
		if err := m.validateRouteBinding(ctx, route); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) validateRouteBinding(ctx context.Context, route RouteIntent) error {
	var binding string
	if raw, ok := route.Search["workspace"]; ok {
		if err := json.Unmarshal(raw, &binding); err != nil {
			return fmt.Errorf("%w: workspace must be a string", ErrWindowBindingInvalid)
		}
	}
	binding = strings.TrimSpace(binding)
	if binding == "" || binding == workspaceaccess.UserSelector {
		return nil
	}
	if binding == string(GlobalDesktopWorkspaceID) || binding == "user" {
		return fmt.Errorf("%w: %q is not a project binding", ErrWindowBindingInvalid, binding)
	}
	computer, err := remoteRouteComputer(route)
	if err != nil {
		return fmt.Errorf("%w: computer must be a string", ErrWindowBindingInvalid)
	}
	if computer != "" {
		// Remote-computer routes carry the remote host's workspace ID, which is not
		// registered in this controller's local workspace table.
		return nil
	}
	if err := m.workspaces.ResolveWorkspace(ctx, WorkspaceID(binding)); err != nil {
		return fmt.Errorf("%w: workspace %q: %v", ErrWindowBindingInvalid, binding, err)
	}
	return nil
}

// remoteRouteComputer names the remote computer that route shows. It is empty for this computer.
func remoteRouteComputer(route RouteIntent) (string, error) {
	var computer string
	if raw, ok := route.Search["computer"]; ok {
		if err := json.Unmarshal(raw, &computer); err != nil {
			return "", err
		}
	}
	if computer = strings.TrimSpace(computer); computer == "local" {
		return "", nil
	}
	return computer, nil
}

// Remote reports whether another computer owns this route's bindings.
func (route RouteIntent) Remote() bool {
	computer, err := remoteRouteComputer(route)
	return err == nil && computer != ""
}
