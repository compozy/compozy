package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

// committedSessionProjectionError preserves a projection read failure after the
// authoritative metadata and catalog write have already committed.
type committedSessionProjectionError struct{ cause error }

func (e *committedSessionProjectionError) Error() string { return e.cause.Error() }
func (e *committedSessionProjectionError) Unwrap() error { return e.cause }

// persistSessionLifecycleState is the lifecycle transition choke point. Callers
// mutate the in-memory Session first, then this function durably writes
// meta.json before projecting the same snapshot into the global catalog. If the
// catalog write fails, meta.json remains the recovery source and boot repair
// reconciles the catalog from it.
func (m *Manager) persistSessionLifecycleState(ctx context.Context, session *Session, register bool) error {
	if session == nil {
		return fmt.Errorf("session: session is required")
	}
	if register && session.hasPendingReplacementReceipt() {
		// Archive and Later check projected membership under the same lock.
		if err := m.lifecycleMu.LockContext(ctx); err != nil {
			return fmt.Errorf("session: await replacement lifecycle lock: %w", err)
		}
		defer m.lifecycleMu.Unlock()
	}
	session.persistMu.Lock()
	defer session.persistMu.Unlock()
	return m.persistSessionLifecycleStateLocked(ctx, session, register)
}

func (m *Manager) persistSessionLifecycleStateLocked(ctx context.Context, session *Session, register bool) error {
	return m.persistSessionLifecycleStateWithAnnotation(ctx, session, register, nil, "", nil)
}

func (m *Manager) persistSessionLifecycleStateWithAnnotation(
	ctx context.Context, session *Session, register bool,
	annotation *store.SessionAnnotation, intent string, grant *store.ChildToolGrant,
) error {
	return m.persistSessionProjection(ctx, session, register, annotation, intent, grant, false)
}

// Repeated failures can have identical durable values. The event owner identifies a new occurrence.
func (m *Manager) persistBlockerOccurrence(ctx context.Context, s *Session) error {
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	return m.persistSessionProjection(ctx, s, false, nil, "", nil, true)
}

func (m *Manager) persistSessionProjection(ctx context.Context, session *Session, register bool,
	annotation *store.SessionAnnotation, intent string, grant *store.ChildToolGrant, raised bool) error {
	if err := m.writeMeta(session); err != nil {
		return err
	}
	return m.projectSessionLifecycleState(ctx, session, register, annotation, intent, grant, raised)
}

func (m *Manager) projectSessionLifecycleState(ctx context.Context, session *Session, register bool,
	annotation *store.SessionAnnotation, intent string, grant *store.ChildToolGrant, raised bool) error {
	if m.sessionCatalog == nil {
		m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, session.Info()))
		return nil
	}
	info := session.Info()
	if register {
		if receipt := session.takePendingDeriveReceipt(); receipt != nil {
			return m.registerDerivedSession(ctx, session, *receipt)
		}
		meta := session.Meta()
		if identity := creationIdentityFromMeta(&meta); identity != nil && m.creationStore != nil {
			if err := m.registerAnnotatedSessionCreation(
				ctx,
				info,
				&meta,
				*identity,
				annotation,
				intent,
				grant,
			); err != nil {
				return err
			}
		} else {
			row := sessionCatalogInfoFromRuntime(info)
			row.SpendInstanceID = meta.SpendInstanceID
			row.Annotation, row.AnnotationIntent, row.ChildToolGrant = annotation, intent, grant
			if err := m.sessionCatalog.RegisterSession(ctx, &row); err != nil {
				return fmt.Errorf("session: register catalog state for %q: %w", session.ID, err)
			}
		}
		if annotation != nil {
			// Initial registration is the durable creation receipt. The normal
			// activation path hydrates attention after this row is committed.
			m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, info))
			return nil
		}
		return m.finishSessionCatalogPersistence(ctx, session)
	}
	before, err := m.durableSessionInfoForLifecycleTransition(ctx, session.ID)
	if err != nil {
		return err
	}
	update := sessionCatalogStateUpdate(info)
	update.RepeatedBlocker = raised && ((before.StopVerificationFailed && info.StopVerificationFailed) ||
		(infoFailureNeedsAuth(info.Failure) && sessionFailureEqual(before.Failure, info.Failure)))
	update.AttentionTransition = raised || BadgeForInfo(before) != BadgeForInfo(info)
	if err := m.sessionCatalog.UpdateSessionState(ctx, update); err != nil {
		return fmt.Errorf("session: update catalog state for %q: %w", session.ID, err)
	}
	if err := m.hydrateSessionAttention(ctx, session); err != nil {
		return err
	}
	m.publishLifecycleAttentionTransition(ctx, before, session.Info())
	return nil
}

func (m *Manager) finishSessionCatalogPersistence(ctx context.Context, session *Session) error {
	if err := m.hydrateSessionAttention(ctx, session); err != nil {
		return &committedSessionProjectionError{cause: err}
	}
	m.publishSessionCatalogEvent(sessionCatalogEventFromInfo(CatalogEventUpserted, session.Info()))
	return nil
}

