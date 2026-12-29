package sessioncheckpoint

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/testutil"
)

func TestRestoreExclusions(t *testing.T) {
	t.Parallel()

	t.Run("Should exclude ignored ancestors only within the selected directory chain", func(t *testing.T) {
		t.Parallel()
		c := checkout{scope: "src/sub"}
		files := inventory{entries: make(map[string]treeEntry)}
		raw := []byte("!! src/\x00!! src/sub/\x00?? src/sub/local\x00")
		if _, _, err := c.statusPaths(raw, &files); err != nil {
			t.Fatal(err)
		}
		if _, ok := files.entries["local"]; !ok || len(files.entries) != 1 {
			t.Fatalf("scoped entries = %+v", files.entries)
		}
		for _, record := range []string{"!! sr/", "!! src/sibling/", "!! src", "?? src/"} {
			if _, _, err := c.statusPaths([]byte(record), &files); !errors.Is(err, ErrSkippedPathConflict) {
				t.Fatalf("out-of-scope record %q = %v", record, err)
			}
		}
	})

	t.Run("Should capture tracked files under an ignored ancestor without its untracked contents", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("src/sub/keep", "tracked")
		f.commit()
		f.write(".gitignore", "src/\n")
		f.write("src/sub/private", "ignored")
		f.write("src/sub/keep", "updated")
		base := f.capture("src/sub")
		dir := f.store.shadow(base.CheckoutRoot).dir
		if f.git(dir, "ls-tree", "-r", "--name-only", base.TreeOID) != "keep" ||
			f.git(dir, "show", base.RefName+":keep") != "updated" {
			t.Fatalf("scoped capture lost tracked bytes or included an ignored path: %+v", base)
		}
	})

	t.Run("Should stop an untracked file that grows after inventory at the byte limit", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("tracked", "original")
		f.commit()
		f.write("tracked", "changed tracked file")
		f.write("grows", "1234")
		opts := CaptureOptions{MaxUntrackedFileBytes: 4}
		base, err := f.store.CaptureBaseline(t.Context(), f.root, BaselineRef("s", "m"), opts)
		if err != nil {
			t.Fatal(err)
		}
		shadow := f.store.shadow(f.root)
		if f.git(shadow.dir, "show", base.RefName+":grows") != "1234" ||
			f.git(shadow.dir, "show", base.RefName+":tracked") != "changed tracked file" {
			t.Fatal("capture applied the untracked limit to the wrong files")
		}
		defer f.lock(base)()
		c := checkout{source: gitRepo{dir: f.root, excludes: os.DevNull}, shadow: shadow, top: f.root, scope: "."}
		files, _, _, err := c.inventory(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		f.write("grows", "12345678")
		if tree, err := f.store.writeTree(t.Context(), c, files); !errors.Is(err, errUntrackedFileTooLarge) ||
			tree.oid != "" {
			t.Fatalf("oversized copy = %q, %v", tree.oid, err)
		}
	})

	t.Run("Should protect the whole clean LFS set above budget and restore other files", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.options.cleanLFSBudget = 7
		f.write(".gitattributes", "*.dat filter=lfs -text\n")
		f.write("a.dat", "aaaa")
		f.write("b.dat", "bbbb")
		f.write("edited.dat", "old")
		f.write("plain", "before")
		f.commit()
		f.write("edited.dat", "updated")
		f.write("new.dat", "untracked")
		base := f.capture("")
		if base.Stats.SkippedCount != 2 || !slices.Equal(base.SkippedPaths, []string{"a.dat", "b.dat"}) {
			t.Fatalf("protected LFS set = %q", base.SkippedPaths)
		}
		inline, err := f.store.ReadSkippedPaths(t.Context(), f.root, base.SkippedPathsJSON)
		if err != nil || base.SkippedPathsJSON != `["a.dat","b.dat"]` || !slices.Equal(inline, base.SkippedPaths) {
			t.Fatalf("inline exclusions = %s, %v", base.SkippedPathsJSON, err)
		}
		shadow := f.store.shadow(f.root).dir
		if got := f.git(
			shadow,
			"ls-tree",
			"--name-only",
			base.TreeOID,
		); got != ".gitattributes\nedited.dat\nnew.dat\nplain" {
			t.Fatalf("captured files = %q", got)
		}
		defer f.lock(base)()
		f.write("plain", "after")
		plan := f.plan(base)
		if plan.Digest == "" || len(plan.Diff.Files) != 1 || plan.Diff.Files[0].Path != "plain" {
			t.Fatalf("unchanged protected files blocked restore: %+v", plan)
		}
		f.restore(plan)
		if f.read("plain") != "before" || f.read("a.dat") != "aaaa" || f.read("b.dat") != "bbbb" {
			t.Fatal("restore changed the protected LFS set or lost ordinary files")
		}
		f.write("a.dat", "agent edit")
		plan, err = f.store.DiffWorkingTreeToBaseline(t.Context(), f.root, base.TreeOID, base.HeadSHA,
			base.SkippedPaths, base.BaselineIgnoreRules, f.options)
		if !errors.Is(err, ErrSkippedPathConflict) || plan.Digest != "" || f.read("a.dat") != "agent edit" {
			t.Fatalf("protected LFS edit = %+v, %v", plan, err)
		}
		f.commit()
		if plan := f.plan(base); plan.SkippedConflict != "a.dat" || plan.Digest != "" {
			t.Fatalf("committed LFS edit = %+v", plan)
		}
	})

	t.Run("Should share large LFS lists and omit edits without a baseline from turn statistics", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.options.cleanLFSBudget = 1
		f.write(".gitattributes", "*.dat filter=lfs -text\n")
		f.write("ordinary", "before\n")
		var name string
		for i := range 100 {
			name = fmt.Sprintf("%03d-%s.dat", i, strings.Repeat("x", 80))
			f.write(name, "unchanged")
		}
		f.commit()
		base := f.capture("")
		next, err := f.store.CaptureBaseline(t.Context(), f.root, BaselineRef("s", "m"), f.options)
		if err != nil || base.SkippedPathsJSON != next.SkippedPathsJSON ||
			len(base.SkippedPathsJSON) > 80 || len(base.SkippedPaths) != 100 {
			t.Fatalf(
				"shared exclusions = %d bytes, %d paths, %v",
				len(base.SkippedPathsJSON),
				len(base.SkippedPaths),
				err,
			)
		}
		dir := f.store.shadow(f.root).dir
		oid := f.git(dir, "rev-parse", "--verify", skippedRef(base.RefName))
		if f.git(dir, "rev-parse", "--verify", skippedRef(next.RefName)) != oid {
			t.Fatal("identical exclusions did not share a Git blob")
		}
		var owners RefOwners
		owners.Keep(f.root, base.RefName)
		if err := f.store.ReconcileRefs(t.Context(), &owners); err != nil {
			t.Fatal(err)
		}
		if refs := f.git(
			dir,
			"for-each-ref",
			"--format=%(refname)",
			sessionRefNamespace,
		); !strings.Contains(refs, skippedRef(base.RefName)) ||
			strings.Contains(refs, skippedRef(next.RefName)) {
			t.Fatalf("retained refs = %s", refs)
		}
		skipped, err := f.store.ReadSkippedPaths(t.Context(), f.root, base.SkippedPathsJSON)
		if err != nil || !slices.Equal(skipped, base.SkippedPaths) {
			t.Fatalf("read exclusions = %d paths, %v", len(skipped), err)
		}
		f.write(name, "large protected edit\nnew line\n")
		f.write("ordinary", "after\n")
		after, err := f.store.CaptureAfter(t.Context(), f.root, AfterRef("s", "m"), f.options)
		if err != nil {
			t.Fatal(err)
		}
		stats, err := f.store.DiffTurn(t.Context(), base.TreeOID, base.SkippedPathsJSON, after)
		if err != nil || stats.FilesChanged != 1 || stats.Insertions != 1 || stats.Deletions != 1 ||
			len(stats.Files) != 1 || stats.Files[0].Path != "ordinary" || stats.Files[0].Action != FileActionModified {
			t.Fatalf("covered turn changes = %+v, %v", stats, err)
		}
		if err := f.store.UnpinRefs(t.Context(), f.root, []string{base.RefName}); err != nil {
			t.Fatal(err)
		}
		if refs := f.git(dir, "for-each-ref", "--format=%(refname)", sessionRefNamespace); refs != after.RefName {
			t.Fatalf("remaining refs = %s", refs)
		}
		missing := `{"blob":"` + strings.Repeat("0", len(oid)) + `"}`
		if _, err := f.store.ReadSkippedPaths(t.Context(), f.root, missing); !exited(err, 128) {
			t.Fatalf("missing exclusion blob = %v, want Git exit status 128", err)
		}
	})

	t.Run("Should compare saved LFS bytes when only the live snapshot exceeds the budget", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write(".gitattributes", "*.dat filter=lfs text eol=crlf\n")
		f.write("a.dat", "data\r\n")
		f.write("b.dat", "more\r\n")
		f.write("ordinary", "before")
		f.commit()
		base := f.capture("")
		if len(base.SkippedPaths) != 0 || base.TreeOID == f.git(f.root, "rev-parse", "HEAD:") {
			t.Fatal("the baseline must contain the original LFS bytes")
		}
		// A checkpoint from before the limit can cover files that the live inventory omits.
		f.options.cleanLFSBudget = 7
		f.write("ordinary", "after")
		defer f.lock(base)()
		plan := f.plan(base)
		if !slices.Equal(plan.SkippedPaths, []string{"a.dat", "b.dat"}) || plan.SkippedConflict != "" ||
			plan.Digest == "" || len(plan.Diff.Files) != 1 || plan.Diff.Files[0].Path != "ordinary" {
			t.Fatalf("unchanged LFS files blocked restore: %+v", plan)
		}
		f.restore(plan)
		if f.read("ordinary") != "before" || f.read("a.dat") != "data\r\n" || f.read("b.dat") != "more\r\n" {
			t.Fatal("restore lost ordinary or protected file contents")
		}

		f.write("a.dat", "updated\r\n")
		f.commit()
		plan, err := f.store.DiffWorkingTreeToBaseline(t.Context(), f.root, base.TreeOID, base.HeadSHA,
			base.SkippedPaths, base.BaselineIgnoreRules, f.options)
		if !errors.Is(err, ErrSkippedPathConflict) || plan.Digest != "" || f.read("a.dat") != "updated\r\n" {
			t.Fatalf("changed LFS file lost protection: %+v, %v", plan, err)
		}
	})

	t.Run("Should restore original LFS bytes at the budget boundary", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.options.cleanLFSBudget = 6
		f.write(".gitattributes", "*.dat filter=lfs text eol=crlf\n")
		f.write("small.dat", "data\r\n")
		f.commit()
		base := f.capture("")
		if len(base.SkippedPaths) != 0 || base.TreeOID == f.git(f.root, "rev-parse", "HEAD:") {
			t.Fatalf("small LFS file lost raw bytes: %+v", base)
		}
		defer f.lock(base)()
		f.write("small.dat", "new content\r\n")
		f.restore(f.plan(base))
		if got := f.read("small.dat"); got != "data\r\n" {
			t.Fatalf("restored bytes = %q", got)
		}
	})

	t.Run("Should preserve oversized untracked files in both size transitions", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("tracked", "tracked")
		f.commit()
		f.write("shrinks", "small")
		f.write("grows", "small")
		if err := os.Truncate(filepath.Join(f.root, "shrinks"), 3<<20); err != nil {
			t.Fatal(err)
		}
		base := f.capture("")
		if !slices.Equal(base.SkippedPaths, []string{"shrinks"}) {
			t.Fatalf("excluded paths = %v", base.SkippedPaths)
		}
		if err := os.Truncate(filepath.Join(f.root, "shrinks"), 1<<20); err != nil {
			t.Fatal(err)
		}
		defer f.lock(base)()
		if plan := f.plan(base); plan.SkippedConflict != "shrinks" || len(plan.Diff.Files) != 0 {
			t.Fatalf("unsafe deletion: %+v", plan)
		}
		if err := os.Truncate(filepath.Join(f.root, "grows"), 3<<20); err != nil {
			t.Fatal(err)
		}
		plan := f.plan(base)
		if plan.SkippedConflict != "grows" || !slices.Equal(plan.SkippedPaths, []string{"grows"}) ||
			len(plan.Diff.Files) != 0 {
			t.Fatalf("unsafe overwrite: %+v", plan)
		}
	})

	t.Run("Should report the path conflict when a file replaces a tracked rule directory", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("dir/.gitignore", "*.private\n")
		f.write("dir/a", "tracked")
		f.commit()
		base := f.capture("")
		f.remove("dir/.gitignore")
		f.remove("dir/a")
		f.remove("dir")
		f.write("dir", "replacement")
		defer f.lock(base)()
		plan := f.plan(base)
		if plan.SkippedConflict != "dir" || plan.Digest != "" || len(plan.Diff.Files) != 0 ||
			!slices.Contains(plan.SkippedPaths, "dir") || f.read("dir") != "replacement" {
			t.Fatalf("replacement file escaped the conflict guard: %+v", plan)
		}
	})

	t.Run("Should reject both directions of a file and directory replacement during preview", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "file")
		f.write("a.b", "sibling")
		file := f.capture("")
		f.remove("a")
		f.remove("a.b")
		f.write("a/nested/b", "child")
		dir := f.capture("")
		defer f.lock(file)()
		if plan := f.plan(file); plan.SkippedConflict != "a" || plan.Digest != "" || len(plan.Diff.Files) != 0 {
			t.Fatalf("directory to file = %+v", plan)
		}
		f.remove("a/nested/b")
		f.remove("a/nested")
		f.remove("a")
		f.write("a", "file")
		f.write("a.b", "sibling")
		if plan := f.plan(dir); plan.SkippedConflict != "a" || plan.Digest != "" || len(plan.Diff.Files) != 0 {
			t.Fatalf("file to directory = %+v", plan)
		}
	})

	t.Run("Should restore ordinary files after a commit moves a protected gitlink", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("ordinary", "before")
		f.commit()
		if err := os.Mkdir(filepath.Join(f.root, "nested"), 0o700); err != nil {
			t.Fatal(err)
		}
		moveLink := func() {
			t.Helper()
			commit := f.git(f.root, "rev-parse", "HEAD")
			f.git(f.root, "update-index", "--add", "--cacheinfo", "160000,"+commit+",nested")
			f.git(f.root, "commit", "--quiet", "-m", "move gitlink")
		}
		moveLink()
		base := f.capture("")
		if !slices.Equal(base.SkippedPaths, []string{"nested"}) {
			t.Fatalf("excluded paths = %v", base.SkippedPaths)
		}
		moveLink()
		link := f.git(f.root, "rev-parse", ":nested")
		f.write("ordinary", "after")
		defer f.lock(base)()
		plan := f.plan(base)
		if plan.Digest == "" || plan.SkippedConflict != "" || len(plan.Diff.Files) != 1 ||
			plan.Diff.Files[0].Path != "ordinary" {
			t.Fatalf("restore after gitlink change = %+v", plan)
		}
		f.restore(plan)
		if f.read("ordinary") != "before" || f.git(f.root, "rev-parse", ":nested") != link {
			t.Fatal("restore lost the original file or changed the gitlink")
		}
	})

	t.Run("Should reject a nested repository that becomes an ordinary directory", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("tracked", "base")
		f.commit()
		f.write("nested/a", "private")
		nested := filepath.Join(f.root, "nested")
		f.git(nested, "init", "--quiet", "--template=")
		base := f.capture("")
		if !slices.Equal(base.SkippedPaths, []string{"nested"}) {
			t.Fatalf("excluded paths = %v", base.SkippedPaths)
		}
		if err := os.Rename(filepath.Join(nested, ".git"), filepath.Join(t.TempDir(), "metadata")); err != nil {
			t.Fatal(err)
		}
		defer f.lock(base)()
		if plan := f.plan(
			base,
		); plan.SkippedConflict != "nested/a" || len(plan.Diff.Files) != 0 ||
			f.read("nested/a") != "private" {
			t.Fatalf("unsafe directory restore: %+v", plan)
		}
	})

	for _, tc := range []struct{ name, file, rule string }{
		{"Should preserve a removed parent ignore rule in a subdirectory", ".gitignore", "/src/data/*.env\n"},
		{"Should preserve a removed local ignore rule in a subdirectory", "src/data/.gitignore", "*.env\n!public.env\n"},
		{"Should preserve removed repository excludes in a subdirectory", ".git/info/exclude", "src/data/*.env\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("src/data/a", "base")
			f.write(tc.file, tc.rule)
			f.write("src/data/local.env", "secret")
			f.commit()
			base := f.capture("src")
			f.write(tc.file, "")
			f.write("src/data/public.env", "new")
			defer f.lock(base)()
			plan := f.plan(base)
			if plan.SkippedConflict != "data/local.env" {
				t.Fatalf("missing baseline ignore conflict: %+v", plan)
			}
			public := false
			for _, file := range plan.Diff.Files {
				if file.Path == "data/local.env" {
					t.Fatal("restore included a previously ignored file")
				}
				if file.Path == "data/public.env" {
					public = true
				}
			}
			if public != (tc.file == "src/data/.gitignore") {
				t.Fatalf("incorrect negation handling: %+v", plan)
			}
			if f.read("src/data/local.env") != "secret" {
				t.Fatal("plan modified an ignored file")
			}
		})
	}

	t.Run("Should preserve the BOM and precedence of repository excludes after global excludes", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write(".git/test-excludes", "*.private\n")
		f.write(".git/info/exclude", "\ufeff*.secret\n!shared.private\n")
		f.write("src/a.secret", "repository")
		f.write("src/b.private", "global")
		f.write("src/tracked", "original")
		f.commit()
		base := f.capture("src")
		f.write(".git/test-excludes", "")
		f.write(".git/info/exclude", "")
		f.write("src/shared.private", "public")
		defer f.lock(base)()
		plan := f.plan(base)
		if plan.SkippedConflict != "a.secret" || len(plan.Diff.Files) != 1 ||
			plan.Diff.Files[0].Path != "shared.private" {
			t.Fatalf("incorrect baseline excludes = %+v", plan)
		}
	})

	t.Run("Should block current ignore rules during planning and during compensation", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "original")
		f.commit()
		base := f.capture("")
		f.write("a", "manual")
		defer f.lock(base)()
		plan := f.plan(base)
		f.restore(plan)
		f.write(".gitignore", "a\n")
		err := f.store.ApplyChange(t.Context(), f.root, base.TreeOID, plan.CurrentTreeOID, "a", ApplyHooks{})
		if !errors.Is(err, ErrSkippedPathConflict) || f.read("a") != "original" {
			t.Fatalf("ignored rollback: %v", err)
		}
		f.write("a", "manual")
		if live := f.plan(base); live.SkippedConflict != "a" {
			t.Fatalf("missing current rule conflict: %+v", live)
		}
	})
}

