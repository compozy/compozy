package contract

import "github.com/compozy/compozy/internal/remoteproto"

const CapabilityProjectAdd = "project-add/1"

type AddComputerProjectRequest struct {
	WorkspaceID string `json:"workspace_id"`
}

type ComputerProjectMissing struct {
	State string `json:"state"`
	Name  string `json:"name"`
}

type AddComputerProjectResponse struct {
	ComputerID  remoteproto.ComputerID    `json:"computer_id"`
	Name        string                    `json:"name"`
	WorkspaceID string                    `json:"workspace_id"`
	Path        string                    `json:"path"`
	Created     *bool                     `json:"created"`
	Preference  int                       `json:"preference"`
	Missing     *[]ComputerProjectMissing `json:"missing"`
}
