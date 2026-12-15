//go:build !(aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris)

package session

import "os"

// platformFileID retains FileInfo where Unix dev/ino fields are unavailable at stat time
// so identity comparison falls back to os.SameFile.
type platformFileID struct {
	info os.FileInfo
}

func platformFileIDOf(info os.FileInfo) platformFileID {
	return platformFileID{info: info}
}

func (p platformFileID) equal(other platformFileID) bool {
	return p.info != nil && other.info != nil && os.SameFile(p.info, other.info)
}
