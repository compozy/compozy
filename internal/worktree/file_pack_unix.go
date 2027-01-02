//go:build !windows

package worktree

import (
	"os"

	"golang.org/x/sys/unix"
)

func packLinked(file *os.File) (bool, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &st); err != nil {
		return false, err
	}
	return st.Nlink != 1, nil
}
