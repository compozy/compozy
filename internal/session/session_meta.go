package session

import (
	"time"

	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

const unknownValue = "unknown"

// Meta returns the current metadata snapshot for persistence.
func (s *Session) Meta() store.SessionMeta {
	if s == nil {
		return store.SessionMeta{}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.metaLocked()
}

func (s *Session) metaLocked() store.SessionMeta {
	identity := cloneCreationIdentity(s.creationIdentity)
	meta := store.SessionMeta{
		ID:                     s.ID,
		WorktreeTransition:     store.CloneSessionWorktreeTransition(s.worktreeTransition),
		ProfileID:              s.ProfileID,
		Name:                   s.Name,
		AgentName:              s.AgentName,
		Provider:               s.Provider,
		Model:                  s.Model,
		ReasoningEffort:        s.ReasoningEffort,
		Speed:                  s.Speed,
		RuntimeStatus:          s.RuntimeStatus,
		RuntimeTransition:      s.RuntimeTransition,
		RuntimeGeneration:      s.RuntimeGeneration,
		WorkspaceID:            s.WorkspaceID,
		SessionType:            string(normalizeSessionType(s.Type)),
		Lineage:                store.NormalizeSessionLineage(s.ID, s.Lineage),
		State:                  string(s.State),
		StopActor:              s.stopActor,
		StopSeq:                s.stopSeq,
		PendingStopActor:       s.pendingStopActor,
		StopReason:             stopReasonPointer(s.stopReason),
		StopDetail:             s.stopDetail,
		StopEscalated:          s.stopEscalated,
		StopVerificationFailed: s.stopVerificationFailed,
		Failure:                store.CloneSessionFailure(s.failure),
		ACPSessionID:           stringPointer(s.ACPSessionID),
		AcceptedRoute:          store.CloneSessionAcceptedRoute(s.acceptedRoute),
		Liveness:               store.CloneSessionLivenessMeta(s.Liveness),
		RestartBoundary:        store.CloneSessionRestartCheckpoint(s.restartBoundary),
		EarlyStopRetry:         s.earlyStopRetry.Clone(),
		LimitFallback:          s.limitFallback.Clone(),
		QuotaWaitTTL:           store.CloneSessionQuotaWaitTTL(s.quotaWaitTTL),
		SidePromotion:          s.sidePromotion.Clone(),
		Derivation:             store.CloneSessionDerivation(s.derivation),
		ImportedContext:        store.CloneSessionImportedContext(s.importedContext),
		CreationProfile:        cloneCreationProfile(s.creationProfile),
		CreationOptions:        cloneCreationOptions(s.creationOptions),
		SoulSnapshotID:         s.SoulSnapshotID,
		SoulDigest:             s.SoulDigest,
		ParentSoulDigest:       s.ParentSoulDigest,
		CreatedAt:              s.CreatedAt,
		UpdatedAt:              s.UpdatedAt,
	}
	// Stop intent is durable before termination; the catalog's terminal classification
	// is still published only after verified process exit.
	if s.stopCause != CauseNone && s.stopReason == "" {
		reason, detail := classifyStopReason(s.stopCause, nil, s.stopDetail)
		meta.StopReason, meta.StopDetail = stopReasonPointer(reason), detail
	}
	s.setRuntimeMetaLocked(&meta)
	meta.EffectiveWorkspaceAccess = s.EffectiveWorkspaceAccess
	meta.EffectiveSessionApproval = s.EffectiveSessionApproval
	meta.PermissionRules = append([]store.SessionPermissionRule(nil), s.PermissionRules...)
	meta.StartedBy, meta.CreatorLimits = s.creator.StartedBy, s.creator.Limits
	meta.InitiatorKind, meta.InitiatorID = s.InitiatorKind, s.InitiatorID
	meta.SpendInstanceID = s.spendInstanceID
	meta.SetEffectivePermissions(s.EffectivePermissions)
	meta.SetEffectiveProviderAuthMode(string(s.effectiveProviderAuthMode))
	meta.SetWorktreeID(s.WorktreeID)
	meta.SetCWD(s.CWD)
	meta.SetAdvertisedCommands(s.AdvertisedCommands)
	if identity != nil {
		meta.CreationProfileRef = identity.CreationProfileRef
		meta.PolicySpecDigest = identity.PolicySpecDigest
		meta.CreationDigest = identity.CreationDigest
	}
	return meta
}

func (s *Session) setRuntimeMetaLocked(meta *store.SessionMeta) {
	if s.process != nil {
		caps := s.process.CapsSnapshot()
		meta.SpeedResolution = s.speedResolutionForCapsLocked(caps)
		meta.PermissionModeDegraded = caps.PermissionModeDegraded
	} else {
		meta.SpeedResolution = speedpkg.CloneResolution(s.SpeedResolution)
		meta.PermissionModeDegraded = s.ACPCaps.PermissionModeDegraded
	}
	meta.SetPendingResumeReplay(s.pendingResumeReplay)
	meta.SetRuntimeFailure(s.RuntimeFailure)
	meta.SetRuntimeSelection(store.NewSessionRuntimeSelectionState(
		storeSessionRuntimeSelection(s.SelectedRuntime),
		s.RuntimeSelectionRevision,
	))
	meta.SetACPOptions(storeOptionSelectionsFromACP(s.ACPOptions))
	meta.SetRuntimeRecovery(s.RuntimeRecovery)
}

func (s *Session) meta() store.SessionMeta {
	return s.Meta()
}

func cloneTimePointer(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	return new(*value)
}
