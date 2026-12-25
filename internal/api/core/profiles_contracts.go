package core

import (
	"github.com/compozy/compozy/internal/api/contract"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/gin-gonic/gin"
)

func profileContract(
	value profilepkg.Profile,
	workItems int,
	needsSetup bool,
	requirements []profilepkg.CredentialRequirement,
) contract.Profile {
	return contract.Profile{
		ID: value.ID, Name: value.Name, Color: value.Color, Icon: optionalString(value.Icon),
		Emoji: optionalString(value.Emoji), State: string(value.State), CreatedAt: value.CreatedAt,
		ArchivedAt: value.ArchivedAt, WorkItems: workItems, NeedsSetup: needsSetup,
		CredentialRequirements: credentialRequirementContracts(requirements),
	}
}

func credentialRequirementContracts(
	values []profilepkg.CredentialRequirement,
) []contract.ProfileCredentialRequirement {
	result := make([]contract.ProfileCredentialRequirement, 0, len(values))
	for _, value := range values {
		result = append(result, contract.ProfileCredentialRequirement{
			Provider: value.Provider, Slot: value.Slot,
			SourceExtension: value.SourceExtension, Missing: value.Missing,
		})
	}
	return result
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func repoChoice(values []string) profilepkg.RepoChoice {
	choice := profilepkg.RepoChoice{}
	if len(values) == 0 {
		choice.None = true
		return choice
	}
	if len(values) == 1 && values[0] == "all" {
		choice.All = true
		return choice
	}
	if len(values) == 1 && values[0] == "none" {
		choice.None = true
		return choice
	}
	choice.WorkspaceIDs = append([]string(nil), values...)
	return choice
}

func renamePlanContract(plan profilepkg.RenamePlan) contract.RenameProfilePlan {
	repos := make([]contract.ProfileFolderRef, 0, len(plan.RepoCandidates))
	for _, item := range plan.RepoCandidates {
		repos = append(repos, contract.ProfileFolderRef{
			WorkspaceID: item.WorkspaceID, WorkspaceName: item.WorkspaceName, Path: item.Path,
		})
	}
	return contract.RenameProfilePlan{
		Revision: plan.Revision, MachineFolders: plan.MachineFolders, RepoCandidates: repos,
		DormantPlacements: placementContracts(plan.DormantPlacements), VaultRefRewrites: plan.VaultRefRewrites,
	}
}

func renameResultContract(result profilepkg.RenameResult) contract.RenameProfileResponse {
	repos := make([]contract.ProfileRepoRenameOutcome, 0, len(result.RepoResults))
	for _, item := range result.RepoResults {
		repos = append(repos, contract.ProfileRepoRenameOutcome{
			WorkspaceID: item.WorkspaceID, Renamed: item.Renamed, Reason: item.Reason,
		})
	}
	return contract.RenameProfileResponse{
		Renamed: true, RepoResults: repos, DormantPlacements: placementContracts(result.DormantPlacements),
	}
}

func placementContracts(values []profilepkg.PlacementRef) []contract.ProfilePlacement {
	result := make([]contract.ProfilePlacement, 0, len(values))
	for _, value := range values {
		result = append(result, contract.ProfilePlacement{
			Extension: value.Extension, Resource: value.Resource, Profile: value.ProfileName,
		})
	}
	return result
}

func removalContract(value profilepkg.RemovalSummary) contract.ProfileRemovalSummary {
	return contract.ProfileRemovalSummary{
		AgentInstances: value.AgentInstances, AgentMemoryFiles: value.AgentMemoryFiles,
		Agents: value.Agents, Skills: value.Skills, Loops: value.Loops, MCPServers: value.MCPServers,
		ConfigKeys: value.ConfigKeys, CredentialOverrides: value.CredentialOverrides,
		DesktopPartitions: value.DesktopPartitions,
		PaletteUsage:      value.PaletteUsage, PaletteQueryHits: value.PaletteQueryHits,
		SessionLabelGroups: value.SessionLabelGroups, SessionLabels: value.SessionLabels,
		SessionLabelAssignments: value.SessionLabelAssignments,
		PalettePins:             value.PalettePins, TerminalApprovals: value.TerminalApprovals,
		EventSummaries: value.EventSummaries, ArchivedTaskRecords: value.ArchivedTaskRecords,
	}
}

func operationContracts(values []profilepkg.LifecycleOp) []contract.ProfileOperation {
	result := make([]contract.ProfileOperation, 0, len(values))
	for _, value := range values {
		result = append(result, operationContract(value))
	}
	return result
}

func operationContract(value profilepkg.LifecycleOp) contract.ProfileOperation {
	return contract.ProfileOperation{
		ID:      value.ID,
		Kind:    value.Kind,
		Profile: value.Profile,
		Status:  value.Status,
		Step:    value.Step,
		Error:   value.Error,
	}
}

func (h *BaseHandlers) profileSelections(
	c *gin.Context,
) ([]profilepkg.Selection, map[string]profilepkg.Profile, error) {
	selections, err := h.profileService().ListSelections(c.Request.Context())
	if err != nil {
		return nil, nil, err
	}
	profiles, err := h.profileService().List(c.Request.Context())
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]profilepkg.Profile, len(profiles))
	for _, item := range profiles {
		byID[item.ID] = item.Profile
	}
	return selections, byID, nil
}

func selectionContracts(
	values []profilepkg.Selection,
	profiles map[string]profilepkg.Profile,
) []contract.ProfileSelection {
	result := make([]contract.ProfileSelection, 0, len(values))
	for _, value := range values {
		profile, found := profiles[value.ProfileID]
		if !found {
			continue
		}
		selection := contract.ProfileSelection{
			Scope: contract.ProfileSelectionScope(value.Lens), WorkspaceID: value.WorkspaceID, Profile: profile.Name,
		}
		if profile.State == profilepkg.StateArchived {
			selection.Profile = profileDefaultName
			selection.Note = string(profilepkg.ResolutionNoteArchivedRememberedFallback)
		}
		result = append(result, selection)
	}
	return result
}
