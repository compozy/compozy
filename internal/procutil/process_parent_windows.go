package procutil

import (
	"context"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ProcessParent reads a live process's parent PID and the process's own start time.
func ProcessParent(ctx context.Context, pid int) (parent int, start time.Time) {
	if ctx.Err() != nil {
		return 0, time.Time{}
	}
	handle, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE,
		false,
		uint32(pid),
	)
	if err != nil {
		return 0, time.Time{}
	}
	defer func() {
		if err := windows.CloseHandle(handle); err != nil {
			parent, start = 0, time.Time{}
		}
	}()
	var info windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(
		handle, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil,
	); err != nil {
		return 0, time.Time{}
	}
	startedAt, err := windowsProcessStartTime(handle, pid)
	if err != nil {
		return 0, time.Time{}
	}
	return int(info.InheritedFromUniqueProcessId), startedAt
}
