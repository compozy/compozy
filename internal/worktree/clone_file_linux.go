package worktree

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func cloneFile(src, dst string) (err error) {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	created := false
	defer func() {
		err = errors.Join(err, source.Close())
		if err != nil && created {
			err = errors.Join(err, os.Remove(dst))
		}
	}()
	target, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	created = true
	err = unix.IoctlFileClone(int(target.Fd()), int(source.Fd()))
	err = errors.Join(err, target.Close())
	return err
}
func cloneImmutable(path string) bool { return false }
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
