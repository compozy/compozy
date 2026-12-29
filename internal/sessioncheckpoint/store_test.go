package sessioncheckpoint

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/testutil"
)

type fixture struct {
	t       *testing.T
	root    string
	store   *Store
	options CaptureOptions
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixtureWithGlobalExcludes(t)
	f.write(".git/test-excludes", "")
	f.git(f.root, "config", "core.excludesFile", filepath.Join(f.root, ".git", "test-excludes"))
	return f
}

func newFixtureWithGlobalExcludes(t *testing.T) fixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t: t, root: root, store: NewStore(filepath.Join(t.TempDir(), "checkpoints"))}
	f.git(root, "init", "--quiet", "--template=", "-b", "main")
	f.git(root, "config", "user.name", "Checkpoint Tests")
	f.git(root, "config", "user.email", "checkpoint@example.test")
	f.git(root, "config", "core.autocrlf", "false")
	return f
}

func (f fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.CommandContext(f.t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(
		testutil.HermeticProcessEnv(nil),
		func(entry string) bool { return strings.HasPrefix(entry, "GIT_") },
	)
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_OPTIONAL_LOCKS=0")
	data, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v failed: %v, %s", args, err, data)
	}
	return strings.TrimSuffix(string(data), "\n")
}

func (f fixture) commit() {
	f.t.Helper()
	f.git(f.root, "add", "--all")
	f.git(f.root, "commit", "--quiet", "-m", "fixture")
}

func (f fixture) write(name, data string) {
	f.t.Helper()
	file := filepath.Join(f.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) read(name string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(name)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}

func (f fixture) remove(name string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.root, filepath.FromSlash(name))); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) capture(subdir string) CaptureResult {
	f.t.Helper()
	ref := BaselineRef("session:one", "msg/one")
	result, err := f.store.CaptureBaseline(f.t.Context(), filepath.Join(f.root, subdir), ref, f.options)
	if err != nil || result.UnavailableReason != "" || result.TreeOID == "" || result.RefName != ref {
		f.t.Fatalf("baseline = %+v, error = %v", result, err)
	}
	return result
}

