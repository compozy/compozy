package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/config"
)

func (f moveFixture) newManaged(s *Service) Worktree {
	f.t.Helper()
	f.git(f.target, "remote", "set-url", "origin", "https://example.invalid/project.git")
	item, err := s.Create(f.t.Context(), f.ws.ID, CreateOptions{
		ProfileID: testWorktreeProfileID, Name: "retained", BaseRef: "main",
	})
	if err != nil {
		f.t.Fatalf("unexpected error: %v", err)
	}
	return *item
}

func TestRemoveMoveSnapshot(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		mismatch bool
	}{
		{"Should remove matching dirty bytes and keep the branch ref", false},
		{"Should retain worktree after changes to the captured projection", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			item := f.newManaged(s)
			f.write(item.Path, "a.txt", "captured\n")
			capture := f.capture(s, item.Path)
			if tc.mismatch {
				f.write(item.Path, "a.txt", "later edit\n")
			}
			outcome, err := s.RemoveIfMatchesSnapshot(t.Context(), item, capture.SnapshotExpectation(nil))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, f.git(f.target, "rev-parse", "refs/heads/"+item.Branch), capture.Head)
			if tc.mismatch {
				checkMoveEqual(t, outcome, RemoveOutcome{Retained: true, Reason: "changed_after_move"})
				f.expectFile(item.Path, "a.txt", "later edit\n")
			} else {
				checkMoveEqual(t, outcome, RemoveOutcome{Removed: true})
				if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("expected path to be absent, got %v", err)
				}
			}
		})
	}
}

func TestMoveIgnoredInventory(t *testing.T) {
	t.Parallel()
	t.Run("Should count ignored entries and bytes excluding only regenerable top-level folders", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		item := f.newManaged(s)
		f.write(item.Path, "node_modules/package", "third party")
		f.write(item.Path, ".env", "secret")
		f.write(item.Path, "logs/one", "line")
		regenerable := []string{"node_modules"}
		inventory, err := s.CountMoveIgnored(t.Context(), item, regenerable)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, inventory.Count, 2)
		checkMoveEqual(t, inventory.Bytes, int64(10))
		checkMoveEqual(t, inventory.RegenerablePresent, regenerable)
		f.write(item.Path, "packages/a/node_modules/nested", "nested")
		inventory, err = s.CountMoveIgnored(t.Context(), item, regenerable)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		checkMoveEqual(t, inventory.Count, 3)
		checkMoveEqual(t, inventory.Bytes, int64(16))
		git, err := s.moveGit(item.Path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		partial, _, err := git.ignoredInventory(t.Context(), regenerable, 1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !partial.BytesPartial {
			t.Fatal("expected partial.BytesPartial")
		}
		checkMoveEqual(t, partial.Count, 3)
		root, err := s.CountMoveIgnored(t.Context(), Worktree{Path: f.target}, regenerable)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if root != nil {
			t.Fatalf("expected nil, got %v", root)
		}
		c := f.capture(s, item.Path)
		outcome, err := s.RemoveIfMatchesSnapshot(t.Context(), item, c.SnapshotExpectation(regenerable))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !outcome.Removed {
			t.Fatal("expected outcome.Removed")
		}
		if _, err := os.Stat(filepath.Join(item.Path, "node_modules")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected path to be absent, got %v", err)
		}
	})
	t.Run("Should delete a matching checkout that contains only regenerable ignored files", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		item := f.newManaged(s)
		f.write(item.Path, "node_modules/package", "third party")
		regenerable := []string{"node_modules"}
		inventory, err := s.CountMoveIgnored(t.Context(), item, regenerable)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if inventory.Count != 0 {
			t.Fatalf("unexpected value %v", inventory.Count)
		}
		if inventory.Bytes != 0 {
			t.Fatalf("unexpected value %v", inventory.Bytes)
		}
		c := f.capture(s, item.Path)
		outcome, err := s.RemoveIfMatchesSnapshot(t.Context(), item, c.SnapshotExpectation(regenerable))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !outcome.Removed {
			t.Fatal("expected outcome.Removed")
		}
		if _, err := os.Stat(item.Path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected path to be absent, got %v", err)
		}
	})
}

