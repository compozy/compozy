package mcp

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func hostedProcessIdentity(pid int) (int, time.Time) {
	handle, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE,
		false,
		uint32(pid),
	)
	if err != nil {
		return 0, time.Time{}
	}
	defer windows.CloseHandle(handle)
	var info windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(
		handle, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil,
	); err != nil {
		return 0, time.Time{}
	}
	var created, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &created, &exit, &kernel, &user); err != nil {
		return 0, time.Time{}
	}
	if state, err := windows.WaitForSingleObject(handle, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		return 0, time.Time{}
	}
	return int(info.InheritedFromUniqueProcessId), time.Unix(0, created.Nanoseconds()).UTC()
}
