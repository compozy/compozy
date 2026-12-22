//go:build integration && darwin

package worktree

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	t.Run("Should match Git for case colliding index paths", testCloneCaseCollision)
	t.Run("Should leave append only files to Git", testCloneAppendFlag)
	t.Run("Should preserve Git parent directory spelling", testCloneParentSpelling)
	t.Run("Should preserve Git gitlink directory spelling", testCloneGitlinkSpelling)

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
	t.Run("Should match Git when lowercase is cloned first", func(t *testing.T) {
		t.Parallel()
		testCloneCaseOrder(t, true)
	})
	t.Run("Should match Git when uppercase is removed first", func(t *testing.T) {
		t.Parallel()
		testCloneCaseOrder(t, false)
	})
}

func testCloneCaseOrder(t *testing.T, lowerFirst bool) {
	t.Helper()
	f, _ := newCloneIntegrationFixture(t)
	root := f.workspace.Root
	requireCaseInsensitiveVolume(t, root)
	f.git(root, "config", "core.ignorecase", "false")
	blobs := t.TempDir()
	for name, content := range map[string]string{"upper": "upper\n", "lower": "lower\n"} {
		writeCloneFixture(t, blobs, name, content, 0o644)
	}
	upperID := f.git(root, "hash-object", "-w", filepath.Join(blobs, "upper"))
	lowerID := f.git(root, "hash-object", "-w", filepath.Join(blobs, "lower"))
	f.git(root, "update-index", "--add", "--cacheinfo", "100644,"+upperID+",A")
	f.git(root, "update-index", "--add", "--cacheinfo", "100644,"+lowerID+",a")
	f.git(root, "commit", "-m", "case collision")
	f.git(root, "checkout-index", "--all", "--force")
	plain := createCloneFixture(t, f, "CasePlain", "")
	f.service.cloneFile = orderedCaseCloner(t, lowerFirst)
	cloned := createCloneFixture(t, f, "CaseCloned", root)
	for _, name := range []string{"A", "a"} {
		want, err := os.ReadFile(filepath.Join(plain.Path, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(cloned.Path, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want, got) {
			t.Fatalf("different content for %s", name)
		}
	}
	if got, want := f.git(
		cloned.Path,
		"status",
		"--porcelain",
	), f.git(
		plain.Path,
		"status",
		"--porcelain",
	); got != want {
		t.Fatalf("status %q, want %q", got, want)
	}
}

func testCloneAppendFlag(t *testing.T) {
	t.Helper()
	t.Parallel()
	f, logs := newCloneIntegrationFixture(t)
	f.service.cloneFile = cloneFile
	source := filepath.Join(f.workspace.Root, "README.md")
	if err := unix.Chflags(source, unix.UF_APPEND); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Chflags(source, 0); err != nil {
			t.Error(err)
		}
	})
	item := createCloneFixture(t, f, "AppendFlag", f.workspace.Root)
	target := filepath.Join(item.Path, "README.md")
	assertFileContent(t, target, "initial\n")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	var stat unix.Stat_t
	if err := unix.Lstat(source, &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Flags&unix.UF_APPEND == 0 {
		t.Fatal("donor append flag changed")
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

func orderedCaseCloner(t *testing.T, lowerFirst bool) fileCloner {
	t.Helper()
	firstDone := make(chan struct{})
	first, second := "A", "a"
	if lowerFirst {
		first, second = second, first
	}
	return func(src, dst string) error {
		name := filepath.Base(dst)
		if name == second {
			select {
			case <-firstDone:
			case <-time.After(10 * time.Second):
				t.Error("first clone did not finish")
				return errors.New("first clone did not finish")
			}
			if !lowerFirst {
				if err := waitForRejectedClone(filepath.Join(filepath.Dir(dst), first)); err != nil {
					t.Error(err)
					return err
				}
			}
		}
		err := cloneFile(src, dst)
		if name == first {
			if err != nil {
				t.Errorf("first clone failed: %v", err)
			}
			close(firstDone)
		}
		return err
	}
}

func waitForRejectedClone(path string) error {
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		select {
		case <-timeout.C:
			return errors.New("rejected clone was not removed")
		case <-tick.C:
		}
	}
}

func testCloneParentSpelling(t *testing.T) {
	t.Helper()
	t.Parallel()
	f, _ := newCloneIntegrationFixture(t)
	root := f.workspace.Root
	requireCaseInsensitiveVolume(t, root)
	f.git(root, "config", "core.ignorecase", "false")
	blobs := t.TempDir()
	writeCloneFixture(t, blobs, "content", "content\n", 0o644)
	blob := f.git(root, "hash-object", "-w", filepath.Join(blobs, "content"))
	for _, path := range []string{"A/one", "a/two"} {
		f.git(root, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+path)
	}
	f.git(root, "commit", "-m", "parent spelling")
	f.git(root, "checkout-index", "--all", "--force")
	plain := createCloneFixture(t, f, "ParentPlain", "")
	secondDone := make(chan struct{})
	f.service.cloneFile = func(src, dst string) error {
		if filepath.Base(dst) == "one" {
			select {
			case <-secondDone:
			case <-time.After(10 * time.Second):
				t.Error("second clone did not finish")
				return errors.New("second clone did not finish")
			}
		}
		err := cloneFile(src, dst)
		if filepath.Base(dst) == "two" {
			if err != nil {
				t.Errorf("second clone failed: %v", err)
			}
			close(secondDone)
		}
		return err
	}
	cloned := createCloneFixture(t, f, "ParentCloned", root)
	assertCloneDirectoryNames(t, plain.Path, cloned.Path)
	for _, path := range []string{"A/one", "a/two"} {
		assertFileContent(t, filepath.Join(cloned.Path, path), "content\n")
	}
}

func testCloneGitlinkSpelling(t *testing.T) {
	t.Helper()
	t.Parallel()
	f, _ := newCloneIntegrationFixture(t)
	root := f.workspace.Root
	requireCaseInsensitiveVolume(t, root)
	f.git(root, "config", "core.ignorecase", "false")
	commit := f.git(root, "rev-parse", "HEAD")
	blobs := t.TempDir()
	writeCloneFixture(t, blobs, "child", "gitlink child\n", 0o644)
	blob := f.git(root, "hash-object", "-w", filepath.Join(blobs, "child"))
	f.git(root, "update-index", "--add", "--cacheinfo", "160000,"+commit+",A")
	f.git(root, "update-index", "--add", "--cacheinfo", "100644,"+blob+",a/child")
	f.git(root, "commit", "-m", "gitlink spelling")
	writeCloneFixture(t, root, "a/child", "gitlink child\n", 0o644)
	plain := createCloneFixture(t, f, "GitlinkPlain", "")
	f.service.cloneFile = cloneFile
	cloned := createCloneFixture(t, f, "GitlinkCloned", root)
	assertCloneDirectoryNames(t, plain.Path, cloned.Path)
	assertFileContent(t, filepath.Join(cloned.Path, "a/child"), "gitlink child\n")
}

func assertCloneDirectoryNames(t *testing.T, plain, cloned string) {
	t.Helper()
	want, err := os.ReadDir(plain)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadDir(cloned)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("entry count = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Name() != want[i].Name() {
			t.Fatalf("name = %q, want %q", got[i].Name(), want[i].Name())
		}
	}
}
