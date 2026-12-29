package sessioncheckpoint

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	captureScratch = "capture-"
	gcRecordFile   = "compozy-gc"
	gcMaxDelay     = 24 * time.Hour
)

// Prune expires unreachable objects. It skips a shadow that did not change after
// its last collection, because each collection starts several Git processes.
func (s *Store) Prune(ctx context.Context, retention time.Duration) error {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cutoff := time.Now().Add(-retention)
	var result error
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".git")
		if !entry.IsDir() || !ok || len(name) != 64 || !validOID(name) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		release, err := s.locks.Acquire(ctx, filepath.Join(s.dir, entry.Name()))
		if err != nil {
			return errors.Join(result, err)
		}
		result = errors.Join(result, s.pruneShadow(ctx, filepath.Join(s.dir, entry.Name()), retention, cutoff))
		release()
	}
	return result
}

func (s *Store) pruneShadow(ctx context.Context, dir string, retention time.Duration, cutoff time.Time) error {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// Imports and private writes require the shadow objects and scratch files.
	// Both start under the shadow lock, which the caller holds.
	if s.seeds.active(dir) {
		return nil
	}
	if err := removeAbandonedCaptures(ctx, dir); err != nil {
		return err
	}
	pinned, err := hasRefs(dir)
	if err != nil {
		return err
	}
	if !pinned {
		if err := s.releaseSeed(dir, cutoff); err != nil {
			return err
		}
	}
	// Expired objects stay for one more delay at most.
	settled, err := collected(dir, min(gcMaxDelay, retention/8))
	if err != nil || settled {
		return err
	}
	g := gitRepo{dir: dir, gitDir: dir}
	if _, err := g.run(ctx, "gc", "--quiet", "--prune="+cutoff.UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, gcRecordFile), []byte(packedRefsVersion(dir)), 0o600)
}

// The caller holds the shadow lock and has excluded private writes that outlived their prompt.
func removeAbandonedCaptures(ctx context.Context, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		suffix, ok := strings.CutPrefix(entry.Name(), captureScratch)
		if !ok || !entry.IsDir() {
			continue
		}
		if _, err := strconv.ParseUint(suffix, 10, 32); err != nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// forgetCollection makes the next pass collect the shadow. Call it before the
// protection of a pack ends: the refs do not change then, so a crash after the end
// of the protection would keep the pack for good.
func forgetCollection(dir string) error {
	err := os.Remove(filepath.Join(dir, gcRecordFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func packedRefsVersion(dir string) string {
	info, err := os.Stat(filepath.Join(dir, "packed-refs"))
	if err != nil {
		return "none"
	}
	return fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano())
}

// collected reports that another collection has nothing to pack or to expire.
func collected(dir string, delay time.Duration) (bool, error) {
	objects, err := os.ReadDir(filepath.Join(dir, "objects"))
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	loose, err := looseRefs(dir)
	if err != nil || loose {
		return false, err
	}
	for _, entry := range objects {
		if entry.Name() != "info" && entry.Name() != "pack" {
			return false, nil
		}
	}
	packs, err := os.ReadDir(filepath.Join(dir, "objects", "pack"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if len(packs) == 0 {
		return true, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, gcRecordFile))
	if errors.Is(err, os.ErrNotExist) || (err == nil && string(data) != packedRefsVersion(dir)) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	info, err := os.Stat(filepath.Join(dir, gcRecordFile))
	if err != nil {
		return false, err
	}
	single, expiring := inspectPacks(packs)
	return single && (!expiring || time.Since(info.ModTime()) < delay), nil
}

// inspectPacks reports that no two packs can merge, and that a pack holds objects that expire.
func inspectPacks(packs []os.DirEntry) (single, expiring bool) {
	unkept := 0
	for _, entry := range packs {
		name := entry.Name()
		switch {
		case !strings.HasPrefix(name, "pack-"):
			return false, false
		case strings.HasSuffix(name, ".mtimes"):
			// Git keeps recent unreachable objects in one cruft pack.
			expiring = true
			unkept--
		case strings.HasSuffix(name, ".idx"):
			unkept++
		case strings.HasSuffix(name, ".keep"):
			unkept--
		}
	}
	return unkept <= 1, expiring
}

func hasRefs(dir string) (bool, error) {
	loose, err := looseRefs(dir)
	if err != nil || loose {
		return loose, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "packed-refs"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for line := range bytes.Lines(data) {
		if len(line) > 1 && line[0] != '#' && line[0] != '^' {
			return true, nil
		}
	}
	return false, nil
}

func looseRefs(dir string) (found bool, err error) {
	err = filepath.WalkDir(filepath.Join(dir, "refs"), func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		found = true
		return fs.SkipAll
	})
	// A concurrent Git process can remove an empty directory or the last loose ref.
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	return found, err
}
