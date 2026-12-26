package windowmanager

import (
	"slices"
	"strings"
)

const (
	openAppShortcutPrefix = "app.open."
	viewShortcutPrefix    = "palette.view."
)

// MigrateSavedAutomationShortcuts combines the bindings of the former Jobs and Triggers commands.
// The caller owns both maps. The second result names global settings that have no free slot.
func MigrateSavedAutomationShortcuts(
	local map[string]ShortcutBinding,
	global map[string]string,
) (map[string]ShortcutBinding, []string) {
	if len(local) == 0 && len(global) == 0 {
		return local, nil
	}
	// Resolve both local commands before a global chord can claim either one's keys.
	prefixes := []string{openAppShortcutPrefix, viewShortcutPrefix}
	previous := func(prefix string) [2]string {
		return [2]string{prefix + retiredJobsApp, prefix + retiredTriggersApp}
	}
	for _, prefix := range prefixes {
		migrateSavedLocalChords(local, prefix+automationsApp, previous(prefix))
	}
	var inactive []string
	for _, prefix := range prefixes {
		var blocked []string
		local, blocked = migrateSavedGlobalChords(local, global, prefix+automationsApp, previous(prefix))
		inactive = append(inactive, blocked...)
	}
	return local, inactive
}

func migrateSavedLocalChords(local map[string]ShortcutBinding, command string, previous [2]string) {
	if _, exists := local[command]; exists {
		// Keep the original keys inactive so a saved layout retains the user's bindings.
		return
	}
	for _, id := range previous {
		if binding, ok := local[id]; ok {
			delete(local, id)
			local[command] = mergeSavedChords(local[command], binding)
		}
	}
}

type savedGlobalShortcut struct {
	id    string
	chord string
}

func migrateSavedGlobalChords(
	local map[string]ShortcutBinding,
	global map[string]string,
	command string,
	previous [2]string,
) (map[string]ShortcutBinding, []string) {
	chords := takeSavedGlobalChords(global, previous)
	if len(chords) == 0 {
		return local, nil
	}
	canonical, err := CanonicalStoredShortcutsV2(local)
	if err != nil {
		// The loader reports invalid local settings after applying the overlay.
		return local, nil
	}
	for id := range canonical {
		if RetiredShortcut(id) {
			delete(canonical, id)
		}
	}
	owners := shortcutOwners(canonical)
	if _, exists := global[command]; !exists {
		global[command] = savedGlobalChord(chords, owners, command)
	}
	selected, err := canonicalShortcutChord(global[command])
	if err != nil {
		return local, nil
	}
	current, exists := canonical[command]
	disabled := exists && len(current) == 0
	var inactive []string
	for _, saved := range chords {
		if saved.chord == selected || owners[saved.chord] == command {
			continue
		}
		if _, occupied := owners[saved.chord]; occupied || disabled {
			inactive = append(inactive, saved.id)
			continue
		}
		if local == nil {
			local = make(map[string]ShortcutBinding)
		}
		local[command] = mergeSavedChords(local[command], ShortcutBinding{saved.chord})
	}
	return local, inactive
}

func takeSavedGlobalChords(global map[string]string, previous [2]string) []savedGlobalShortcut {
	var chords []savedGlobalShortcut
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
		chords = append(chords, savedGlobalShortcut{id: id, chord: chord})
		delete(global, id)
	}
	return chords
}

// Each command has one global slot. Prefer a chord that another local command already owns.
func savedGlobalChord(chords []savedGlobalShortcut, owners map[string]string, command string) string {
	for _, saved := range chords {
		if owner, occupied := owners[saved.chord]; occupied && owner != command {
			return saved.chord
		}
	}
	return chords[0].chord
}

func unboundShortcut(binding ShortcutBinding) bool {
	return len(binding) == 0 || (len(binding) == 1 && strings.TrimSpace(binding[0]) == "")
}

func mergeSavedChords(current, incoming ShortcutBinding) ShortcutBinding {
	if unboundShortcut(current) {
		return incoming
	}
	if unboundShortcut(incoming) {
		return current
	}
	for _, chord := range incoming {
		if !slices.Contains(current, chord) {
			current = append(current, chord)
		}
	}
	return current
}
