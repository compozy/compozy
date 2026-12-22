//go:build integration && darwin

package worktree

import (
	"encoding/binary"
	"os"
	"path/filepath"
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
