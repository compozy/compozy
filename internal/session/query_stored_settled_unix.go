//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package session

import (
	"os"
	"syscall"
)

type platformFileID struct {
	devSigned   int64
	devUnsigned uint64
	inoSigned   int64
	inoUnsigned uint64
}

func platformFileIDOf(info os.FileInfo) platformFileID {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return platformFileID{}
	}
	devSigned, devUnsigned := platformFileIDValue(stat.Dev)
	inoSigned, inoUnsigned := platformFileIDValue(stat.Ino)
	return platformFileID{
		devSigned:   devSigned,
		devUnsigned: devUnsigned,
		inoSigned:   inoSigned,
		inoUnsigned: inoUnsigned,
	}
}

func statMetaFileIdentity(path string) (metaFileIdentity, error) {
	info, err := os.Stat(path)
	if err != nil {
		return metaFileIdentity{}, err
	}
	return newMetaFileIdentity(info), nil
}

func (p platformFileID) equal(other platformFileID) bool {
	return p == other
}

func platformFileIDValue(value any) (int64, uint64) {
	switch v := value.(type) {
	case int32:
		return int64(v), 0
	case int64:
		return v, 0
	case int:
		return int64(v), 0
	case uint32:
		return 0, uint64(v)
	case uint64:
		return 0, v
	case uint:
		return 0, uint64(v)
	default:
		return 0, 0
	}
}
