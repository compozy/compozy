package sessionrows

import (
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type snapshotIndex struct {
	children map[string][]*store.SessionCatalogRow
	receipts map[string][]store.SessionDeletedDerivation
	hidden   map[string]bool
	mains    map[string]store.SessionCatalogMainOwner
	folders  map[string]*store.SessionCatalogRow
	pins     map[string]store.SessionPinScope
	families map[string]family
}

type family struct {
	prompted, unsettled bool
}

func buildIndex(s *snapshot) snapshotIndex {
	index := snapshotIndex{
		children: make(map[string][]*store.SessionCatalogRow),
		receipts: make(map[string][]store.SessionDeletedDerivation),
		hidden:   make(map[string]bool),
		mains:    make(map[string]store.SessionCatalogMainOwner, len(s.InstanceMains)),
		folders:  make(map[string]*store.SessionCatalogRow),
		pins:     make(map[string]store.SessionPinScope),
		families: make(map[string]family),
	}
	for _, main := range s.InstanceMains {
		index.mains[main.ID] = store.SessionCatalogMainOwner{WorkspaceID: main.WorkspaceID, ProfileID: main.ProfileID}
	}
	for id, row := range s.byID {
		if row.ParentID != "" && row.Kind != store.LineageKindFork {
			index.children[row.ParentID] = append(index.children[row.ParentID], row)
		}
		if row.HumanPrompt || row.Badge != badgeStopped {
			index.recordFamily(id, row)
			if child(row) && row.RootID != "" {
				index.recordFamily(row.RootID, row)
			}
		}
	}
	predecessors := make(map[string]string, len(s.Replacements))
	for _, edge := range s.Replacements {
		index.hidden[edge.SourceID] = true
		predecessors[edge.ChildID] = edge.SourceID
	}
	for _, receipt := range s.Receipts {
		if receipt.Kind == store.LineageKindContinue {
			index.receipts[receipt.SourceID] = append(index.receipts[receipt.SourceID], receipt)
		}
	}
	index.indexPins(s, predecessors)
	index.hideSides(s)
	index.indexFolders(s)
	return index
}

func child(row *store.SessionCatalogRow) bool {
	return row.ParentID != "" && !row.Kind.Derived()
}

func (index *snapshotIndex) recordFamily(id string, row *store.SessionCatalogRow) {
	state := index.families[id]
	state.unsettled = state.unsettled || row.Badge != badgeStopped
	state.prompted = state.prompted || row.HumanPrompt
	index.families[id] = state
}

func (index *snapshotIndex) hideSides(s *snapshot) {
	type sideMember struct{ ID, WorkspaceID, ProfileID string }
	var queue []sideMember
	seen := make(map[sideMember]bool)
	for _, receipt := range s.Receipts {
		if receipt.Kind == store.LineageKindSide && s.byID[receipt.ChildID] == nil {
			queue = append(queue, sideMember{
				ID: receipt.ChildID, WorkspaceID: receipt.WorkspaceID, ProfileID: receipt.ProfileID,
			})
		}
	}
	for id, row := range s.byID {
		if row.Kind == store.LineageKindSide {
			queue = append(
				queue,
				sideMember{ID: id, WorkspaceID: row.WorkspaceID, ProfileID: row.ProfileID},
			)
		}
	}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		if seen[parent] {
			continue
		}
		seen[parent] = true
		index.hidden[parent.ID] = true
		for _, row := range index.children[parent.ID] {
			if child(row) && row.WorkspaceID == parent.WorkspaceID && row.ProfileID == parent.ProfileID {
				queue = append(
					queue,
					sideMember{ID: row.ID, WorkspaceID: row.WorkspaceID, ProfileID: row.ProfileID},
				)
			}
		}
	}
}

func (index *snapshotIndex) indexFolders(s *snapshot) {
	var queue []*store.SessionCatalogRow
	for id, row := range s.byID {
		if row.FolderID != "" {
			index.folders[id] = row
			queue = append(queue, row)
		}
	}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, row := range index.children[parent.ID] {
			if row.Position != store.SessionManualUnplacedPosition || index.folders[row.ID] != nil ||
				row.WorkspaceID != parent.WorkspaceID || row.ProfileID != index.folders[parent.ID].PlacementProfileID ||
				row.Kind == store.LineageKindContinue && parent.FolderID != "" {
				continue
			}
			index.folders[row.ID] = index.folders[parent.ID]
			queue = append(queue, row)
		}
	}
}

// A receipt can bridge continuations but cannot act as a parent for a new child.
type member struct {
	id               string
	carried, receipt bool
}

func inThread(seed, row *store.SessionCatalogRow) bool {
	return row != nil && row.WorkspaceID == seed.WorkspaceID && row.ProfileID == seed.ProfileID
}

func (parent member) carries(row *store.SessionCatalogRow) bool {
	if row.Kind == store.LineageKindContinue {
		return parent.carried
	}
	return child(row) && !parent.receipt
}

func (index *snapshotIndex) descendants(
	s *snapshot,
	seed *store.SessionCatalogRow,
	predecessors map[string]string,
	mains map[string]bool,
) map[member]bool {
	queue := []member{{id: seed.ID}}
	seen := make(map[member]bool)
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		if seen[parent] {
			continue
		}
		seen[parent] = true
		if predecessor := s.byID[predecessors[parent.id]]; !parent.receipt && inThread(seed, predecessor) {
			queue = append(queue, member{id: predecessor.ID, carried: parent.carried})
		}
		for _, row := range index.children[parent.id] {
			if inThread(seed, row) && !mains[row.ID] && parent.carries(row) {
				queue = append(queue, member{id: row.ID, carried: true})
			}
		}
		if !parent.carried {
			continue
		}
		for _, receipt := range index.receipts[parent.id] {
			if receipt.WorkspaceID == seed.WorkspaceID && receipt.ProfileID == seed.ProfileID &&
				(mains == nil || s.byID[receipt.ChildID] == nil) {
				queue = append(queue, member{id: receipt.ChildID, carried: true, receipt: true})
			}
		}
	}
	return seen
}

func (index *snapshotIndex) indexPins(s *snapshot, predecessors map[string]string) {
	nested := make(map[string]bool)
	for id, row := range s.byID {
		if row.PinnedAt == nil || index.hidden[id] || nested[id] {
			continue
		}
		scope := store.SessionPinScope{RootID: id, Position: row.PinPosition}
		if row.ArchivedAt != nil || row.LaterState() != nil {
			index.pins[id] = scope
			continue
		}
		// A later outer pin supersedes each nested pin and every member it carries.
		for node := range index.descendants(s, row, predecessors, nil) {
			if node.receipt {
				continue
			}
			if node.carried && node.id != id {
				nested[node.id] = true
			}
			index.pins[node.id] = scope
		}
	}
	for id, scope := range index.pins {
		if nested[scope.RootID] {
			delete(index.pins, id)
		}
	}
}

func (s *snapshot) threadMembers(facets *store.SessionListFacets) map[string]bool {
	if facets == nil || facets.InstanceThreads == store.SessionInstanceThreadsInclude {
		return nil
	}
	mains := make(map[string]bool, len(facets.InstanceThreadMainIDs))
	for _, id := range facets.InstanceThreadMainIDs {
		if id = strings.TrimSpace(id); id != "" {
			mains[id] = true
		}
	}
	members := make(map[string]bool)
	for id := range mains {
		if row := s.byID[id]; row != nil {
			for node := range s.index.descendants(s, row, nil, mains) {
				members[node.id] = true
			}
		}
	}
	return members
}
