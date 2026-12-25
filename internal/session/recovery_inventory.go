package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/store"
)

type recoveryMetaLineageProbe struct {
	SpawnRole string `json:"spawn_role,omitempty"`
}

type recoveryMetaProbe struct {
	ID                     string                         `json:"id"`
	AgentName              string                         `json:"agent_name"`
	ProfileID              string                         `json:"profile_id"`
	WorkspaceID            string                         `json:"workspace_id,omitempty"`
	SessionType            string                         `json:"session_type,omitempty"`
	Lineage                *recoveryMetaLineageProbe      `json:"lineage,omitempty"`
	State                  string                         `json:"state"`
	StopActor              string                         `json:"stop_actor,omitempty"`
	StopSeq                int64                          `json:"stop_seq,omitempty"`
	StopReason             *store.StopReason              `json:"stop_reason,omitempty"`
	StopEscalated          bool                           `json:"stop_escalated,omitempty"`
	StopVerificationFailed bool                           `json:"stop_verification_failed,omitempty"`
	StopDetail             string                         `json:"stop_detail,omitempty"`
	Failure                *store.SessionFailure          `json:"failure,omitempty"`
	ACPSessionID           *string                        `json:"acp_session_id,omitempty"`
	Liveness               *store.SessionLivenessMeta     `json:"liveness,omitempty"`
	RuntimeStatus          store.SessionRuntimeStatus     `json:"runtime_status"`
	RuntimeTransition      store.SessionRuntimeTransition `json:"runtime_transition,omitempty"`
}

// probeSettledRecoveryMeta avoids full SessionMeta unmarshaling (CreationProfile,
// ImportedContext, ACPCaps, AdvertisedCommands) for already-stopped sessions whose
// minimal on-disk lifecycle fields match the global catalog row and have no stop receipt.
func (m *Manager) probeSettledRecoveryMeta(
	metaPath string, target string, row *store.SessionInfo,
) (store.SessionMeta, bool, error) {
	if row == nil || State(strings.TrimSpace(row.State)) != StateStopped ||
		row.StopVerificationFailed || strings.TrimSpace(row.WorkspaceID) == "" {
		return store.SessionMeta{}, false, nil
	}
	if _, err := os.Stat(m.recoveredStopReceiptPath(target)); !errors.Is(err, os.ErrNotExist) {
		return store.SessionMeta{}, false, nil
	}
	data, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store.SessionMeta{}, false, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return store.SessionMeta{}, false, nil
	}
	var probe recoveryMetaProbe
	if err := json.Unmarshal(data, &probe); err != nil {
		return store.SessionMeta{}, false, nil
	}
	return buildSettledRecoveryMetaFromProbe(target, row, &probe)
}

func buildSettledRecoveryMetaFromProbe(
	target string, row *store.SessionInfo, probe *recoveryMetaProbe,
) (store.SessionMeta, bool, error) {
	metaID, err := normalizeStoredSessionID(probe.ID)
	if err != nil || metaID != target || strings.TrimSpace(probe.AgentName) == "" {
		return store.SessionMeta{}, false, nil
	}
	if strings.TrimSpace(probe.WorkspaceID) != strings.TrimSpace(row.WorkspaceID) ||
		normalizeCreateProfileID(probe.ProfileID) != normalizeCreateProfileID(row.ProfileID) {
		return store.SessionMeta{}, false, nil
	}
	state := strings.TrimSpace(probe.State)
	stopDetail := strings.TrimSpace(probe.StopDetail)
	if !settledProbeStateValid(state, stopDetail, probe) {
		return store.SessionMeta{}, false, nil
	}
	meta := store.SessionMeta{
		ID:                     metaID,
		ProfileID:              normalizeCreateProfileID(probe.ProfileID),
		WorkspaceID:            strings.TrimSpace(probe.WorkspaceID),
		SessionType:            strings.TrimSpace(probe.SessionType),
		State:                  state,
		StopActor:              strings.TrimSpace(probe.StopActor),
		StopSeq:                probe.StopSeq,
		StopReason:             probe.StopReason,
		StopEscalated:          probe.StopEscalated,
		StopVerificationFailed: probe.StopVerificationFailed,
		StopDetail:             stopDetail,
		Failure:                probe.Failure,
		ACPSessionID:           probe.ACPSessionID,
		Liveness:               probe.Liveness,
	}
	if probe.Lineage != nil && strings.TrimSpace(probe.Lineage.SpawnRole) != "" {
		meta.Lineage = &store.SessionLineage{SpawnRole: strings.TrimSpace(probe.Lineage.SpawnRole)}
	}
	if RecoveryMetadataSkipReason(&meta) != "" || !recoveryCatalogMatches(row, &meta) {
		return store.SessionMeta{}, false, nil
	}
	return meta, true, nil
}