func TestConditionalApply(t *testing.T) {
	t.Parallel()

	t.Run("Should detect a restored file edit or a recreated deletion before the cut", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("changed", "old")
		f.write("missing", "original")
		f.commit()
		base := f.capture("")
		defer f.lock(base)()
		f.write("changed", "new")
		f.write("added", "added")
		f.remove("missing")
		plan := f.plan(base)
		f.restore(plan)
		if err := plan.VerifyRestoredPaths(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"added", "changed", "missing"} {
			f.write(name, "editor")
			if err := plan.VerifyRestoredPaths(t.Context()); !errors.Is(err, ErrPreimageChanged) {
				t.Fatalf("verify edit of %q = %v", name, err)
			}
			if f.read(name) != "editor" {
				t.Fatalf("verification replaced an edit of %q", name)
			}
			switch name {
			case "added":
				f.remove(name)
			case "changed":
				f.write(name, "old")
			}
		}
	})

	t.Run("Should refuse changed permissions and canceled creation after opening the parent", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("file", "editor")
		ctx := t.Context()
		root, err := openCheckoutRoot(f.root)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := root.Close(); err != nil {
				t.Error(err)
			}
		}()
		dir, leaf, err := fileutil.OpenParentDirectoryAt(ctx, root, "file")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := dir.Close(); err != nil {
				t.Error(err)
			}
		}()
		original, err := root.Lstat(leaf)
		if err != nil {
			t.Fatal(err)
		}
		before, err := workingEntry(ctx, root, leaf, 40)
		if err != nil {
			t.Fatal(err)
		}
		change := transition{name: leaf, local: leaf, root: root, before: before, after: treeEntry{mode: regular}}
		if err := root.Chmod(leaf, 0o400); err != nil {
			t.Fatal(err)
		}
		err = dir.AtomicWriteFileIf(leaf, []byte("restore"), original.Mode().Perm(), func() error {
			return change.verifyPublication(ctx, dir, original)
		})
		if !errors.Is(err, ErrPreimageChanged) || f.read(leaf) != "editor" {
			t.Fatalf("permission conflict = %v, contents = %q", err, f.read(leaf))
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		change.name, change.local, change.before = "missing", "missing", treeEntry{}
		state, err := change.publishFile(canceled, dir, change.local)
		if state != notPublished || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled publication = %v, %v", state, err)
		}
		if _, err := root.Lstat(change.local); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("canceled publication changed the target: %v", err)
		}
	})
	t.Run("Should preserve a new file created between verification and publication", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		root, err := openCheckoutRoot(f.root)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := root.Close(); err != nil {
				t.Error(err)
			}
		}()
		change := transition{
			name:  "file",
			local: "file",
			root:  root,
			after: treeEntry{mode: regular},
			data:  []byte("restore"),
		}
		if err := change.verify(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.write("file", "editor")
		state, err := change.publish(t.Context())
		if state != notPublished || !errors.Is(err, ErrPreimageChanged) || f.read("file") != "editor" {
			t.Fatalf("publication = %v, error = %v, contents = %q", state, err, f.read("file"))
		}
	})
	t.Run(
		"Should restore missing files privately and reverse only the directories created by apply",
		func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("keep/new/private", "data")
			f.write("keep/new/script", "run")
			if err := os.Chmod(filepath.Join(f.root, "keep", "new", "script"), 0o700); err != nil {
				t.Fatal(err)
			}
			base := f.capture("")
			f.remove("keep/new/private")
			f.remove("keep/new/script")
			f.remove("keep/new")
			defer f.lock(base)()
			plan := f.plan(base)
			var created []string
			hooks := ApplyHooks{CreatedDirectory: func(dir string) { created = append(created, dir) }}
			for _, change := range plan.Diff.Files {
				if err := f.store.ApplyChange(t.Context(), f.root, plan.CurrentTreeOID, base.TreeOID,
					change.Path, hooks); err != nil {
					t.Fatal(err)
				}
			}
			if !slices.Equal(created, []string{"keep/new"}) {
				t.Fatalf("created directories = %v", created)
			}
			for name, mode := range map[string]os.FileMode{"keep/new/private": 0o600, "keep/new/script": 0o700} {
				info, err := os.Stat(filepath.Join(f.root, name))
				if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != mode) {
					t.Fatalf("restored %s = %v, %v", name, info, err)
				}
				if err := f.store.ApplyChange(t.Context(), f.root, base.TreeOID, plan.CurrentTreeOID,
					name, ApplyHooks{}); err != nil {
					t.Fatal(err)
				}
			}
			if err := RemoveCreatedDirectories(t.Context(), f.root, created); err != nil {
				t.Fatal(err)
			}
			if entries, err := os.ReadDir(filepath.Join(f.root, "keep")); err != nil || len(entries) != 0 {
				t.Fatalf("original directory = %v, %v", entries, err)
			}
		},
	)

	t.Run(
		"Should record intent before publication and report the written path if completion fails",
		func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("a", "original")
			f.commit()
			base := f.capture("")
			f.write("a", "modified")
			defer f.lock(base)()
			plan := f.plan(base)
			journalErr := errors.New("journal failed")
			var records []string
			hooks := ApplyHooks{
				Intent:   func() error { records = append(records, "intent "+f.read("a")); return nil },
				Complete: func() error { records = append(records, "complete "+f.read("a")); return journalErr },
			}
			err := f.store.ApplyChange(t.Context(), f.root, plan.CurrentTreeOID, base.TreeOID, "a", hooks)
			failure, ok := errors.AsType[*ApplyError](err)
			if !ok || failure.NotPublished || !errors.Is(err, journalErr) ||
				!slices.Equal(failure.AppliedPaths, []string{"a"}) ||
				!slices.Equal(records, []string{"intent modified", "complete original"}) {
				t.Fatalf("journal = %v, failure = %+v", records, failure)
			}
			if err := f.store.ApplyChange(
				t.Context(),
				f.root,
				plan.CurrentTreeOID,
				base.TreeOID,
				"a",
				hooks,
			); err != nil ||
				len(records) != 2 {
				t.Fatalf("replay wrote another change: %v, %v", records, err)
			}
			f.write("a", "later edit")
			err = f.store.ApplyChange(t.Context(), f.root, base.TreeOID, plan.CurrentTreeOID, "a", ApplyHooks{})
			if !errors.Is(err, ErrPreimageChanged) || f.read("a") != "later edit" {
				t.Fatalf("unsafe compensation: %v", err)
			}
		},
	)

	t.Run("Should preserve a manual edit after durable intent and reject a failed intent", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "original")
		f.commit()
		base := f.capture("")
		f.write("a", "change")
		defer f.lock(base)()
		plan := f.plan(base)
		failed := errors.New("intent failed")
		hooks := ApplyHooks{
			Intent:   func() error { return failed },
			Complete: func() error { t.Error("unexpected completion"); return nil },
		}
		if err := f.store.ApplyChange(
			t.Context(),
			f.root,
			plan.CurrentTreeOID,
			base.TreeOID,
			"a",
			hooks,
		); !errors.Is(err, failed) ||
			f.read("a") != "change" {
			t.Fatalf("failed intent changed the path: %v", err)
		}
		hooks.Intent = func() error { f.write("a", "concurrent"); return nil }
		err := f.store.ApplyChange(t.Context(), f.root, plan.CurrentTreeOID, base.TreeOID, "a", hooks)
		failure, ok := errors.AsType[*ApplyError](err)
		if !ok || !failure.NotPublished || !errors.Is(err, ErrPreimageChanged) ||
			len(failure.AppliedPaths) != 0 || f.read("a") != "concurrent" {
			t.Fatalf("conditional restore = %+v", failure)
		}
	})

	t.Run("Should reject Git metadata and a symlink parent that replaces the planned directory", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("src/a", "original")
		f.commit()
		base := f.capture("")
		f.write("src/a", "planned")
		defer f.lock(base)()
		plan := f.plan(base)
		for _, name := range []string{"/tmp/path", "../x", ".git/index", "sub/.GIT/config", "git~1/HEAD", "x\\..\\.git"} {
			err := f.store.ApplyChange(t.Context(), f.root, plan.CurrentTreeOID, base.TreeOID, name, ApplyHooks{})
			if !errors.Is(err, ErrSkippedPathConflict) {
				t.Fatalf("accepted unsafe path %q: %v", name, err)
			}
		}
		outside := t.TempDir()
		target := filepath.Join(outside, "a")
		if err := os.WriteFile(target, []byte("planned"), 0o600); err != nil {
			t.Fatal(err)
		}
		parent := filepath.Join(f.root, "src")
		hooks := ApplyHooks{Intent: func() error {
			if err := os.Rename(parent, filepath.Join(f.root, "old")); err != nil {
				return err
			}
			return os.Symlink(outside, parent)
		}}
		err := f.store.ApplyChange(t.Context(), f.root, plan.CurrentTreeOID, base.TreeOID, "src/a", hooks)
		if !errors.Is(err, ErrSkippedPathConflict) {
			t.Fatalf("symlink parent = %v", err)
		}
		if data, err := os.ReadFile(target); err != nil || string(data) != "planned" {
			t.Fatalf("external file = %q, %v", data, err)
		}
	})

	t.Run("Should preserve a working executable bit when Git ignores mode changes", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.git(f.root, "config", "core.fileMode", "false")
		f.write("script", "before")
		f.commit()
		script := filepath.Join(f.root, "script")
		if err := os.Chmod(script, 0o700); err != nil {
			t.Fatal(err)
		}
		base := f.capture("")
		f.write("script", "after")
		if err := os.Chmod(script, 0o600); err != nil {
			t.Fatal(err)
		}
		defer f.lock(base)()
		f.restore(f.plan(base))
		info, err := os.Stat(script)
		if err != nil || info.Mode()&0o100 == 0 || f.read("script") != "before" {
			t.Fatalf("restored script = %v, %v", info, err)
		}
	})

	t.Run("Should restore link text and executable mode without writing the target", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("script", "run\n")
		script := filepath.Join(f.root, "script")
		if err := os.Chmod(script, 0o700); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside")
		if err := os.WriteFile(outside, []byte("untouched"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(f.root, "link")
		if err := os.Symlink("script", link); err != nil {
			t.Fatal(err)
		}
		f.commit()
		base := f.capture("")
		f.remove("link")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(script, 0o600); err != nil {
			t.Fatal(err)
		}
		defer f.lock(base)()
		plan := f.plan(base)
		f.restore(plan)
		if got, err := os.Readlink(link); err != nil || got != "script" {
			t.Fatalf("link = %q, %v", got, err)
		}
		if data, err := os.ReadFile(outside); err != nil || string(data) != "untouched" {
			t.Fatalf("external file = %q, %v", data, err)
		}
		if info, err := os.Stat(script); err != nil || info.Mode()&0o100 == 0 {
			t.Fatalf("script mode = %v, %v", info, err)
		}
	})
}

