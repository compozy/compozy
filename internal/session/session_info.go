package session

import (
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

// Info returns a consistent snapshot of the current session state.
func (s *Session) Info() *Info {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.infoLocked()
}

// LiveInfo returns a consistent snapshot of an active session, including after idle process release.
func (s *Session) LiveInfo() (*Info, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.State != StateActive {
		return nil, false
	}
	return s.infoLocked(), true
}

// infoLocked returns a session snapshot; the caller must hold s.mu for reading or writing.
func (s *Session) infoLocked() *Info {
	acpCaps, acpCapsKnown := s.capabilitiesSnapshotLocked()
	leaderKernelToken, pendingPermission := s.runtimeSignalsLocked()
	resolution := s.reportedSpeedResolutionLocked(acpCaps)

	info := &Info{
		ActiveTurnID:    s.currentTurnID,
		Prompting:       s.isPromptingLocked(),
		InstanceID:      s.InstanceID,
		SpendInstanceID: s.spendInstanceID,
		InitiatorKind:   s.InitiatorKind, InitiatorID: s.InitiatorID,
		LeaderKernelToken:        leaderKernelToken,
		runtimeStrategy:          s.runtimeStrategyLocked(),
		Supervision:              CloneSupervisionState(s.supervisionState),
		QuotaWait:                s.quotaWaitLocked(),
		BusyInput:                s.busyInputStateLocked(acpCaps),
		ID:                       s.ID,
		ProfileID:                s.ProfileID,
		Name:                     s.Name,
		AgentName:                s.AgentName,
		Provider:                 s.Provider,
		ProviderHomePolicy:       s.providerHomePolicy,
		Model:                    s.Model,
		ReasoningEffort:          s.ReasoningEffort,
		Speed:                    s.Speed,
		ACPOptions:               acp.CloneSessionConfigOptionSelections(s.ACPOptions),
		SpeedResolution:          resolution,
		VerdictOnly:              s.creationProfile != nil && s.creationProfile.RuntimeMode == RuntimeModeVerdictOnly,
		RuntimeStatus:            s.RuntimeStatus,
		RuntimeTransition:        s.RuntimeTransition,
		RuntimeFailure:           strings.TrimSpace(s.RuntimeFailure),
		RuntimeGeneration:        s.RuntimeGeneration,
		RuntimeRecovery:          store.CloneSessionRuntimeRecovery(s.RuntimeRecovery),
		LimitFallback:            s.limitFallback.Clone(),
		SelectedRuntime:          cloneRuntimeSelection(s.SelectedRuntime),
		RuntimeSelectionRevision: s.RuntimeSelectionRevision,
		StartedBy:                s.creator.StartedBy,
		EffectiveWorkspaceAccess: s.EffectiveWorkspaceAccess,
		EffectiveSessionApproval: s.EffectiveSessionApproval,
		PermissionRules:          append([]store.SessionPermissionRule(nil), s.PermissionRules...),
		EffectivePermissions:     reportedPermissionMode(s.EffectivePermissions, acpCaps.PermissionModeDegraded),
		PermissionModeDegraded:   acpCaps.PermissionModeDegraded,
		WorkspaceID:              s.WorkspaceID,
		Workspace:                s.Workspace,
		WorktreeID:               s.WorktreeID,
		Type:                     normalizeSessionType(s.Type),
		Lineage:                  store.NormalizeSessionLineage(s.ID, s.Lineage),
		Derivation:               store.CloneSessionDerivation(s.derivation),
		FirstMessagePending:      sideFirstMessagePending(s.derivation, s.importedContext),
		State:                    s.State,
		PendingPermission:        pendingPermission,
		StopActor:                s.stopActor,
		StopSeq:                  s.stopSeq,
		StopReason:               s.stopReason,
		StopCause:                s.stopCause,
		StopDetail:               s.stopDetail,
		StopEscalated:            s.stopEscalated,
		StopVerificationFailed:   s.stopVerificationFailed,
		Failure:                  store.CloneSessionFailure(s.failure),
		ACPSessionID:             s.ACPSessionID,
		ProviderRoute:            s.effectiveProviderRouteLocked(),
		ACPCaps:                  acpCaps,
		ACPCapsKnown:             acpCapsKnown,
		AdvertisedCommands:       s.advertisedCommandsViewLocked(),
		Liveness:                 store.CloneSessionLivenessMeta(s.Liveness),
		SoulSnapshotID:           s.SoulSnapshotID,
		SoulDigest:               s.SoulDigest,
		ParentSoulDigest:         s.ParentSoulDigest,
		AttachedTo:               strings.TrimSpace(s.AttachedTo),
		AttachExpiresAt:          cloneSessionTimePtr(s.AttachExpiresAt),
		TranscriptEpoch:          s.TranscriptEpoch,
		CreatedAt:                s.CreatedAt,
		UpdatedAt:                s.UpdatedAt,
	}
	s.fillAttentionLocked(info)
	return info
}

func (s *Session) quotaWaitLocked() *QuotaWaitInfo {
	if s.quotaWait != nil {
		return s.quotaWait.Clone()
	}
	return QuotaWaitFromSupervision(s.supervisionState)
}

func (s *Session) fillAttentionLocked(info *Info) {
	info.PendingCredentialCount = s.PendingCredentialCount
	info.PendingPermissionCount = s.PendingPermissionCount
	info.PendingClarifyCount = s.PendingClarifyCount
	info.BlockerState = s.BlockerState
	info.AttentionRevision = s.AttentionRevision
	info.LastSettledRevision = s.LastSettledRevision
	info.LastSeenRevision = s.LastSeenRevision
	info.LastSeenAt = cloneSessionTimePtr(s.LastSeenAt)
	info.AttentionChangedAt = cloneSessionTimePtr(s.AttentionChangedAt)
	info.EndedEarlyTurnID = s.EndedEarlyTurnID
	info.FailureSeenAt = cloneSessionTimePtr(s.FailureSeenAt)
	info.PendingInteractions = clonePendingInteractions(s.PendingInteractions)
}

// currentState reads the state without an Info snapshot. Prompt delivery calls it for each event.
func (s *Session) currentState() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.State
}

