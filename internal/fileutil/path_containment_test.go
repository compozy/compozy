package fileutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveExistingPathWithinRoot(t *testing.T) {
	t.Parallel()

	t.Run("Should accept direct and internally linked existing paths", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		target := filepath.Join(root, "target.txt")
		if err := os.WriteFile(target, []byte("ok"), 0o600); err != nil {
			t.Fatalf("WriteFile(target) error = %v", err)
		}
		link := filepath.Join(root, "link.txt")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("Symlink(internal) unavailable: %v", err)
		}

		resolvedRoot, resolvedCandidate, err := ResolveExistingPathWithinRoot(root, link)
		if err != nil {
			t.Fatalf("ResolveExistingPathWithinRoot() error = %v", err)
		}
		wantRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatalf("EvalSymlinks(root) error = %v", err)
		}
		wantCandidate, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatalf("EvalSymlinks(target) error = %v", err)
		}
		if resolvedRoot != wantRoot || resolvedCandidate != wantCandidate {
			t.Fatalf(
				"resolved paths = %q/%q, want %q/%q",
				resolvedRoot,
				resolvedCandidate,
				wantRoot,
				wantCandidate,
			)
		}
	})

	t.Run("Should reject a symlink whose target escapes the root", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.txt")
		if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
			t.Fatalf("WriteFile(outside) error = %v", err)
		}
		link := filepath.Join(root, "escape.txt")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("Symlink(escape) unavailable: %v", err)
		}

		_, resolvedCandidate, err := ResolveExistingPathWithinRoot(root, link)
		if !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("ResolveExistingPathWithinRoot() error = %v, want ErrPathOutsideRoot", err)
		}
		wantCandidate, evalErr := filepath.EvalSymlinks(outside)
		if evalErr != nil {
			t.Fatalf("EvalSymlinks(outside) error = %v", evalErr)
		}
		if resolvedCandidate != wantCandidate {
			t.Fatalf("resolved candidate = %q, want %q", resolvedCandidate, wantCandidate)
		}
	})

	t.Run("Should preserve a missing-path cause", func(t *testing.T) {
		t.Parallel()

		_, _, err := ResolveExistingPathWithinRoot(t.TempDir(), filepath.Join(t.TempDir(), "missing"))
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("ResolveExistingPathWithinRoot() error = %v, want os.ErrNotExist", err)
		}
	})
}

func TestCanonicalExistingDirectory(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve a linked existing directory", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		target := filepath.Join(root, "target")
		if err := os.Mkdir(target, 0o700); err != nil {
			t.Fatalf("Mkdir(target) error = %v", err)
		}
		link := filepath.Join(root, "link")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("Symlink(directory) unavailable: %v", err)
		}

		got, err := CanonicalExistingDirectory(link)
		if err != nil {
			t.Fatalf("CanonicalExistingDirectory() error = %v", err)
		}
		want, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatalf("EvalSymlinks(target) error = %v", err)
		}
		if got != want {
			t.Fatalf("CanonicalExistingDirectory() = %q, want %q", got, want)
		}
	})

	t.Run("Should reject an existing regular file", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(path, []byte("value"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		if _, err := CanonicalExistingDirectory(path); err == nil {
			t.Fatal("CanonicalExistingDirectory() error = nil, want non-directory failure")
		}
	})
}

func TestPathWithinRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	inside := filepath.Join(root, "nested", "value")
	outside := filepath.Join(filepath.Dir(root), filepath.Base(root)+"-outside")
	type containmentCase struct {
		name      string
		root      string
		candidate string
		want      bool
		wantErr   bool
	}
	cases := []containmentCase{
		{name: "Should accept the root", root: root, candidate: root, want: true},
		{name: "Should accept a descendant", root: root, candidate: inside, want: true},
		{name: "Should reject a sibling prefix", root: root, candidate: outside, want: false},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases,
			containmentCase{
				name:      "Should reject a candidate on another drive",
				root:      `D:\Projects`,
				candidate: `C:\Home\profiles\default`,
			},
			containmentCase{
				name:      "Should reject a drive candidate under a UNC root",
				root:      `\\server\share\projects`,
				candidate: `C:\Projects\app`,
			},
			containmentCase{
				name:      "Should reject a candidate on another UNC share",
				root:      `\\server\share\projects`,
				candidate: `\\server\backup\projects\app`,
			},
			containmentCase{
				name:      "Should accept a descendant with a different drive letter case",
				root:      `c:\Projects`,
				candidate: `C:\Projects\app`,
				want:      true,
			},
			containmentCase{
				name:      "Should report an error for an extended drive path",
				root:      `C:\Projects`,
				candidate: `\\?\C:\Projects\app`,
				wantErr:   true,
			},
			containmentCase{
				name:      "Should report an error for an extended UNC path",
				root:      `\\server\share\projects`,
				candidate: `\\?\UNC\server\share\projects\app`,
				wantErr:   true,
			},
			containmentCase{
				name:      "Should report an error for a local device path",
				root:      `\\.\C:\Projects`,
				candidate: `C:\Projects\app`,
				wantErr:   true,
			},
			containmentCase{
				name:      "Should report an error for an NT device path",
				root:      `\??\C:\Projects`,
				candidate: `C:\Projects\app`,
				wantErr:   true,
			},
		)
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			got, err := PathWithinRoot(testCase.root, testCase.candidate)
			if (err != nil) != testCase.wantErr {
				t.Fatalf("PathWithinRoot() error = %v, want error = %t", err, testCase.wantErr)
			}
			if got != testCase.want {
				t.Fatalf("PathWithinRoot() = %t, want %t", got, testCase.want)
			}
		})
	}
}