// The wrapper blocks Git only after the capture has private copies of the working files.
func TestCheckpointTimeoutReuse(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit bool
	}{
		{"Should reuse a completed private tree after cancellation during hashing", false},
		{"Should reject a stale tree when the provider edits files during private hashing", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
				t.Skip("tree reuse requires a file change identity")
			}
			f := newFixture(t)
			f.write("tracked", "original")
			f.commit()
			f.capture("")
			f.write("tracked", "pending")
			git, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			fifo := filepath.Join(dir, "release")
			if err := exec.CommandContext(t.Context(), "mkfifo", fifo).Run(); err != nil {
				t.Fatal(err)
			}
			gate, err := os.OpenFile(fifo, os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := gate.Close(); err != nil {
					t.Error(err)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := f.store.Shutdown(ctx); err != nil {
					t.Error(err)
				}
			})
			wrapper := fmt.Sprintf(`#!/bin/sh
case " $* " in *" hash-object "*)
	if mkdir '%[1]s/entered' 2>/dev/null; then
		read -r value < '%[1]s/release' || exit 1
	fi ;;
esac
exec '%[2]s' "$@"
`, dir, git)
			if err := os.WriteFile(filepath.Join(dir, "git"), []byte(wrapper), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			ref := BaselineRef("session", "expired")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var result CaptureResult
			done := make(chan error, 1)
			opts := CaptureOptions{Timeout: testutil.Scaled(t, 30*time.Second)}
			go func() {
				var captureErr error
				result, captureErr = f.store.CaptureBaseline(ctx, f.root, ref, opts)
				done <- captureErr
			}()
			testutil.Eventually(t, "private hashing to start", 15*time.Second, func() bool {
				_, err := os.Stat(filepath.Join(dir, "entered"))
				return err == nil
			})
			cancel()
			err = testutil.Receive(t, "capture cancellation", 5*time.Second, done)
			if !errors.Is(err, context.Canceled) || result.TreeOID != "" || result.RefName != "" ||
				result.Stats.Tree <= 0 {
				t.Fatalf("canceled capture = %+v, %v", result, err)
			}
			if tc.edit {
				f.write("tracked", "changed")
			}
			if err := f.store.Prune(t.Context(), 0); err != nil {
				t.Fatal(err)
			}
			if _, err := gate.WriteString("continue\n"); err != nil {
				t.Fatal(err)
			}
			f.store.seeds.tasks.Wait()
			shadow := f.store.shadow(f.root).dir
			if got := f.git(shadow, "for-each-ref", ref); got != "" {
				t.Fatalf("a timed capture published a ref: %q", got)
			}
			if scratch, err := filepath.Glob(filepath.Join(shadow, "capture-*")); err != nil || len(scratch) > 0 {
				t.Fatalf("capture files remain: %v, %v", scratch, err)
			}
			// Reuse rejects a file whose last change is too recent to rule out another edit in the same tick.
			testutil.Eventually(t, "the file change time to settle", 5*time.Second, func() bool {
				info, err := os.Lstat(filepath.Join(f.root, "tracked"))
				if err != nil {
					return false
				}
				_, changed := fileutil.ChangeIdentity(info)
				return fileutil.SettledBefore(changed, time.Now())
			})
			next := f.capture("")
			want := "pending"
			if tc.edit {
				want = "changed"
			}
			if next.Stats.Reused == tc.edit || f.git(shadow, "show", next.RefName+":tracked") != want {
				t.Fatalf("later capture returned the wrong tree: %+v", next)
			}
		})
	}
}

