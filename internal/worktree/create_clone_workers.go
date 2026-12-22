package worktree

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

func (s *Service) cloneEntries(
	ctx context.Context,
	donor, target string,
	modes cloneModes,
	entries []indexEntry,
	excluded map[string]bool,
	raw []byte,
) int {
	workers, cancel := context.WithCancel(ctx)
	defer cancel()
	var next atomic.Int64
	var accepted atomic.Int64
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for workers.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(entries) {
					return
				}
				entry := entries[i]
				if excluded[entry.path] {
					continue
				}
				stat, ok, err := s.cloneEntry(ctx, donor, target, modes, entry)
				if cloneUnavailable(err) && err != nil {
					cancel()
					return
				}
				if ok {
					recordIndexStat(raw, entry, stat)
					accepted.Add(1)
				}
			}
		})
	}
	group.Wait()
	return int(accepted.Load())
}

func (s *Service) cloneEntry(
	ctx context.Context,
	donor, target string,
	modes cloneModes,
	entry indexEntry,
) (stat indexStat, accepted bool, err error) {
	src := filepath.Join(donor, filepath.FromSlash(entry.path))
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() || cloneImmutable(src) {
		return stat, false, nil
	}
	if (info.Mode()&0o111 != 0) != entry.executable {
		return stat, false, nil
	}
	dst := filepath.Join(target, filepath.FromSlash(entry.path))
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return stat, false, err
	}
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
	file, err := os.Open(dst)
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
	info, err = file.Stat()
	if err != nil {
		return stat, false, err
	}
	hash := sha1.New()
	if _, err = fmt.Fprintf(hash, "blob %d\x00", info.Size()); err != nil {
		return stat, false, err
	}
	buffer := make([]byte, 64<<10)
	for {
		if err = ctx.Err(); err != nil {
			return stat, false, err
		}
		n, readErr := file.Read(buffer)
		if n > 0 {
			if _, err = hash.Write(buffer[:n]); err != nil {
				return stat, false, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return stat, false, readErr
		}
	}
	if string(hash.Sum(nil)) != string(entry.objectID[:]) {
		return stat, false, nil
	}
	mode := modes.regular
	if entry.executable {
		mode = modes.executable
	}
	if info.Mode().Perm() != mode {
		if err = file.Chmod(mode); err != nil {
			return stat, false, err
		}
	}
	stat, err = readIndexStat(file)
	return stat, err == nil, err
}