// currentAgentName reads the agent name without an Info snapshot.
func (s *Session) currentAgentName() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.AgentName
}

// currentACPSessionID reads the provider session without an Info snapshot.
func (s *Session) currentACPSessionID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ACPSessionID
}

// IdentityInfo returns only the identity, provider, permission mode, state, and lineage links of a
// session. Event delivery reads it for each event. The lineage has no permission policy, and
// capabilities, commands, liveness, attention, and the other runtime fields stay zero.
func (s *Session) IdentityInfo() *Info {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	permissionModeDegraded := s.permissionModeDegradedLocked()
	links := store.SessionLineage{}
	if s.Lineage != nil {
		links = *s.Lineage
		links.PermissionPolicy = nil
	}
	return &Info{
		StartedBy:                s.creator.StartedBy,
		ID:                       s.ID,
		ProfileID:                s.ProfileID,
		Name:                     s.Name,
		AgentName:                s.AgentName,
		Provider:                 s.Provider,
		Model:                    s.Model,
		RuntimeSelectionRevision: s.RuntimeSelectionRevision,
		EffectivePermissions:     reportedPermissionMode(s.EffectivePermissions, permissionModeDegraded),
		PermissionModeDegraded:   permissionModeDegraded,
		WorkspaceID:              s.WorkspaceID,
		Workspace:                s.Workspace,
		WorktreeID:               s.WorktreeID,
		Type:                     normalizeSessionType(s.Type),
		Lineage:                  store.NormalizeSessionLineage(s.ID, &links),
		State:                    s.State,
		ACPSessionID:             s.ACPSessionID,
		SoulSnapshotID:           s.SoulSnapshotID,
		SoulDigest:               s.SoulDigest,
		CreatedAt:                s.CreatedAt,
		UpdatedAt:                s.UpdatedAt,
	}
}

// summaryInfo returns the snapshot without capabilities and advertised commands.
func (s *Session) summaryInfo() *Info {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.infoSummaryLocked()
}

// capsPermissionModeDegraded reads only the degradation bit without cloning ConfigOptions.
func (p *AgentProcess) capsPermissionModeDegraded() (bool, bool) {
	if p == nil {
		return false, false
	}
	if native, ok := p.native.(*acp.AgentProcess); ok && native != nil {
		return native.PermissionModeDegraded(), true
	}
	if p.capsSnapshotFn != nil {
		return p.capsSnapshotFn().PermissionModeDegraded, true
	}
	p.capsMu.RLock()
	degraded := p.caps.PermissionModeDegraded
	p.capsMu.RUnlock()
	return degraded, true
}

// permissionModeDegradedLocked prefers the bound process over the last known capabilities.
func (s *Session) permissionModeDegradedLocked() bool {
	if s.process != nil {
		if degraded, ok := s.process.capsPermissionModeDegraded(); ok {
			return degraded
		}
	}
	return s.ACPCaps.PermissionModeDegraded
}