// This test measures the Git process output through a wrapper on PATH.
func TestCheckpointAttributeInventory(t *testing.T) {
	t.Run("Should limit attribute output to defined rules in directory order", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the wrapper is a shell script")
		}
		f := newFixture(t)
		for i := range 64 {
			f.write(fmt.Sprintf("dir%02d/file", i), "plain")
		}
		f.write(".gitattributes", "text.txt text eol=crlf\n*.bin -text custom=value\n")
		f.write("text.txt", "original\r\n")
		f.write("raw.bin", "raw")
		f.commit()
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		wrapper := fmt.Sprintf(`#!/bin/sh
case " $* " in *" check-attr "*)
	cat > '%[1]s/input' || exit 1
	'%[2]s' "$@" < '%[1]s/input' > '%[1]s/output' || exit 1
	exec cat '%[1]s/output' ;;
esac
exec '%[2]s' "$@"
`, dir, git)
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte(wrapper), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		base := f.capture("")
		input, err := os.ReadFile(filepath.Join(dir, "input"))
		if err != nil {
			t.Fatal(err)
		}
		names := strings.Split(strings.TrimSuffix(string(input), "\x00"), "\x00")
		if len(names) != 67 || !slices.IsSorted(names) {
			t.Fatalf("unexpected inventory order: %q", names)
		}
		output, err := os.ReadFile(filepath.Join(dir, "output"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(output), "unspecified") {
			t.Fatal("Git emitted records for absent attributes")
		}
		if got := f.git(f.store.shadow(f.root).dir, "show", base.RefName+":text.txt"); got != "original\r" {
			t.Fatalf("checkpoint normalized the original bytes: %q", got)
		}
	})
}

