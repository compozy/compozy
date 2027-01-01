package worktree

import (
	"errors"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func cloneFile(src, dst string) (err error) { return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW) }
func cloneBlocksChanges(path string) bool {
	var stat unix.Stat_t
	if err := unix.Lstat(path, &stat); err != nil {
		return true
	}
	const excluded = unix.UF_IMMUTABLE | unix.SF_IMMUTABLE | unix.UF_APPEND | unix.SF_APPEND |
		unix.SF_NOUNLINK | unix.UF_HIDDEN
	return stat.Flags&excluded != 0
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

func openCloneFile(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path) // #nosec G115 -- Successful open returns a nonnegative descriptor.
	info, err := file.Stat()
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, errors.Join(errCloneNotRegular, file.Close())
	}
	return file, nil
}

func cloneIdentity(info os.FileInfo) (cloneFileIdentity, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return cloneFileIdentity{}, false
	}
	return cloneFileIdentity{
		dev: uint64(stat.Dev), // #nosec G115 -- Preserve the device identity bits for equality comparisons.
		ino: stat.Ino,
	}, true
}

func checkCloneAttributes(file *os.File) error {
	const provenance = "com.apple.provenance\x00"
	var names [len(provenance)]byte
	n, err := unix.Flistxattr(int(file.Fd()), names[:])
	if err != nil {
		return err
	}
	if n != 0 && (n != len(names) || string(names[:]) != provenance) {
		return errors.New("worktree: clone has an extended attribute")
	}
	return nil
}

func setCloneTimes(file *os.File, modified time.Time) error {
	stamp := unix.NsecToTimeval(modified.UnixNano())
	return unix.Futimes(int(file.Fd()), []unix.Timeval{stamp, stamp})
}
