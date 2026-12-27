package hooks

import (
	"slices"
	"strings"
)

// HookPlacement keeps optional projection scope outside the copied declaration value.
type HookPlacement struct {
	// ProjectConsentKey identifies the project declaration even if a broken file prevents a reload.
	ProjectConsentKey  string   `json:"-"                    yaml:"-"`
	ProfileID          string   `json:"profile_id,omitempty" yaml:"profile_id,omitempty"`
	ShadowedWorkspaces []string `json:"-"                    yaml:"-"`
}

func (d HookDecl) PlacementConsentKey() string {
	if d.HookPlacement == nil {
		return ""
	}
	return d.ProjectConsentKey
}

func (d HookDecl) PlacementProfileID() string {
	if d.HookPlacement == nil {
		return ""
	}
	return d.ProfileID
}

func (d HookDecl) PlacementWorkspaces() []string {
	if d.HookPlacement == nil {
		return nil
	}
	return d.ShadowedWorkspaces
}

func (d HookDecl) WithPlacement(profileID string, workspaces []string) HookDecl {
	if strings.TrimSpace(profileID) == "" && len(workspaces) == 0 && d.PlacementConsentKey() == "" {
		d.HookPlacement = nil
	} else {
		d.HookPlacement = &HookPlacement{
			ProjectConsentKey:  d.PlacementConsentKey(),
			ProfileID:          strings.TrimSpace(profileID),
			ShadowedWorkspaces: slices.Clone(workspaces),
		}
	}
	return d
}

func (d HookDecl) ClonePlacement() *HookPlacement {
	return d.WithPlacement(d.PlacementProfileID(), d.PlacementWorkspaces()).HookPlacement
}
