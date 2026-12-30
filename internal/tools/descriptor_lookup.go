package tools

import (
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/toolmeta"
)

type descriptorMetadataIndex struct {
	mu          sync.RWMutex
	byWorkspace map[string]map[ToolID]toolmeta.DescriptorMetadata
	lastVersion map[string]uint64
}

var _ toolmeta.DescriptorLookup = (*RuntimeRegistry)(nil)

// LookupToolMetadata returns descriptor metadata from the runtime registry.
func (r *RuntimeRegistry) LookupToolMetadata(
	workspaceID string,
	toolID string,
) (toolmeta.DescriptorMetadata, bool) {
	if r == nil {
		return toolmeta.DescriptorMetadata{}, false
	}
	id := ToolID(strings.TrimSpace(toolID))
	if err := id.Validate(); err != nil {
		return toolmeta.DescriptorMetadata{}, false
	}
	return r.descriptorMetadata.lookup(workspaceID, id)
}

func (i *descriptorMetadataIndex) rememberIndex(workspaceID string, index *registryIndex) {
	if i == nil || index == nil {
		return
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if index.version != 0 {
		i.mu.RLock()
		current := i.lastVersion[workspaceID]
		i.mu.RUnlock()
		if current == index.version {
			return
		}
	}
	entries := index.entries
	next := make(map[ToolID]toolmeta.DescriptorMetadata, len(entries))
	for _, entry := range entries {
		if entry == nil || !descriptorMetadataVisibleToWorkspace(entry.descriptor.Source, workspaceID) {
			continue
		}
		descriptor := entry.descriptor
		presentation := descriptor.Presentation()
		next[descriptor.ID] = toolmeta.DescriptorMetadata{
			ID:           descriptor.ID.String(),
			ReadOnly:     descriptor.ReadOnly,
			DisplayTitle: presentation.DisplayTitle,
			FriendlyVerb: presentation.FriendlyVerb,
			Preview:      presentation.Preview,
		}
	}
	i.mu.Lock()
	if i.byWorkspace == nil {
		i.byWorkspace = make(map[string]map[ToolID]toolmeta.DescriptorMetadata)
	}
	if i.lastVersion == nil {
		i.lastVersion = make(map[string]uint64)
	}
	i.byWorkspace[workspaceID] = next
	if index.version != 0 {
		i.lastVersion[workspaceID] = index.version
	} else {
		delete(i.lastVersion, workspaceID)
	}
	i.mu.Unlock()
}

func (i *descriptorMetadataIndex) lookup(
	workspaceID string,
	id ToolID,
) (toolmeta.DescriptorMetadata, bool) {
	if i == nil {
		return toolmeta.DescriptorMetadata{}, false
	}
	workspaceID = strings.TrimSpace(workspaceID)
	i.mu.RLock()
	defer i.mu.RUnlock()
	metadataByID, indexed := i.byWorkspace[workspaceID]
	if !indexed && workspaceID != "" {
		metadataByID = i.byWorkspace[""]
	}
	metadata, ok := metadataByID[id]
	return metadata, ok
}

func descriptorMetadataVisibleToWorkspace(source SourceRef, workspaceID string) bool {
	sourceWorkspaceID := strings.TrimSpace(source.WorkspaceID)
	workspaceScoped := sourceWorkspaceID != "" || strings.EqualFold(strings.TrimSpace(source.Scope), "workspace")
	if !workspaceScoped {
		return true
	}
	return workspaceID != "" && sourceWorkspaceID == workspaceID
}
