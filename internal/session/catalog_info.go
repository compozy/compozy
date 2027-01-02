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

// The page cursor and the full snapshot must use the same badge inputs. The cursor only borrows them.
func applyCatalogBadgeFields(info *Info, row *store.SessionInfo) {
	info.CatalogInstance = row.CatalogInstance
	info.State = State(strings.TrimSpace(row.State))
	info.StopActor = row.StopActor
	info.StopReason = row.StopReason
	info.StopDetail = strings.TrimSpace(row.StopDetail)
	info.StopVerificationFailed = row.StopVerificationFailed
	info.Failure = row.Failure
	info.Liveness = row.Liveness
	if row.SessionRuntimeDetails != nil {
		info.RuntimeRecovery = row.RuntimeRecovery
	}
	info.ArchivedAt = row.ArchivedAt
	info.catalogQuotaWait = row.WaitingForQuota
	info.Restart = restartProjection(info, row.Interruption)
	if attention := row.Attention; attention != nil {
		info.BlockerState = attention.BlockerState
		info.PendingCredentialCount = attention.PendingCredentialCount
		info.PendingPermissionCount = attention.PendingPermissionCount
		info.PendingClarifyCount = attention.PendingClarifyCount
		info.EndedEarlyTurnID = attention.EndedEarlyTurnID
		info.Later = attention.Later
		info.LaterReturnedAt = attention.LaterReturnedAt
		info.FailureSeenAt = attention.FailureSeenAt
		info.LastSettledRevision = attention.LastSettledRevision
		info.LastSeenRevision = attention.LastSeenRevision
	}
}

// InfoFromCatalog projects a stored session into the live catalog view.
func InfoFromCatalog(info *store.SessionInfo) *Info {
	result := &Info{
		Annotation:    info.Annotation,
		InstanceID:    info.InstanceID,
		InitiatorKind: info.InitiatorKind, InitiatorID: info.InitiatorID,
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
		SelectedRuntime:          runtimeSelectionFromSessionStore(info.SelectedRuntime),
		RuntimeSelectionRevision: info.RuntimeSelectionRevision,
		WorkspaceID:              strings.TrimSpace(info.WorkspaceID),
		StartedBy:                info.StartedBy,
		EffectiveWorkspaceAccess: strings.TrimSpace(info.EffectiveWorkspaceAccess),
		WorktreeID:               strings.TrimSpace(info.WorktreeID),
		Type:                     Type(strings.TrimSpace(info.SessionType)),
		Lineage:                  store.CloneSessionLineage(info.Lineage),
		StopSeq:                  info.StopSeq,
		StopEscalated:            info.StopEscalated,
		ACPSessionID:             stringValue(info.ACPSessionID),
		SoulSnapshotID:           strings.TrimSpace(info.SoulSnapshotID),
		SoulDigest:               strings.TrimSpace(info.SoulDigest),
		ParentSoulDigest:         strings.TrimSpace(info.ParentSoulDigest),
		AttachedTo:               strings.TrimSpace(info.AttachedToValue()),
		AttachExpiresAt:          cloneTimePointer(info.AttachExpiresAtValue()),
		TranscriptEpoch:          info.TranscriptEpoch,
		PinnedAt:                 cloneTimePointer(info.PinnedAt),
		PinScope:                 clonePinScope(info.PinScope),
		CreatedAt:                info.CreatedAt,
		UpdatedAt:                info.UpdatedAt,
	}
	applyCatalogBadgeFields(result, info)
	result.Failure = store.CloneSessionFailure(result.Failure)
	result.Liveness = store.CloneSessionLivenessMeta(result.Liveness)
	result.RuntimeRecovery = store.CloneSessionRuntimeRecovery(result.RuntimeRecovery)
	result.ArchivedAt = cloneTimePointer(result.ArchivedAt)
	result.Later = store.CloneSessionLater(result.Later)
	result.LaterReturnedAt = cloneTimePointer(result.LaterReturnedAt)
	result.FailureSeenAt = cloneTimePointer(result.FailureSeenAt)
	if attention := info.Attention; attention != nil {
		result.AttentionRevision = attention.AttentionRevision
		result.LastSeenAt = cloneTimePointer(attention.LastSeenAt)
		result.AttentionChangedAt = cloneTimePointer(attention.AttentionChangedAt)
	}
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
