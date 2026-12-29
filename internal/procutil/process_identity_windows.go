//go:build windows

package procutil

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Read the parent PID and creation time from one handle so PID reuse cannot mix two processes.
func scanProcessIdentity(pid int) (identity ScannedProcess, err error) {
	if pid <= 0 || uint64(pid) > 1<<32-1 {
		return ScannedProcess{}, fmt.Errorf("procutil: invalid process pid %d", pid)
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return ScannedProcess{}, ErrProcessIdentityGone
	}
	if err != nil {
		return ScannedProcess{}, fmt.Errorf("procutil: open process %d: %w", pid, err)
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(process)) }()
	started, err := windowsProcessStart(process, pid)
	if err != nil {
		return ScannedProcess{}, err
	}
	var info windows.PROCESS_BASIC_INFORMATION
	if err := windows.NtQueryInformationProcess(
		process, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil,
	); err != nil {
		return ScannedProcess{}, fmt.Errorf("procutil: query parent of process %d: %w", pid, err)
	}
	return ScannedProcess{PID: pid, PPID: int(info.InheritedFromUniqueProcessId), StartedAt: started}, nil
}

// InspectWindowsProcess reads the token user SID and executable from one owned process handle.
func InspectWindowsProcess(pid uint32) (userSID string, executablePath string, err error) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", "", fmt.Errorf("procutil: open Windows process: %w", err)
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(process)) }()
	var token windows.Token
	if err := windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token); err != nil {
		return "", "", fmt.Errorf("procutil: open Windows process token: %w", err)
	}
	defer func() { err = errors.Join(err, token.Close()) }()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", "", fmt.Errorf("procutil: read Windows process user: %w", err)
	}
	path := make([]uint16, 32768)
	size := uint32(len(path))
	if err := windows.QueryFullProcessImageName(process, 0, &path[0], &size); err != nil {
		return "", "", fmt.Errorf("procutil: resolve Windows process executable: %w", err)
	}
	return user.User.Sid.String(), windows.UTF16ToString(path[:size]), nil
}
