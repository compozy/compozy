package config

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	burnttoml "github.com/BurntSushi/toml"
	"github.com/compozy/compozy/internal/retired"
)

var warnedRetiredConfigKeys sync.Map

type retiredTaskCapOverlay struct {
	Task struct {
		Orchestration struct {
			MaxActiveRunsPerWorkspace *int `toml:"max_active_runs_per_workspace"`
		} `toml:"orchestration"`
	} `toml:"task"`
}

// IsRetiredConfigPath reports whether a TOML key path belongs to a permanently retired section.
func IsRetiredConfigPath(path []string) bool {
	_, found := retired.LookupConfigPath(path)
	return found
}

// withoutRetiredTaskConfigKeys filters permanently retired Task/Autonomy/Coordinator keys from
// undecoded TOML keys without rewriting the config file, warning once per process per unseen key.
func withoutRetiredTaskConfigKeys(keys []burnttoml.Key, source string) ([]burnttoml.Key, bool) {
	if len(keys) == 0 {
		return keys, false
	}
	filtered := make([]burnttoml.Key, 0, len(keys))
	var retiredKeys []string
	sawLegacyCap := false
	for _, key := range keys {
		if _, found := retired.LookupConfigPath(key); found {
			name := key.String()
			if name == retired.LegacyMaxActiveRunsConfigPath {
				sawLegacyCap = true
			}
			retiredKeys = append(retiredKeys, name)
			continue
		}
		filtered = append(filtered, key)
	}
	warnRetiredTaskConfigKeys(source, leafRetiredConfigKeys(retiredKeys))
	return filtered, sawLegacyCap
}

// leafRetiredConfigKeys keeps only the deepest retired paths and omits the actively translated
// cap key (and its ancestor tables when no other retired key sits beneath them).
func leafRetiredConfigKeys(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	unique := slices.Clone(keys)
	slices.Sort(unique)
	unique = slices.Compact(unique)
	leaves := make([]string, 0, len(unique))
	for i, key := range unique {
		prefix := key + "."
		hasChild := false
		for j := i + 1; j < len(unique); j++ {
			if strings.HasPrefix(unique[j], prefix) {
				hasChild = true
				break
			}
			if !strings.HasPrefix(unique[j], key) {
				break
			}
		}
		if hasChild || key == retired.LegacyMaxActiveRunsConfigPath {
			continue
		}
		leaves = append(leaves, key)
	}
	return leaves
}

func warnRetiredTaskConfigKeys(source string, names []string) {
	if len(names) == 0 {
		return
	}
	var unseen []string
	for _, name := range names {
		if _, loaded := warnedRetiredConfigKeys.LoadOrStore(name, struct{}{}); !loaded {
			unseen = append(unseen, name)
		}
	}
	if len(unseen) == 0 {
		return
	}
	slog.Warn(
		"retired.reference_ignored",
		"owner", strings.TrimSpace(source),
		"surface", string(retired.ConfigKey),
		"keys", unseen,
		"message", fmt.Sprintf(
			`warning: ignoring retired config keys: %s (remove with "compozy config unset <key>")`,
			strings.Join(unseen, ", "),
		),
	)
}

// extractLegacyMaxActiveRunsFromTOML extracts task.orchestration.max_active_runs_per_workspace
// independently of taskOverlay so per-layer cap translation survives removal of TaskConfig.
func extractLegacyMaxActiveRunsFromTOML(contents []byte) (*int, error) {
	var parsed retiredTaskCapOverlay
	if _, err := burnttoml.Decode(string(contents), &parsed); err != nil {
		return nil, err
	}
	if parsed.Task.Orchestration.MaxActiveRunsPerWorkspace == nil {
		return nil, nil
	}
	return new(*parsed.Task.Orchestration.MaxActiveRunsPerWorkspace), nil
}