// Invariant: a path from the file system is literal, so its canonical form opens the same folder.
// Owner: fileutil path containment.
func TestCanonicalPathWithExistingPrefix(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"100% Design", "my%20dir", "%2e%2e", "cafe\u0301"} {
		t.Run("Should resolve the folder named "+name, func(t *testing.T) {
			t.Parallel()

			folder := filepath.Join(t.TempDir(), name)
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatalf("Mkdir() error = %v", err)
			}
			want, err := os.Stat(folder)
			if err != nil {
				t.Fatalf("Stat(folder) error = %v", err)
			}
			missing, err := CanonicalPathWithExistingPrefix(filepath.Join(folder, "missing%20file"))
			if err != nil {
				t.Fatalf("CanonicalPathWithExistingPrefix() error = %v", err)
			}
			got, err := os.Stat(filepath.Dir(missing))
			if err != nil {
				t.Fatalf("Stat(canonical folder) error = %v", err)
			}
			if !os.SameFile(got, want) || filepath.Base(missing) != "missing%20file" {
				t.Fatalf("CanonicalPathWithExistingPrefix() = %q, want a literal path in %q", missing, folder)
			}
		})
	}
}

func TestResolvePathWithinRoot(t *testing.T) {
	t.Parallel()

	t.Run("Should reject targets that escape the root through symlinks", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		outside := t.TempDir()
		linkPath := filepath.Join(root, "escape")
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Fatalf("os.Symlink() error = %v", err)
		}
		outsideSkill := filepath.Join(outside, "SKILL.md")
		if err := os.WriteFile(outsideSkill, []byte("outside"), 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		_, err := ResolvePathWithinRoot(root, filepath.Join(linkPath, "SKILL.md"))
		if !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("ResolvePathWithinRoot() error = %v, want ErrPathOutsideRoot", err)
		}
	})

	t.Run("Should preserve lexical targets that stay within the root", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		targetDir := filepath.Join(root, "review")
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatalf("os.MkdirAll() error = %v", err)
		}
		targetPath := filepath.Join(targetDir, "SKILL.md")
		if err := os.WriteFile(targetPath, []byte("inside"), 0o644); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}

		resolved, err := ResolvePathWithinRoot(root, targetPath)
		if err != nil {
			t.Fatalf("ResolvePathWithinRoot() error = %v", err)
		}
		want, err := filepath.EvalSymlinks(targetPath)
		if err != nil {
			t.Fatalf("EvalSymlinks(target) error = %v", err)
		}
		if got := resolved; got != want {
			t.Fatalf("ResolvePathWithinRoot() = %q, want resolved %q", got, want)
		}
	})

	t.Run("Should allow missing targets beneath the resolved root", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		targetPath := filepath.Join(root, "review", "SKILL.md")

		resolved, err := ResolvePathWithinRoot(root, targetPath)
		if err != nil {
			t.Fatalf("ResolvePathWithinRoot() error = %v", err)
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			t.Fatalf("EvalSymlinks(root) error = %v", err)
		}
		want := filepath.Join(resolvedRoot, "review", "SKILL.md")
		if got := resolved; got != want {
			t.Fatalf("ResolvePathWithinRoot() = %q, want resolved %q", got, want)
		}
	})

	t.Run("Should return the validated canonical target for an internal symlink", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		realDir := filepath.Join(root, "real")
		if err := os.MkdirAll(realDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(real) error = %v", err)
		}
		target := filepath.Join(realDir, "SKILL.md")
		if err := os.WriteFile(target, []byte("inside"), 0o644); err != nil {
			t.Fatalf("WriteFile(target) error = %v", err)
		}
		alias := filepath.Join(root, "alias")
		if err := os.Symlink(realDir, alias); err != nil {
			t.Fatalf("Symlink(alias) error = %v", err)
		}

		resolved, err := ResolvePathWithinRoot(root, filepath.Join(alias, "SKILL.md"))
		if err != nil {
			t.Fatalf("ResolvePathWithinRoot() error = %v", err)
		}
		want, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatalf("EvalSymlinks(target) error = %v", err)
		}
		if resolved != want {
			t.Fatalf("ResolvePathWithinRoot() = %q, want canonical %q", resolved, want)
		}
	})

	t.Run("Should reject blank roots", func(t *testing.T) {
		t.Parallel()

		_, err := ResolvePathWithinRoot("   ", "review/SKILL.md")
		if !errors.Is(err, ErrPathRootRequired) {
			t.Fatalf("ResolvePathWithinRoot() error = %v, want ErrPathRootRequired", err)
		}
	})

	t.Run("Should reject percent-encoded traversal paths", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()

		for _, encoded := range []string{"%2e%2e", "%252e%252e", "%2e%2e%2fsibling", "%zz/%2e%2e"} {
			_, err := ResolvePathWithinRoot(root, filepath.Join(root, encoded, "escape", "SKILL.md"))
			if !errors.Is(err, ErrPathOutsideRoot) {
				t.Fatalf("ResolvePathWithinRoot(%q) error = %v, want ErrPathOutsideRoot", encoded, err)
			}
		}
	})

	t.Run("Should accept a file name with a percent sign", func(t *testing.T) {
		t.Parallel()

		root := filepath.Join(t.TempDir(), "100% Design")
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatalf("Mkdir() error = %v", err)
		}
		target := filepath.Join(root, "report%20final.pdf")
		if err := os.WriteFile(target, []byte("report"), 0o600); err != nil {
			t.Fatalf("WriteFile() error = %v", err)
		}
		resolved, err := ResolvePathWithinRoot(root, target)
		if err != nil {
			t.Fatalf("ResolvePathWithinRoot() error = %v", err)
		}
		want, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatalf("EvalSymlinks(target) error = %v", err)
		}
		if resolved != want {
			t.Fatalf("ResolvePathWithinRoot() = %q, want %q", resolved, want)
		}
	})
}
