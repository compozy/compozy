package subprocess

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveExecutablePermissionDistinction(t *testing.T) {
	t.Parallel()

	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not enforced on Windows")
	}

	t.Run("Should retain permission when only non-executable candidates exist", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, "blocked")
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		_, err := ResolveExecutable("blocked", []string{"PATH=" + dir}, dir)
		if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("error = %v, want os.ErrPermission", err)
		}
		if errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("error = %v, must not collapse into not-found", err)
		}
	})

	t.Run("Should prefer later executable PATH candidate", func(t *testing.T) {
		t.Parallel()
		first := t.TempDir()
		second := t.TempDir()
		if err := os.WriteFile(filepath.Join(first, "tool"), []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile(first) error = %v", err)
		}
		want := filepath.Join(second, "tool")
		if err := os.WriteFile(want, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("WriteFile(second) error = %v", err)
		}
		got, err := ResolveExecutable("tool", []string{"PATH=" + first + string(os.PathListSeparator) + second}, second)
		if err != nil {
			t.Fatalf("ResolveExecutable() error = %v", err)
		}
		if got != filepath.Clean(want) {
			t.Fatalf("executable = %q, want %q", got, want)
		}
	})

	t.Run("Should continue after a PATH entry that is a regular file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		entry := filepath.Join(dir, "entry")
		if err := os.WriteFile(entry, []byte("x"), 0o755); err != nil {
			t.Fatalf("WriteFile(entry) error = %v", err)
		}
		want := filepath.Join(dir, "tool")
		if err := os.WriteFile(want, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("WriteFile(tool) error = %v", err)
		}
		got, err := ResolveExecutable("tool", []string{"PATH=" + entry + string(os.PathListSeparator) + dir}, dir)
		if err != nil {
			t.Fatalf("ResolveExecutable() error = %v", err)
		}
		if got != filepath.Clean(want) {
			t.Fatalf("executable = %q, want %q", got, want)
		}
		if _, err := ResolveExecutable(filepath.Join(entry, "tool"), nil, dir); err == nil ||
			errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("explicit path error = %v, want the inspection cause", err)
		}
	})

	t.Run("Should report not found when the only PATH entry is unsearchable", func(t *testing.T) {
		t.Parallel()
		if os.Geteuid() == 0 {
			t.Skip("root can search each folder")
		}
		dir := t.TempDir()
		closed := filepath.Join(dir, "closed")
		if err := os.Mkdir(closed, 0o000); err != nil {
			t.Fatalf("Mkdir(closed) error = %v", err)
		}
		_, err := ResolveExecutable("tool", []string{"PATH=" + closed}, dir)
		if !errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("error = %v, want exec.ErrNotFound", err)
		}
	})
}
