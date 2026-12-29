//go:build windows

package procutil

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

// StartedAt reports the observed start time for pid using the Windows process table.
func StartedAt(pid int) (time.Time, error) {
	if pid <= 0 {
		return time.Time{}, fmt.Errorf("procutil: invalid process pid %d", pid)
	}

	handle, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE,
		false,
		uint32(pid),
	)
	if err != nil {
		return time.Time{}, fmt.Errorf("procutil: open process %d: %w", pid, err)
	}
	if handle == 0 || handle == windows.InvalidHandle {
		return time.Time{}, fmt.Errorf("procutil: open process %d: invalid handle", pid)
	}
	defer windows.CloseHandle(handle)
	return windowsProcessStart(handle, pid)
}

func windowsProcessStart(handle windows.Handle, pid int) (time.Time, error) {
	// GetProcessTimes crashes with ACCESS_VIOLATION when passed nil pointers
	// for the exit/kernel/user time outputs on some Windows builds. Allocate
	// discard buffers so the syscall receives four valid Filetime pointers.
	var createdAt, exitAt, kernelTime, userTime windows.Filetime
	if err := windows.GetProcessTimes(handle, &createdAt, &exitAt, &kernelTime, &userTime); err != nil {
		return time.Time{}, fmt.Errorf("procutil: read process %d times: %w", pid, err)
	}

	// Another process can keep the kernel object alive after exit.
	state, err := windows.WaitForSingleObject(handle, 0)
	if err != nil {
		return time.Time{}, fmt.Errorf("procutil: check process %d exit: %w", pid, err)
	}
	if state == windows.WAIT_OBJECT_0 {
		return time.Time{}, ErrProcessIdentityGone
	}
	return time.Unix(0, createdAt.Nanoseconds()).UTC(), nil
}
