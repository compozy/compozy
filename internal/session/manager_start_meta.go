package session

import (
	"errors"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func sessionStartSpecFromMeta(
	meta *store.SessionMeta,
	workspace *workspacepkg.ResolvedWorkspace,
	cwd string,
) (sessionStartSpec, error) {
	if meta == nil || workspace == nil {
		return sessionStartSpec{}, errors.New("session: start metadata and workspace are required")
	}
	requestedSpeed, err := normalizeRequestedSpeed(meta.Speed)
	if err != nil {
		return sessionStartSpec{}, err
	}
	selectedRuntime, selectionRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	acpOptions := ACPOptionSelectionsFromStore(meta.ACPOptionsValue())
	spec := sessionStartSpec{
		computerPlacement: meta.ComputerPlacement,
		creator:           Creator{StartedBy: meta.StartedBy, Limits: meta.CreatorLimits},
		initiatorKind:     meta.InitiatorKind, initiatorID: meta.InitiatorID,
		sessionID:                meta.ID,
		worktreeTransition:       store.CloneSessionWorktreeTransition(meta.WorktreeTransition),
		profileID:                strings.TrimSpace(meta.ProfileID),
		sessionName:              meta.Name,
		agentName:                meta.AgentName,
		provider:                 strings.TrimSpace(meta.Provider),
		model:                    strings.TrimSpace(meta.Model),
		reasoningEffort:          strings.TrimSpace(meta.ReasoningEffort),
		speed:                    requestedSpeed,
		acpOptions:               acpOptions,
		selectedRuntime:          runtimeSelectionFromSessionStore(selectedRuntime),
		runtimeSelectionRevision: selectionRevision,
		effectiveWorkspaceAccess: meta.EffectiveWorkspaceAccess,
		effectiveSessionApproval: meta.EffectiveSessionApproval,
		permissionRules:          append([]store.SessionPermissionRule(nil), meta.PermissionRules...),
		permissions:              compozyconfig.PermissionMode(strings.TrimSpace(meta.EffectivePermissionsValue())),
		workspace:                *workspace,
		worktreeID:               strings.TrimSpace(meta.WorktreeIDValue()),
		cwd:                      cwd,
		sessionType:              normalizeSessionType(Type(meta.SessionType)),
		lineage:                  store.NormalizeSessionLineage(meta.ID, meta.Lineage),
		preserveDelegationPolicy: meta.Lineage != nil,
		stopActor:                meta.StopActor, stopSeq: meta.StopSeq,
		createdAt:               meta.CreatedAt,
		soulSnapshotID:          strings.TrimSpace(meta.SoulSnapshotID),
		soulDigest:              strings.TrimSpace(meta.SoulDigest),
		parentSoulDigest:        strings.TrimSpace(meta.ParentSoulDigest),
		creationProfile:         cloneCreationProfile(meta.CreationProfile),
		promptOverlay:           resolveEffectivePromptOverlay(meta),
		creationOptions:         cloneCreationOptions(meta.CreationOptions),
		creationIdentity:        creationIdentityFromMeta(meta),
		creationIdentityPinned:  meta.CreationProfile != nil,
		creationIdentityEnabled: meta.CreationProfile != nil,
		advertisedCommands:      store.CloneSessionAdvertisedCommands(meta.AdvertisedCommandsValue()),
		sidePromotion:           meta.SidePromotion.Clone(),
		derivation:              store.CloneSessionDerivation(meta.Derivation),
		importedContext:         store.CloneSessionImportedContext(meta.ImportedContext),
		resumeReplayBlock:       meta.PendingResumeReplayValue(),
	}
	if spec.creationProfile != nil {
		spec.runtimeMode = spec.creationProfile.RuntimeMode
		spec.allowedToolsOverride = append([]string(nil), spec.creationProfile.AllowedTools...)
		spec.deniedToolsOverride = append([]string(nil), spec.creationProfile.DeniedTools...)
	}
	return spec, nil
}
