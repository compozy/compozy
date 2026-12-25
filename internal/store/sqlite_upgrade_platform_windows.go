package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"github.com/compozy/compozy/internal/fileutil"
	"golang.org/x/sys/windows"
)

type sqliteWindowsFileRenameInfo struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [1]uint16
}

func sqliteUpgradeFreeBytes(path string) (uint64, error) {
	directory, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(directory, &available, nil, nil); err != nil {
		return 0, err
	}
	return available, nil
}

func syncSQLiteUpgradeDirectory(path string) error { return fileutil.SyncDir(path) }

func sqliteUpgradeLinkUnavailable(err error) bool {
	return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) || errors.Is(err, windows.ERROR_NOT_SUPPORTED) ||
		errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) ||
		errors.Is(err, syscall.EXDEV) || errors.Is(err, errors.ErrUnsupported)
}

func sqliteUpgradeDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) ||
		errors.Is(err, syscall.ENOSPC)
}

const sqliteUpgradeCloseBeforeRename = true

func sqliteUpgradeSharingViolation(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func checkSQLiteUpgradePrivateLiveFile(path string) error {
	return checkSQLiteUpgradePrivateFile(path)
}

// restrictSQLiteUpgradeLiveFile removes the access that the live database inherits from the home.
// Another program can add an entry there, and the publish step refuses a file that has one.
func restrictSQLiteUpgradeLiveFile(path string) error {
	return fileutil.SetPrivatePermissions(path, 0o600)
}

// acquireSQLiteUpgradeExclusiveHold opens path with FILE_SHARE_DELETE only (denying all external
// read and write opens) while allowing POSIX-semantics FileRenameInfoEx to replace path atomically.
func acquireSQLiteUpgradeExclusiveHold(path string) (*os.File, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("store: resolve exclusive hold path %q: %w", path, err)
	}
	utf16Path, err := windows.UTF16PtrFromString(absPath)
	if err != nil {
		return nil, fmt.Errorf("store: encode exclusive hold path %q: %w", path, err)
	}
	handle, err := windows.CreateFile(
		utf16Path,
		windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE,
		windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return nil, fmt.Errorf("store: acquire exclusive publish hold on %q: %w", path, err)
	}
	return os.NewFile(uintptr(handle), absPath), nil
}

// renameSQLiteUpgradeFile atomically replaces to with from using FileRenameInfoEx POSIX semantics
// so replacement succeeds while our exclusive non-shared hold remains open on to, refusing if
// the filesystem cannot guarantee atomic replacement under exclusion.
func renameSQLiteUpgradeFile(from, to string) (retErr error) {
	absFrom, err := filepath.Abs(from)
	if err != nil {
		return fmt.Errorf("store: resolve rename source %q: %w", from, err)
	}
	absTo, err := filepath.Abs(to)
	if err != nil {
		return fmt.Errorf("store: resolve rename target %q: %w", to, err)
	}
	fromUTF16, err := windows.UTF16PtrFromString(absFrom)
	if err != nil {
		return fmt.Errorf("store: encode rename source %q: %w", from, err)
	}
	toUTF16, err := windows.UTF16FromString(absTo)
	if err != nil {
		return fmt.Errorf("store: encode rename target %q: %w", to, err)
	}
	if len(toUTF16)-1 > windows.MAX_LONG_PATH {
		return fmt.Errorf("store: rename target %q exceeds Windows path limit", to)
	}
	copyHandle, err := windows.CreateFile(
		fromUTF16,
		windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return fmt.Errorf("store: open staged copy %q for POSIX rename: %w", from, err)
	}
	defer func() {
		if closeErr := windows.CloseHandle(copyHandle); closeErr != nil {
			retErr = errors.Join(retErr, closeErr)
		}
	}()
	targetByteLength := (len(toUTF16) - 1) * 2
	var template sqliteWindowsFileRenameInfo
	bufferSize := int(unsafe.Offsetof(template.FileName)) + len(toUTF16)*2
	buffer := make([]byte, bufferSize)
	// #nosec G103 -- required to populate Win32 FILE_RENAME_INFO for SetFileInformationByHandle.
	info := (*sqliteWindowsFileRenameInfo)(unsafe.Pointer(&buffer[0]))
	info.Flags = windows.FILE_RENAME_REPLACE_IF_EXISTS | windows.FILE_RENAME_POSIX_SEMANTICS
	info.RootDirectory = 0
	// #nosec G115 -- bounded by windows.MAX_LONG_PATH check above.
	info.FileNameLength = uint32(targetByteLength)
	// #nosec G103 -- FileName is a variable-length UTF-16 tail inside buffer.
	copy(unsafe.Slice(&info.FileName[0], len(toUTF16)), toUTF16)
	// #nosec G115 -- bufferSize is bounded by windows.MAX_LONG_PATH check above.
	if err := windows.SetFileInformationByHandle(
		copyHandle,
		windows.FileRenameInfoEx,
		&buffer[0],
		uint32(bufferSize),
	); err != nil {
		return fmt.Errorf("store: POSIX rename %q over %q: %w", from, to, err)
	}
	return nil
}

// removeSQLiteUpgradeHeldFile marks an exclusively held file for POSIX unlink on Windows so
// there is no unlocked window between releasing exclusion and deleting the file.
func removeSQLiteUpgradeHeldFile(hold *os.File, path string) error {
	if hold == nil {
		return fmt.Errorf("store: exclusive hold required to remove %q on Windows", path)
	}
	flags := uint32(
		windows.FILE_DISPOSITION_DELETE |
			windows.FILE_DISPOSITION_POSIX_SEMANTICS |
			windows.FILE_DISPOSITION_IGNORE_READONLY_ATTRIBUTE,
	)
	var status windows.IO_STATUS_BLOCK
	// #nosec G103 -- required to pass FILE_DISPOSITION_INFO_EX flags to NtSetInformationFile.
	flagsPtr := (*byte)(unsafe.Pointer(&flags))
	if err := windows.NtSetInformationFile(
		windows.Handle(hold.Fd()),
		&status,
		flagsPtr,
		uint32(unsafe.Sizeof(flags)),
		windows.FileDispositionInformationEx,
	); err != nil {
		return fmt.Errorf("store: remove held upgrade file %q: %w", path, err)
	}
	return nil
}
