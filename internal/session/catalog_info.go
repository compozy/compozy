package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

func activeCatalogMatch(row *store.SessionInfo, activeByID map[string]*Info) *Info {
	if active := activeByID[strings.TrimSpace(row.ID)]; active != nil {
		snapshot := *active
		snapshot.Restart = restartProjection(active, row.Interruption)
		return &snapshot
	}
	return InfoFromCatalog(row)
}

// InfoFromCatalog projects a stored session into the live catalog view.
func InfoFromCatalog(info *store.SessionInfo) *Info {
	attention := info.AttentionSnapshot()
	result := &Info{
		catalogQuotaWait: info.WaitingForQuota,
		CatalogInstance:  info.CatalogInstance,
		Annotation:       info.Annotation,
		InstanceID:       info.InstanceID,
		InitiatorKind:    info.InitiatorKind, InitiatorID: info.InitiatorID,
		VerdictOnly:              info.VerdictOnly,
		ID:                       strings.TrimSpace(info.ID),
		ProfileID:                strings.TrimSpace(info.ProfileID),
		Name:                     strings.TrimSpace(info.Name),
		AgentName:                strings.TrimSpace(info.AgentName),
		Provider:                 strings.TrimSpace(info.Provider),
		Model:                    strings.TrimSpace(info.Model),
		ReasoningEffort:          strings.TrimSpace(info.ReasoningEffort),
		Speed:                    info.Speed,
		ACPOptions:               ACPOptionSelectionsFromStore(info.ACPOptionsValue()),
		SpeedResolution:          speedpkg.CloneResolution(info.SpeedResolution),
		RuntimeStatus:            info.RuntimeStatus,
		RuntimeTransition:        info.RuntimeTransition,
		RuntimeFailure:           strings.TrimSpace(info.RuntimeFailure),
		RuntimeGeneration:        info.RuntimeGeneration,
		RuntimeRecovery:          info.RuntimeRecoveryValue(),
		SelectedRuntime:          runtimeSelectionFromSessionStore(info.SelectedRuntime),
		RuntimeSelectionRevision: info.RuntimeSelectionRevision,
		WorkspaceID:              strings.TrimSpace(info.WorkspaceID),
		StartedBy:                info.StartedBy,
		EffectiveWorkspaceAccess: strings.TrimSpace(info.EffectiveWorkspaceAccess),
		WorktreeID:               strings.TrimSpace(info.WorktreeID),
		Type:                     Type(strings.TrimSpace(info.SessionType)),
		Lineage:                  store.CloneSessionLineage(info.Lineage),
		State:                    State(strings.TrimSpace(info.State)),
		StopActor:                info.StopActor,
		StopSeq:                  info.StopSeq,
		StopReason:               info.StopReason,
		StopEscalated:            info.StopEscalated,
		StopVerificationFailed:   info.StopVerificationFailed,
		StopDetail:               strings.TrimSpace(info.StopDetail),
		Failure:                  store.CloneSessionFailure(info.Failure),
		ACPSessionID:             stringValue(info.ACPSessionID),
		Liveness:                 store.CloneSessionLivenessMeta(info.Liveness),
		SoulSnapshotID:           strings.TrimSpace(info.SoulSnapshotID),
		SoulDigest:               strings.TrimSpace(info.SoulDigest),
		ParentSoulDigest:         strings.TrimSpace(info.ParentSoulDigest),
		AttachedTo:               strings.TrimSpace(info.AttachedToValue()),
		AttachExpiresAt:          cloneTimePointer(info.AttachExpiresAtValue()),
		TranscriptEpoch:          info.TranscriptEpoch,
		PendingCredentialCount:   attention.PendingCredentialCount,
		PendingPermissionCount:   attention.PendingPermissionCount,
		PendingClarifyCount:      attention.PendingClarifyCount,
		BlockerState:             attention.BlockerState,
		AttentionRevision:        attention.AttentionRevision,
		LastSettledRevision:      attention.LastSettledRevision,
		LastSeenRevision:         attention.LastSeenRevision,
		LastSeenAt:               cloneTimePointer(attention.LastSeenAt),
		AttentionChangedAt:       cloneTimePointer(attention.AttentionChangedAt),
		EndedEarlyTurnID:         attention.EndedEarlyTurnID,
		ArchivedAt:               cloneTimePointer(info.ArchivedAt),
		PinnedAt:                 cloneTimePointer(info.PinnedAt),
		PinScope:                 clonePinScope(info.PinScope),
		Later:                    store.CloneSessionLater(info.LaterState()),
		LaterReturnedAt:          cloneTimePointer(info.LaterReturnedAtValue()),
		FailureSeenAt:            cloneTimePointer(attention.FailureSeenAt),
		CreatedAt:                info.CreatedAt,
		UpdatedAt:                info.UpdatedAt,
	}
	result.Restart = restartProjection(result, info.Interruption)
	result.BoardColumn = catalogInstanceColumn(result)
	return result
}

func (m *Manager) populateInstanceMetadata(ctx context.Context, info *Info) error {
	if m.sessionCatalog == nil || strings.TrimSpace(info.ID) == "" {
		return nil
	}
	// Status runs on many per-session hot paths; read only the binding column, keyed.
	instanceID, err := m.sessionCatalog.SessionInstanceID(ctx, info.ID)
	switch {
	case errors.Is(err, store.ErrSessionNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("session: read instance binding: %w", err)
	}
	info.InstanceID = instanceID
	return nil
}
