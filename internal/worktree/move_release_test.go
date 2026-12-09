package worktree

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/stretchr/testify/require"
)

func (f moveFixture) newManaged(s *Service) Worktree {
	f.t.Helper()
	f.git(f.target, "remote", "set-url", "origin", "https://example.invalid/project.git")
	item, err := s.Create(f.t.Context(), f.ws.ID, CreateOptions{
		ProfileID: testWorktreeProfileID, Name: "retained", BaseRef: "main",
	})
	require.NoError(f.t, err)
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
			require.NoError(t, err)
			require.Equal(t, capture.Head, f.git(f.target, "rev-parse", "refs/heads/"+item.Branch))
			if tc.mismatch {
				require.Equal(t, RemoveOutcome{Retained: true, Reason: "changed_after_move"}, outcome)
				f.expectFile(item.Path, "a.txt", "later edit\n")
			} else {
				require.Equal(t, RemoveOutcome{Removed: true}, outcome)
				require.NoDirExists(t, item.Path)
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
		require.NoError(t, err)
		require.Equal(t, 2, inventory.Count)
		require.EqualValues(t, 10, inventory.Bytes)
		require.Equal(t, regenerable, inventory.RegenerablePresent)
		f.write(item.Path, "packages/a/node_modules/nested", "nested")
		inventory, err = s.CountMoveIgnored(t.Context(), item, regenerable)
		require.NoError(t, err)
		require.Equal(t, 3, inventory.Count)
		require.EqualValues(t, 16, inventory.Bytes)
		git, err := s.moveGit(item.Path)
		require.NoError(t, err)
		partial, _, err := git.ignoredInventory(t.Context(), regenerable, 1)
		require.NoError(t, err)
		require.True(t, partial.BytesPartial)
		require.Equal(t, 3, partial.Count)
		root, err := s.CountMoveIgnored(t.Context(), Worktree{Path: f.target}, regenerable)
		require.NoError(t, err)
		require.Nil(t, root)
		c := f.capture(s, item.Path)
		outcome, err := s.RemoveIfMatchesSnapshot(t.Context(), item, c.SnapshotExpectation(regenerable))
		require.NoError(t, err)
		require.True(t, outcome.Removed)
		require.NoDirExists(t, filepath.Join(item.Path, "node_modules"))
	})
	t.Run("Should delete a matching checkout that contains only regenerable ignored files", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		item := f.newManaged(s)
		f.write(item.Path, "node_modules/package", "third party")
		regenerable := []string{"node_modules"}
		inventory, err := s.CountMoveIgnored(t.Context(), item, regenerable)
		require.NoError(t, err)
		require.Zero(t, inventory.Count)
		require.Zero(t, inventory.Bytes)
		c := f.capture(s, item.Path)
		outcome, err := s.RemoveIfMatchesSnapshot(t.Context(), item, c.SnapshotExpectation(regenerable))
		require.NoError(t, err)
		require.True(t, outcome.Removed)
		require.NoDirExists(t, item.Path)
	})
}

func TestMoveReleasePreview(t *testing.T) {
	t.Parallel()
	t.Run("Should recheck changes before deleting and preserve the digest across detach and reattach", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		item := f.newManaged(s)
		expect := f.capture(s, item.Path).SnapshotExpectation([]string{"node_modules"})
		f.write(item.Path, ".env", "original")
		f.write(item.Path, "node_modules/a", "package")
		preview, err := s.PreviewRelease(t.Context(), item, expect)
		require.NoError(t, err)
		require.Equal(t, []IgnoredMoveEntry{{Path: ".env", Bytes: 8}}, preview.Ignored.Entries)
		f.write(item.Path, "node_modules/b", "another package")
		cached, err := s.PreviewRelease(t.Context(), item, expect)
		require.NoError(t, err)
		require.Equal(t, preview.PreviewDigest, cached.PreviewDigest)
		detachedHead := f.git(item.Path, "rev-parse", "HEAD")
		require.NoError(t, s.DetachRetainedIfPreviewMatches(t.Context(), item, expect, preview.PreviewDigest))
		require.Equal(t, detachedHead, f.git(item.Path, "rev-parse", "HEAD"))
		require.Empty(t, f.git(item.Path, "branch", "--show-current"))
		detached, err := s.PreviewRelease(t.Context(), item, expect)
		require.NoError(t, err)
		require.Equal(t, preview.PreviewDigest, detached.PreviewDigest)
		require.NoError(t, s.ReattachRetained(t.Context(), item, item.Branch))
		require.Equal(t, item.Branch, f.git(item.Path, "branch", "--show-current"))
		for _, change := range []struct{ path, content string }{
			{"a.txt", "later edit"},
			{".env.local", ""},
			{".env", "different length"},
		} {
			f.write(item.Path, change.path, change.content)
			fresh, err := s.ReleaseMoveCheckout(t.Context(), item, expect, preview.PreviewDigest)
			require.ErrorIs(t, err, ErrMoveReleasePreviewStale)
			require.NotEqual(t, preview.PreviewDigest, fresh.PreviewDigest)
			require.Equal(t, []MoveDifferingFile{{Path: "a.txt", Change: "modified_after_move"}}, fresh.DifferingFiles)
			require.DirExists(t, item.Path)
			f.expectFile(item.Path, change.path, change.content)
			preview = fresh
		}
		_, err = s.ReleaseMoveCheckout(t.Context(), item, expect, preview.PreviewDigest)
		require.NoError(t, err)
		_, err = os.Stat(item.Path)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}
