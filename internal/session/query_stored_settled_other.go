//go:build !(aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris)

package session

import "os"

// platformFileID retains an eagerly-statted FileInfo (from File.Stat on an open handle)
// so Windows captures volume and file-index identity before any subsequent replacement.
type platformFileID struct {
	info os.FileInfo
}

func statMetaFileIdentity(path string) (metaFileIdentity, error) {
	file, err := os.Open(path)
	if err != nil {
		return metaFileIdentity{}, err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if statErr != nil {
		return metaFileIdentity{}, statErr
	}
	if closeErr != nil {
		return metaFileIdentity{}, closeErr
	}
	return newMetaFileIdentity(info), nil
}

func platformFileIDOf(info os.FileInfo) platformFileID {
	return platformFileID{info: info}
}

func (p platformFileID) equal(other platformFileID) bool {
	return p.info != nil && other.info != nil && os.SameFile(p.info, other.info)
}
