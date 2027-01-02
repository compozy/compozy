package worktree

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/config"
)

func TestSubagentGit(t *testing.T) {
	t.Parallel()
	t.Run("Should release only pins of the exact journal owner after a remount (UT-023)", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		ctx := t.Context()
		base := f.git(f.source, "rev-parse", "HEAD")
		f.write(f.source, "new.txt", "changed")
		head := commitSubagentFile(f, f.source, "new.txt")
		const owner = "sub-1234567890abcdef12345678"
		for _, id := range []string{owner, owner + "0", "prior-ABC"} {
			if err := s.PinSubagentCommit(ctx, f.source, id, base); err != nil {
				t.Fatal(err)
			}
		}
		prefix := delegationRefPrefix + owner + "/"
		// The journal knows base. The second pin was interrupted before the journal write.
		f.git(f.source, "update-ref", prefix+base, head, base)
		f.git(f.source, "update-ref", prefix+head, base)
		if err := s.DropSubagentPins(ctx, f.source, owner, base); err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(f.source, "rev-parse", prefix+base), head)
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "--format=%(refname)", prefix), prefix+base)
		for _, other := range []string{owner + "0", "prior-ABC"} {
			checkMoveEqual(t, f.git(f.source, "rev-parse", delegationRefPrefix+other+"/"+base), base)
		}
	})
	// UT-023
	t.Run("Should transfer only the pinned commit from a dirty detached checkout", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		base := f.git(f.source, "rev-parse", "HEAD")
		f.git(f.source, "update-ref", "--no-deref", "HEAD", base)
		f.write(f.source, "c.txt", "committed\n")
		head := commitSubagentFile(f, f.source, "c.txt")
		f.write(f.source, "a.txt", "staged\n")
		f.git(f.source, "add", "a.txt")
		f.write(f.source, "a.txt", "staged and unstaged\n")
		f.write(f.source, "b.txt", "unstaged\n")
		f.write(f.source, "new folder/one", "one")
		f.write(f.source, "new folder/two", "two")
		f.write(f.source, ".env", "ignored")
		index := subagentIndex(f)
		source, err := s.InspectSubagentSource(ctx, f.source, "")
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, source.Head, head)
		checkMoveEqual(t, source.UncommittedFiles, 4)
		server := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(server.Close)
		f.git(f.target, "remote", "set-url", "origin", server.URL)
		plan, err := s.PrepareSubagent(ctx, f.ws, "attempt-1", head, source.Candidates)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, plan.Fetch, "failed")
		checkMoveEqual(t, plan.NeedsBundle, true)
		checkMoveEqual(t, plan.KnownCommits, []string{base})
		checkMoveEqual(t, f.git(f.target, "for-each-ref", "--format=%(objectname)", delegationRefPrefix), base)
		if err := s.PinSubagentCommit(ctx, f.source, "input-1", head); err != nil {
			t.Fatal(err)
		}
		opts := SubagentBundleOptions{
			OwnerID:        "input-1",
			Head:           head,
			KnownCommits:   plan.KnownCommits,
			BundlePath:     filepath.Join(f.root, "start.bundle"),
			MaxBundleBytes: 1,
		}
		_, err = s.CaptureSubagentBundle(ctx, f.source, opts)
		large, ok := errors.AsType[*ErrCodeTooLarge](err)
		if !ok || large.Limit != 1 || large.Size <= large.Limit || !strings.Contains(large.Error(), "code_too_large") {
			t.Fatalf("expected both bundle sizes, got %v", err)
		}
		if _, err := os.Stat(opts.BundlePath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("oversized bundle remains: %v", err)
		}
		opts.MaxBundleBytes = 1 << 20
		bundle, err := s.CaptureSubagentBundle(ctx, f.source, opts)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, subagentIndex(f), index)
		f.expectFile(f.source, "a.txt", "staged and unstaged\n")
		f.expectFile(f.source, "b.txt", "unstaged\n")
		f.expectFile(f.source, "new folder/one", "one")
		pin := delegationRefPrefix + "input-1/" + head
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "--format=%(refname)", "refs/compozy/"), pin)
		checkMoveEqual(t, f.git(f.source, "rev-parse", "HEAD"), head)
		header, err := readMoveBundleHeader(bundle.Path)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, header.prerequisites, []string{base})
		checkMoveEqual(t, header.refCount, 1)
		checkMoveEqual(t, header.refs[pin], head)
		bytes, err := os.ReadFile(bundle.Path)
		if err != nil {
			t.Fatal(err)
		}
		f.write(f.source, "later", "later")
		later := commitSubagentFile(f, f.source, "later")
		if _, err := s.CaptureSubagentBundle(ctx, f.source, opts); !errors.Is(err, os.ErrExist) {
			t.Fatalf("expected publication to preserve the first bundle, got %v", err)
		}
		f.expectFile(f.root, "start.bundle", string(bytes))
		// After an interrupted transfer, the journal can release every bundle ref by owner.
		if err := s.DropSubagentPins(ctx, f.source, opts.OwnerID); err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "refs/compozy/"), "")
		if err := s.ImportSubagentStart(ctx, f.ws, "attempt-1", head, bundle, opts.MaxBundleBytes); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.runner.Run(ctx, f.target, "cat-file", "-e", later); err == nil {
			t.Fatal("the bundle included a later commit")
		}
		item, err := s.CreateSubagentWorktree(ctx, f.ws.ID, head, CreateOptions{
			ProfileID: testWorktreeProfileID, Name: "child",
		})
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(item.Path, "rev-parse", "HEAD"), head)
		checkMoveEqual(t, f.git(item.Path, "status", "--porcelain"), "")
		checkMoveEqual(t, item.PendingPhase, PhaseCopy)
		f.expectFile(item.Path, "a.txt", "before\n")
		f.expectFile(item.Path, "b.txt", "before\n")
		f.expectFile(item.Path, "c.txt", "committed\n")
		if err := s.DropSubagentPins(ctx, f.target, "attempt-1"); err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(f.target, "for-each-ref", delegationRefPrefix), "")
	})
	t.Run("Should pin the fetched head and omit the bundle", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		f.write(f.source, "a.txt", "on origin")
		head := commitSubagentFile(f, f.source, "a.txt")
		remote := filepath.Join(f.root, "remote.git")
		f.git(f.root, "clone", "--bare", "--no-local", f.source, remote)
		f.git(remote, "update-server-info")
		server := httptest.NewServer(http.FileServer(http.Dir(remote)))
		t.Cleanup(server.Close)
		f.git(f.target, "remote", "set-url", "origin", server.URL)
		s := f.service(f.runner, config.DefaultWorktreesConfig(), WithMoveLoopbackHTTPForTests())
		plan, err := s.PrepareSubagent(t.Context(), f.ws, "attempt-2", head, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, plan.Fetch, "ok")
		checkMoveEqual(t, plan.NeedsBundle, false)
		checkMoveEqual(t, plan.KnownCommits, []string{head})
		checkMoveEqual(t, f.git(f.target, "for-each-ref", "--format=%(objectname)", delegationRefPrefix), head)
	})

	// UT-024
	t.Run("Should accept only the signed head and leave the parent checkout intact", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		base := f.git(f.target, "rev-parse", "HEAD")
		f.write(f.target, "uncommitted", "stays here")
		empty, err := s.InspectSubagentReturn(ctx, f.target, base)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, empty.State, SubagentReturnNoCommits)
		checkMoveEqual(t, empty.UncommittedFiles, 1)
		f.write(f.target, "b.txt", "child\n")
		head := commitSubagentFile(f, f.target, "b.txt")
		facts, err := s.InspectSubagentReturn(ctx, f.target, base)
		if err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, facts, SubagentReturn{
			Base:             base,
			Head:             head,
			Commits:          1,
			ChangedFiles:     []string{"b.txt"},
			UncommittedFiles: 1,
			State:            SubagentReturnPending,
		})
		if err := s.PinSubagentCommit(ctx, f.target, "result-1", head); err != nil {
			t.Fatal(err)
		}
		bundle, err := s.CaptureSubagentBundle(ctx, f.target, SubagentBundleOptions{
			OwnerID:      "result-1",
			Head:         facts.Head,
			KnownCommits: []string{facts.Base},
			BundlePath:   filepath.Join(f.root, "return.bundle"),
		})
		if err != nil {
			t.Fatal(err)
		}
		f.write(f.source, "a.txt", "parent index")
		f.git(f.source, "add", "a.txt")
		f.write(f.source, "a.txt", "parent files")
		index := subagentIndex(f)
		branches := f.git(f.source, "for-each-ref", "refs/heads")
		const id = "sub-test"
		bad := bundle
		bad.SHA256 = strings.Repeat("0", 64)
		if _, err := s.ImportSubagentReturn(ctx, f.source, id, head, bad, 0); err == nil {
			t.Fatal("accepted a changed digest")
		}
		if _, err := s.ImportSubagentReturn(ctx, f.source, id, base, bundle, 0); err == nil {
			t.Fatal("accepted a different head")
		}
		if _, err := s.ImportSubagentReturn(ctx, f.source, "../heads/topic", head, bundle, 0); err == nil {
			t.Fatal("accepted a ref outside the private namespace")
		}
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "refs/compozy/"), "")
		for range 2 {
			ref, err := s.ImportSubagentReturn(ctx, f.source, id, head, bundle, 0)
			if err != nil {
				t.Fatal(err)
			}
			checkMoveEqual(t, ref, "refs/compozy/subagents/sub-test")
			checkMoveEqual(t, f.git(f.source, "rev-parse", ref), head)
		}
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "--format=%(refname)", "refs/compozy/"), subagentRefPrefix+id)
		if err := s.DeleteReturnedCommit(ctx, f.source, id, base); err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(f.source, "rev-parse", subagentRefPrefix+id), head)
		if err := s.DeleteReturnedCommit(ctx, f.source, id, head); err != nil {
			t.Fatal(err)
		}
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "refs/compozy/"), "")
		checkMoveEqual(t, f.git(f.source, "for-each-ref", "refs/heads"), branches)
		checkMoveEqual(t, f.git(f.source, "symbolic-ref", "HEAD"), "refs/heads/topic")
		checkMoveEqual(t, f.git(f.source, "rev-parse", "HEAD"), base)
		checkMoveEqual(t, subagentIndex(f), index)
		f.expectFile(f.source, "a.txt", "parent files")
		f.expectFile(f.source, "b.txt", "before\n")
		f.expectFile(f.target, "uncommitted", "stays here")
	})

	// UT-025
	t.Run("Should check separate files and a conflicting line against the current HEAD", func(t *testing.T) {
		t.Parallel()
		f := newMoveFixture(t)
		s := f.service(f.runner, config.DefaultWorktreesConfig())
		child := filepath.Join(f.root, "child")
		f.git(f.source, "worktree", "add", "--detach", child, "HEAD")
		f.write(child, "a.txt", "child\n")
		head := commitSubagentFile(f, child, "a.txt")
		f.write(f.source, "b.txt", "parent\n")
		commitSubagentFile(f, f.source, "b.txt")
		checkMoveEqual(t, s.CheckSubagentMerge(t.Context(), f.source, head), SubagentMergeClean)
		f.write(f.source, "a.txt", "same line\n")
		parent := commitSubagentFile(f, f.source, "a.txt")
		index := subagentIndex(f)
		checkMoveEqual(t, s.CheckSubagentMerge(t.Context(), f.source, head), SubagentMergeConflicts)
		checkMoveEqual(t, f.git(f.source, "rev-parse", "HEAD"), parent)
		checkMoveEqual(t, subagentIndex(f), index)
		f.expectFile(f.source, "a.txt", "same line\n")
		old := &moveInterceptRunner{RealGitRunner: f.runner, fail: func(args []string) error {
			if args[0] == "merge-tree" {
				return errors.New("unknown option: write-tree")
			}
			return nil
		}}
		legacy := f.service(old, config.DefaultWorktreesConfig())
		checkMoveEqual(t, legacy.CheckSubagentMerge(t.Context(), f.source, head), SubagentMergeUnknown)
	})
}

