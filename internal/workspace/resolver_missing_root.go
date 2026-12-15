package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

type missingRootEntry struct {
	workspaceID string
	rootDir     string
	skipLogged  bool
}

// checkMissingRoot fast-fails known missing workspace roots without hitting the store.
// A single os.Stat verifies the directory is still missing so restored folders are
// detected immediately on the next call with zero stale window.
func (r *Resolver) checkMissingRoot(ref string) (string, bool) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", false
	}

	wsID, rootDir, found := r.lookupMissingRootEntry(trimmed)
	if !found {
		return "", false
	}

	info, err := os.Stat(rootDir)
	if errors.Is(err, os.ErrNotExist) {
		return wsID, true
	}

	restored := err == nil && info.IsDir()
	r.clearMissingRoot(wsID, restored, rootDir)
	return "", false
}

func (r *Resolver) lookupMissingRootEntry(trimmed string) (string, string, bool) {
	r.mu.RLock()
	entry := r.missingRoots[trimmed]
	if entry == nil {
		if wsID, ok := r.missingRootRefs[trimmed]; ok {
			entry = r.missingRoots[wsID]
		}
	}
	if entry != nil {
		wsID, rootDir := entry.workspaceID, entry.rootDir
		r.mu.RUnlock()
		return wsID, rootDir, true
	}
	hasMissing := len(r.missingRoots) > 0
	r.mu.RUnlock()

	if !hasMissing || !filepath.IsAbs(trimmed) {
		return "", "", false
	}
	canonical, err := fileutil.CanonicalPathWithExistingPrefix(trimmed)
	if err != nil || canonical == "" || canonical == trimmed {
		return "", "", false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	wsID, ok := r.missingRootRefs[canonical]
	if !ok {
		return "", "", false
	}
	entry = r.missingRoots[wsID]
	if entry == nil {
		return "", "", false
	}
	return entry.workspaceID, entry.rootDir, true
}

// recordMissingRoot records a missing-root transition and reports whether this is
// the first observation since the workspace was last available.
func (r *Resolver) recordMissingRoot(ref string, ws Workspace) bool {
	wsID := strings.TrimSpace(ws.ID)
	rootDir := strings.TrimSpace(ws.RootDir)
	if wsID == "" || rootDir == "" {
		return true
	}
	trimmedRef := strings.TrimSpace(ref)

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.missingRoots == nil {
		r.missingRoots = make(map[string]*missingRootEntry)
	}
	if r.missingRootRefs == nil {
		r.missingRootRefs = make(map[string]string)
	}
	if r.missingRootWarned == nil {
		r.missingRootWarned = make(map[string]struct{})
	}

	// Evict any cached healthy snapshot for this workspace now that its root is gone.
	for key := range r.cache {
		if key == wsID || strings.HasPrefix(key, wsID+"\x00") {
			delete(r.cache, key)
		}
	}

	_, alreadyWarned := r.missingRootWarned[wsID]
	r.missingRootWarned[wsID] = struct{}{}

	entry := r.missingRoots[wsID]
	if entry == nil {
		entry = &missingRootEntry{
			workspaceID: wsID,
			rootDir:     rootDir,
			skipLogged:  alreadyWarned,
		}
		r.missingRoots[wsID] = entry
	} else {
		entry.rootDir = rootDir
	}
	if trimmedRef != "" && trimmedRef != wsID {
		r.missingRootRefs[trimmedRef] = wsID
	}
	if rootDir != wsID {
		r.missingRootRefs[rootDir] = wsID
	}
	return !alreadyWarned
}

func (r *Resolver) clearMissingRoot(workspaceID string, restored bool, rootDir string) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		return
	}

	r.mu.Lock()
	entry, existed := r.missingRoots[wsID]
	_, wasWarned := r.missingRootWarned[wsID]
	delete(r.missingRootWarned, wsID)
	r.evictMissingRootEntryLocked(wsID)
	r.mu.Unlock()

	if (existed || wasWarned) && restored {
		loggedRoot := strings.TrimSpace(rootDir)
		if loggedRoot == "" && entry != nil {
			loggedRoot = entry.rootDir
		}
		r.logger.Info("workspace.root_restored",
			"workspace_id", wsID,
			"root_dir", loggedRoot,
		)
	}
}

// evictMissingRootEntryLocked drops cached rootDir metadata for one workspace while preserving
// missingRootWarned so explicit Invalidate(wsID) picks up store edits without re-spamming WARN logs.
func (r *Resolver) evictMissingRootEntryLocked(workspaceID string) {
	if _, existed := r.missingRoots[workspaceID]; !existed {
		return
	}
	delete(r.missingRoots, workspaceID)
	for ref, target := range r.missingRootRefs {
		if target == workspaceID {
			delete(r.missingRootRefs, ref)
		}
	}
}

// ConsumeMissingRootSkipWarning reports true once per missing-root transition so periodic
// callers (such as hook and resource rebuilds) warn once instead of spamming every rebuild.
func (r *Resolver) ConsumeMissingRootSkipWarning(workspaceID string) bool {
	if r == nil {
		return true
	}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		return true
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	entry := r.missingRoots[wsID]
	if entry == nil {
		return true
	}
	if entry.skipLogged {
		return false
	}
	entry.skipLogged = true
	return true
}
