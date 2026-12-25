//go:build windows

package fileutil

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicWriteFileWindowsOverwrite(t *testing.T) {
	t.Run("Should replace existing target without missing or partial reads", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "target.txt")
		versions := [][]byte{
			bytes.Repeat([]byte("A"), 1024),
			bytes.Repeat([]byte("B"), 4096),
			bytes.Repeat([]byte("C"), 8192),
		}
		if err := os.WriteFile(path, versions[0], 0o644); err != nil {
			t.Fatalf("WriteFile(seed) error = %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		readErr := make(chan error, 1)
		go func() {
			for {
				select {
				case <-ctx.Done():
					readErr <- nil
					return
				default:
				}

				content, _, err := ReadRegularFile(path)
				if err != nil {
					readErr <- fmt.Errorf("ReadRegularFile(during overwrite): %w", err)
					return
				}
				if !matchesAtomicContent(content, versions) {
					readErr <- fmt.Errorf("ReadRegularFile(during overwrite) returned unexpected content length %d", len(content))
					return
				}
			}
		}()

		last := versions[0]
		for i := 1; i <= 150; i++ {
			last = versions[i%len(versions)]
			if err := AtomicWriteFile(path, last, 0o644); err != nil {
				t.Fatalf("AtomicWriteFile() error = %v", err)
			}
		}

		cancel()
		if err := <-readErr; err != nil {
			t.Fatal(err)
		}

		got, _, err := ReadRegularFile(path)
		if err != nil {
			t.Fatalf("ReadRegularFile(final) error = %v", err)
		}
		if !bytes.Equal(got, last) {
			t.Fatalf("ReadRegularFile(final) = %d bytes, want %d bytes", len(got), len(last))
		}
	})

	t.Run("Should overwrite an open regular file handle sharing delete access", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "restart-op.json")
		initial := []byte(`{"status":"starting"}`)
		updated := []byte(`{"status":"ready"}`)
		if err := AtomicWriteFile(path, initial, 0o600); err != nil {
			t.Fatalf("AtomicWriteFile(initial) error = %v", err)
		}

		held, err := OpenRegularFile(path)
		if err != nil {
			t.Fatalf("OpenRegularFile(initial) error = %v", err)
		}
		defer func() {
			if closeErr := held.Close(); closeErr != nil {
				t.Errorf("held.Close() error = %v", closeErr)
			}
		}()

		if err := AtomicWriteFile(path, updated, 0o600); err != nil {
			t.Fatalf("AtomicWriteFile(while reader open) error = %v", err)
		}

		fromHeld, err := io.ReadAll(held)
		if err != nil {
			t.Fatalf("io.ReadAll(held) error = %v", err)
		}
		if !bytes.Equal(fromHeld, initial) {
			t.Fatalf("held reader saw %q, want %q", fromHeld, initial)
		}

		fresh, _, err := ReadRegularFile(path)
		if err != nil {
			t.Fatalf("ReadRegularFile(updated) error = %v", err)
		}
		if !bytes.Equal(fresh, updated) {
			t.Fatalf("ReadRegularFile(updated) = %q, want %q", fresh, updated)
		}
	})
}

// Invariant: SyncDir acquires the write access required by FlushFileBuffers on
// Windows instead of attempting the flush through a read-only directory handle.
// Owner: fileutil public directory-sync boundary.
// Canonical suite: fileutil Windows atomic filesystem behavior.
func TestSyncDirWindowsUsesMutationCapableHandle(t *testing.T) {
	t.Parallel()

	t.Run("Should flush an existing directory", func(t *testing.T) {
		t.Parallel()

		if err := SyncDir(t.TempDir()); err != nil {
			t.Fatalf("SyncDir() error = %v", err)
		}
	})
}

func matchesAtomicContent(got []byte, versions [][]byte) bool {
	for _, version := range versions {
		if bytes.Equal(got, version) {
			return true
		}
	}
	return false
}
