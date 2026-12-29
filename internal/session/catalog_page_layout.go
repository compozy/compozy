package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// sessionCatalogPlacements reads folder placements for every page candidate in
// one bounded lookup so manual ordering and folder decoration share one view.
func (m *Manager) sessionCatalogPlacements(
	ctx context.Context,
	durable []store.SessionInfo,
	active []store.SessionInfo,
) (map[string]store.SessionPlacement, error) {
	layout, ok := m.sessionCatalog.(store.SessionLayoutStore)
	if !ok || layout == nil {
		return map[string]store.SessionPlacement{}, nil
	}
	ids := make([]string, 0, len(durable)+len(active))
	for index := range durable {
		ids = append(ids, durable[index].ID)
	}
	for index := range active {
		ids = append(ids, active[index].ID)
	}
	placements := make(map[string]store.SessionPlacement, len(ids))
	for start := 0; start < len(ids); start += store.MaxSessionPlacementLookup {
		end := min(start+store.MaxSessionPlacementLookup, len(ids))
		chunk, err := layout.SessionPlacements(ctx, ids[start:end])
		if err != nil {
			return nil, fmt.Errorf("session: read catalog placements: %w", err)
		}
		maps.Copy(placements, chunk)
	}
	return placements, nil
}

func sessionCatalogPlacedPosition(
	info *store.SessionInfo,
	sortKey string,
	placements map[string]store.SessionPlacement,
) store.SessionCatalogPosition {
	position := sessionCatalogPosition(info, sortKey)
	if sortKey != ListSortManual {
		return position
	}
	rank := store.SessionManualRootRank
	manual := store.SessionManualUnplacedPosition
	if placement, ok := placements[info.ID]; ok {
		manual = placement.Position
		if placement.FolderID != "" {
			rank = placement.FolderPosition
		}
	}
	position.ManualFolderRank = &rank
	position.ManualPosition = &manual
	position.PrimaryAt = info.CreatedAt.UTC()
	return position
}

func compareSessionCatalogManualPosition(left store.SessionCatalogPosition, right store.SessionCatalogPosition) int {
	if *left.ManualFolderRank != *right.ManualFolderRank {
		return *left.ManualFolderRank - *right.ManualFolderRank
	}
	if *left.ManualPosition != *right.ManualPosition {
		return *left.ManualPosition - *right.ManualPosition
	}
	if !left.CreatedAt.Equal(right.CreatedAt) {
		if left.CreatedAt.After(right.CreatedAt) {
			return -1
		}
		return 1
	}
	return compareStringsDescending(left.ID, right.ID)
}

func (m *Manager) pageSessionPlacements(
	ctx context.Context,
	page []store.SessionInfo,
	placements map[string]store.SessionPlacement,
) (map[string]store.SessionPlacement, error) {
	// Only manual order needs off-page placements to select the page.
	if placements == nil {
		return m.sessionCatalogPlacements(ctx, page, nil)
	}
	selected := make(map[string]store.SessionPlacement)
	for index := range page {
		if placement, ok := placements[page[index].ID]; ok {
			selected[placement.SessionID] = placement
		}
	}
	return selected, nil
}

// RowSelection preserves request order and indexes IDs for active session reads.
type RowSelection struct {
	ids      []string
	selected map[string]bool
}

// NewRowSelection keeps the first occurrence of each nonempty session ID.
func NewRowSelection(values []string) *RowSelection {
	rows := &RowSelection{
		ids:      make([]string, 0, len(values)),
		selected: make(map[string]bool, len(values)),
	}
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id != "" && !rows.selected[id] {
			rows.selected[id] = true
			rows.ids = append(rows.ids, id)
		}
	}
	return rows
}

// IDs returns the session IDs in request order. Callers must not modify the slice.
func (r *RowSelection) IDs() []string {
	if r == nil {
		return nil
	}
	return r.ids
}