// This test puts a Git wrapper on the process-wide PATH.
func TestCheckpointHeadMovesDuringCapture(t *testing.T) {
	t.Run("Should refuse a baseline when a commit lands before the status", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the wrapper is a shell script")
		}
		f := newFixture(t)
		f.write("a", "old")
		f.commit()
		f.write("a", "edited")
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		wrapper := fmt.Sprintf(`#!/bin/sh
case " $* " in *" --porcelain=v1 "*)
	if mkdir '%[1]s/moved' 2>/dev/null; then
		'%[2]s' -C '%[3]s' commit --quiet --all -m moved || exit 1
	fi ;;
esac
exec '%[2]s' "$@"
`, dir, git, f.root)
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte(wrapper), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		ref := BaselineRef("session", "moved")
		base, err := f.store.CaptureBaseline(t.Context(), f.root, ref, CaptureOptions{})
		if !errors.Is(err, errHeadMoved) || base.TreeOID != "" {
			t.Fatalf("baseline during a commit = %+v, %v", base, err)
		}
		base, err = f.store.CaptureBaseline(t.Context(), f.root, ref, CaptureOptions{})
		if err != nil || base.TreeOID != f.git(f.root, "rev-parse", "HEAD:") {
			t.Fatalf("baseline after the commit = %+v, %v", base, err)
		}
	})
	t.Run("Should refuse a replaced index when HEAD stays fixed", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the wrapper is a shell script")
		}
		f := newFixture(t)
		f.write("tracked", "original")
		f.write("sibling", "before")
		f.commit()
		head := f.git(f.root, "rev-parse", "HEAD")
		f.write("tracked", "staged")
		f.git(f.root, "add", "--", "tracked")
		staged := f.capture("")
		f.write("tracked", "original")
		f.write("sibling", "dirty")
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		// Return the old index records and then replace that index before ls-files exits.
		wrapper := fmt.Sprintf(`#!/bin/sh
case " $* " in *" ls-files --stage "*)
	if mkdir '%[1]s/replaced' 2>/dev/null; then
		'%[2]s' "$@" || exit 1
		exec '%[2]s' -C '%[3]s' add -- tracked
	fi ;;
esac
exec '%[2]s' "$@"
`, dir, git, f.root)
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte(wrapper), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		ref := BaselineRef("session", "index")
		base, err := f.store.CaptureBaseline(t.Context(), f.root, ref, CaptureOptions{})
		if !errors.Is(err, errIndexMoved) || base.TreeOID != "" || base.RefName != "" {
			t.Fatalf("baseline during index replacement = %+v, %v", base, err)
		}
		shadow := f.store.shadow(f.root).dir
		if f.git(f.root, "rev-parse", "HEAD") != head || f.git(shadow, "for-each-ref", ref) != "" ||
			f.git(shadow, "show", staged.RefName+":tracked") != "staged" {
			t.Fatal("index replacement changed HEAD or the saved baseline, or published an inconsistent ref")
		}
		next, err := f.store.CaptureBaseline(t.Context(), f.root, ref, CaptureOptions{})
		if err != nil || next.TreeOID == "" || f.git(shadow, "show", ref+":tracked") != "original" ||
			f.git(shadow, "show", ref+":sibling") != "dirty" {
			t.Fatalf("baseline after index replacement = %+v, %v", next, err)
		}
	})
}