// steerCapability reads only the steer capability without cloning full ACPCaps.
func (p *AgentProcess) steerCapability() compozyconfig.SteerCapability {
	if p == nil {
		return ""
	}
	if p.capsSnapshotFn != nil {
		return p.capsSnapshotFn().SteerCapability
	}
	p.capsMu.RLock()
	capVal := p.caps.SteerCapability
	p.capsMu.RUnlock()
	return capVal
}

// infoSummaryLocked returns a session snapshot without cloning heavy ACPCaps or AdvertisedCommands.
// Catalog scans, facets, and relation lookups use it and hydrate full caps only for returned rows.
func (s *Session) infoSummaryLocked() *Info {
	permissionModeDegraded := s.permissionModeDegradedLocked()
	leaderKernelToken, pendingPermission := s.runtimeSignalsLocked()

	return &Info{
		ActiveTurnID:    s.currentTurnID,
		Prompting:       s.isPromptingLocked(),
		InstanceID:      s.InstanceID,
		SpendInstanceID: s.spendInstanceID,
		InitiatorKind:   s.InitiatorKind, InitiatorID: s.InitiatorID,
		LeaderKernelToken:        leaderKernelToken,
		runtimeStrategy:          s.runtimeStrategyLocked(),
		Supervision:              CloneSupervisionState(s.supervisionState),
		QuotaWait:                s.quotaWaitLocked(),
		ID:                       s.ID,
		ProfileID:                s.ProfileID,
		Name:                     s.Name,
		AgentName:                s.AgentName,
		Provider:                 s.Provider,
		ProviderHomePolicy:       s.providerHomePolicy,
		Model:                    s.Model,
		ReasoningEffort:          s.ReasoningEffort,
		Speed:                    s.Speed,
		ACPOptions:               acp.CloneSessionConfigOptionSelections(s.ACPOptions),
		SpeedResolution:          speedpkg.CloneResolution(s.SpeedResolution),
		VerdictOnly:              s.creationProfile != nil && s.creationProfile.RuntimeMode == RuntimeModeVerdictOnly,
		RuntimeStatus:            s.RuntimeStatus,
		RuntimeTransition:        s.RuntimeTransition,
		RuntimeFailure:           strings.TrimSpace(s.RuntimeFailure),
		RuntimeGeneration:        s.RuntimeGeneration,
		RuntimeRecovery:          store.CloneSessionRuntimeRecovery(s.RuntimeRecovery),
		LimitFallback:            s.limitFallback.Clone(),
		SelectedRuntime:          cloneRuntimeSelection(s.SelectedRuntime),
		RuntimeSelectionRevision: s.RuntimeSelectionRevision,
		StartedBy:                s.creator.StartedBy,
		EffectiveWorkspaceAccess: s.EffectiveWorkspaceAccess,
		EffectiveSessionApproval: s.EffectiveSessionApproval,
		PermissionRules:          append([]store.SessionPermissionRule(nil), s.PermissionRules...),
		EffectivePermissions:     reportedPermissionMode(s.EffectivePermissions, permissionModeDegraded),
		PermissionModeDegraded:   permissionModeDegraded,
		WorkspaceID:              s.WorkspaceID,
		Workspace:                s.Workspace,
		WorktreeID:               s.WorktreeID,
		Type:                     normalizeSessionType(s.Type),
		Lineage:                  store.NormalizeSessionLineage(s.ID, s.Lineage),
		Derivation:               store.CloneSessionDerivation(s.derivation),
		FirstMessagePending:      sideFirstMessagePending(s.derivation, s.importedContext),
		State:                    s.State,
		PendingPermission:        pendingPermission,
		StopActor:                s.stopActor,
		StopSeq:                  s.stopSeq,
		StopReason:               s.stopReason,
		StopCause:                s.stopCause,
		StopDetail:               s.stopDetail,
		StopEscalated:            s.stopEscalated,
		StopVerificationFailed:   s.stopVerificationFailed,
		Failure:                  store.CloneSessionFailure(s.failure),
		ACPSessionID:             s.ACPSessionID,
		ProviderRoute:            s.effectiveProviderRouteLocked(),
		Liveness:                 store.CloneSessionLivenessMeta(s.Liveness),
		SoulSnapshotID:           s.SoulSnapshotID,
		SoulDigest:               s.SoulDigest,
		ParentSoulDigest:         s.ParentSoulDigest,
		AttachedTo:               strings.TrimSpace(s.AttachedTo),
		AttachExpiresAt:          cloneSessionTimePtr(s.AttachExpiresAt),
		TranscriptEpoch:          s.TranscriptEpoch,
		PendingCredentialCount:   s.PendingCredentialCount,
		PendingPermissionCount:   s.PendingPermissionCount,
		PendingClarifyCount:      s.PendingClarifyCount,
		BlockerState:             s.BlockerState,
		AttentionRevision:        s.AttentionRevision,
		LastSettledRevision:      s.LastSettledRevision,
		LastSeenRevision:         s.LastSeenRevision,
		LastSeenAt:               cloneSessionTimePtr(s.LastSeenAt),
		AttentionChangedAt:       cloneSessionTimePtr(s.AttentionChangedAt),
		EndedEarlyTurnID:         s.EndedEarlyTurnID,
		FailureSeenAt:            cloneSessionTimePtr(s.FailureSeenAt),
		PendingInteractions:      clonePendingInteractions(s.PendingInteractions),
		CreatedAt:                s.CreatedAt,
		UpdatedAt:                s.UpdatedAt,
	}
}

