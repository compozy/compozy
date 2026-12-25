package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// retiredInternalSpawnRoles names spawn roles of internal sessions removed with the memory
// feature. Their directories are never deleted, so this recovery boundary is permanent.
var retiredInternalSpawnRoles = []string{"memory-extractor", "checkpoint-summary"}

// ErrRecoveryPersistence prevents admission against an incompletely recovered session inventory.
var ErrRecoveryPersistence = errors.New("session: recovery persistence failed")

// RecoveryMetadataSkipReason refuses unsupported lifecycle metadata before recovery can normalize or persist it.
func RecoveryMetadataSkipReason(meta *store.SessionMeta) string {
	if meta == nil {
		return ""
	}
	sessionType := Type(strings.TrimSpace(meta.SessionType))
	if sessionType != "" && normalizeSessionType(sessionType) != sessionType {
		return "unknown_session_type"
	}
	if meta.Lineage != nil {
		role := strings.TrimSpace(meta.Lineage.SpawnRole)
		if slices.Contains(retiredInternalSpawnRoles, role) {
			return "retired_spawn_role"
		}
	}
	return ""
}

func recoveryCatalogMatches(row *store.SessionInfo, meta *store.SessionMeta) bool {
	if row == nil || meta == nil {
		return false
	}
	return State(strings.TrimSpace(row.State)) == State(meta.State) &&
		row.StopReason == sessionMetaStopReason(meta) &&
		row.StopActor == meta.StopActor &&
		row.StopSeq == meta.StopSeq &&
		strings.TrimSpace(row.StopDetail) == meta.StopDetail &&
		row.StopEscalated == meta.StopEscalated &&
		row.StopVerificationFailed == meta.StopVerificationFailed &&
		stringValue(row.ACPSessionID) == stringValue(meta.ACPSessionID) &&
		sessionFailureEqual(row.Failure, meta.Failure) &&
		sessionLivenessEqual(row.Liveness, meta.Liveness)
}

func (m *Manager) persistRecoveryCatalog(ctx context.Context, meta *store.SessionMeta) error {
	if m.sessionCatalog == nil {
		return nil
	}
	before, err := m.durableSessionInfoForLifecycleTransition(ctx, meta.ID)
	if err != nil {
		return err
	}
	after := sessionInfoFromMeta(meta)
	if before.State == after.State && before.StopReason == after.StopReason &&
		before.StopActor == after.StopActor && before.StopSeq == after.StopSeq &&
		before.StopDetail == after.StopDetail && before.StopEscalated == after.StopEscalated &&
		before.StopVerificationFailed == after.StopVerificationFailed &&
		before.ACPSessionID == after.ACPSessionID && sessionFailureEqual(before.Failure, after.Failure) &&
		sessionLivenessEqual(before.Liveness, after.Liveness) {
		return nil
	}
	if err := m.hydrateSessionInfoAttention(ctx, after); err != nil {
		return err
	}
	update := sessionCatalogStateUpdate(after)
	update.ACPSessionID = new(after.ACPSessionID)
	update.AttentionTransition = BadgeForInfo(before) != BadgeForInfo(after)
	if err := m.sessionCatalog.UpdateSessionState(ctx, update); err != nil {
		return fmt.Errorf("session: project recovered state for %q: %w", meta.ID, err)
	}
	m.statusSummaryGen.Add(1)
	if err := m.hydrateSessionInfoAttention(ctx, after); err != nil {
		return err
	}
	m.publishLifecycleAttentionTransition(ctx, before, after)
	return nil
}
