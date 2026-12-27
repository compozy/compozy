package contract

// SurfaceInspectionPayload summarizes a live surface without exposing its content.
type SurfaceInspectionPayload struct {
	SurfaceID      string `json:"surface_id"`
	CatalogID      string `json:"catalog_id"`
	Origin         string `json:"origin"`
	Revision       int    `json:"revision"`
	ComponentCount int    `json:"component_count"`
}

// SurfaceInventoryResponse contains all live surfaces for one session.
type SurfaceInventoryResponse struct {
	Surfaces []SurfaceInspectionPayload `json:"surfaces"`
}

// ClearSurfaceRequest prevents clearing a surface changed since it was inspected.
type ClearSurfaceRequest struct {
	ExpectedRevision int `json:"expected_revision"`
}
