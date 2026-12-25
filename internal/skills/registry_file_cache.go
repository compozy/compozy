package skills

import (
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/filesnap"
)

// parsedSkillFile is the parse result of one skill file. It is the same for
// every workspace and profile that finds the file, so they share it. Only
// lastAccess changes after the entry is stored.
type parsedSkillFile struct {
	skill      *Skill
	warnings   []Warning
	snapshots  map[string]filesnap.Snapshot
	lastAccess time.Time
}

// parseSkillFile returns the definition and the content warnings of one skill
// file. It reads the file again only after the file or its MCP sidecar changes.
func (r *Registry) parseSkillFile(path string) (*Skill, []Warning, error) {
	// The snapshots come first, so a change during the read invalidates the entry.
	snapshots, reusable := skillFileSnapshots(path)
	if reusable {
		if entry := r.cachedSkillFile(path, snapshots); entry != nil {
			return cloneSkill(entry.skill), cloneWarnings(entry.warnings), nil
		}
	}
	skill, content, err := parseSkillFileDocument(path)
	if err != nil {
		return nil, nil, err
	}
	warnings := VerifyContent(content)
	if reusable {
		r.storeSkillFile(path, &parsedSkillFile{
			skill:     cloneSkill(skill),
			warnings:  cloneWarnings(warnings),
			snapshots: snapshots,
		})
	}
	return skill, warnings, nil
}

func (r *Registry) cachedSkillFile(path string, snapshots map[string]filesnap.Snapshot) *parsedSkillFile {
	now := r.now()
	r.skillFilesMu.Lock()
	defer r.skillFilesMu.Unlock()
	entry := r.skillFiles[path]
	if entry == nil || !filesnap.Equal(entry.snapshots, snapshots) {
		return nil
	}
	entry.lastAccess = now
	return entry
}

func (r *Registry) storeSkillFile(path string, entry *parsedSkillFile) {
	now := r.now()
	cutoff := now.Add(-workspaceCacheTTL)
	entry.lastAccess = now
	r.skillFilesMu.Lock()
	defer r.skillFilesMu.Unlock()
	maps.DeleteFunc(r.skillFiles, func(_ string, existing *parsedSkillFile) bool {
		return existing.lastAccess.Before(cutoff)
	})
	r.skillFiles[path] = entry
}

func skillFileSnapshots(path string) (map[string]filesnap.Snapshot, bool) {
	definition, err := filesnap.FromPath(path)
	if err != nil {
		return nil, false
	}
	snapshots := map[string]filesnap.Snapshot{path: definition}
	sidecarPath := filepath.Join(filepath.Dir(path), compozyconfig.MCPJSONName)
	sidecar, err := filesnap.FromPath(sidecarPath)
	switch {
	case err == nil:
		snapshots[sidecarPath] = sidecar
	case !errors.Is(err, fs.ErrNotExist):
		return nil, false
	}
	return snapshots, true
}
