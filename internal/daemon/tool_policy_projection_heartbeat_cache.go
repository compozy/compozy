package daemon

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/filesnap"
)

type cachedObservedHeartbeat struct {
	fileSnap     filesnap.Snapshot
	dirSnap      filesnap.Snapshot
	fileMissing  bool
	dirMissing   bool
	heartbeat    [sha256.Size]byte
	canonicalDir string
}

// observeHeartbeatFileStats reuses the heartbeat digest and canonical directory when neither
// the heartbeat file nor its parent directory metadata changed.
func (r *nativeToolPolicyResolver) observeHeartbeatFile(path string) ([sha256.Size]byte, string, error) {
	dirPath := filepath.Dir(path)
	fileSnap, fileErr := filesnap.FromPath(path)
	fileMissing := errors.Is(fileErr, os.ErrNotExist)
	if fileErr != nil && !fileMissing {
		return [sha256.Size]byte{}, "", fileErr
	}
	dirSnap, dirErr := filesnap.FromPath(dirPath)
	dirMissing := errors.Is(dirErr, os.ErrNotExist)
	if dirErr != nil && !dirMissing {
		return [sha256.Size]byte{}, "", dirErr
	}

	r.authorityMu.Lock()
	if cached, ok := r.observedHeartbeats[path]; ok &&
		cached.fileMissing == fileMissing &&
		cached.dirMissing == dirMissing &&
		(fileMissing || cached.fileSnap.Equal(fileSnap)) &&
		(dirMissing || cached.dirSnap.Equal(dirSnap)) {
		r.authorityMu.Unlock()
		return cached.heartbeat, cached.canonicalDir, nil
	}
	r.authorityMu.Unlock()

	var body []byte
	var readErr error
	if fileMissing {
		readErr = os.ErrNotExist
	} else {
		body, readErr = os.ReadFile(path)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return [sha256.Size]byte{}, "", readErr
		}
		fileMissing = errors.Is(readErr, os.ErrNotExist)
	}
	digest := authorityBodyDigest(body, readErr)

	var canonicalDir string
	if !dirMissing {
		resolvedDir, evalErr := filepath.EvalSymlinks(dirPath)
		switch {
		case errors.Is(evalErr, os.ErrNotExist):
			dirMissing = true
		case evalErr != nil:
			return [sha256.Size]byte{}, "", evalErr
		default:
			canonicalDir = resolvedDir
		}
	}

	r.authorityMu.Lock()
	if r.observedHeartbeats == nil || len(r.observedHeartbeats) >= instanceSourceDeclarationCacheLimit {
		r.observedHeartbeats = make(map[string]cachedObservedHeartbeat)
	}
	r.observedHeartbeats[path] = cachedObservedHeartbeat{
		fileSnap:     fileSnap,
		dirSnap:      dirSnap,
		fileMissing:  fileMissing,
		dirMissing:   dirMissing,
		heartbeat:    digest,
		canonicalDir: canonicalDir,
	}
	r.authorityMu.Unlock()
	return digest, canonicalDir, nil
}