func (m *Manager) persistSessionIdentitySnapshot(
	ctx context.Context,
	metaPath string,
	meta *store.SessionMeta,
	info *Info,
) error {
	if err := store.WriteSessionMeta(metaPath, meta); err != nil {
		return fmt.Errorf("session: write meta for %q: %w", meta.ID, err)
	}
	if m.sessionCatalog == nil {
		return nil
	}
	row := sessionCatalogInfoFromRuntime(info)
	row.SpendInstanceID = meta.SpendInstanceID
	if err := m.sessionCatalog.RegisterSession(ctx, &row); err != nil {
		return fmt.Errorf("session: update catalog identity for %q: %w", meta.ID, err)
	}
	return nil
}

func (m *Manager) persistSessionMetadataOnly(session *Session) error {
	if session == nil {
		return fmt.Errorf("session: session is required")
	}
	session.persistMu.Lock()
	defer session.persistMu.Unlock()
	if err := m.writeMeta(session); err != nil {
		return err
	}
	m.recordCaseActivity(session)
	return nil
}

func (m *Manager) persistSessionCatalogFromMeta(ctx context.Context, meta *store.SessionMeta) error {
	return m.persistSessionCatalogSnapshot(ctx, meta, sessionInfoFromMeta(meta))
}

func (m *Manager) persistSessionCatalogSnapshot(
	ctx context.Context,
	meta *store.SessionMeta,
	info *Info,
) error {
	if m == nil || m.sessionCatalog == nil {
		return nil
	}
	if meta == nil || info == nil {
		return nil
	}
	if err := m.recoverCatalogWorktree(ctx, meta, info); err != nil {
		return err
	}
	if identity := creationIdentityFromMeta(meta); identity != nil && m.creationStore != nil {
		return m.registerAnnotatedSessionCreation(ctx, info, meta, *identity, nil, "", nil)
	}
	row := sessionCatalogInfoFromRuntime(info)
	row.SpendInstanceID = meta.SpendInstanceID
	if err := m.sessionCatalog.RegisterSession(ctx, &row); err != nil {
		return fmt.Errorf("session: register catalog state from metadata for %q: %w", meta.ID, err)
	}
	return nil
}

func (m *Manager) recoverCatalogWorktree(ctx context.Context, meta *store.SessionMeta, info *Info) error {
	if meta.WorktreeTransition != nil && meta.WorktreeTransition.Pending {
		bindingStore, ok := m.sessionCatalog.(store.SessionWorktreeBindingStore)
		if !ok {
			return errors.New("session: worktree binding recovery store is unavailable")
		}
		path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, meta.ID))
		if err := store.RecoverSessionWorktreeTransition(ctx, bindingStore, path, meta); err != nil {
			return fmt.Errorf("session: recover worktree binding: %w", err)
		}
		info.WorktreeID = meta.WorktreeIDValue()
	}
	return nil
}

func (m *Manager) registerAnnotatedSessionCreation(
	ctx context.Context, info *Info, meta *store.SessionMeta, identity store.SessionCreationIdentity,
	annotation *store.SessionAnnotation, intent string, grant *store.ChildToolGrant,
) error {
	if err := m.persistCreationProfile(ctx, meta, identity); err != nil {
		return err
	}
	row := sessionCatalogInfoFromRuntime(info)
	row.SpendInstanceID = meta.SpendInstanceID
	row.Annotation, row.AnnotationIntent, row.ChildToolGrant = annotation, intent, grant
	if _, err := m.creationStore.RegisterSessionWithCreationIdentity(ctx, &row, identity); err != nil {
		return fmt.Errorf("session: register creation identity for %q: %w", meta.ID, err)
	}
	return nil
}

func (m *Manager) persistCreationProfile(
	ctx context.Context, meta *store.SessionMeta, identity store.SessionCreationIdentity,
) error {
	if meta == nil {
		return errors.New("session: creation metadata is required")
	}
	if m.creationStore == nil || meta.CreationProfile == nil {
		return fmt.Errorf("session: creation store/profile is unavailable for %q", meta.ID)
	}
	profileRef, err := m.creationStore.PutSessionCreationProfile(ctx, *meta.CreationProfile)
	if err != nil {
		return fmt.Errorf("session: persist creation profile for %q: %w", meta.ID, err)
	}
	if profileRef != identity.CreationProfileRef {
		return fmt.Errorf("session: creation profile ref changed for %q", meta.ID)
	}
	return nil
}

