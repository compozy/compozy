package windowmanager

import (
	"slices"
	"strings"
)

// MigrateSavedAutomationShortcuts combines the bindings of the former Jobs and Triggers commands.
// The caller owns both maps. Only stored settings pass through this translation.
func MigrateSavedAutomationShortcuts(
	local map[string]ShortcutBinding,
	global map[string]string,
) map[string]ShortcutBinding {
	if len(local) == 0 && len(global) == 0 {
		return local
	}
	for _, prefix := range []string{"app.open.", "palette.view."} {
		command := prefix + "automations"
		for _, previous := range []string{prefix + "jobs", prefix + "triggers"} {
			if binding, ok := local[previous]; ok {
				delete(local, previous)
				local[command] = mergeSavedChords(local[command], binding)
			}
			chord, ok := global[previous]
			if !ok {
				continue
			}
			delete(global, previous)
			if _, exists := global[command]; !exists {
				global[command] = chord
				continue
			}
			if global[command] == chord {
				continue
			}
			// Each command has one global slot. Keep any additional chord in the app.
			if local == nil {
				local = make(map[string]ShortcutBinding)
			}
			local[command] = mergeSavedChords(local[command], ShortcutBinding{chord})
		}
	}
	return local
}

func mergeSavedChords(current, incoming ShortcutBinding) ShortcutBinding {
	if len(current) == 0 || (len(current) == 1 && strings.TrimSpace(current[0]) == "") {
		return incoming
	}
	if len(incoming) == 1 && strings.TrimSpace(incoming[0]) == "" {
		return current
	}
	for _, chord := range incoming {
		if !slices.Contains(current, chord) {
			current = append(current, chord)
		}
	}
	return current
}