func settledProbeStateValid(state, stopDetail string, probe *recoveryMetaProbe) bool {
	if state != string(StateStopped) || probe.StopVerificationFailed {
		return false
	}
	if stopDetail == resumeStopDetailStartIncomplete && probe.ACPSessionID != nil {
		return false
	}
	if probe.RuntimeStatus != "" &&
		probe.RuntimeStatus != store.SessionRuntimeReady &&
		probe.RuntimeStatus != store.SessionRuntimeUnbound {
		return false
	}
	return probe.RuntimeTransition == "" || probe.RuntimeTransition == store.SessionRuntimeTransitionNone
}

// ReconcileInactiveSessions recovers retained metadata before runtime admission. A session whose
// recovery cannot be saved does not stop the pass: the returned RecoveryError names it.
func (m *Manager) ReconcileInactiveSessions(ctx context.Context) error {
	_, failures, err := m.reconcileInactiveSessions(ctx)
	if err != nil {
		return err
	}
	return recoveryError(failures)
}

func (m *Manager) reconcileInactiveSessions(ctx context.Context) ([]string, []RecoveryFailure, error) {
	if ctx == nil {
		return nil, nil, errors.New("session: reconciliation context is required")
	}
	entries, err := os.ReadDir(m.homePaths.SessionsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("session: read recovery inventory: %w", err)
	}
	rows := m.readRecoveryCatalogSnapshot(ctx)
	var unreadable loggerpkg.FailureSummary
	var unsaved []RecoveryFailure
	var stoppingIDs []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), sessionDeleteTombstonePrefix) {
			continue
		}
		id := entry.Name()
		meta, err := m.reconcileInactiveSessionWithCatalog(ctx, id, rows)
		if err != nil {
			switch {
			case errors.Is(err, ErrRecoveryPersistence):
				unsaved = append(unsaved, NewRecoveryFailure(id, meta.WorkspaceID, err))
			case !errors.Is(err, ErrSessionNotFound):
				unreadable.Add(id, err)
			}
			continue
		}
		if meta.State == string(StateStopping) || m.hasPendingStopSettlement(id) {
			stoppingIDs = append(stoppingIDs, id)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	m.metadataWarnings.Warn(m.logger, "session: skip unreadable session metadata", unreadable, m.now())
	return stoppingIDs, unsaved, nil
}

func (m *Manager) readRecoveryCatalogSnapshot(ctx context.Context) sessionInventory {
	if m.sessionCatalog == nil {
		return nil
	}
	stored, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope:          store.ReadScope{AllProfiles: true},
		Archive:            store.SessionArchiveInclude,
		IncludeMoveTargets: true,
	})
	if err != nil {
		return nil
	}
	rows := make(sessionInventory, len(stored))
	duplicates := make(map[string]struct{})
	for index := range stored {
		row := &stored[index]
		id := strings.TrimSpace(row.ID)
		if _, dup := duplicates[id]; dup {
			continue
		}
		if _, exists := rows[id]; exists {
			delete(rows, id)
			duplicates[id] = struct{}{}
			continue
		}
		rows[id] = row
	}
	return rows
}

