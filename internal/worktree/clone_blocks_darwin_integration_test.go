//go:build integration && darwin

package worktree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

func TestCloneCheckoutSharesBlocks(t *testing.T) {
	t.Parallel()
	t.Run("Should share APFS blocks and isolate later writes", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		f.service.cloneFile = cloneFile
		content := make([]byte, 64<<20)
		for i := range content {
			content[i] = byte(i*31 + 17)
		}
		source := filepath.Join(f.workspace.Root, "large")
		if err := os.WriteFile(source, content, 0o644); err != nil {
			t.Fatal(err)
		}
		f.git(f.workspace.Root, "add", "large")
		f.git(f.workspace.Root, "commit", "-m", "large clone")
		item := createCloneFixture(t, f, "Blocks", f.workspace.Root)
		target := filepath.Join(item.Path, "large")
		private, err := clonePrivateSize(target)
		if err != nil {
			t.Fatal(err)
		}
		if private > 1<<20 {
			t.Fatalf("private bytes=%d logs=%s", private, logs.String())
		}
		file, err := os.OpenFile(target, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := file.WriteAt([]byte("changed"), 0)
		closeErr := file.Close()
		if writeErr != nil || closeErr != nil {
			t.Fatalf("write=%v close=%v", writeErr, closeErr)
		}
		original, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if string(original) != string(content) {
			t.Fatal("donor changed")
		}
	})
	t.Run("Should share an ordinary checkout without transferring donor attributes", func(t *testing.T) {
		t.Parallel()
		f, logs := newCloneIntegrationFixture(t)
		f.service.cloneFile = cloneFile
		donor := filepath.Join(t.TempDir(), "donor")
		f.git(f.workspace.Root, "worktree", "add", "-b", "donor", donor, "main")
		data := bytes.Repeat([]byte("shared01"), 1<<20)
		source := filepath.Join(donor, "shared")
		if err := os.WriteFile(source, data, 0o644); err != nil {
			t.Fatal(err)
		}
		f.git(donor, "add", "shared")
		f.git(donor, "commit", "-m", "shared file")
		const attribute = "com.compozy.test"
		tagged := filepath.Join(donor, "README.md")
		if err := unix.Setxattr(tagged, attribute, []byte("private"), 0); err != nil {
			t.Fatal(err)
		}
		item := createAtCommit(t, f, "ordinary", "donor")
		requireNearest(t, logs, item.ID, 0, 1)
		target := filepath.Join(item.Path, "shared")
		private, err := clonePrivateSize(target)
		if err != nil || private > 1<<20 {
			t.Fatalf("private bytes=%d error=%v", private, err)
		}
		if _, err := unix.Getxattr(
			filepath.Join(item.Path, "README.md"),
			attribute,
			nil,
		); !errors.Is(
			err,
			unix.ENOATTR,
		) {
			t.Fatalf("target attribute error=%v", err)
		}
		if _, err := unix.Getxattr(tagged, attribute, nil); err != nil {
			t.Fatalf("source attribute: %v", err)
		}
		if status := f.git(item.Path, "status", "--porcelain"); status != "" {
			t.Fatal(status)
		}
		file, err := os.OpenFile(target, os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := file.WriteAt([]byte("changed!"), 0)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			t.Fatal(err)
		}
		original, err := os.ReadFile(source)
		if err != nil || !bytes.Equal(original, data) {
			t.Fatalf("donor changed: %v", err)
		}
		f.git(f.workspace.Root, "worktree", "remove", donor)
		copy(data, "changed!")
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("ordinary checkout lost data: %v", err)
		}
		assertFileContent(t, filepath.Join(item.Path, "README.md"), "initial\n")
		assertFileContent(t, filepath.Join(item.Path, ".gitignore"), ".env\n.setup-marker\n")
	})
	t.Run("Should match Git for case colliding index paths", testCloneCaseCollision)
	t.Run("Should leave append only files to Git", func(t *testing.T) {
		testCloneFileFlag(t, unix.UF_APPEND)
	})
	t.Run("Should leave hidden files to Git", func(t *testing.T) {
		testCloneFileFlag(t, unix.UF_HIDDEN)
	})
	t.Run("Should find normalization collisions on a volume that keeps case", func(t *testing.T) {
		t.Parallel()
		// The directory has no ".git" file, so ".GIT" is absent as on a volume that keeps case.
		target := t.TempDir()
		if !clonePathsCollide(t.Context(), target, []indexEntry{{path: "caf\u00e9/child"}, {path: "cafe\u0301"}}) {
			t.Fatal("normalization collision not found")
		}
		if clonePathsCollide(
			t.Context(),
			target,
			[]indexEntry{{path: "nested/one"}, {path: "nested/two"}, {path: "other"}},
		) {
			t.Fatal("collision found for different names")
		}
	})

}