// Invariant: a move that removes a checkout keeps every ignored file that a setup script cannot make
// again. Owner: the worktree service, which knows the ignored entries of a checkout.
func TestKeptFiles(t *testing.T) {
	t.Parallel()
	regenerable := []string{"node_modules"}
	const key = "wt_target"
	source := func(f moveFixture, s *Service) Worktree {
		f.t.Helper()
		item := f.newManaged(s)
		f.git(item.Path, "config", "user.name", "Move Tests")
		f.git(item.Path, "config", "user.email", "move@example.test")
		f.write(item.Path, "packages/a/index.js", "tracked\n")
		f.git(item.Path, "add", "packages")
		f.git(item.Path, "commit", "-m", "package")
		f.write(item.Path, ".env.local", "from the session")
		f.write(item.Path, "logs/dev/run.sh", "#!/bin/sh\n")
		f.write(item.Path, "packages/a/.env", "nested")
		f.write(item.Path, "node_modules/package", "third party")
		f.write(item.Path, "packages/a/node_modules/nested", "third party")
		return item
	}

	for _, tc := range []struct {
		name  string
		clone fileCloner
	}{
		{name: "Should carry the ignored files to the new checkout", clone: cloneFile},
		{
			name:  "Should copy the bytes on a volume that cannot share blocks",
			clone: func(string, string) error { return errCloneUnsupported },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			settings := config.DefaultWorktreesConfig()
			settings.CopyList = []string{".env.local"}
			s := f.service(f.runner, settings)
			s.cloneFile = tc.clone
			f.write(f.target, ".env.local", "from the project")
			item := source(f, s)
			script := filepath.Join(item.Path, "logs", "dev", "run.sh")
			changedAt := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
			want := []string{".env.local", "logs", "packages/a/.env"}
			if runtime.GOOS != "windows" {
				want = slices.Insert(want, 0, ".env.link")
				if err := errors.Join(
					os.Chmod(script, 0o755), os.Symlink(".env.local", filepath.Join(item.Path, ".env.link")),
				); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chtimes(script, changedAt, changedAt); err != nil {
				t.Fatal(err)
			}

			measured, err := s.MeasureKeptFiles(t.Context(), f.ws.ID, item.ID, regenerable)
			if err != nil || measured.BytesPartial {
				t.Fatalf("MeasureKeptFiles() = %#v, %v", measured, err)
			}
			var paths []string
			for _, entry := range measured.Entries {
				paths = append(paths, entry.Path)
			}
			checkMoveEqual(t, paths, want)
			if err := s.KeepFiles(t.Context(), f.ws.ID, item.ID, key, regenerable); err != nil {
				t.Fatalf("KeepFiles() error = %v", err)
			}
			if err := os.RemoveAll(filepath.Join(item.Path, "logs")); err != nil {
				t.Fatal(err)
			}

			arrived, err := s.Create(t.Context(), f.ws.ID, CreateOptions{
				ProfileID: testWorktreeProfileID, Name: "arrived", BaseRef: item.Branch,
			})
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			f.expectFile(arrived.Path, ".env.local", "from the project")
			f.write(arrived.Path, "logs/setup.log", "made by the setup script")
			if err := s.PlaceKeptFiles(t.Context(), f.ws.ID, arrived.ID, key); err != nil {
				t.Fatalf("PlaceKeptFiles() error = %v", err)
			}
			f.expectFile(arrived.Path, ".env.local", "from the session")
			f.expectFile(arrived.Path, "packages/a/.env", "nested")
			f.expectFile(arrived.Path, "packages/a/index.js", "tracked\n")
			moved, err := os.Stat(filepath.Join(arrived.Path, "logs", "dev", "run.sh"))
			if err != nil || !moved.ModTime().Equal(changedAt) {
				t.Fatalf("moved script = %v, %v; want the time of the source", moved, err)
			}
			if runtime.GOOS != "windows" {
				checkMoveEqual(t, moved.Mode().Perm(), os.FileMode(0o755))
				link, err := os.Readlink(filepath.Join(arrived.Path, ".env.link"))
				if err != nil || link != ".env.local" {
					t.Fatalf("moved link = %q, %v", link, err)
				}
			}
			for _, absent := range []string{"logs/setup.log", "node_modules", "packages/a/node_modules"} {
				if _, err := os.Lstat(filepath.Join(arrived.Path, absent)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("%s after the move: %v, want it absent", absent, err)
				}
			}
			checkMoveEqual(t, f.git(arrived.Path, "status", "--porcelain"), "")

			f.write(arrived.Path, ".env.local", "edited later")
			if err := s.PlaceKeptFiles(t.Context(), f.ws.ID, arrived.ID, key); err != nil {
				t.Fatalf("repeated PlaceKeptFiles() error = %v", err)
			}
			f.expectFile(arrived.Path, ".env.local", "edited later")
			keys, err := s.ListKeptFiles()
			if err != nil {
				t.Fatal(err)
			}
			checkMoveEqual(t, keys, []string{key})
			if err := s.DropKeptFiles(key); err != nil {
				t.Fatal(err)
			}
			if keys, err := s.ListKeptFiles(); err != nil || len(keys) != 0 {
				t.Fatalf("kept files after the drop = %v, %v", keys, err)
			}
			if err := s.PlaceKeptFiles(t.Context(), f.ws.ID, arrived.ID, key); err != nil {
				t.Fatalf("PlaceKeptFiles() without kept files error = %v", err)
			}
		})
	}

	t.Run("Should leave the checkout complete and keep nothing when the copy stops", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		item := source(f, s)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s.cloneFile = func(string, string) error {
			cancel()
			return errCloneUnsupported
		}
		if err := s.KeepFiles(ctx, f.ws.ID, item.ID, key, regenerable); !errors.Is(err, context.Canceled) {
			t.Fatalf("KeepFiles() error = %v, want %v", err, context.Canceled)
		}
		if keys, err := s.ListKeptFiles(); err != nil || len(keys) != 0 {
			t.Fatalf("kept files after a stopped copy = %v, %v; want none", keys, err)
		}
		f.expectFile(item.Path, ".env.local", "from the session")
		f.expectFile(item.Path, "logs/dev/run.sh", "#!/bin/sh\n")
	})
}