func commitSubagentFile(f moveFixture, dir, path string) string {
	f.t.Helper()
	f.git(dir, "add", "--", path)
	f.git(dir, "-c", "user.name=Child", "-c", "user.email=child@example.test", "commit", "-m", "change "+path)
	return f.git(dir, "rev-parse", "HEAD")
}

func subagentIndex(f moveFixture) []byte {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.source, ".git", "index"))
	if err != nil {
		f.t.Fatal(err)
	}
	return data
}

func TestSubagentCheckoutConditions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		prepare func(moveFixture)
		want    error
	}{
		{"Should retain a checkout with a merge in progress", func(f moveFixture) {
			f.write(f.source, ".git/MERGE_HEAD", f.git(f.source, "rev-parse", "HEAD")+"\n")
		}, ErrMoveOperationInProgress},
		{"Should retain a checkout with a rebase in progress", func(f moveFixture) {
			f.write(f.source, ".git/rebase-merge/head-name", "refs/heads/topic\n")
		}, ErrMoveOperationInProgress},
		{"Should retain a checkout without origin", func(f moveFixture) {
			f.git(f.source, "remote", "remove", "origin")
		}, ErrMoveNoOrigin},
		{"Should retain a checkout with an untracked LFS file", func(f moveFixture) {
			f.write(f.source, ".gitattributes", "*.asset filter=lfs\n")
			f.write(f.source, "new asset.asset", "asset")
		}, ErrMoveLFSUnpushed},
		{"Should retain a checkout with a committed LFS pointer", func(f moveFixture) {
			f.write(f.source, "asset", "version https://git-lfs.github.com/spec/v1\noid sha256:"+strings.Repeat("a", 64)+"\nsize 9\n")
			commitSubagentFile(f, f.source, "asset")
		}, ErrMoveLFSUnpushed},
		{"Should retain a checkout with a changed submodule", func(f moveFixture) {
			base := f.git(f.source, "rev-parse", "HEAD")
			f.git(f.source, "update-index", "--add", "--cacheinfo", "160000,"+base+",module")
			f.git(f.source, "commit", "-m", "module")
		}, ErrSubagentSubmodule},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newMoveFixture(t)
			tc.prepare(f)
			s := f.service(f.runner, config.DefaultWorktreesConfig())
			if _, err := s.InspectSubagentSource(t.Context(), f.source, ""); !errors.Is(err, tc.want) {
				t.Fatalf("source inspection error = %v, want %v", err, tc.want)
			}
		})
	}
}
