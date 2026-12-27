package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

// AttentionSummary derives exact counts with the same badge authority used by row payloads.
func (m *Manager) AttentionSummary(
	ctx context.Context,
	readScope store.ReadScope,
	signals store.SessionInstanceSignals,
) (store.SessionAttentionSummary, error) {
	if m == nil {
		return store.SessionAttentionSummary{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return store.SessionAttentionSummary{}, errors.New("session: attention summary context is required")
	}
	// An empty map still requests the projection when the operator has no always-on agents.
	if signals == nil {
		signals = store.SessionInstanceSignals{}
	}
	facets, err := m.catalogFacets(ctx, ListQuery{
		ReadScope:     readScope,
		AllWorkspaces: true,
		Archive:       ArchiveExclude,
	}, signals)
	if err != nil {
		return store.SessionAttentionSummary{}, err
	}
	summary := store.SessionAttentionSummary{
		WorkingProfileIDs: make([]string, 0, len(facets.WorkingProfiles)),
		TerminalApprovals: facets.TerminalApprovals,
		NeedsYou:          facets.Facets.NeedsYou,
		Finished:          facets.Facets.Finished,
		ByWorkspace:       make([]store.WorkspaceAttentionSummary, 0, len(facets.ByWorkspace)),
	}
	for _, profile := range facets.ByProfile {
		if facets.WorkingProfiles[profile.ProfileID] {
			summary.WorkingProfileIDs = append(summary.WorkingProfileIDs, profile.ProfileID)
		}
	}
	for _, workspace := range facets.ByWorkspace {
		if workspace.Facets.NeedsYou == 0 && workspace.Facets.Finished == 0 {
			continue
		}
		summary.ByWorkspace = append(summary.ByWorkspace, store.WorkspaceAttentionSummary{
			WorkspaceID: workspace.WorkspaceID,
			NeedsYou:    workspace.Facets.NeedsYou,
			Finished:    workspace.Facets.Finished,
		})
	}
	return summary, nil
}

func workingOutsideSubagents(info *Info, badge Badge, signals store.SessionInstanceSignals) bool {
	if info.Lineage != nil && info.Lineage.SpawnRole == store.SubagentSpawnRole {
		return false
	}
	if _, ok := signals[info.ID]; !ok {
		return badge == BadgeRunning
	}
	// Instance signals affect the tray only. Keep the original attention counts intact.
	row := *info
	overlayCatalogInstance(&row, signals)
	return BadgeForInfo(&row) == BadgeRunning
}