func (f fixture) incompleteShadow(ctx context.Context) string {
	f.t.Helper()
	if err := ctx.Err(); err != nil {
		f.t.Fatal(err)
	}
	dir := f.store.shadow(f.root).dir
	if err := os.MkdirAll(filepath.Join(dir, "refs", "heads"), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	return dir
}

func (f fixture) lock(base CaptureResult) func() {
	f.t.Helper()
	release, err := f.store.AcquireCheckoutLock(f.t.Context(), base.CheckoutRoot)
	if err != nil {
		f.t.Fatal(err)
	}
	return release
}

func (f fixture) plan(base CaptureResult) RestorePlan {
	f.t.Helper()
	plan, err := f.store.DiffWorkingTreeToBaseline(f.t.Context(), base.CheckoutRoot, base.TreeOID, base.HeadSHA,
		base.SkippedPaths, base.BaselineIgnoreRules, f.options)
	if err != nil {
		f.t.Fatal(err)
	}
	return plan
}

func (f fixture) restore(plan RestorePlan) {
	f.t.Helper()
	if plan.SkippedConflict != "" {
		f.t.Fatalf("unexpected conflict for %q", plan.SkippedConflict)
	}
	if err := f.store.RestoreToBaseline(
		f.t.Context(),
		plan.CheckoutRoot,
		plan.BaselineTreeOID,
		plan.Diff.Files,
	); err != nil {
		f.t.Fatal(err)
	}
}

func TestStore(t *testing.T) {
	t.Parallel()
	t.Run("Should capture a checkpoint after interrupted shadow initialization", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		dir := f.incompleteShadow(t.Context())
		f.write("a", "first")
		f.git(f.root, "add", "a")
		base := f.capture("")
		if got := f.git(dir, "show", base.RefName+":a"); got != "first" {
			t.Fatalf("captured contents = %q", got)
		}
	})

	t.Run("Should keep stage durations when the pin fails and publish only the next capture", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("file", "one")
		f.commit()
		result, err := f.store.CaptureBaseline(t.Context(), f.root, "invalid", CaptureOptions{})
		if err == nil || err.Error() != "checkpoint ref must start with refs/compozy/" ||
			result.TreeOID != "" || result.RefName != "" ||
			result.Stats.Discovery <= 0 || result.Stats.Seed <= 0 || result.Stats.Inventory <= 0 || result.Stats.Pin <= 0 {
			t.Fatalf("failed capture = %+v, %v", result, err)
		}
		f.write("file", "two")
		next := f.capture("")
		if got := f.git(f.store.shadow(f.root).dir, "show", next.RefName+":file"); got != "two" {
			t.Fatalf("published stale contents: %q", got)
		}
	})

	t.Run("Should preserve attribute triples across arbitrary pipe boundaries", func(t *testing.T) {
		t.Parallel()
		out := attributeWriter{verify: make(map[string]bool)}
		data := "a\x00text\x00unset\x00b\x00custom\x00set\x00dir/c\x00working-tree-encoding\x00UTF-16\x00"
		for i := range len(data) {
			if n, err := out.Write([]byte{data[i]}); err != nil || n != 1 {
				t.Fatalf("attribute write = %d, %v", n, err)
			}
		}
		if len(out.verify) != 1 || !out.verify["dir/c"] {
			t.Fatalf("raw byte checks = %v", out.verify)
		}
	})

	t.Run("Should reuse a staged deletion and refresh the tree when the file returns", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("tracked", "original")
		f.write("keep", "untouched")
		f.commit()
		f.remove("tracked")
		f.git(f.root, "add", "-u")
		first := f.capture("")
		next := f.capture("")
		if !next.Stats.Reused || next.TreeOID != first.TreeOID {
			t.Fatalf("the matching index did not reuse the stored tree: %+v", next)
		}
		f.write("tracked", "different")
		replaced := f.capture("")
		if replaced.TreeOID == first.TreeOID || replaced.Stats.Reused {
			t.Fatalf("a new file reused a deleted entry: %+v", replaced)
		}
	})

	t.Run("Should retain only matching bytes when dirty file names and times stay the same", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("src/tracked", "original")
		f.commit()
		f.write("src/tracked", "before")
		f.write("src/new", "first")
		f.write("src/.gitignore", "private/\n")
		f.write("src/private/hidden", "ignored")
		stamp := time.Unix(123456789, 0)
		for _, name := range []string{"src/tracked", "src/new"} {
			if err := os.Chtimes(filepath.Join(f.root, name), stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		before := f.capture("src")
		again := f.capture("src")
		if before.TreeOID != again.TreeOID {
			t.Fatal("an unchanged checkout produced two different trees")
		}
		f.write("src/tracked", "second")
		f.write("src/new", "other")
		for _, name := range []string{"src/tracked", "src/new"} {
			if err := os.Chtimes(filepath.Join(f.root, name), stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		after := f.capture("src")
		dir := f.store.shadow(after.CheckoutRoot).dir
		if after.TreeOID == before.TreeOID || f.git(dir, "show", after.RefName+":tracked") != "second" ||
			f.git(dir, "show", after.RefName+":new") != "other" ||
			strings.Contains(f.git(dir, "ls-tree", "-r", "--name-only", after.TreeOID), "hidden") {
			t.Fatalf("stale or excluded file in %+v", after)
		}
	})

	t.Run("Should seed a clean scoped tree without refreshing the source index or changing refs", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("src/a.txt", "original\n")
		f.write("docs/sibling", "outside\n")
		f.commit()
		f.write("docs/sibling", "unrelated\n")
		f.git(f.root, "config", "status.showUntrackedFiles", "no")
		stamp := time.Unix(123456789, 0)
		if err := os.Chtimes(filepath.Join(f.root, "src", "a.txt"), stamp, stamp); err != nil {
			t.Fatal(err)
		}
		head, index := f.read(".git/HEAD"), f.read(".git/index")
		refs := f.git(f.root, "show-ref")
		status := f.git(f.root, "status", "--porcelain=v1", "-z")
		base := f.capture("src")
		shadow := f.store.shadow(base.CheckoutRoot).dir
		if base.CheckoutRoot != filepath.Join(f.root, "src") ||
			base.TreeOID != f.git(f.root, "rev-parse", "HEAD:src") ||
			f.git(shadow, "rev-parse", base.RefName) != base.TreeOID ||
			f.git(shadow, "ls-tree", "--name-only", base.TreeOID) != "a.txt" {
			t.Fatalf("wrong scope or shadow ref: %+v", base)
		}
		if f.read(".git/HEAD") != head || f.read(".git/index") != index || f.git(f.root, "show-ref") != refs ||
			f.git(f.root, "status", "--porcelain=v1", "-z") != status {
			t.Fatal("source Git state changed")
		}
		f.write("src/untracked file", "small\n")
		after, err := f.store.CaptureAfter(
			t.Context(),
			base.CheckoutRoot,
			AfterRef("session:one", "msg/one"),
			CaptureOptions{},
		)
		if err != nil || after.TreeOID == base.TreeOID ||
			f.git(shadow, "show", after.RefName+":untracked file") != "small" {
			t.Fatalf("capture omitted untracked file: %+v, %v", after, err)
		}
		if err := os.Rename(filepath.Join(f.root, ".git"), filepath.Join(f.root, "source-disabled")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(shadow, "objects", "info", "alternates")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unexpected alternates: %v", err)
		}
		if got := f.git(shadow, "show", base.RefName+":a.txt"); got != "original" {
			t.Fatalf("independent blob = %q", got)
		}
	})

	t.Run("Should distinguish a missing recovery ref from a broken ref", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("tracked", "original")
		base := f.capture("")
		defer f.lock(base)()
		ref := RecoveryRef("session", "request")
		if err := f.store.PinTree(t.Context(), f.root, ref, base.TreeOID); err != nil {
			t.Fatal(err)
		}
		if removed, err := f.store.UnpinRecoveryRef(t.Context(), f.root, ref, base.TreeOID); err != nil || !removed {
			t.Fatalf("valid ref = %t, %v", removed, err)
		}
		if removed, err := f.store.UnpinRecoveryRef(t.Context(), f.root, ref, base.TreeOID); err != nil || removed {
			t.Fatalf("absent ref = %t, %v", removed, err)
		}
		if err := f.store.PinTree(t.Context(), f.root, ref, base.TreeOID); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(f.store.shadow(f.root).dir, filepath.FromSlash(ref))
		if err := os.WriteFile(file, []byte("broken\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		removed, err := f.store.UnpinRecoveryRef(t.Context(), f.root, ref, base.TreeOID)
		if !errors.Is(err, ErrUnreadableRecoveryRef) || removed {
			t.Fatalf("broken ref = %t, %v", removed, err)
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "broken\n" {
			t.Fatalf("ref after failed release = %q, %v", data, err)
		}
	})

	t.Run("Should hash raw identifiers and retain a shared tree and recovery pin through GC", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "first")
		f.commit()
		base := f.capture("")
		recovery := RecoveryRef("session:one", "client:42/path")
		after := AfterRef("session:one", "msg/one")
		if recovery == RecoveryRef("session:one", "client:42") || base.RefName == BaselineRef("session:one", "msg") ||
			!regexp.MustCompile("^refs/compozy/recovery/[a-f0-9]{16}/req-[a-f0-9]{16}$").MatchString(recovery) ||
			!regexp.MustCompile("^refs/compozy/sessions/[a-f0-9]{16}/msg-[a-f0-9]{16}/baseline$").
				MatchString(base.RefName) {
			t.Fatal("refs contain raw IDs or collide")
		}
		for _, ref := range []string{"refs/heads/main", "refs/compozy/../unsafe", "refs/compozy/client:42"} {
			if err := ValidateRef(t.Context(), ref); err == nil {
				t.Fatalf("accepted %q", ref)
			}
		}
		for _, ref := range []string{recovery, after} {
			if err := f.store.PinTree(t.Context(), f.root, ref, base.TreeOID); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.store.UnpinRefs(t.Context(), f.root, []string{base.RefName, base.RefName, after}); err != nil {
			t.Fatal(err)
		}
		if err := f.store.Prune(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
		shadow := f.store.shadow(f.root).dir
		if refs := f.git(shadow, "for-each-ref", "--format=%(refname)"); refs != recovery ||
			f.git(shadow, "show", recovery+":a") != "first" {
			t.Fatalf("unexpected pins: %q", refs)
		}
		if err := f.store.UnpinRefs(t.Context(), f.root, []string{recovery}); err != nil {
			t.Fatal(err)
		}
		if refs := f.git(shadow, "for-each-ref"); refs != "" {
			t.Fatalf("unexpected remaining refs: %s", refs)
		}
	})

	t.Run(
		"Should capture working bytes across staged and unstaged changes without running repository programs",
		func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("a", "original")
			f.commit()
			f.write("a", "staged")
			f.git(f.root, "add", "a")
			f.write("a", "unstaged\n")
			marker := testutil.ConfigureGitReadMarkers(t, f.root)
			index := f.read(".git/index")
			base := f.capture("")
			if f.git(f.store.shadow(f.root).dir, "show", base.RefName+":a") != "unstaged" ||
				index != f.read(".git/index") {
				t.Fatal("capture changed the index or missed working bytes")
			}
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("repository program ran: %v", err)
			}
		},
	)

	t.Run("Should capture same-size edits that Git misses when it ignores ctime", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.git(f.root, "config", "core.trustctime", "false")
		stamp := time.Unix(123456789, 0)
		write := func(data string) {
			t.Helper()
			f.write("a", data)
			if err := os.Chtimes(filepath.Join(f.root, "a"), stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
		write("before")
		f.commit()
		write("edited")
		if status := f.git(f.root, "status", "--porcelain=v1"); status != "" {
			t.Fatalf("expected a clean Git status, got %q", status)
		}
		base := f.capture("")
		if got := f.git(f.store.shadow(f.root).dir, "show", base.RefName+":a"); got != "edited" {
			t.Fatalf("captured stale index bytes = %q", got)
		}
	})

	t.Run("Should capture a regular symlink placeholder when Git disables symlinks", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.git(f.root, "config", "core.symlinks", "false")
		f.write("link", "target")
		f.git(f.root, "add", "link")
		oid := f.git(f.root, "rev-parse", ":link")
		f.git(f.root, "update-index", "--cacheinfo", symlink+","+oid+",link")
		f.git(f.root, "commit", "--quiet", "-m", "link placeholder")
		base := f.capture("")
		entry := f.git(f.store.shadow(f.root).dir, "ls-tree", base.TreeOID, "link")
		if !strings.HasPrefix(entry, regular+" blob "+oid) {
			t.Fatalf("placeholder tree entry = %q", entry)
		}
	})

	t.Run("Should return the Git error for malformed checkout configuration", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write(".git/config", "[broken\n")
		got, err := f.store.CaptureBaseline(t.Context(), f.root, BaselineRef("s", "m"), CaptureOptions{})
		if !exited(err, 128) || got.UnavailableReason != "" || got.RefName != "" || got.TreeOID != "" {
			t.Fatalf("malformed Git configuration = %+v, %v", got, err)
		}
	})

	t.Run("Should preserve original line endings when Git reports a clean normalized tree", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write(".gitattributes", "*.txt text eol=crlf\n")
		f.write("file.txt", "before\r\n")
		f.commit()
		base := f.capture("")
		if base.TreeOID == f.git(f.root, "rev-parse", "HEAD^{tree}") {
			t.Fatal("capture lost CRLF bytes")
		}
		f.write("file.txt", "after\r\n")
		defer f.lock(base)()
		f.restore(f.plan(base))
		if got := f.read("file.txt"); got != "before\r\n" {
			t.Fatalf("restored bytes = %q", got)
		}
	})

	t.Run("Should decline broad directories and a non Git checkout", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ dir, want string }{
			{home, broadDirectory}, {filepath.VolumeName(home) + string(filepath.Separator), broadDirectory},
			{filepath.Dir(f.store.dir), broadDirectory}, {"@user", broadDirectory}, {t.TempDir(), notGit},
		} {
			got, err := f.store.CaptureBaseline(t.Context(), tc.dir, BaselineRef("s", "m"), CaptureOptions{})
			if err != nil || got.UnavailableReason != tc.want || got.RefName != "" || got.TreeOID != "" {
				t.Fatalf("capture %q = %+v, %v", tc.dir, got, err)
			}
		}
	})

	t.Run("Should restore only the confirmed paths and report action direction and numstat", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a.txt", "old\n")
		f.write("c.txt", "lost\n")
		f.write(".gitignore", ".env\n")
		f.write(".env", "hidden")
		f.commit()
		base := f.capture("")
		f.write("a.txt", "new\nsecond\n")
		f.write("b.txt", "added\n")
		f.remove("c.txt")
		f.write(".env", "new hidden")
		after, err := f.store.CaptureAfter(t.Context(), f.root, AfterRef("s", "m"), CaptureOptions{})
		if err != nil {
			t.Fatal(err)
		}
		stats, err := f.store.DiffTrees(t.Context(), f.root, base.TreeOID, after.TreeOID)
		if err != nil || stats.FilesChanged != 3 || stats.Insertions != 3 || stats.Deletions != 2 {
			t.Fatalf("turn stats = %+v, %v", stats, err)
		}
		defer f.lock(base)()
		plan := f.plan(base)
		if plan.Diff.FilesChanged != 3 || plan.Diff.Insertions != 2 || plan.Diff.Deletions != 3 ||
			plan.CurrentTreeOID != after.TreeOID {
			t.Fatalf("restore stats = %+v", plan)
		}
		for i, action := range []FileChangeAction{FileActionModified, FileActionDeleted, FileActionCreated} {
			file := plan.Diff.Files[i]
			if file.Path != []string{"a.txt", "b.txt", "c.txt"}[i] || file.Action != action {
				t.Fatalf("unexpected action: %+v", file)
			}
		}
		if !strings.HasPrefix(plan.Digest, "sha256:") || plan.Digest != f.plan(base).Digest {
			t.Fatal("unstable plan digest")
		}
		f.write("a.txt", "manual edit\n")
		if plan.Digest == f.plan(base).Digest {
			t.Fatal("digest omitted a manual edit")
		}
		f.write("a.txt", "new\nsecond\n")
		f.restore(plan)
		if f.read("a.txt") != "old\n" || f.read("c.txt") != "lost\n" || f.read(".env") != "new hidden" {
			t.Fatal("incorrect restore")
		}
		if _, err := os.Stat(filepath.Join(f.root, "b.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("created file remains: %v", err)
		}
	})

	t.Run("Should apply only positive limits to concurrent captures", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			limit int
			want  int64
		}{{-1, 4}, {0, 4}, {1, 1}, {6, 6}} {
			s := NewStore(t.TempDir(), WithCaptureConcurrency(tc.limit))
			if !s.captureSlots.TryAcquire(tc.want) || s.captureSlots.TryAcquire(1) {
				t.Fatalf("capture limit %d did not provide exactly %d slots", tc.limit, tc.want)
			}
			s.captureSlots.Release(tc.want)
		}
	})

	t.Run("Should measure only time spent waiting for another capture", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			s := NewStore(t.TempDir(), WithCaptureConcurrency(1))
			if wait, err := s.acquireCaptureSlot(t.Context()); err != nil || wait != 0 {
				t.Fatalf("uncontended admission took %v, error %v", wait, err)
			}
			const delay = 4700 * time.Millisecond
			timer := time.AfterFunc(delay, func() { s.captureSlots.Release(1) })
			defer timer.Stop()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			wait, err := s.acquireCaptureSlot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer s.captureSlots.Release(1)
			if wait != delay || ctx.Err() != nil {
				t.Fatalf("admission took %v, error %v", wait, ctx.Err())
			}
		})
	})

	t.Run("Should bound capture queue time and release the checkout after a timeout", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "unborn")
		synctest.Test(t, func(t *testing.T) {
			if !f.store.captureSlots.TryAcquire(defaultCaptureConcurrency) {
				t.Fatal("capture slots are busy")
			}
			defer f.store.captureSlots.Release(defaultCaptureConcurrency)
			const budget = time.Second
			result, err := f.store.CaptureAfter(
				t.Context(),
				f.root,
				AfterRef("s", "m"),
				CaptureOptions{Timeout: budget},
			)
			if !errors.Is(err, context.DeadlineExceeded) ||
				!strings.Contains(err.Error(), "wait for checkpoint capture admission") {
				t.Fatalf("capture admission error = %v, want a wrapped deadline", err)
			}
			if result.RefName != "" || !result.Stats.QueueExpired ||
				result.Stats.Queue != budget || result.Stats.Lock != budget {
				t.Fatalf("queued capture = %+v, %v", result, err)
			}
			if _, err := os.Stat(filepath.Join(f.store.shadow(f.root).dir, "HEAD")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a queued capture initialized the shadow: %v", err)
			}
		})
		if next := f.capture(""); next.Stats.Queue != 0 || next.Stats.QueueExpired {
			t.Fatalf("uncontended capture reported a wait: %+v", next.Stats)
		}
		if !f.store.captureSlots.TryAcquire(defaultCaptureConcurrency) {
			t.Fatal("the completed capture kept a slot")
		}
		f.store.captureSlots.Release(defaultCaptureConcurrency)
	})

	t.Run(
		"Should include checkout lock contention in the deadline and release it without lock files",
		func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("a", "unborn")
			release, err := f.store.AcquireCheckoutLock(t.Context(), f.root)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.store.CaptureBaseline(
				t.Context(),
				f.root,
				BaselineRef("s", "m"),
				CaptureOptions{Timeout: 20 * time.Millisecond},
			)
			release()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("capture error = %v", err)
			}
			if matches, err := filepath.Glob(
				filepath.Join(f.store.shadow(f.root).dir, "*.lock"),
			); err != nil ||
				len(matches) != 0 {
				t.Fatalf("lock files = %v, %v", matches, err)
			}
			if base := f.capture(""); base.HeadSHA != "" {
				t.Fatalf("unexpected unborn HEAD: %s", base.HeadSHA)
			}
		},
	)

	t.Run("Should leave HEAD and the user index at the new commit", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "before")
		f.commit()
		base := f.capture("")
		f.write("a", "committed")
		f.commit()
		head, index := f.git(f.root, "rev-parse", "HEAD"), f.read(".git/index")
		defer f.lock(base)()
		plan := f.plan(base)
		if plan.CurrentHeadSHA != head || plan.CurrentHeadSHA == base.HeadSHA {
			t.Fatalf("HEAD = %s", plan.CurrentHeadSHA)
		}
		f.restore(plan)
		if f.read("a") != "before" || f.git(f.root, "rev-parse", "HEAD") != head || f.read(".git/index") != index {
			t.Fatal("restore moved HEAD, modified the index or failed to restore the working tree")
		}
	})

	t.Run("Should report only new directories for compensation after a partial restore", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("keep/new/deep/file", "original")
		f.write("z", "original")
		f.commit()
		base := f.capture("")
		f.remove("keep/new/deep/file")
		f.remove("keep/new/deep")
		f.remove("keep/new")
		f.write("z", "edited")
		defer f.lock(base)()
		plan := f.plan(base)
		f.write("z", "concurrent")
		err := f.store.RestoreToBaseline(t.Context(), f.root, base.TreeOID, plan.Diff.Files)
		failure, ok := errors.AsType[*ApplyError](err)
		if !ok || !errors.Is(err, ErrPreimageChanged) ||
			!slices.Equal(failure.AppliedPaths, []string{"keep/new/deep/file"}) ||
			!slices.Equal(failure.CreatedDirectories, []string{"keep/new", "keep/new/deep"}) {
			t.Fatalf("partial restore = %+v", failure)
		}
		if err := f.store.ApplyChange(t.Context(), f.root, base.TreeOID, plan.CurrentTreeOID,
			failure.AppliedPaths[0], ApplyHooks{}); err != nil {
			t.Fatal(err)
		}
		f.write("keep/new/deep/other", "concurrent")
		err = RemoveCreatedDirectories(t.Context(), f.root, failure.CreatedDirectories)
		if !errors.Is(err, syscall.ENOTEMPTY) && !errors.Is(err, os.ErrExist) ||
			f.read("keep/new/deep/other") != "concurrent" {
			t.Fatalf("cleanup of a nonempty directory = %v", err)
		}
		f.remove("keep/new/deep/other")
		if err := RemoveCreatedDirectories(t.Context(), f.root, failure.CreatedDirectories); err != nil {
			t.Fatal(err)
		}
		if entries, err := os.ReadDir(filepath.Join(f.root, "keep")); err != nil || len(entries) != 0 {
			t.Fatalf("original directory = %v, %v", entries, err)
		}
	})

	t.Run("Should report exactly the files written before a read only directory fails", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "base")
		f.write("z/b", "base")
		f.commit()
		base := f.capture("")
		f.write("a", "edited")
		f.write("z/b", "edited")
		defer f.lock(base)()
		plan := f.plan(base)
		if err := f.store.PinTree(t.Context(), f.root, RecoveryRef("s", "req"), plan.CurrentTreeOID); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(f.root, "z")
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Errorf("restore mode: %v", err)
			}
		})
		wantErr := os.ErrPermission
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			f.write("z/b", "manual edit")
			wantErr = ErrPreimageChanged
		}
		err := f.store.RestoreToBaseline(t.Context(), f.root, base.TreeOID, plan.Diff.Files)
		failure, ok := errors.AsType[*ApplyError](err)
		if !ok || !errors.Is(err, wantErr) || !slices.Equal(failure.AppliedPaths, []string{"a"}) ||
			f.read("a") != "base" ||
			f.read("z/b") == "base" {
			t.Fatalf("partial restore = %+v", failure)
		}
		if err := f.store.ApplyChange(
			t.Context(),
			f.root,
			base.TreeOID,
			plan.CurrentTreeOID,
			"a",
			ApplyHooks{},
		); err != nil {
			t.Fatal(err)
		}
		if f.read("a") != "edited" {
			t.Fatal("compensation missed the applied path")
		}
	})
}

