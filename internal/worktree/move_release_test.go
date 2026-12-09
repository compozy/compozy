package worktree

import (
	"errors"
	"os"
	"path/filepath"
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
