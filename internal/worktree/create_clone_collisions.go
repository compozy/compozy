package worktree

import (
	"errors"
	"os"
	"path/filepath"
)

type cloneFileIdentity struct{ dev, ino uint64 }

func clearCloneCollisions(target string, entries []indexEntry, accepted []bool, raw []byte) int {
	identities, clearAll := unacceptedCloneIdentities(target, entries, accepted)
	count := 0
	for i, ok := range accepted {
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
	return count
}

func unacceptedCloneIdentities(
	target string, entries []indexEntry, accepted []bool,
) (map[cloneFileIdentity]bool, bool) {
	identities := make(map[cloneFileIdentity]bool)
	for i, entry := range entries {
		if accepted[i] {
			continue
		}
		info, err := os.Lstat(filepath.Join(target, filepath.FromSlash(entry.path)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil && entry.gitlink && info.IsDir() {
			continue // createCloneParents made this directory, as plain Git does.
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
