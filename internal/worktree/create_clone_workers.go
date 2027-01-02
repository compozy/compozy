package worktree

import (
	"bytes"
	"context"
	"crypto/sha1" // #nosec G505 -- Git object identity, not an authentication primitive.
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

var errCloneNotRegular = errors.New("worktree: clone is not a regular file")

func (s *Service) cloneEntries(
	ctx context.Context,
	donor, target string,
	modes cloneModes,
	modified time.Time,
	entries []indexEntry,
	excluded map[string]bool,
	raw []byte,
) int {
	createCloneParents(ctx, target, entries)
	directories := donorDirectories(ctx, donor, entries)
	workers, cancel := context.WithCancel(ctx)
	defer cancel()
	var next atomic.Int64
	accepted := make([]bool, len(entries))
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for workers.Err() == nil {
				i := int(next.Add(1) - 1) // #nosec G115 -- bounded by the index length plus four.
				if i >= len(entries) {
					return
				}
				entry := entries[i]
				if !entry.regular || excluded[entry.path] || !directories[path.Dir(entry.path)] {
					continue
				}
				stat, ok, err := s.cloneEntry(ctx, donor, target, modes, modified, entry)
				if err != nil && cloneUnavailable(err) {
					cancel()
					return
				}
				if ok {
					recordIndexStat(raw, entry, stat)
					accepted[i] = true
				}
			}
		})
	}
	group.Wait()
	if ctx.Err() != nil {
		return 0
	}
	return clearCloneCollisions(ctx, target, entries, accepted, raw)
}

func (s *Service) cloneEntry(
	ctx context.Context,
	donor, target string,
	modes cloneModes,
	modified time.Time,
	entry indexEntry,
) (stat indexStat, accepted bool, err error) {
	src := filepath.Join(donor, filepath.FromSlash(entry.path))
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() || cloneBlocksChanges(src) {
		return stat, false, nil
	}
	if (info.Mode()&0o111 != 0) != entry.executable {
		return stat, false, nil
	}
	dst := filepath.Join(target, filepath.FromSlash(entry.path))
	if err := ctx.Err(); err != nil {
		return stat, false, err
	}
	if err := s.cloneFile(src, dst); err != nil {
		return stat, false, err
	}
	defer func() {
		if !accepted {
			err = errors.Join(err, os.Remove(dst))
		}
	}()
	file, err := openCloneFile(dst)
	if err != nil {
		return stat, false, err
	}
	defer func() {
		closeErr := file.Close()
		if closeErr != nil {
			accepted = false
			err = errors.Join(err, closeErr)
		}
	}()
	mode := modes.regular
	if entry.executable {
		mode = modes.executable
	}
	size, err := prepareCloneFile(file, mode, modified)
	if err != nil {
		return stat, false, err
	}
	before, err := readIndexStat(file)
	if err != nil {
		return stat, false, err
	}
	digest, err := s.hashClone(ctx, file, size)
	if err != nil {
		return stat, false, err
	}
	stat, err = readIndexStat(file)
	return stat, err == nil && before == stat && bytes.Equal(digest, entry.objectID[:]), err
}

func prepareCloneFile(file *os.File, mode os.FileMode, modified time.Time) (int64, error) {
	if err := checkCloneAttributes(file); err != nil {
		return 0, err
	}
	info, err := file.Stat()
	if err != nil {
		return 0, err
	}
	if info.Mode().Perm() != mode {
		if err := file.Chmod(mode); err != nil {
			return 0, err
		}
	}
	return info.Size(), setCloneTimes(file, modified)
}

func hashClone(ctx context.Context, file *os.File, size int64) ([]byte, error) {
	hash := sha1.New() // #nosec G401 -- Git requires SHA-1 for this object or index format.
	if _, err := fmt.Fprintf(hash, "blob %d\x00", size); err != nil {
		return nil, err
	}
	buffer := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			if _, err := hash.Write(buffer[:n]); err != nil {
				return nil, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	return hash.Sum(nil), nil
}

// donorDirectories reports which index directories are real directories in the donor.
// Git treats a file behind a symlinked directory as deleted, so it is not a file of the donor checkout.
func donorDirectories(ctx context.Context, donor string, entries []indexEntry) map[string]bool {
	known := map[string]bool{".": true}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return known
		}
		isDonorDirectory(donor, path.Dir(entry.path), known)
	}
	return known
}

func isDonorDirectory(donor, dir string, known map[string]bool) bool {
	if result, ok := known[dir]; ok {
		return result
	}
	result := isDonorDirectory(donor, path.Dir(dir), known)
	if result {
		info, err := os.Lstat(filepath.Join(donor, filepath.FromSlash(dir)))
		result = err == nil && info.IsDir()
	}
	known[dir] = result
	return result
}

func createCloneParents(ctx context.Context, target string, entries []indexEntry) {
	last := ""
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		parent := filepath.Dir(filepath.Join(target, filepath.FromSlash(entry.path)))
		if parent == last {
			continue
		}
		if err := os.MkdirAll(parent, 0o777); err != nil {
			continue
		}
		last = parent
	}
}