func TestMoveReleasePreview(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should recheck changes before deleting and preserve the digest across detach and reattach",
		func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			item := f.newManaged(s)
			expect := f.capture(s, item.Path).SnapshotExpectation([]string{"node_modules"})
			f.write(item.Path, ".env", "original")
			f.write(item.Path, "node_modules/a", "package")
			preview, err := s.PreviewRelease(t.Context(), item, expect)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, preview.Ignored.Entries, []IgnoredMoveEntry{{Path: ".env", Bytes: 8}})
			f.write(item.Path, "node_modules/b", "another package")
			cached, err := s.PreviewRelease(t.Context(), item, expect)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, cached.PreviewDigest, preview.PreviewDigest)
			detachedHead := f.git(item.Path, "rev-parse", "HEAD")
			if err := s.DetachRetainedIfPreviewMatches(t.Context(), item, expect, preview.PreviewDigest); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, f.git(item.Path, "rev-parse", "HEAD"), detachedHead)
			checkMoveEqual(t, f.git(item.Path, "branch", "--show-current"), "")
			detached, err := s.PreviewRelease(t.Context(), item, expect)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, detached.PreviewDigest, preview.PreviewDigest)
			if err := s.ReattachRetained(t.Context(), item, item.Branch); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			checkMoveEqual(t, f.git(item.Path, "branch", "--show-current"), item.Branch)
			for _, change := range []struct {
				path, content string
				sameSize      bool
			}{
				{"a.txt", "later edit", false},
				{".env.local", "", false},
				{".env", "modified", true},
				{".env", "different length", false},
			} {
				var changedAt time.Time
				path := filepath.Join(item.Path, change.path)
				if change.sameSize {
					info, err := os.Stat(path)
					if err != nil {
						t.Fatal(err)
					}
					checkMoveEqual(t, info.Size(), int64(len(change.content)))
					changedAt = info.ModTime().Add(2 * time.Second)
				}
				f.write(item.Path, change.path, change.content)
				if change.sameSize {
					if err := os.Chtimes(path, changedAt, changedAt); err != nil {
						t.Fatal(err)
					}
				}
				fresh, err := s.ReleaseMoveCheckout(t.Context(), item, expect, preview.PreviewDigest)
				if !errors.Is(err, ErrMoveReleasePreviewStale) {
					t.Fatalf("got error %v, want %v", err, ErrMoveReleasePreviewStale)
				}
				if preview.PreviewDigest == fresh.PreviewDigest {
					t.Fatalf("values unexpectedly match: %v", preview.PreviewDigest)
				}
				checkMoveEqual(
					t,
					fresh.DifferingFiles,
					[]MoveDifferingFile{{Path: "a.txt", Change: "modified_after_move"}},
				)
				if info, err := os.Stat(item.Path); err != nil || !info.IsDir() {
					t.Fatalf("expected directory, got %v", err)
				}
				f.expectFile(item.Path, change.path, change.content)
				preview = fresh
			}
			_, err = s.ReleaseMoveCheckout(t.Context(), item, expect, preview.PreviewDigest)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			_, err = os.Stat(item.Path)
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("got error %v, want %v", err, os.ErrNotExist)
			}
		},
	)
}