// hydrateLiveDetails fills heavy capability, busy-input, and command snapshots onto a summary Info.
func (s *Session) hydrateLiveDetails(info *Info) {
	if s == nil || info == nil {
		return
	}
	s.mu.RLock()
	acpCaps, acpCapsKnown := s.capabilitiesSnapshotLocked()
	resolution := s.reportedSpeedResolutionLocked(acpCaps)
	busyInput := s.busyInputStateLocked(acpCaps)
	effectivePerms := reportedPermissionMode(s.EffectivePermissions, acpCaps.PermissionModeDegraded)
	commands := s.advertisedCommandsViewLocked()
	s.mu.RUnlock()

	info.ACPCaps = acpCaps
	info.ACPCapsKnown = acpCapsKnown
	info.SpeedResolution = resolution
	info.BusyInput = busyInput
	info.EffectivePermissions = effectivePerms
	info.PermissionModeDegraded = acpCaps.PermissionModeDegraded
	info.AdvertisedCommands = commands
}

func (s *Session) capabilitiesSnapshotLocked() (acp.Caps, bool) {
	if s.process != nil {
		return s.process.CapsSnapshot(), true
	}
	return cloneCaps(s.ACPCaps), s.ACPCapsKnown
}

// RequestedRuntime returns the persisted intent of the current or last binding.
func (info *Info) RequestedRuntime() RuntimeSelection {
	if info != nil && info.LimitFallback != nil && info.LimitFallback.Original != nil {
		return *runtimeSelectionFromSessionStore(info.LimitFallback.Original)
	}
	return info.boundRuntime()
}
func (info *Info) boundRuntime() RuntimeSelection {
	if info == nil {
		return RuntimeSelection{}
	}
	return RuntimeSelection{
		Provider: info.Provider, Model: info.Model, ReasoningEffort: info.ReasoningEffort,
		Speed: info.Speed, ACPOptions: acp.CloneSessionConfigOptionSelections(info.ACPOptions),
	}
}

// EffectiveRuntime projects the latest provider observations while Info retains persisted intent.
func (info *Info) EffectiveRuntime() RuntimeSelection {
	if info == nil {
		return RuntimeSelection{}
	}
	runtime := info.boundRuntime()
	strategy := info.runtimeStrategy
	if strategy == "" {
		strategy = RuntimeStrategyForProvider(info.Provider)
	}
	if strategy != acp.RuntimeApplicationSessionConfig {
		return runtime
	}
	if option, ok := acp.ReasoningConfigOption(info.ACPCaps.ConfigOptions); ok {
		runtime.ReasoningEffort = strings.TrimSpace(option.CurrentValueID)
	} else if info.ACPCapsKnown {
		runtime.ReasoningEffort = ""
	}
	if current := acp.CurrentSpeed(info.ACPCaps.ConfigOptions); current != "" {
		runtime.Speed = current
	} else if info.SpeedResolution != nil && info.SpeedResolution.Status != speedpkg.ResolutionApplied {
		runtime.Speed = ""
	}
	return runtime
}

func (s *Session) runtimeStrategyLocked() acp.RuntimeApplicationStrategy {
	provider := strings.TrimSpace(s.providerRoute.RuntimeProvider)
	if provider == "" {
		provider = s.Provider
	}
	return RuntimeStrategyForProvider(provider)
}

// runtimeSignalsLocked reads process-owned UI signals while the session lock is held.
func (s *Session) runtimeSignalsLocked() (string, bool) {
	if s.process == nil {
		return "", false
	}
	return s.process.KernelToken, s.process.HasPendingPermission()
}

func (s *Session) recorderHandle() EventRecorder {
	if s == nil {
		return nil
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.recorder
}
