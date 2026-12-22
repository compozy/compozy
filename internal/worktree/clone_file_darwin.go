package worktree

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func cloneFile(src, dst string) (err error) { return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW) }
func cloneImmutable(path string) bool {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return true
	}
	return stat.Flags&(unix.UF_IMMUTABLE|unix.SF_IMMUTABLE) != 0
}
func readIndexStat(file *os.File) (indexStat, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		return indexStat{}, err
	}
	return indexStat{
		uint32(stat.Ctim.Sec), uint32(stat.Ctim.Nsec), uint32(stat.Mtim.Sec), uint32(stat.Mtim.Nsec),
		uint32(stat.Dev), uint32(stat.Ino), stat.Uid, stat.Gid, uint32(stat.Size),
	}, nil
}
func cloneUnavailable(err error) bool {
	return errors.Is(err, unix.EXDEV) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) ||
		errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.ENOSYS)
}