func TestSeed(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the resolved Git path and each argument under the disk policy", func(t *testing.T) {
		t.Parallel()
		git := filepath.Join(t.TempDir(), "custom git")
		cmd := exec.CommandContext(t.Context(), git, "index-pack", "--stdin", "pack file")
		lowerSeedDiskPriority(cmd)
		want := []string{git, "index-pack", "--stdin", "pack file"}
		const policy = "/usr/sbin/taskpolicy"
		if _, err := exec.LookPath(policy); err == nil && runtime.GOOS == "darwin" {
			want = append([]string{policy, "-d", "throttle"}, want...)
		}
		if cmd.Path != want[0] || !slices.Equal(cmd.Args, want) {
			t.Fatalf("command = %s %q, want %q", cmd.Path, cmd.Args, want)
		}
	})
	// Git compares whole seconds, so an object of the present second does not expire.
	expire := func(t *testing.T, dir string) {
		t.Helper()
		packs, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "*"))
		if err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		for _, file := range packs {
			if err := os.Chtimes(file, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	capture := func(f fixture, root string) (CaptureResult, error) {
		return f.store.CaptureBaseline(f.t.Context(), root, BaselineRef("session:one", "msg/one"), CaptureOptions{})
	}
	t.Run(
		"Should degrade while another import runs and serve the next capture from the queued seed",
		func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("a", "original")
			f.commit()
			f.store.seeds.slot <- struct{}{}
			for range 2 {
				if result, err := capture(f, f.root); !errors.Is(err, errSeedPending) ||
					!errors.Is(err, context.DeadlineExceeded) || result.TreeOID != "" {
					t.Fatalf("capture during an import = %+v, %v", result, err)
				}
			}
			if n := len(f.store.seeds.runs); n != 1 {
				t.Fatalf("queued imports = %d", n)
			}
			<-f.store.seeds.slot
			f.store.seeds.tasks.Wait()
			shadow := f.store.shadow(f.root)
			if !shadow.hasTree(t.Context(), f.git(f.root, "rev-parse", "HEAD:")) {
				t.Fatal("the queued seed did not import the source tree")
			}
			f.capture("")
		},
	)

	t.Run("Should seed both checkouts while a private tree write occupies its own slot", func(t *testing.T) {
		t.Parallel()
		first, second := newFixture(t), newFixture(t)
		first.write("a", "initial")
		first.commit()
		first.capture("")
		first.write("a", "new head")
		first.commit()
		second.write("b", "other checkout")
		second.commit()

		dir := first.store.shadow(first.root).dir
		done := first.store.seeds.startTree(dir, func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		if done == nil {
			t.Fatal("private write did not start")
		}
		t.Cleanup(func() {
			if err := first.store.Shutdown(testutil.Context(t)); err != nil {
				t.Error(err)
			}
			err := testutil.Receive(t, "private write shutdown", time.Second, done)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("private write after shutdown = %v", err)
			}
		})
		if first.store.seeds.startTree(first.store.shadow(second.root).dir, func(context.Context) error {
			return nil
		}) != nil {
			t.Fatal("a second background write used the occupied slot")
		}
		for _, root := range []string{second.root, first.root} {
			result, err := capture(first, root)
			if err != nil || result.TreeOID != first.git(root, "rev-parse", "HEAD:") {
				t.Fatalf("capture during private write = %+v, %v", result, err)
			}
		}
		if !first.store.seeds.active(dir) {
			t.Fatal("seed completion removed the private write from GC protection")
		}
	})

	t.Run("Should back off after a failure and cancel an import on shutdown", func(t *testing.T) {
		t.Parallel()
		store := NewStore(t.TempDir())
		failed := errors.New("import failed")
		run := store.seeds.start("a", func(context.Context) error { return failed })
		<-run.done
		if !errors.Is(run.err, failed) || store.seeds.start("a", func(context.Context) error { return nil }) != nil {
			t.Fatalf("a failed import restarted at once: %v", run.err)
		}
		run = store.seeds.start("b", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
		if err := store.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if <-run.done; !errors.Is(run.err, context.Canceled) {
			t.Fatalf("import after shutdown = %v", run.err)
		}
		if store.seeds.start("c", func(context.Context) error { return nil }) != nil {
			t.Fatal("an import started after shutdown")
		}
	})

	t.Run("Should share one complete pack between worktrees until both release it", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "original")
		f.write("dir/b", "stable")
		f.commit()
		sibling := filepath.Join(t.TempDir(), "sibling")
		f.git(f.root, "worktree", "add", "--quiet", "-b", "sibling", sibling)
		sibling, err := filepath.EvalSymlinks(sibling)
		if err != nil {
			t.Fatal(err)
		}
		f.capture("")
		if err := os.WriteFile(filepath.Join(sibling, "a"), []byte("sibling"), 0o600); err != nil {
			t.Fatal(err)
		}
		f.git(sibling, "commit", "--quiet", "--all", "-m", "sibling")
		result, err := capture(f, sibling)
		if err != nil || result.TreeOID != f.git(sibling, "rev-parse", "HEAD:") {
			t.Fatalf("sibling capture = %+v, %v", result, err)
		}
		first, second := f.store.shadow(f.root).dir, f.store.shadow(sibling).dir
		record, ok := readSeedRecord(second)
		if !ok || record.Last != result.TreeOID {
			t.Fatalf("sibling record = %+v, %t", record, ok)
		}
		var packs [2]os.FileInfo
		for i, dir := range []string{first, second} {
			if packs[i], err = os.Stat(packFile(dir, record.Pack, ".pack")); err != nil {
				t.Fatal(err)
			}
		}
		if !os.SameFile(packs[0], packs[1]) {
			t.Fatal("the sibling worktree copied the complete pack")
		}
		expire(t, first)
		// Collection of one shadow must not reach the objects of the other.
		if err := f.store.UnpinRefs(t.Context(), f.root, []string{result.RefName}); err != nil {
			t.Fatal(err)
		}
		if err := f.store.Prune(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
		if left, err := filepath.Glob(filepath.Join(first, "objects", "pack", "*")); err != nil || len(left) != 0 {
			t.Fatalf("released seed = %v, %v", left, err)
		}
		if err := os.Rename(filepath.Join(f.root, ".git"), filepath.Join(f.root, "source-disabled")); err != nil {
			t.Fatal(err)
		}
		if f.git(second, "show", result.RefName+":a") != "sibling" ||
			f.git(second, "show", result.RefName+":dir/b") != "stable" {
			t.Fatal("the sibling checkpoint lost objects")
		}
	})

	t.Run("Should expire an unused complete pack after an earlier collection", func(t *testing.T) {
		t.Parallel()
		// The helper expire makes the files one hour old.
		const retention = 30 * time.Minute
		for name, stopped := range map[string]bool{
			"Should expire it when the retention ends":               false,
			"Should expire it after a stop between the two removals": true,
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newFixture(t)
				f.write("a", "original")
				f.commit()
				base := f.capture("")
				dir := f.store.shadow(f.root).dir
				record, ok := readSeedRecord(dir)
				if !ok {
					t.Fatal("the capture has no seed record")
				}
				if err := f.store.UnpinRefs(t.Context(), f.root, []string{base.RefName}); err != nil {
					t.Fatal(err)
				}
				if err := f.store.Prune(t.Context(), retention); err != nil {
					t.Fatal(err)
				}
				for _, file := range []string{filepath.Join(dir, gcRecordFile), packFile(dir, record.Pack, ".keep")} {
					if _, err := os.Stat(file); err != nil {
						t.Fatalf("first collection: %v", err)
					}
				}
				expire(t, dir)
				seed, old := filepath.Join(dir, seedRecordFile), time.Now().Add(-time.Hour)
				if err := os.Chtimes(seed, old, old); err != nil {
					t.Fatal(err)
				}
				if stopped {
					if err := os.Remove(seed); err != nil {
						t.Fatal(err)
					}
				}
				if err := f.store.Prune(t.Context(), retention); err != nil {
					t.Fatal(err)
				}
				left, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "*"))
				if err != nil || len(left) != 0 {
					t.Fatalf("unused pack = %v, %v", left, err)
				}
			})
		}
	})

	t.Run("Should not collect a shadow while an import uses its objects", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "original")
		f.commit()
		base := f.capture("")
		dir := f.store.shadow(f.root).dir
		if err := f.store.UnpinRefs(t.Context(), f.root, []string{base.RefName}); err != nil {
			t.Fatal(err)
		}
		expire(t, dir)
		finish := make(chan struct{})
		run := f.store.seeds.start(dir, func(context.Context) error { <-finish; return nil })
		if err := f.store.Prune(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
		kept := f.store.shadow(f.root).hasTree(t.Context(), base.TreeOID)
		close(finish)
		<-run.done
		if !kept {
			t.Fatal("collection removed objects during an import")
		}
		if err := f.store.Prune(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
		if f.store.shadow(f.root).hasTree(t.Context(), base.TreeOID) {
			t.Fatal("collection kept unused objects after the import")
		}
	})

	t.Run("Should skip collection when the shadow object directory is missing", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		dir := f.incompleteShadow(t.Context())
		if err := f.store.Prune(t.Context(), 0); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, "objects")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("pruned shadow objects: %v", err)
		}
	})

	t.Run("Should report object directory read failures during collection", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		objects := filepath.Join(f.incompleteShadow(t.Context()), "objects")
		if err := os.WriteFile(objects, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		err := f.store.Prune(t.Context(), 0)
		pathErr, ok := errors.AsType[*os.PathError](err)
		if !ok || pathErr.Path != objects || errors.Is(err, os.ErrNotExist) {
			t.Fatalf("object directory read error = %v", err)
		}
	})

	t.Run("Should collect abandoned capture files after a restart", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "original")
		f.commit()
		f.capture("")
		dir := f.store.shadow(f.root).dir
		scratch, err := os.MkdirTemp(dir, captureScratch)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(scratch, "0"), []byte("private copy"), 0o600); err != nil {
			t.Fatal(err)
		}
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if err := removeAbandonedCaptures(canceled, dir); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled cleanup = %v", err)
		}
		if _, err := os.Stat(filepath.Join(scratch, "0")); err != nil {
			t.Fatalf("canceled cleanup removed a private file: %v", err)
		}
		reopened := NewStore(f.store.dir)
		if err := reopened.Prune(t.Context(), 24*time.Hour); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(scratch); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("abandoned capture survived the sweep: %v", err)
		}
	})

	t.Run("Should collect a shadow again only after a change", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.write("a", "original")
		f.commit()
		base := f.capture("")
		file := filepath.Join(f.store.shadow(f.root).dir, gcRecordFile)
		stamp := time.Unix(123456789, 0)
		collect := func() bool {
			t.Helper()
			if err := f.store.Prune(t.Context(), 14*24*time.Hour); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(file, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			return !info.ModTime().Equal(stamp)
		}
		if !collect() || collect() {
			t.Fatal("an unchanged shadow was collected again")
		}
		f.write("a", "edited")
		if f.capture("").TreeOID == base.TreeOID || !collect() || collect() {
			t.Fatal("a new object did not start one collection")
		}
		if err := f.store.UnpinRefs(t.Context(), f.root, []string{base.RefName}); err != nil {
			t.Fatal(err)
		}
		if !collect() {
			t.Fatal("a released ref did not start a collection")
		}
	})
}