func sessionCatalogInfoFromRuntime(info *Info) store.SessionInfo {
	if info == nil {
		return store.SessionInfo{}
	}
	result := store.SessionInfo{
		CatalogInstance: info.CatalogInstance,
		InstanceID:      info.InstanceID,
		Annotation:      info.Annotation,
		InitiatorKind:   info.InitiatorKind, InitiatorID: info.InitiatorID,
		StartedBy:                info.StartedBy,
		EffectiveWorkspaceAccess: info.EffectiveWorkspaceAccess,
		VerdictOnly:              info.VerdictOnly,
		ID:                       info.ID,
		ProfileID:                info.ProfileID,
		Name:                     info.Name,
		AgentName:                info.AgentName,
		Provider:                 info.Provider,
		Model:                    info.Model,
		ReasoningEffort:          info.ReasoningEffort,
		Speed:                    info.Speed,
		SpeedResolution:          speedpkg.CloneResolution(info.SpeedResolution),
		RuntimeStatus:            info.RuntimeStatus,
		RuntimeTransition:        info.RuntimeTransition,
		RuntimeFailure:           info.RuntimeFailure,
		RuntimeGeneration:        info.RuntimeGeneration,
		SelectedRuntime:          storeSessionRuntimeSelection(info.SelectedRuntime),
		RuntimeSelectionRevision: info.RuntimeSelectionRevision,
		WorkspaceID:              info.WorkspaceID,
		WorktreeID:               info.WorktreeID,
		SessionType:              string(info.Type),
		Lineage:                  store.CloneSessionLineage(info.Lineage),
		State:                    string(info.State),
		ACPSessionID:             stringPointer(info.ACPSessionID),
		StopActor:                info.StopActor,
		StopSeq:                  info.StopSeq,
		StopReason:               info.StopReason,
		StopDetail:               info.StopDetail,
		StopEscalated:            info.StopEscalated,
		StopVerificationFailed:   info.StopVerificationFailed,
		Failure:                  store.CloneSessionFailure(info.Failure),
		Liveness:                 store.CloneSessionLivenessMeta(info.Liveness),
		SoulSnapshotID:           strings.TrimSpace(info.SoulSnapshotID),
		SoulDigest:               strings.TrimSpace(info.SoulDigest),
		ParentSoulDigest:         strings.TrimSpace(info.ParentSoulDigest),
		TranscriptEpoch:          info.TranscriptEpoch,
		Attention: &store.SessionAttention{
			PendingCredentialCount: info.PendingCredentialCount,
			PendingPermissionCount: info.PendingPermissionCount,
			PendingClarifyCount:    info.PendingClarifyCount,
			BlockerState:           info.BlockerState,
			AttentionRevision:      info.AttentionRevision,
			LastSettledRevision:    info.LastSettledRevision,
			LastSeenRevision:       info.LastSeenRevision,
			LastSeenAt:             cloneTimePointer(info.LastSeenAt),
			AttentionChangedAt:     cloneTimePointer(info.AttentionChangedAt),
			EndedEarlyTurnID:       info.EndedEarlyTurnID,
			Later:                  store.CloneSessionLater(info.Later),
			LaterReturnedAt:        cloneTimePointer(info.LaterReturnedAt),
			FailureSeenAt:          cloneTimePointer(info.FailureSeenAt),
		},
		ArchivedAt: cloneTimePointer(info.ArchivedAt),
		PinnedAt:   cloneTimePointer(info.PinnedAt),
		PinScope:   clonePinScope(info.PinScope),
		CreatedAt:  info.CreatedAt,
		UpdatedAt:  info.UpdatedAt,
	}
	result.SetACPOptions(storeOptionSelectionsFromACP(info.ACPOptions))
	result.SetRuntimeRecovery(info.RuntimeRecovery)
	return result
}

func sessionCatalogStateUpdate(info *Info) store.SessionStateUpdate {
	if info == nil {
		return store.SessionStateUpdate{}
	}
	return store.SessionStateUpdate{
		ID:                       info.ID,
		State:                    string(info.State),
		ACPSessionID:             stringPointer(info.ACPSessionID),
		RuntimeSet:               true,
		Provider:                 info.Provider,
		Model:                    info.Model,
		ReasoningEffort:          info.ReasoningEffort,
		Speed:                    info.Speed,
		ACPOptions:               storeOptionSelectionsFromACP(info.ACPOptions),
		SpeedResolution:          speedpkg.CloneResolution(info.SpeedResolution),
		RuntimeStatus:            info.RuntimeStatus,
		RuntimeTransition:        info.RuntimeTransition,
		RuntimeFailure:           info.RuntimeFailure,
		RuntimeGeneration:        info.RuntimeGeneration,
		RuntimeRecovery:          store.CloneSessionRuntimeRecovery(info.RuntimeRecovery),
		SelectedRuntimeSet:       true,
		SelectedRuntime:          storeSessionRuntimeSelection(info.SelectedRuntime),
		RuntimeSelectionRevision: info.RuntimeSelectionRevision,
		StopFactsSet:             true,
		StopActor:                info.StopActor,
		StopSeq:                  info.StopSeq,
		StopReasonSet:            true,
		StopReason:               stringPointer(string(info.StopReason)),
		StopDetail:               info.StopDetail,
		StopEscalated:            info.StopEscalated,
		StopVerificationFailed:   info.StopVerificationFailed,
		FailureSet:               true,
		Failure:                  store.CloneSessionFailure(info.Failure),
		Liveness:                 store.CloneSessionLivenessMeta(info.Liveness),
		UpdatedAt:                info.UpdatedAt,
	}
}