func clonePrivateSize(path string) (uint64, error) {
	name, err := unix.BytePtrFromString(path)
	if err != nil {
		return 0, err
	}
	attrs := struct {
		Count                                 uint16
		Reserved                              uint16
		Common, Volume, Directory, File, Fork uint32
	}{Count: 5, Common: unix.ATTR_CMN_RETURNED_ATTRS, Fork: 0x8}
	var result [36]byte
	_, _, errno := unix.Syscall6(
		unix.SYS_GETATTRLIST,
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&result[0])),
		uintptr(len(result)),
		unix.FSOPT_ATTR_CMN_EXTENDED,
		0,
	)
	if errno != 0 {
		return 0, errno
	}
	if binary.LittleEndian.Uint32(result[:4]) < 32 || binary.LittleEndian.Uint32(result[20:24])&0x8 == 0 {
		return 0, unix.ENOTSUP
	}
	return binary.LittleEndian.Uint64(result[24:32]), nil
}

func testCloneCaseCollision(t *testing.T) {
	t.Helper()
	t.Parallel()
	for _, scenario := range []struct {
		name    string
		paths   [2]string
		gitlink int
		unicode bool
	}{
		{name: "files", paths: [2]string{"A", "a"}, gitlink: -1},
		{name: "parents", paths: [2]string{"A/one", "a/two"}, gitlink: -1},
		{name: "gitlink parent", paths: [2]string{"A", "a/child"}, gitlink: 0},
		{name: "file and gitlink", paths: [2]string{"A", "a"}, gitlink: 1},
		{name: "normalization", paths: [2]string{"caf\u00e9", "cafe\u0301"}, gitlink: -1, unicode: true},
	} {
		t.Run("Should match Git for "+scenario.name, func(t *testing.T) {
			t.Parallel()
			f, logs := newCloneIntegrationFixture(t)
			root := f.workspace.Root
			requireCaseInsensitiveVolume(t, root)
			f.git(root, "config", "core.ignorecase", "false")
			if scenario.unicode {
				f.git(root, "config", "core.precomposeunicode", "false")
			}
			commit := f.git(root, "rev-parse", "HEAD")
			blobs := t.TempDir()
			for i, name := range scenario.paths {
				mode, object := "100644", commit
				if i == scenario.gitlink {
					mode = "160000"
					writeCloneFixture(t, root, ".gitmodules",
						"[submodule \"fixture\"]\n path = "+name+"\n url = ./fixture\n", 0o644)
					f.git(root, "add", ".gitmodules")
				} else {
					writeCloneFixture(t, blobs, "blob", name+"\n", 0o644)
					object = f.git(root, "hash-object", "-w", filepath.Join(blobs, "blob"))
				}
				f.git(root, "update-index", "--add", "--cacheinfo", mode+","+object+","+name)
			}
			f.git(root, "commit", "-m", "path collisions")
			plain := createPlainReference(t, f, logs, "CollisionPlain", "")
			f.service.cloneFile = cloneFile
			cloned := createCloneFixture(t, f, "CollisionCloned", root)
			requireCheckoutEvent(t, logs, cloned.ID, "git", "path_collision")
			if !reflect.DeepEqual(clonePhysicalTree(t, plain.Path), clonePhysicalTree(t, cloned.Path)) {
				t.Fatal("checkout names, types or bytes differ")
			}
			if got, want := f.git(cloned.Path, "status", "--porcelain"),
				f.git(plain.Path, "status", "--porcelain"); got != want {
				t.Fatalf("status = %q, want %q", got, want)
			}
			if !strings.Contains(logs.String(), `"reason":"path_collision"`) {
				t.Fatal(logs.String())
			}
		})
	}
}

func clonePhysicalTree(t *testing.T, root string) map[string]string {
	t.Helper()
	result := make(map[string]string)
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == root {
			return nil
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		if relative == ".git" {
			return nil
		}
		result[relative] = entry.Type().String()
		if entry.Type().IsRegular() {
			content, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			result[relative] += string(content)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func testCloneFileFlag(t *testing.T, flag uint32) {
	t.Helper()
	t.Parallel()
	f, logs := newCloneIntegrationFixture(t)
	f.service.cloneFile = cloneFile
	source := filepath.Join(f.workspace.Root, "README.md")
	if err := unix.Chflags(source, int(flag)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Chflags(source, 0); err != nil {
			t.Error(err)
		}
	})
	item := createCloneFixture(t, f, "FileFlag", f.workspace.Root)
	target := filepath.Join(item.Path, "README.md")
	assertFileContent(t, target, "initial\n")
	var stat unix.Stat_t
	if err := unix.Lstat(target, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Flags&flag != 0 {
		t.Fatalf("checkout inherited flag %#x", flag)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := unix.Lstat(source, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Flags&flag == 0 {
		t.Fatalf("donor lost flag %#x", flag)
	}
	if !strings.Contains(logs.String(), `"git_files":1`) {
		t.Fatal(logs.String())
	}
}

func requireCaseInsensitiveVolume(t *testing.T, root string) {
	t.Helper()
	probe := filepath.Join(root, "case-probe")
	if err := os.WriteFile(probe, []byte("probe"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Remove(probe); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
	}()
	lower, err := os.Stat(probe)
	if err != nil {
		t.Fatal(err)
	}
	upper, err := os.Stat(filepath.Join(root, "CASE-PROBE"))
	if os.IsNotExist(err) {
		t.Skip("volume is case-sensitive")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(lower, upper) {
		t.Skip("volume is case-sensitive")
	}
	if err := os.Remove(probe); err != nil {
		t.Fatal(err)
	}
}