// Includes accepts every session when a list has no row selection.
func (r *RowSelection) Includes(id string) bool {
	return r == nil || r.selected[id]
}

// readCatalogPageRows excludes live identities from the durable count, then
// decorates the active rows that the requested partition can return or summarize.
func (m *Manager) readCatalogPageRows(
	ctx context.Context,
	pager store.SessionCatalogPager,
	query ListQuery,
	durableQuery store.SessionCatalogPageQuery,
) (store.SessionCatalogPage, map[string]*Info, []store.SessionInfo, error) {
	infos, excluded := m.activeCatalogSnapshots(ctx, query)
	activeIDs := make([]string, 0, len(excluded)+len(infos)+len(query.InstanceMainIDs))
	activeIDs = append(activeIDs, excluded...)
	for _, info := range infos {
		activeIDs = append(activeIDs, info.ID)
	}
	if query.ExcludeInstanceMain {
		activeIDs = append(activeIDs, query.InstanceMainIDs...)
	}
	durableQuery.ExcludeIDs = activeIDs
	durable, err := m.readCatalogCandidates(ctx, pager, durableQuery, query.Rows)
	if err != nil {
		return store.SessionCatalogPage{}, nil, nil, fmt.Errorf("session: page durable catalog: %w", err)
	}
	applyCatalogInstances(durable.Sessions, query.InstanceSignals)
	query.catalogMains = durable.OverlayMains
	belongs := catalogFolderMembership(query.Folder, durable.FolderMemberIDs)
	var decorate func(*Info) bool
	if query.Folder != "" {
		decorate = catalogFolderDecoration(infos, durable.Sessions, belongs)
	}
	activeByID, _, activeMatches, err := m.projectActiveCatalogRows(ctx, query, infos, excluded, decorate)
	if err != nil {
		return store.SessionCatalogPage{}, nil, nil, err
	}
	activeMatches = slices.DeleteFunc(activeMatches, func(info store.SessionInfo) bool {
		return !query.Rows.Includes(info.ID) ||
			!belongs(info.ID) || query.ExcludeInstanceMain && slices.Contains(query.InstanceMainIDs, info.ID)
	})
	return durable, activeByID, activeMatches, nil
}

// Exact reads use the same scoped lookup as missing parents. Keep live relatives for child counts.
func (m *Manager) readCatalogCandidates(
	ctx context.Context, pager store.SessionCatalogPager, query store.SessionCatalogPageQuery, selection *RowSelection,
) (store.SessionCatalogPage, error) {
	if selection == nil {
		return pager.PageSessions(ctx, query)
	}
	reader, ok := m.catalogReadSource().(store.SessionCatalogAncestorReader)
	if !ok {
		return store.SessionCatalogPage{}, errors.New("session: catalog ancestor reader is required")
	}
	rows, err := reader.SessionCatalogAncestors(ctx, query, selection.ids)
	if err != nil {
		return store.SessionCatalogPage{}, err
	}
	return store.SessionCatalogPage{Sessions: rows}, nil
}

func catalogFolderMembership(folder string, members map[string]struct{}) func(string) bool {
	return func(id string) bool {
		_, member := members[id]
		return folder == "" || member != (folder == store.SessionCatalogRootFolder)
	}
}

// An active child outside the partition can still contribute to a visible
// parent's child counts, for example when the child has its own placement.
func catalogFolderDecoration(
	active []*Info, durable []store.SessionInfo, belongs func(string) bool,
) func(*Info) bool {
	relevantParents := make(map[string]struct{}, len(active)+len(durable))
	for _, info := range active {
		if belongs(info.ID) {
			relevantParents[info.ID] = struct{}{}
		}
	}
	for i := range durable {
		relevantParents[durable[i].ID] = struct{}{}
	}
	return func(info *Info) bool {
		_, countsForParent := relevantParents[store.HierarchyParentSessionID(info.Lineage)]
		return belongs(info.ID) || countsForParent
	}
}
