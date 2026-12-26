package windowmanager

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// ShortcutBinding is one action's ordered shortcut list. An empty binding disables the action.
type ShortcutBinding []string

// A copied default follows the printed character. Existing overrides retain their physical key.
const layoutShortcutPrefix = "layout:"

// ShortcutCode removes storage metadata for keymap comparison and legacy clients.
func ShortcutCode(raw string) string {
	return strings.TrimPrefix(raw, layoutShortcutPrefix)
}

// Codes returns the plain chords used by the command catalog and conflict resolver.
func (b ShortcutBinding) Codes() ShortcutBinding {
	codes := slices.Clone(b)
	for i, chord := range codes {
		codes[i] = ShortcutCode(chord)
	}
	return codes
}

// PreserveLayout restores metadata when a physical-only client echoes the binding or adds
// an alternate. A replacement, including a CLI bind to a single key, is explicitly physical.
func (b ShortcutBinding) PreserveLayout(previous ShortcutBinding) {
	if len(b) < len(previous) {
		return
	}
	prefix := b[:len(previous)]
	if slices.Equal(prefix, previous.Codes()) {
		copy(prefix, previous)
		return
	}
	if len(b) == len(previous) {
		return
	}
	// The v0.8.19 editor appends to the sorted command catalog, even when the
	// stored list has a different order. Keep each marker on its original key.
	ordered := slices.Clone(previous)
	slices.SortFunc(ordered, func(a, b string) int {
		return strings.Compare(ShortcutCode(a), ShortcutCode(b))
	})
	if slices.Equal(prefix, ordered.Codes()) {
		copy(prefix, ordered)
	}
}

// UnmarshalJSON accepts the public v2 string-or-array shape.
func (b *ShortcutBinding) UnmarshalJSON(data []byte) error {
	if b == nil {
		return fmt.Errorf("shortcut binding target is nil: %w", ErrInvalidCommand)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("shortcut binding JSON is empty: %w", ErrInvalidCommand)
	}
	switch trimmed[0] {
	case '"':
		var chord string
		if err := json.Unmarshal(trimmed, &chord); err != nil {
			return fmt.Errorf("decode shortcut binding string: %w", err)
		}
		*b = ShortcutBinding{chord}
		return nil
	case '[':
		var chords []string
		if err := json.Unmarshal(trimmed, &chords); err != nil {
			return fmt.Errorf("decode shortcut binding array: %w", err)
		}
		*b = ShortcutBinding(chords)
		return nil
	default:
		return fmt.Errorf("shortcut binding JSON must be a string or array of strings: %w", ErrInvalidCommand)
	}
}

// UnmarshalTOML accepts the v2 untagged string-or-array shape.
func (b *ShortcutBinding) UnmarshalTOML(value any) error {
	if b == nil {
		return fmt.Errorf("shortcut binding target is nil: %w", ErrInvalidCommand)
	}
	switch typed := value.(type) {
	case string:
		*b = ShortcutBinding{typed}
		return nil
	case []any:
		result := make(ShortcutBinding, len(typed))
		for index, member := range typed {
			chord, ok := member.(string)
			if !ok {
				return fmt.Errorf(
					"shortcut binding member %d must be a string, got %T: %w",
					index,
					member,
					ErrInvalidCommand,
				)
			}
			result[index] = chord
		}
		*b = result
		return nil
	default:
		return fmt.Errorf(
			"shortcut binding must be a string or array of strings, got %T: %w",
			value,
			ErrInvalidCommand,
		)
	}
}

// CloneShortcutMap returns an ownership-safe copy of a shortcut map and its bindings.
func CloneShortcutMap(source map[string]ShortcutBinding) map[string]ShortcutBinding {
	if source == nil {
		return nil
	}
	cloned := make(map[string]ShortcutBinding, len(source))
	for action, binding := range source {
		cloned[action] = slices.Clone(binding)
	}
	return cloned
}
