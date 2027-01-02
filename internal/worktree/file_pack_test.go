package worktree

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
)

func packFixture(t *testing.T) (moveFixture, *Service, PackInput) {
	t.Helper()
	f := newMoveFixture(t)
	s := f.service(f.runner, config.DefaultWorktreesConfig())
	t.Cleanup(s.Close)
	return f, s, PackInput{
		CheckoutRoot: f.source,
		WorkingDir:   f.source,
		ProjectRoot:  f.source,
		Commit:       f.git(f.source, "rev-parse", "HEAD"),
		Destination:  filepath.Join(f.root, "in"),
	}
}

func requirePackError(t *testing.T, err error, code string) {
	t.Helper()
	e, ok := errors.AsType[*FileError](err)
	if !ok || e.Code != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

func TestPackFiles(t *testing.T) {
	t.Parallel()
	t.Run("Should reject unsafe inputs and use only committed ignore rules UT-034", func(t *testing.T) {
		t.Parallel()
		f, s, in := packFixture(t)
		for _, name := range []string{"plain", "local", "index-only", ".env.local", "logs/.aws/credentials", "logs/CLAUDE.local.md", "logs/claude.md", "logs/bad/.claude/settings.json", "logs/a/Report.md", "logs/a/report.md"} {
			f.write(f.source, name, "content")
		}
		f.write(f.source, ".git/info/exclude", "local\n")
		f.write(f.source, ".gitignore", "index-only\n")
		f.write(f.source, "logs/ok", "initial")
		if err := os.Link(filepath.Join(f.source, ".env.local"), filepath.Join(f.source, "logs", "alias")); err != nil {
			t.Fatal(err)
		}
		refused := []string{
			"../other",
			filepath.Join(f.root, "outside"),
			".env.local",
			"logs/.aws/credentials",
			"logs/CLAUDE.local.md",
			"logs/claude.md",
			"logs/bad",
			"logs/alias",
		}
		if runtime.GOOS != "windows" {
			for _, name := range []string{"logs/ok", "logs/a"} {
				if err := os.Symlink(filepath.Join(f.source, name), filepath.Join(f.source, name+"-link")); err != nil {
					t.Fatal(err)
				}
			}
			refused = append(refused, "logs/ok-link", "logs/a-link/report.md")
		}
		for _, tc := range []struct {
			paths []string
			code  string
		}{
			{refused, "file_not_allowed"},
			{[]string{"a.txt", "plain", "local", "index-only"}, "file_not_ignored"},
			{[]string{"missing"}, "file_not_found"},
		} {
			for _, name := range tc.paths {
				in.Files = []string{name}
				_, err := s.PackFiles(t.Context(), in)
				requirePackError(t, err, tc.code)
				if !strings.Contains(err.Error(), name) {
					t.Fatalf("missing path %q in %v", name, err)
				}
			}
		}
		in.Files = []string{"logs/a/Report.md", "logs/a/report.md"}
		_, err := s.PackFiles(t.Context(), in)
		requirePackError(t, err, "file_path_conflict")
		in.Files = make([]string, 65)
		_, err = s.PackFiles(t.Context(), in)
		requirePackError(t, err, "files_too_large")
		in.AllowedRoots = []string{filepath.Join(f.source, "other")}
		in.Files = []string{"logs/ok"}
		_, err = s.PackFiles(t.Context(), in)
		requirePackError(t, err, "file_not_allowed")
		if _, err = os.Stat(in.Destination); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("refusal left pack: %v", err)
		}
	})
	t.Run(
		"Should resolve a nested linked checkout before the project root and freeze staged files UT-034",
		func(t *testing.T) {
			t.Parallel()
			f, s, in := packFixture(t)
			f.write(f.source, ".gitignore", "pkg/*.txt\n.compozy/tasks/\n")
			f.git(f.source, "add", ".gitignore")
			f.git(f.source, "commit", "-m", "rules")
			in.Commit = f.git(f.source, "rev-parse", "HEAD")
			in.CheckoutRoot = filepath.Join(f.root, "feature")
			f.git(f.source, "worktree", "add", "--detach", in.CheckoutRoot, in.Commit)
			in.WorkingDir = filepath.Join(in.CheckoutRoot, "pkg")
			f.write(in.CheckoutRoot, "pkg/report.txt", "first")
			f.write(f.source, ".compozy/tasks/export/spec", "spec")
			f.write(f.source, ".compozy/tasks/other", "other")
			f.git(in.CheckoutRoot, "add", "-f", "pkg/report.txt")
			in.Files = []string{"report.txt", "pkg/report.txt", ".compozy/tasks/export"}
			in.HandoffFiles = []string{"report.txt", ".compozy/tasks/other"}
			pack, err := s.PackFiles(t.Context(), in)
			if err != nil || len(pack.Files) != 2 ||
				!slices.Equal(pack.MissingHandoff, []string{".compozy/tasks/other"}) {
				t.Fatal(pack, err)
			}
			f.write(in.CheckoutRoot, "pkg/report.txt", "second")
			f.expectFile(pack.Path, "pkg/report.txt", "first")
			if runtime.GOOS != "windows" {
				for name, want := range map[string]os.FileMode{pack.Path: 0700, filepath.Join(pack.Path, "pkg", "report.txt"): 0600} {
					if info, err := os.Stat(name); err != nil || info.Mode().Perm() != want {
						t.Fatal(name, info, err)
					}
				}
			}
			f.expectFile(pack.Path, ".compozy/tasks/export/spec", "spec")
			f.write(f.source, "pkg/report.txt", "other")
			in.Files = append(in.Files, filepath.Join(f.source, "pkg", "report.txt"))
			_, err = s.PackFiles(t.Context(), in)
			requirePackError(t, err, "file_path_conflict")
		},
	)
	t.Run("Should enforce the exact byte and count limits UT-034", func(t *testing.T) {
		t.Parallel()
		f, s, in := packFixture(t)
		for i := range MaxPackFiles {
			f.write(f.source, fmt.Sprintf("logs/%03d", i), "")
		}
		in.Files = []string{"logs"}
		pack, err := s.PackFiles(t.Context(), in)
		if err != nil || len(pack.Files) != MaxPackFiles {
			t.Fatal(len(pack.Files), err)
		}
		f.write(f.source, "logs/extra", "")
		in.Destination = filepath.Join(f.root, "next")
		_, err = s.PackFiles(t.Context(), in)
		requirePackError(t, err, "files_too_large")
		if !strings.Contains(err.Error(), "501") || !strings.Contains(err.Error(), "500") {
			t.Fatal(err)
		}
		in.Files = []string{"logs/extra"}
		file := filepath.Join(f.source, "logs", "extra")
		if err = os.Truncate(file, MaxPackBytes); err != nil {
			t.Fatal(err)
		}
		pack, err = s.PackFiles(t.Context(), in)
		if err != nil || pack.Files[0].Size != MaxPackBytes {
			t.Fatal(err)
		}
		if err = os.Truncate(file, MaxPackBytes+1); err != nil {
			t.Fatal(err)
		}
		_, err = s.PackFiles(t.Context(), in)
		requirePackError(t, err, "files_too_large")
		if !strings.Contains(err.Error(), "52428801") || !strings.Contains(err.Error(), "52428800") {
			t.Fatal(err)
		}
	})
}

