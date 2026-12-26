package contract

import "time"

type ProjectDeclarationApprovalRequest struct {
	WorkspaceID string `json:"workspace_id"`
	Profile     string `json:"profile,omitempty"`
	Digest      string `json:"digest"`
}

type ProjectDeclarationDetail struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

type ProjectDeclarationPayload struct {
	ID         string                     `json:"id"`
	Kind       string                     `json:"kind"`
	Source     string                     `json:"source"`
	Name       string                     `json:"name"`
	Details    []ProjectDeclarationDetail `json:"details"`
	Digest     string                     `json:"digest"`
	State      string                     `json:"state"`
	Active     bool                       `json:"active"`
	ApprovedAt time.Time                  `json:"approved_at,omitzero"`
}

type ProjectDeclarationsResponse struct {
	Declarations []ProjectDeclarationPayload `json:"declarations"`
}

type ProjectDeclarationResponse struct {
	Declaration ProjectDeclarationPayload `json:"declaration"`
}
