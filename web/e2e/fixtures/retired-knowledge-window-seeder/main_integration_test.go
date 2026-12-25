//go:build integration

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/clientstate"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/compozy/compozy/internal/windowmanager/statekeys"
)

func TestRawSnapshotSeeding(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		key   string
		flags []string
	}{
		{name: "default snapshot", key: statekeys.Snapshot("raw-profile")},
		{name: "explicit snapshot", key: statekeys.Snapshot("raw-profile"), flags: []string{"--raw-key", "snapshot"}},
		{name: "legacy", key: statekeys.Legacy("raw-profile"), flags: []string{"--raw-key", "legacy"}},
	} {
		t.Run("Should persist unchanged bytes under the "+test.name+" key", func(t *testing.T) {
			t.Parallel()
			homeDir := t.TempDir()
			rawFile := filepath.Join(t.TempDir(), "broken-v5.json")
			args := []string{
				"--home", homeDir,
				"--workspace", string(windowmanager.GlobalDesktopWorkspaceID),
				"--profile", "raw-profile",
				"--raw-snapshot", rawFile,
			}
			args = append(args, test.flags...)
			for index, raw := range [][]byte{
				[]byte(" \n{\"version\":5,\"windows\":{\"broken\":{}}}\n"),
				[]byte("{ \"windows\": {\"broken\": {}}, \"version\": 5 }\n\n"),
			} {
				if err := os.WriteFile(rawFile, raw, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := run(t.Context(), args); err != nil {
					t.Fatalf("run raw seeder: %v", err)
				}
				entries := readSeededEntries(t, homeDir)
				if len(entries) != 1 {
					t.Fatalf("stored entries = %+v, want only %q", entries, test.key)
				}
				entry := entries[0]
				if entry.Key != test.key || !bytes.Equal(entry.Value, raw) || entry.Rev != uint64(index+1) {
					t.Fatalf("stored key=%q value=%q rev=%d, want key=%q value=%q rev=%d",
						entry.Key, entry.Value, entry.Rev, test.key, raw, index+1)
				}
			}
		})
	}
}

func readSeededEntries(t *testing.T, homeDir string) []clientstate.Entry {
	t.Helper()
	engine, err := clientstate.Open(
		t.Context(), clientstate.DatabasePath(homeDir), &workspaceResolver{}, clientstate.DefaultLimits(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := engine.Close(); err != nil {
			t.Error(err)
		}
	}()
	entries, err := engine.List(
		t.Context(),
		clientstate.WorkspaceID(windowmanager.GlobalDesktopWorkspaceID),
		"window_manager",
	)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}
