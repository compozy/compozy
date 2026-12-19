package panel

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"strings"
)

// Messages stores the localized labels for one extension. Views can share it.
type Messages struct {
	catalogs map[string]map[string]string
}

// LoadMessages reads messages/<domain>/<locale>.json from an extension. Use English as
// the base and supply the same keys and named inputs in every translation.
func LoadMessages(files fs.FS) (*Messages, error) {
	names, err := fs.Glob(files, "messages/*/*.json")
	if err != nil {
		return nil, fmt.Errorf("list panel catalogs: %w", err)
	}
	m := &Messages{catalogs: make(map[string]map[string]string, len(names))}
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("read panel catalog %s: %w", name, err)
		}
		var catalog map[string]string
		if err = json.Unmarshal(data, &catalog); err != nil {
			return nil, fmt.Errorf("decode panel catalog %s: %w", name, err)
		}
		locale := strings.TrimSuffix(path.Base(name), ".json")
		if m.catalogs[locale] == nil {
			m.catalogs[locale] = catalog
			continue
		}
		for key, value := range catalog {
			if _, exists := m.catalogs[locale][key]; exists {
				return nil, fmt.Errorf("duplicate panel key %s in %s", key, name)
			}
			m.catalogs[locale][key] = value
		}
	}
	base := m.catalogs["en"]
	if len(base) == 0 {
		return nil, fmt.Errorf("the English panel catalog is empty or missing")
	}
	for locale, catalog := range m.catalogs {
		if len(catalog) != len(base) {
			return nil, fmt.Errorf("panel catalog %s has a different number of keys", locale)
		}
		for key, label := range base {
			translated := catalog[key]
			if strings.TrimSpace(translated) == "" {
				return nil, fmt.Errorf("panel catalog %s needs a value for %s", locale, key)
			}
			inputs, valid := messageInputs(translated)
			if !valid {
				return nil, fmt.Errorf("panel catalog %s has an invalid input for %s", locale, key)
			}
			source, _ := messageInputs(label)
			if !maps.Equal(source, inputs) {
				return nil, fmt.Errorf("panel catalog %s has different inputs for %s", locale, key)
			}
		}
	}
	return m, nil
}

func messageInputs(label string) (map[string]bool, bool) {
	var names map[string]bool
	for {
		before, tail, found := strings.Cut(label, "{")
		if strings.Contains(before, "}") {
			return nil, false
		}
		if !found {
			return names, true
		}
		key, rest, ok := strings.Cut(tail, "}")
		if !ok || key == "" || strings.ContainsAny(key, "{ \t\n") {
			return nil, false
		}
		if names == nil {
			names = make(map[string]bool)
		}
		names[key] = true
		label = rest
	}
}

// MustLoadMessages panics on a malformed catalog. Use it only for embedded extension assets.
func MustLoadMessages(files fs.FS) *Messages {
	messages, err := LoadMessages(files)
	if err != nil {
		panic(err)
	}
	return messages
}

// Text selects the requested locale, then English. An unknown key stays visible.
func (m *Messages) Text(locale, key string) string {
	if label, ok := m.catalogs[locale][key]; ok {
		return label
	}
	if label, ok := m.catalogs["en"][key]; ok {
		return label
	}
	return key
}

// Format replaces named inputs once. Pass identifiers as strings to preserve their spelling.
func (m *Messages) Format(locale, key string, values map[string]any) string {
	text := m.Text(locale, key)
	var result strings.Builder
	for {
		before, tail, found := strings.Cut(text, "{")
		if !found {
			result.WriteString(text)
			return result.String()
		}
		name, rest, ok := strings.Cut(tail, "}")
		if !ok {
			result.WriteString(text)
			return result.String()
		}
		result.WriteString(before)
		switch value := values[name].(type) {
		case int:
			result.WriteString(FormatCount(locale, int64(value)))
		case int64:
			result.WriteString(FormatCount(locale, value))
		case string:
			result.WriteString(value)
		case nil:
			result.WriteString("{" + name + "}")
		default:
			result.WriteString(fmt.Sprint(value))
		}
		text = rest
	}
}
