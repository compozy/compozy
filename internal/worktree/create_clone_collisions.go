package worktree

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type cloneFileIdentity struct{ dev, ino uint64 }

func clearCloneCollisions(
	ctx context.Context, target string, entries []indexEntry, accepted []bool, raw []byte,
) int {
	if ctx.Err() != nil {
		return 0
	}
	identities, clearAll := unacceptedCloneIdentities(ctx, target, entries, accepted)
	count := 0
	for i, ok := range accepted {
		if ctx.Err() != nil {
			return 0
		}
		if !ok {
			continue
		}
		collided := clearAll
		if !collided && len(identities) > 0 {
			info, err := os.Lstat(filepath.Join(target, filepath.FromSlash(entries[i].path)))
			if err != nil {
				collided = true
			} else {
				identity, valid := cloneIdentity(info)
				collided = !valid || identities[identity]
			}
		}
		if collided {
			recordIndexStat(raw, entries[i], indexStat{})
		} else {
			count++
		}
	}
	if ctx.Err() != nil {
		return 0
	}
	return count
}

func unacceptedCloneIdentities(
	ctx context.Context, target string, entries []indexEntry, accepted []bool,
) (map[cloneFileIdentity]bool, bool) {
	identities := make(map[cloneFileIdentity]bool)
	for i, entry := range entries {
		if ctx.Err() != nil {
			return nil, false
		}
		if accepted[i] {
			continue
		}
		info, err := os.Lstat(filepath.Join(target, filepath.FromSlash(entry.path)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.IsDir() {
			return nil, true
		}
		identity, valid := cloneIdentity(info)
		if !valid {
			return nil, true
		}
		identities[identity] = true
	}
	return identities, false
}

func clonePathsCollide(ctx context.Context, target string, entries []indexEntry) bool {
	if ctx.Err() != nil {
		return false
	}
	// APFS ignores Unicode normalization even on volumes that keep case, so only Linux can skip the check.
	if runtime.GOOS == "linux" {
		if _, err := os.Lstat(filepath.Join(target, ".GIT")); errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	seen := make(map[string]bool)
	spellings := make(map[string]string)
	fold := cases.Fold()
	for _, entry := range entries {
		if ctx.Err() != nil {
			return false
		}
		for name := entry.path; name != "."; name = path.Dir(name) {
			if seen[name] {
				break
			}
			seen[name] = true
			key := clonePathKey(name, fold)
			if previous, ok := spellings[key]; ok && previous != name {
				return true
			}
			spellings[key] = name
		}
	}
	return false
}

func clonePathKey(name string, fold cases.Caser) string {
	for i := range len(name) {
		if name[i] >= 0x80 {
			return norm.NFC.String(fold.String(norm.NFC.String(name)))
		}
	}
	return strings.ToLower(name)
}
