//go:build darwin

package chrome

import "golang.org/x/sys/unix"

// excludeFromBackup sets the attribute of CSBackupSetItemExcluded. Its value is the binary property
// list of the string "com.apple.backupd".
func excludeFromBackup(path string) error {
	const value = "bplist00_\x10\x11com.apple.backupd\x08" +
		"\x00\x00\x00\x00\x00\x00\x01\x01\x00\x00\x00\x00\x00\x00\x00\x01" +
		"\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x1c"
	return unix.Setxattr(path, "com.apple.metadata:com_apple_backup_excludeItem", []byte(value), 0)
}
