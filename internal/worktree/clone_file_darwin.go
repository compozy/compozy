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