func TestInstallFiles(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve setup files and roll back the entire install on conflict UT-035", func(t *testing.T) {
		t.Parallel()
		f, s, in := packFixture(t)
		f.write(f.source, "logs/one", "one")
		f.write(f.source, "logs/two", "two")
		in.Files = []string{"logs"}
		pack, err := s.PackFiles(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		f.write(f.target, "logs/two", "setup")
		requirePackError(t, s.InstallFiles(t.Context(), f.target, pack), "file_path_conflict")
		if _, err = os.Stat(filepath.Join(f.target, "logs", "one")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		f.expectFile(f.target, "logs/two", "setup")
		f.write(f.target, "logs/two", "two")
		for range 2 {
			if err = s.InstallFiles(t.Context(), f.target, pack); err != nil {
				t.Fatal(err)
			}
		}
		f.expectFile(f.target, "logs/one", "one")
		if got := f.git(f.target, "status", "--porcelain"); got != "" {
			t.Fatal(got)
		}
	})
	t.Run("Should keep a replacement file during rollback after the original closes UT-035", func(t *testing.T) {
		t.Parallel()
		f, s, in := packFixture(t)
		f.write(f.source, "logs/one", "original")
		in.Files = []string{"logs/one"}
		pack, err := s.PackFiles(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		root, err := fileutil.OpenDirectoryForMutation(f.target)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		name := filepath.Join(f.target, "logs", "one")
		original, err := installPackFile(root, pack.Files[0], []byte("original"))
		if err != nil || original == nil {
			t.Fatalf("installPackFile() = %v, %v", original, err)
		}
		if err := os.Rename(name, name+".moved"); err != nil {
			t.Fatal(err)
		}
		f.write(f.target, "logs/one", "replacement")
		err = removeInstalledFile(root, "logs/one", original)
		if !errors.Is(err, fileutil.ErrMoveSourceIdentityChanged) {
			t.Fatal(err)
		}
		f.expectFile(f.target, "logs/one", "replacement")
	})
	t.Run("Should reject tampered packs and a replaced parent UT-035", func(t *testing.T) {
		t.Parallel()
		f, s, in := packFixture(t)
		f.write(f.source, "logs/a", "ok")
		in.Files = []string{"logs/a"}
		pack, err := s.PackFiles(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"../escape", filepath.Join(f.root, "outside"), "logs/.env", "logs/AgEnTs.md", "a.txt", "plain"} {
			bad := pack
			bad.Files = slices.Clone(pack.Files)
			bad.Files[0].Path = name
			bad.Listed = []string{name}
			if err = s.InstallFiles(t.Context(), f.target, bad); err == nil {
				t.Fatal(name)
			}
		}
		if runtime.GOOS != "windows" {
			outside := t.TempDir()
			// Simulate a parent replacement between exclusive creation and the final handle check.
			f.write(f.target, "logs/a", "ok")
			target, err := fileutil.OpenDirectoryForMutation(f.target)
			if err != nil {
				t.Fatal(err)
			}
			defer target.Close()
			created, err := os.Stat(filepath.Join(f.target, "logs", "a"))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Rename(filepath.Join(f.target, "logs"), filepath.Join(f.target, "moved")); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(outside, filepath.Join(f.target, "logs")); err != nil {
				t.Fatal(err)
			}
			requirePackError(t, verifyInstalledFile(target, pack.Files[0], created), "file_not_allowed")
			if err = s.InstallFiles(t.Context(), f.target, pack); err == nil {
				t.Fatal("installed through a link")
			}
			if _, err = os.Stat(filepath.Join(outside, "a")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			if err = os.Remove(filepath.Join(pack.Path, "logs", "a")); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(
				filepath.Join(f.source, "logs", "a"),
				filepath.Join(pack.Path, "logs", "a"),
			); err != nil {
				t.Fatal(err)
			}
			if err = s.InstallFiles(t.Context(), f.source, pack); err == nil {
				t.Fatal("accepted a link in a pack")
			}
		}
	})
	t.Run("Should exclude selected files from copy_list before setup UT-035", func(t *testing.T) {
		t.Parallel()
		f, _, in := packFixture(t)
		f.write(f.target, "logs/task", "private")
		in.Files = []string{"logs/task"}
		in.ProjectRoot = f.target
		cfg := config.DefaultWorktreesConfig()
		cfg.CopyList = []string{"logs/task"}
		cfg.SetupCommand = "test ! -e logs/task"
		if runtime.GOOS == "windows" {
			cfg.SetupCommand = "if (Test-Path logs/task) { exit 1 }"
		}
		s := f.service(f.runner, cfg)
		t.Cleanup(s.Close)
		pack, err := s.PackFiles(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		item, err := s.MaterializeForRun(
			t.Context(),
			f.ws.ID,
			RunWorktreeRequest{
				ProfileID: testWorktreeProfileID,
				RunID:     "sub-files",
				TaskSlug:  "files",
				BaseRef:   in.Commit,
				FilePack:  &pack,
			},
		)
		if err != nil || item.SetupState != SetupOK {
			t.Fatal(item, err)
		}
		if err = s.InstallFiles(t.Context(), item.Path, pack); err != nil {
			t.Fatal(err)
		}
		f.expectFile(item.Path, "logs/task", "private")
	})
}

func TestCollectFiles(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should publish a complete pack after an interrupted write and reject replacement UT-046",
		func(t *testing.T) {
			t.Parallel()
			f, s, in := packFixture(t)
			in.ReturnFiles = []string{"logs"}
			stage := packStagePrefix("files") + strings.Repeat("a", 32)
			f.write(f.root, stage+"/data/logs/first", "one")
			replaced := packStagePrefix("files") + strings.Repeat("b", 32)
			f.write(f.root, replaced, "replacement")
			f.write(f.root, "untouched/keep", "foreign")
			if err := DiscardPackStages(f.root, "files"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(f.root, stage)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("interrupted stage: %v", err)
			}
			f.expectFile(f.root, "untouched/keep", "foreign")
			f.expectFile(f.root, replaced, "replacement")
			f.write(f.source, "logs/first", "one")
			f.write(f.source, "logs/second", "two")
			request := CollectInput{WorktreePath: f.source, Destination: filepath.Join(f.root, "files"),
				Input: FilePack{Commit: in.Commit, ReturnFiles: in.ReturnFiles}}
			got, _, err := s.CollectFiles(t.Context(), request)
			if err != nil || len(got.Files) != 2 {
				t.Fatalf("collected: %+v %v", got, err)
			}
			f.expectFile(got.Path, "logs/second", "two")
			f.write(f.source, "logs/second", "different")
			if _, _, err := s.CollectFiles(t.Context(), request); err == nil {
				t.Fatal("replaced a published result")
			}
			f.expectFile(got.Path, "logs/second", "two")
		},
	)
	t.Run("Should return only requested or changed ignored inputs and report skipped files UT-036", func(t *testing.T) {
		t.Parallel()
		f, s, in := packFixture(t)
		for _, name := range []string{"changed", "same", "committed"} {
			f.write(f.source, "logs/"+name, "before")
		}
		in.Files = []string{"logs"}
		in.ReturnFiles = []string{"logs/out", "missing", "plain", "missing/.env"}
		pack, err := s.PackFiles(t.Context(), in)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.InstallFiles(t.Context(), f.target, pack); err != nil {
			t.Fatal(err)
		}
		f.write(f.target, "logs/changed", "after")
		f.write(f.target, ".gitignore", "plain\n")
		f.write(f.target, "plain", "no")
		for _, name := range []string{"report", ".env.local", "SKILL.md", ".claude/settings.json"} {
			f.write(f.target, "logs/out/"+name, "report")
		}
		if err = os.Link(
			filepath.Join(f.target, "logs", "out", ".env.local"),
			filepath.Join(f.target, "logs", "out", "alias"),
		); err != nil {
			t.Fatal(err)
		}
		f.git(f.target, "add", "-f", "logs/committed")
		f.git(f.target, "-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "-m", "commit input")
		collect := CollectInput{Input: pack, WorktreePath: f.target, Destination: filepath.Join(f.root, "files")}
		out, skipped, err := s.CollectFiles(t.Context(), collect)
		if err != nil || len(out.Files) != 2 {
			t.Fatal(out, skipped, err)
		}
		f.expectFile(out.Path, "logs/changed", "after")
		f.expectFile(out.Path, "logs/out/report", "report")
		f.expectFile(f.source, "logs/changed", "before")
		for _, want := range []SkippedFile{{"logs/out/.env.local", "credential"}, {"logs/out/alias", "link"}, {"logs/out/SKILL.md", "agent_configuration"}, {"logs/out/.claude/settings.json", "agent_configuration"}, {"plain", "not_ignored"}, {"logs/committed", "committed"}} {
			if !slices.Contains(skipped, want) {
				t.Fatalf("missing %v in %v", want, skipped)
			}
		}
		if again, _, err := s.CollectFiles(t.Context(), collect); err != nil || !slices.Equal(again.Files, out.Files) {
			t.Fatal("recovery after a lost terminal write", again, err)
		}
		collect.Destination = filepath.Join(f.root, "oversized")
		if err = os.Truncate(filepath.Join(f.target, "logs", "out", "report"), MaxPackBytes+1); err != nil {
			t.Fatal(err)
		}
		_, _, err = s.CollectFiles(t.Context(), collect)
		requirePackError(t, err, "files_too_large")
		if _, err = os.Stat(collect.Destination); !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	})
}