func (m *Manager) reconcileInactiveSessionWithCatalog(
	ctx context.Context, id string, rows sessionInventory,
) (store.SessionMeta, error) {
	if rows == nil {
		return m.reconcileInactiveSession(ctx, id)
	}
	row := rows[id]
	if row == nil || m.sessionActiveOrPendingSettlement(id) {
		return m.reconcileInactiveSession(ctx, id)
	}
	target, err := normalizeStoredSessionID(id)
	if err != nil {
		return store.SessionMeta{}, err
	}
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
	settledMeta, ok, probeErr := m.probeSettledRecoveryMeta(metaPath, target, row)
	if probeErr != nil {
		return store.SessionMeta{}, probeErr
	}
	if ok {
		return settledMeta, nil
	}
	meta, err := m.readAndBindRecoveryMeta(ctx, target, metaPath, row)
	if err != nil {
		return store.SessionMeta{}, err
	}
	return m.applyCatalogRecoveryClassification(ctx, metaPath, row, &meta)
}

func (m *Manager) sessionActiveOrPendingSettlement(id string) bool {
	_, active := m.Get(id)
	return active || m.isPending(id) || m.hasPendingStopSettlement(id)
}

func (m *Manager) readAndBindRecoveryMeta(
	ctx context.Context, target, metaPath string, row *store.SessionInfo,
) (store.SessionMeta, error) {
	reader := m.readSessionMeta
	if reader == nil {
		reader = store.ReadSessionMeta
	}
	meta, err := reader(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store.SessionMeta{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return store.SessionMeta{}, fmt.Errorf("session: read metadata for %q: %w", target, err)
	}
	metaID, err := normalizeStoredSessionID(meta.ID)
	if err != nil || metaID != target {
		return store.SessionMeta{}, fmt.Errorf(
			"%w: %w: %q does not match directory %q",
			ErrSessionNotFound, errSessionMetaIdentityMismatch, meta.ID, target,
		)
	}
	if err := row.BindCatalogMetadata(ctx, m.creationStore, &meta); err != nil {
		return store.SessionMeta{}, fmt.Errorf(
			"session: prove catalog owner before classifying metadata for %q: %w", target, err,
		)
	}
	return meta, nil
}

func (m *Manager) applyCatalogRecoveryClassification(
	ctx context.Context, metaPath string, row *store.SessionInfo, meta *store.SessionMeta,
) (store.SessionMeta, error) {
	if restored, err := m.restoreRecoveredStopReceipt(meta); err != nil || restored {
		return *meta, err
	}
	classified, changed := ClassifyInactiveMetaForRecovery(ctx, m.now(), m.homePaths.HomeDir, meta)
	if !changed {
		if recoveryCatalogMatches(row, meta) {
			return *meta, nil
		}
		if err := m.persistRecoveryCatalog(ctx, meta); err != nil {
			return *meta, fmt.Errorf("%w: %w", ErrRecoveryPersistence, err)
		}
		return *meta, nil
	}
	if err := m.prepareClassifiedExitSettlement(meta, &classified); err != nil {
		return *meta, fmt.Errorf("%w: %w", ErrRecoveryPersistence, err)
	}
	persisted, err := m.persistResumeCrashClassification(ctx, metaPath, &classified)
	if err != nil {
		return persisted, fmt.Errorf("%w: %w", ErrRecoveryPersistence, err)
	}
	return persisted, nil
}

func (m *Manager) reconcileInactiveSession(ctx context.Context, id string) (store.SessionMeta, error) {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return meta, err
	}
	if _, active := m.Get(id); active || m.isPending(id) || m.hasPendingStopSettlement(id) {
		return meta, nil
	}
	if restored, err := m.restoreRecoveredStopReceipt(&meta); err != nil || restored {
		return meta, err
	}
	return m.repairInactiveMeta(ctx, store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, id)), &meta)
}