// This test changes the process-wide Git config location.
func TestCheckpointGlobalExcludes(t *testing.T) {
	t.Run("Should reject a global excludes path below a regular file", func(t *testing.T) {
		f := newFixture(t)
		f.write("file", "ordinary file")
		c := checkout{
			source:             gitRepo{excludes: filepath.Join(f.root, "file", "ignore")},
			excludesConfigured: true,
		}
		var rules []string
		if err := c.globalExcludes(&rules); !errors.Is(err, fileutil.ErrNotDirectory) || len(rules) != 0 {
			t.Fatalf("invalid global excludes path produced %v, %v", rules, err)
		}
	})

	setExcludes := func(f fixture, file string) {
		f.t.Helper()
		config := filepath.Join(f.t.TempDir(), "config")
		f.git(f.root, "config", "--file", config, "core.excludesFile", file)
		f.t.Setenv("GIT_CONFIG_GLOBAL", config)
	}
	linked := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	t.Run("Should capture and restore with a linked global excludes file", func(t *testing.T) {
		for _, configured := range []bool{true, false} {
			t.Run(fmt.Sprintf("configured=%t", configured), func(t *testing.T) {
				f := newFixtureWithGlobalExcludes(t)
				f.write("tracked", "base")
				f.commit()
				dotfiles, home := t.TempDir(), t.TempDir()
				rules := filepath.Join(dotfiles, "ignore")
				if err := os.WriteFile(rules, []byte("*.private\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if configured {
					linked(t, rules, filepath.Join(home, "ignore"))
					setExcludes(f, filepath.Join(home, "ignore"))
				} else {
					linked(t, dotfiles, filepath.Join(home, "git"))
					t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
					t.Setenv("XDG_CONFIG_HOME", home)
				}
				f.write("notes.private", "pre-existing")
				base := f.capture("")
				f.write("tracked", "agent")
				f.write("created", "agent")
				if err := os.WriteFile(rules, nil, 0o600); err != nil {
					t.Fatal(err)
				}
				defer f.lock(base)()
				plan := f.plan(base)
				for _, file := range plan.Diff.Files {
					if file.Path == "notes.private" {
						t.Fatalf("previously ignored file in plan = %+v", file)
					}
				}
				if err := os.WriteFile(rules, []byte("*.private\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				f.restore(f.plan(base))
				if f.read("tracked") != "base" || f.read("notes.private") != "pre-existing" {
					t.Fatal("restore did not keep the ignored file or recover the tracked file")
				}
				if _, err := os.Stat(filepath.Join(f.root, "created")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("created file after restore = %v", err)
				}
			})
		}
	})

	t.Run("Should refuse a baseline when the effective excludes are unavailable", func(t *testing.T) {
		for name, target := range map[string]func(t *testing.T, link string) string{
			"dangling link":    func(t *testing.T, _ string) string { return filepath.Join(t.TempDir(), "missing") },
			"link loop":        func(_ *testing.T, link string) string { return link },
			"directory target": func(t *testing.T, _ string) string { return t.TempDir() },
		} {
			for _, configured := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s, configured=%t", name, configured), func(t *testing.T) {
					f := newFixtureWithGlobalExcludes(t)
					f.write("tracked", "base")
					f.commit()
					home := t.TempDir()
					link := filepath.Join(home, "git", "ignore")
					if err := os.Mkdir(filepath.Dir(link), 0o700); err != nil {
						t.Fatal(err)
					}
					linked(t, target(t, link), link)
					if configured {
						setExcludes(f, link)
					} else {
						t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
						t.Setenv("XDG_CONFIG_HOME", home)
					}
					ref := BaselineRef("session", "unsafe")
					base, err := f.store.CaptureBaseline(t.Context(), f.root, ref, CaptureOptions{})
					if err == nil || base.TreeOID != "" || base.RefName != "" {
						t.Fatalf("unsafe baseline = %+v, %v", base, err)
					}
					got := f.git(f.store.shadow(f.root).dir, "for-each-ref", "--format=%(refname)", ref)
					if got != "" {
						t.Fatalf("restore could use a baseline without its excludes: %s", got)
					}
				})
			}
		}
	})

	t.Run("Should capture when a linked config directory has no excludes file", func(t *testing.T) {
		f := newFixtureWithGlobalExcludes(t)
		f.write("tracked", "base")
		f.commit()
		home := t.TempDir()
		linked(t, t.TempDir(), filepath.Join(home, "git"))
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		t.Setenv("XDG_CONFIG_HOME", home)
		f.capture("")
	})

	// Git resolves this link when it reports the path, and it follows the link for its own rules.
	t.Run("Should honor a linked exclude file of the repository", func(t *testing.T) {
		f := newFixture(t)
		f.write("tracked", "base")
		f.commit()
		f.write("notes.private", "private")
		exclude := filepath.Join(f.root, ".git", "info", "exclude")
		if err := os.MkdirAll(filepath.Dir(exclude), 0o700); err != nil {
			t.Fatal(err)
		}
		rules := filepath.Join(t.TempDir(), "rules")
		if err := os.WriteFile(rules, []byte("*.private\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// A Git template can already have created this file.
		if err := os.Remove(exclude); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		linked(t, rules, exclude)
		base := f.capture("")
		if err := os.Remove(exclude); err != nil {
			t.Fatal(err)
		}
		defer f.lock(base)()
		for _, file := range f.plan(base).Diff.Files {
			if file.Path == "notes.private" {
				t.Fatalf("ignored file in plan = %+v", file)
			}
		}
		if names := f.git(
			f.store.shadow(f.root).dir,
			"ls-tree",
			"-r",
			"--name-only",
			base.TreeOID,
		); names != "tracked" {
			t.Fatalf("baseline files = %q, want only the tracked file", names)
		}
	})

	t.Run("Should honor custom global excludes during capture, preview and apply", func(t *testing.T) {
		f := newFixtureWithGlobalExcludes(t)
		f.write("tracked", "before")
		f.commit()
		dir := t.TempDir()
		config := filepath.Join(dir, "config")
		excludes := filepath.Join(dir, "custom-ignore")
		f.git(f.root, "config", "--file", config, "core.excludesFile", excludes)
		t.Setenv("GIT_CONFIG_GLOBAL", config)
		setRule := func(rule string) {
			t.Helper()
			if err := os.WriteFile(excludes, []byte(rule), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		setRule("*.private\n")
		f.write("old.private", "ignored")
		base := f.capture("")
		f.write("new.private", "created")
		f.write("tracked", "manual")
		defer f.lock(base)()
		plan := f.plan(base)
		if len(plan.Diff.Files) != 1 || plan.Diff.Files[0].Path != "tracked" {
			t.Fatalf("global excludes = %+v", plan)
		}
		setRule("tracked\n")
		err := f.store.ApplyChange(t.Context(), f.root, plan.CurrentTreeOID, base.TreeOID, "tracked", ApplyHooks{})
		if !errors.Is(err, ErrSkippedPathConflict) || f.read("tracked") != "manual" {
			t.Fatalf("live exclude guard = %v", err)
		}
		setRule("")
		plan = f.plan(base)
		if plan.SkippedConflict == "" || f.read("new.private") != "created" {
			t.Fatalf("lost baseline excludes = %+v", plan)
		}
		for _, file := range plan.Diff.Files {
			if file.Path != "tracked" {
				t.Fatalf("previously ignored file in plan = %+v", file)
			}
		}
	})
}
