package settings

import (
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/windowmanager"
)

func hasWindowManagerMutation(req SectionUpdateRequest) bool {
	return req.WindowManager != nil ||
		req.WindowManagerShortcuts != nil ||
		req.WindowManagerGlobalShortcuts != nil ||
		req.WindowManagerAliases != nil
}

// mergeWindowManagerRequest merges behavior with current shortcut maps when preservation is requested.
func mergeWindowManagerRequest(
	current compozyconfig.WindowManagerConfig,
	aliases map[string]string,
	req SectionUpdateRequest,
) (compozyconfig.WindowManagerConfig, map[string]string) {
	desired := cloneWindowManagerConfig(current)
	if req.WindowManager != nil {
		desired = cloneWindowManagerConfig(*req.WindowManager)
		if req.WindowManagerPreserveShortcuts {
			desired.Shortcuts = windowmanager.CloneShortcutMap(current.Shortcuts)
			desired.GlobalShortcuts = windowmanager.CloneGlobalShortcutMap(current.GlobalShortcuts)
		}
	}
	if req.WindowManagerShortcuts != nil {
		desired.Shortcuts = windowmanager.CloneShortcutMap(*req.WindowManagerShortcuts)
	}
	if req.WindowManagerPlainShortcuts {
		for command, binding := range desired.Shortcuts {
			binding.PreserveLayout(current.Shortcuts[command])
		}
	}
	if req.WindowManagerGlobalShortcuts != nil {
		desired.GlobalShortcuts = windowmanager.CloneGlobalShortcutMap(
			*req.WindowManagerGlobalShortcuts,
		)
	}
	if desired.NewWindowPolicy == compozyconfig.WindowNewPolicyFloating {
		windowmanager.WarnRetiredConfigKey("new_window_policy", true)
		desired.NewWindowPolicy = compozyconfig.WindowNewPolicyTab
	}
	desiredAliases := cloneAliases(aliases)
	if req.WindowManagerAliases != nil {
		desiredAliases = cloneAliases(*req.WindowManagerAliases)
	}
	return desired, desiredAliases
}
