package worktree

import (
	"os"
	"path/filepath"
)

func clearCloneCollisions(target string, entries []indexEntry, accepted, collisions []bool, raw []byte) int {
	var identities []os.FileInfo
	for i, collided := range collisions {
		if !collided {
			continue
		}
		info, err := os.Lstat(filepath.Join(target, filepath.FromSlash(entries[i].path)))
		if err == nil {
			identities = append(identities, info)
		}
	}
	count := 0
	for i, ok := range accepted {
		if !ok {
			continue
		}
		if cloneEntryCollides(target, entries[i], identities) {
			recordIndexStat(raw, entries[i], indexStat{})
		} else {
			count++
		}
	}
	return count
}

func cloneEntryCollides(target string, entry indexEntry, identities []os.FileInfo) bool {
	if len(identities) == 0 {
		return false
	}
	info, err := os.Lstat(filepath.Join(target, filepath.FromSlash(entry.path)))
	if err != nil {
		return true
	}
	for _, identity := range identities {
		if os.SameFile(info, identity) {
			return true
		}
	}
	return false
}
