package marketplace

import (
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/marketplace/pluginsource"
)

// Preset is one ordered built-in plugin marketplace registration.
type Preset struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
	Default     string `json:"default"`
}

// PresetDocument is the v3 source catalog, separate from extension entries.
type PresetDocument struct {
	ManifestVersion int      `json:"manifest_version"`
	GeneratedAt     string   `json:"generated_at"`
	Entries         []Preset `json:"entries"`
	// Diagnostics names each preset that a runtime read left out. It is not part of the document.
	Diagnostics []pluginsource.Diagnostic `json:"-"`
}

// DecodePresets validates publication metadata while preserving registration order.
func DecodePresets(raw []byte) (*PresetDocument, error) {
	var document PresetDocument
	if err := decodeStrict(raw, &document); err != nil {
		return nil, err
	}
	if document.ManifestVersion != ManifestVersion {
		return nil, fmt.Errorf("marketplace presets require manifest_version 3")
	}
	if _, err := time.Parse(time.RFC3339, document.GeneratedAt); err != nil {
		return nil, fmt.Errorf("marketplace presets generated_at: %w", err)
	}
	if document.Entries == nil {
		return nil, fmt.Errorf("marketplace presets entries is required")
	}
	registrations := newPresetRegistrations(len(document.Entries))
	for index := range document.Entries {
		if err := registrations.add(&document.Entries[index]); err != nil {
			return nil, fmt.Errorf("marketplace presets entries[%d]: %w", index, err)
		}
	}
	return &document, nil
}

// presetRegistrations accepts each preset name and each repository one time.
type presetRegistrations struct {
	names map[string]bool
	refs  map[string]bool
}

func newPresetRegistrations(size int) *presetRegistrations {
	return &presetRegistrations{names: make(map[string]bool, size), refs: make(map[string]bool, size)}
}

// add validates one preset and normalizes its source. It records nothing for a preset that it refuses.
func (r *presetRegistrations) add(entry *Preset) error {
	if err := pluginsource.ValidateName(entry.Name); err != nil {
		return fmt.Errorf("marketplace preset name: %w", err)
	}
	if r.names[entry.Name] {
		return fmt.Errorf("marketplace preset %q is duplicated", entry.Name)
	}
	if strings.TrimSpace(entry.Source) == "" || strings.TrimSpace(entry.Description) == "" {
		return fmt.Errorf("marketplace preset %q source and description are required", entry.Name)
	}
	if entry.Default != "on" && entry.Default != "off" {
		return fmt.Errorf("marketplace preset %q default must be on or off", entry.Name)
	}
	ref, err := pluginsource.NormalizeRef(entry.Source)
	if err != nil {
		return fmt.Errorf("marketplace preset %q source: %w", entry.Name, err)
	}
	if r.refs[ref] {
		return fmt.Errorf("marketplace preset source %q is duplicated", ref)
	}
	r.names[entry.Name], r.refs[ref] = true, true
	entry.Source = ref
	return nil
}
