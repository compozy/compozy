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
		command := prefix + automationsApp
		previous := [2]string{prefix + retiredJobsApp, prefix + retiredTriggersApp}
		for _, id := range previous {
			if binding, ok := local[id]; ok {
				delete(local, id)
				local[command] = mergeSavedChords(local[command], binding)
			}
		}
		local = migrateSavedGlobalChords(local, global, command, previous)
	}
	return local
}

func migrateSavedGlobalChords(
	local map[string]ShortcutBinding,
	global map[string]string,
	command string,
	previous [2]string,
) map[string]ShortcutBinding {
	chords := takeSavedGlobalChords(global, previous)
	if len(chords) == 0 {
		return local
	}
	canonical, err := CanonicalStoredShortcutsV2(local)
	if err != nil {
		// The loader reports invalid local settings after applying the overlay.
		return local
	}
	owners := shortcutOwners(canonical)
	if _, exists := global[command]; !exists {
		global[command] = savedGlobalChord(chords, owners, command)
	}
	selected, err := canonicalShortcutChord(global[command])
	if err != nil {
		return local
	}
	for _, chord := range chords {
		if _, occupied := owners[chord]; occupied || chord == selected {
			continue
		}
		if local == nil {
			local = make(map[string]ShortcutBinding)
		}
		local[command] = mergeSavedChords(local[command], ShortcutBinding{chord})
	}
	return local
}

func takeSavedGlobalChords(global map[string]string, previous [2]string) []string {
	var chords []string
	for _, id := range previous {
		raw, exists := global[id]
		if !exists {
			continue
		}
		chord, err := canonicalShortcutChord(raw)
		if err != nil {
			// Leave malformed settings in place for the normal validation error.
			continue
		}
		chords = append(chords, chord)
		delete(global, id)
	}
	return chords
}

// Each command has one global slot. Prefer a chord that another local command already owns.
func savedGlobalChord(chords []string, owners map[string]string, command string) string {
	for _, chord := range chords {
		if owner, occupied := owners[chord]; occupied && owner != command {
			return chord
		}
	}
	return chords[0]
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
