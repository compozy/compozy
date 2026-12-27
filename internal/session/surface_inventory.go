package session

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/ui/a2ui"
)

// SurfaceInspection is a bounded summary of a live session surface.
type SurfaceInspection struct {
	SurfaceID      string `json:"surface_id"`
	CatalogID      string `json:"catalog_id"`
	Origin         string `json:"origin"`
	Revision       int    `json:"revision"`
	ComponentCount int    `json:"component_count"`
}

// InspectSurfaces reads the authoritative session surface state, including older transcript pages.
func (m *Manager) InspectSurfaces(ctx context.Context, sessionID string) ([]SurfaceInspection, error) {
	sessionID = strings.TrimSpace(sessionID)
	ctx, release, err := m.lockSurfaces(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	defer release()
	state, err := m.loadSurfaceState(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	surfaces := make([]SurfaceInspection, 0, len(state.surfaces))
	for _, surface := range state.surfaces {
		if surface == nil || surface.Deleted {
			continue
		}
		surfaces = append(
			surfaces,
			SurfaceInspection{
				SurfaceID:      surface.ID,
				CatalogID:      surface.CatalogID,
				Origin:         sessionID,
				Revision:       surface.Revision,
				ComponentCount: len(surface.Components),
			},
		)
	}
	slices.SortFunc(surfaces, func(a, b SurfaceInspection) int { return strings.Compare(a.SurfaceID, b.SurfaceID) })
	return surfaces, nil
}

// ClearSurface records a tombstone only when the displayed revision is current.
func (m *Manager) ClearSurface(ctx context.Context, sessionID, surfaceID string, expectedRevision int) error {
	surfaceID = strings.TrimSpace(surfaceID)
	if surfaceID == "" || expectedRevision <= 0 {
		return a2ui.Errorf(a2ui.ReasonStaleRevision, "/expected_revision", "a current surface revision is required")
	}
	message, err := json.Marshal(
		a2ui.Message{Version: a2ui.ProtocolVersion, DeleteSurface: &a2ui.DeleteSurface{SurfaceID: surfaceID}},
	)
	if err != nil {
		return fmt.Errorf("session: encode surface deletion: %w", err)
	}
	_, err = m.PublishSurface(
		ctx,
		SurfaceBatch{
			SessionID:         sessionID,
			ExpectedSurfaceID: surfaceID,
			ExpectedRevision:  expectedRevision,
			Messages:          []json.RawMessage{message},
		},
	)
	return err
}
