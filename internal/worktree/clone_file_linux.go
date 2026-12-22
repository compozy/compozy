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
func cloneImmutable(string) bool { return false }
func readIndexStat(file *os.File) (indexStat, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(int(file.Fd()), &stat); err != nil {
		return indexStat{}, err
	}
	return indexStat{
		ctimeSec:  uint32(stat.Ctim.Sec),  // #nosec G115 -- Git truncates stat fields to 32 bits.
		ctimeNsec: uint32(stat.Ctim.Nsec), // #nosec G115 -- Git truncates stat fields to 32 bits.
		mtimeSec:  uint32(stat.Mtim.Sec),  // #nosec G115 -- Git truncates stat fields to 32 bits.
		mtimeNsec: uint32(stat.Mtim.Nsec), // #nosec G115 -- Git truncates stat fields to 32 bits.
		dev:       uint32(stat.Dev),       // #nosec G115 -- Git truncates stat fields to 32 bits.
		ino:       uint32(stat.Ino),       // #nosec G115 -- Git truncates stat fields to 32 bits.
		size:      uint32(stat.Size),      // #nosec G115 -- Git truncates stat fields to 32 bits.
		uid:       stat.Uid, gid: stat.Gid,
	}, nil
}
func cloneUnavailable(err error) bool {
	return errors.Is(err, unix.EXDEV) || errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) ||
		errors.Is(err, unix.ENOTTY) || errors.Is(err, unix.ENOSYS)
}
