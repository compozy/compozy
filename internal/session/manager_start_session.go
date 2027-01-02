package session

import (
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

// newStartingSession retains routing in memory so later configuration edits cannot redirect children.
func (s *sessionStartSpec) newStartingSession(
	resolved compozyconfig.ResolvedAgent,
	agentDef compozyconfig.AgentDef,
	storage sessionStartStorage,
	now time.Time,
) *Session {
	createdAt := s.createdAt
	if createdAt.IsZero() {
		createdAt = now
	}

	var retry store.SessionEarlyStopRetry
	var limitFallback *store.SessionLimitFallback
	var quotaWaitTTL *store.SessionQuotaWaitTTL
	if s.resumeMeta != nil {
		limitFallback = s.resumeMeta.LimitFallback.Clone()
		retry = s.resumeMeta.EarlyStopRetry.Clone()
		quotaWaitTTL = store.CloneSessionQuotaWaitTTL(s.resumeMeta.QuotaWaitTTL)
	}
	var generation int64
	if s.sidePromotion != nil {
		generation = s.sidePromotion.GenerationAtPromotion + 1
		if s.resumeMeta != nil {
			generation = max(generation, s.resumeMeta.RuntimeGeneration+1)
		}
	}
	var initialPermissions string
	if s.creator.Limits != nil || s.instanceCreatorBound {
		initialPermissions = string(s.permissions)
	}
	return &Session{RuntimeGeneration: generation,
		creator:              s.creator,
		spendInstanceID:      s.spendInstanceID,
		EffectivePermissions: initialPermissions,
		InitiatorKind:        s.initiatorKind, InitiatorID: s.initiatorID,
		EffectiveWorkspaceAccess: s.effectiveWorkspaceAccess,
		EffectiveSessionApproval: s.effectiveSessionApproval,
		PermissionRules:          append([]store.SessionPermissionRule(nil), s.permissionRules...),
		ID:                       s.sessionID, ProfileID: s.profileID, Name: s.sessionName, AgentName: resolved.Name,
		Provider: strings.TrimSpace(resolved.Provider), Model: strings.TrimSpace(resolved.Model),
		ReasoningEffort: strings.TrimSpace(s.reasoningEffort), Speed: s.speed,
		ACPOptions: acp.CloneSessionConfigOptionSelections(s.acpOptions), WorkspaceID: s.workspace.ID,
		RuntimeStatus:             RuntimeStatusBinding,
		SelectedRuntime:           cloneRuntimeSelection(s.selectedRuntime),
		RuntimeSelectionRevision:  s.runtimeSelectionRevision,
		effectiveProviderAuthMode: resolved.AuthMode,
		providerHomePolicy:        resolved.HomePolicy,
		Workspace:                 s.workspace.RootDir, WorktreeID: s.worktreeID, CWD: s.cwd,
		Type:    normalizeSessionType(s.sessionType),
		Lineage: store.CloneSessionLineage(s.lineage), State: StateStarting,
		stopActor: s.stopActor, stopSeq: s.stopSeq,
		stopReason: s.stopReason, stopDetail: s.stopDetail, failure: store.CloneSessionFailure(s.failure),
		ACPSessionID:        s.acpSessionID,
		acceptedRoute:       store.CloneSessionAcceptedRoute(s.acceptedRoute),
		restartBoundary:     store.CloneSessionRestartCheckpoint(s.restartBoundary),
		earlyStopRetry:      retry,
		limitFallback:       limitFallback,
		quotaWaitTTL:        quotaWaitTTL,
		TranscriptEpoch:     s.transcriptEpoch,
		sidePromotion:       s.sidePromotion.Clone(),
		derivation:          store.CloneSessionDerivation(s.derivation),
		importedContext:     store.CloneSessionImportedContext(s.importedContext),
		pendingResumeReplay: s.resumeReplayBlock,
		worktreeTransition:  store.CloneSessionWorktreeTransition(s.worktreeTransition),
		acceptedCommand:     s.command,
		SoulSnapshotID:      s.soulSnapshotID, SoulDigest: s.soulDigest, ParentSoulDigest: s.parentSoulDigest,
		AdvertisedCommands: store.CloneSessionAdvertisedCommands(s.advertisedCommands),
		CreatedAt:          createdAt, UpdatedAt: now, creationProfile: cloneCreationProfile(s.creationProfile),
		creationOptions:  cloneCreationOptions(s.creationOptions),
		creationIdentity: cloneCreationIdentity(s.creationIdentity), sessionDir: storage.sessionDir,
		metaPath: storage.metaPath, dbPath: storage.dbPath, recorder: storage.recorder,
		providerRoute: resolved,
		agentDef:      compozyconfig.CloneAgentDef(agentDef),
	}
}
