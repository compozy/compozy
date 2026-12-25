package procutil

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// Values from sys/proc_info.h. The result starts with the vnode data of the current directory,
// and its path follows.
const (
	procPIDVnodePathInfo = 9
	procVnodePathSize    = 2352
	procVnodePathOffset  = 152
)

var procPIDInfo = sync.OnceValues(func() (uintptr, error) {
	library, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, err
	}
	return purego.Dlsym(library, "proc_pidinfo")
})

// WorkingDirectory reads the current directory of one process. It starts no process, so a scan of
// the computer stays fast under load. A process of another user returns os.ErrPermission.
func WorkingDirectory(pid int) (string, error) {
	call, err := procPIDInfo()
	if err != nil {
		return "", fmt.Errorf("find proc_pidinfo: %w", err)
	}
	info := make([]byte, procVnodePathSize)
	size, _, errno := purego.SyscallN(
		call, uintptr(pid), procPIDVnodePathInfo, 0, uintptr(unsafe.Pointer(&info[0])), procVnodePathSize,
	)
	// The function returns C int values, which leave the upper half of the registers undefined.
	if size&0xffffffff != procVnodePathSize {
		return "", fmt.Errorf("read working directory of process %d: %w", pid, unix.Errno(errno&0xffffffff))
	}
	return unix.ByteSliceToString(info[procVnodePathOffset : procVnodePathOffset+unix.PathMax]), nil
}
