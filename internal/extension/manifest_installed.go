package extensionpkg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

func loadInstalledManifestAtPath(path, name string) (*Manifest, error) {
	path = strings.TrimSpace(path)
	if filepath.Base(path) == agentPluginManifestFileName {
		return loadManifestAtPath(path, name)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("extension: read manifest %q: %w", path, err)
	}
	return loadInstalledManifestContent(path, content)
}

// Only installed packages can have saved string paths. Preserve their bytes and
// checksum, and pass the converted declarations through the normal validators.
func loadInstalledManifestContent(path string, content []byte) (*Manifest, error) {
	manifest, err := loadManifestContentAtPath(path, content)
	if err == nil {
		return manifest, nil
	}
	var root map[string]any
	format := strings.ToLower(filepath.Ext(path))
	switch format {
	case manifestFileExtJSON:
		decoder := json.NewDecoder(bytes.NewReader(content))
		decoder.UseNumber()
		if !json.Valid(content) || decoder.Decode(&root) != nil {
			return nil, err
		}
	case manifestFileExtTOML:
		if toml.Unmarshal(content, &root) != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	if !migrateInstalledResourcePaths(root) {
		return nil, err
	}

	var converted bytes.Buffer
	if format == manifestFileExtJSON {
		err = json.NewEncoder(&converted).Encode(root)
	} else {
		err = toml.NewEncoder(&converted).Encode(root)
	}
	if err != nil {
		return nil, fmt.Errorf("extension: migrate resource paths in %q: %w", path, err)
	}
	return loadManifestContentAtPath(path, converted.Bytes())
}

func migrateInstalledResourcePaths(root map[string]any) bool {
	resources, ok := root[manifestResourcesKey].(map[string]any)
	if !ok {
		return false
	}
	changed := false
	for _, family := range []string{manifestSkillsKey, "loops", "agents", "automation", "layouts"} {
		entries, found := resources[family].([]any)
		if !found {
			continue
		}
		for index, entry := range entries {
			if path, ok := entry.(string); ok {
				entries[index] = map[string]any{"path": path}
				changed = true
			}
		}
	}
	return changed
}
