package agentimport

import "golang.org/x/sys/unix"

func exchange(stage, destination string) error {
	return unix.RenameatxNp(unix.AT_FDCWD, stage, unix.AT_FDCWD, destination, unix.RENAME_SWAP)
}
