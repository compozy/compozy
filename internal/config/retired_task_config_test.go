package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	burnttoml "github.com/BurntSushi/toml"
)

func TestRetiredTaskConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should filter retired undecoded keys and report leaf keys without rewriting", func(t *testing.T) {
		t.Parallel()

		keys := []burnttoml.Key{
			{"task"},
			{"task", "orchestration"},
			{"task", "orchestration", "summary_max_bytes"},
			{"task", "orchestration", "max_active_runs_per_workspace"},
			{"autonomy"},
			{"autonomy", "scheduler", "min_queued_age"},
			{"roles", "coordinator"},
			{"roles", "coordinator", "model"},
			{"unknown", "key"},
		}
		remaining, sawLegacyCap := withoutRetiredTaskConfigKeys(keys, "test.toml")
		if !sawLegacyCap {
			t.Fatal("sawLegacyCap = false, want true")
		}
		if len(remaining) != 1 || remaining[0].String() != "unknown.key" {
			t.Fatalf("remaining = %v, want [unknown.key]", remaining)
		}
		leaves := leafRetiredConfigKeys([]string{
			"task",
			"task.orchestration",
			"task.orchestration.summary_max_bytes",
			"task.orchestration.max_active_runs_per_workspace",
			"autonomy",
			"autonomy.scheduler.min_queued_age",
			"roles.coordinator",
			"roles.coordinator.model",
		})
		want := []string{
			"autonomy.scheduler.min_queued_age",
			"roles.coordinator.model",
			"task.orchestration.summary_max_bytes",
		}
		if !slices.Equal(leaves, want) {
			t.Fatalf("leafRetiredConfigKeys() = %v, want %v", leaves, want)
		}
	})

	t.Run("Should allow unsetting retired config catalog paths", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{
			"task.orchestration.summary_max_bytes",
			"task.orchestration.max_active_runs_per_workspace",
			"autonomy.scheduler.min_queued_age",
			"roles.coordinator.model",
			"roles.coordinator",
		} {
			path, err := ParseDottedConfigPath(raw)
			if err != nil {
				t.Fatalf("ParseDottedConfigPath(%q) error = %v", raw, err)
			}
			policy, err := ClassifyToolConfigUnsetPath(path)
			if err != nil {
				t.Fatalf("ClassifyToolConfigUnsetPath(%q) error = %v", raw, err)
			}
			if policy.Denial != ConfigPathAllowed {
				t.Fatalf("ClassifyToolConfigUnsetPath(%q).Denial = %q, want allowed", raw, policy.Denial)
			}
		}

		// Verify OverlayEditor.Delete removes retired keys while preserving other keys.
		dir := t.TempDir()
		path := filepath.Join(dir, "config.toml")
		raw := "[task.orchestration]\nsummary_max_bytes = 256\n[loops]\nmax_active_executions_per_workspace = 8\n"
		writeFile(t, path, raw)
		editor, err := newOverlayEditor(path, []byte(raw))
		if err != nil {
			t.Fatalf("newOverlayEditor() error = %v", err)
		}
		if err := editor.Delete([]string{"task", "orchestration", "summary_max_bytes"}); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		rendered, err := editor.Bytes()
		if err != nil {
			t.Fatalf("Bytes() error = %v", err)
		}
		if _, err := loadConfigOverlayBytes(rendered, path); err != nil {
			t.Fatalf("loadConfigOverlayBytes(after unset) error = %v", err)
		}
		// Original file stays untouched until explicit persistence.
		onDisk, err := os.ReadFile(path)
		if err != nil || string(onDisk) != raw {
			t.Fatalf("original file changed: %q, %v", onDisk, err)
		}
	})

	t.Run("Should extract legacy cap directly from raw TOML", func(t *testing.T) {
		t.Parallel()

		val, err := extractLegacyMaxActiveRunsFromTOML(
			[]byte("[task.orchestration]\nmax_active_runs_per_workspace = 0\n"),
		)
		if err != nil {
			t.Fatalf("extractLegacyMaxActiveRunsFromTOML() error = %v", err)
		}
		if val == nil || *val != 0 {
			t.Fatalf("extractLegacyMaxActiveRunsFromTOML() = %v, want 0", val)
		}
		absent, err := extractLegacyMaxActiveRunsFromTOML(
			[]byte("[loops]\nmax_active_executions_per_workspace = 4\n"),
		)
		if err != nil {
			t.Fatalf("extractLegacyMaxActiveRunsFromTOML(absent) error = %v", err)
		}
		if absent != nil {
			t.Fatalf("extractLegacyMaxActiveRunsFromTOML(absent) = %d, want nil", *absent)
		}
	})
}
