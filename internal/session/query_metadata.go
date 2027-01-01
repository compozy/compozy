package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	loggerpkg "github.com/compozy/compozy/internal/logger"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) readMetaWithContext(ctx context.Context, id string) (store.SessionMeta, error) {
	target, err := normalizeStoredSessionID(id)
	if err != nil {
		return store.SessionMeta{}, err
	}

	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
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
			ErrSessionNotFound,
			errSessionMetaIdentityMismatch,
			meta.ID,
			target,
		)
	}
	if _, ok := m.Get(target); ok || m.isPending(target) {
		return meta, nil
	}
	if _, err := m.resolveStoredSessionOwner(ctx, &meta); err != nil {
		return store.SessionMeta{}, fmt.Errorf(
			"session: prove catalog owner before classifying metadata for %q: %w",
			target,
			err,
		)
	}
	return meta, nil
}

func requirePersistedProvider(meta *store.SessionMeta) error {
	if meta == nil {
		return errors.New("session: metadata is required")
	}
	if strings.TrimSpace(meta.Provider) == "" {
		return fmt.Errorf("session: metadata provider for %q is required", strings.TrimSpace(meta.ID))
	}
	return nil
}

func normalizeStoredSessionID(id string) (string, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return "", errors.New("session: session id is required")
	}
	if filepath.IsAbs(target) || target == "." || target == ".." {
		return "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	if hasWindowsDriveRelativePrefix(target) {
		return "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	if strings.Contains(target, "/") || strings.Contains(target, `\`) {
		return "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	if filepath.Clean(target) != target {
		return "", fmt.Errorf("%w: %s", ErrSessionNotFound, target)
	}
	return target, nil
}

func hasWindowsDriveRelativePrefix(value string) bool {
	if len(value) < 2 || value[1] != ':' {
		return false
	}
	drive := value[0]
	if (drive < 'a' || drive > 'z') && (drive < 'A' || drive > 'Z') {
		return false
	}
	if len(value) == 2 {
		return true
	}
	return value[2] != '/' && value[2] != '\\'
}

func (m *Manager) sessionInfoFromMeta(ctx context.Context, meta *store.SessionMeta) *Info {
	info := sessionInfoFromMeta(meta)
	if info == nil {
		return nil
	}
	m.hydrateMetadataTranscriptEpoch(ctx, info)
	if wait, waiting, err := m.QuotaWaitForSession(ctx, info.ID); err == nil && waiting && wait != nil {
		info.QuotaWait = wait
	}
	if meta.WorkspaceID == "" {
		return info
	}
	workspaceRoot, err := m.resolveWorkspaceRoot(ctx, meta.WorkspaceID)
	if err != nil {
		m.logger.Log(
			ctx,
			loggerpkg.ErrorLevel(err, slog.LevelWarn),
			"session: resolve workspace root for metadata failed",
			"session_id",
			meta.ID,
			"workspace_id",
			meta.WorkspaceID,
			"error",
			err,
		)
		return info
	}
	info.Workspace = workspaceRoot
	return info
}

func (m *Manager) hydrateMetadataTranscriptEpoch(ctx context.Context, info *Info) {
	if m != nil && m.transcriptEpochStore != nil {
		epoch, err := m.transcriptEpochStore.SessionTranscriptEpoch(ctx, info.ID)
		if err != nil {
			m.logger.Log(
				ctx,
				loggerpkg.ErrorLevel(err, slog.LevelWarn),
				"session: read transcript epoch for metadata failed",
				"session_id",
				info.ID,
				"error",
				err,
			)
		} else {
			info.TranscriptEpoch = epoch
		}
	}
}

func sessionInfoFromMeta(meta *store.SessionMeta) *Info {
	if meta == nil {
		return nil
	}
	requestedSpeed := meta.Speed
	if requestedSpeed == "" {
		requestedSpeed = speedpkg.SpeedNormal
	}
	selectedRuntime, selectionRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	return &Info{
		VerdictOnly: meta.CreationProfile != nil &&
			meta.CreationProfile.RuntimeMode == RuntimeModeVerdictOnly,
		ID:                       meta.ID,
		ProfileID:                strings.TrimSpace(meta.ProfileID),
		Name:                     meta.Name,
		AgentName:                meta.AgentName,
		Provider:                 meta.Provider,
		Model:                    strings.TrimSpace(meta.Model),
		ReasoningEffort:          strings.TrimSpace(meta.ReasoningEffort),
		Speed:                    requestedSpeed,
		ACPOptions:               ACPOptionSelectionsFromStore(meta.ACPOptionsValue()),
		SpeedResolution:          speedpkg.CloneResolution(meta.SpeedResolution),
		RuntimeStatus:            meta.RuntimeStatus,
		RuntimeTransition:        meta.RuntimeTransition,
		RuntimeFailure:           meta.RuntimeFailureValue(),
		RuntimeGeneration:        meta.RuntimeGeneration,
		RuntimeRecovery:          meta.RuntimeRecoveryValue(),
		LimitFallback:            meta.LimitFallback.Clone(),
		SelectedRuntime:          runtimeSelectionFromSessionStore(selectedRuntime),
		RuntimeSelectionRevision: selectionRevision,
		StartedBy:                meta.StartedBy,
		EffectiveWorkspaceAccess: meta.EffectiveWorkspaceAccess,
		EffectiveSessionApproval: meta.EffectiveSessionApproval,
		PermissionRules:          append([]store.SessionPermissionRule(nil), meta.PermissionRules...),
		SpendInstanceID:          meta.SpendInstanceID,
		InitiatorKind:            meta.InitiatorKind, InitiatorID: meta.InitiatorID,
		EffectivePermissions: reportedPermissionMode(
			strings.TrimSpace(meta.EffectivePermissionsValue()), meta.PermissionModeDegraded,
		),
		PermissionModeDegraded: meta.PermissionModeDegraded,
		WorkspaceID:            meta.WorkspaceID,
		WorktreeID:             meta.WorktreeIDValue(),
		Type:                   normalizeSessionType(Type(meta.SessionType)),
		Lineage:                store.NormalizeSessionLineage(meta.ID, meta.Lineage),
		Derivation:             store.CloneSessionDerivation(meta.Derivation),
		FirstMessagePending:    sideFirstMessagePending(meta.Derivation, meta.ImportedContext),
		State:                  State(meta.State),
		StopActor:              meta.StopActor,
		StopSeq:                meta.StopSeq,
		StopReason:             sessionMetaStopReason(meta),
		StopEscalated:          meta.StopEscalated,
		StopVerificationFailed: meta.StopVerificationFailed,
		StopDetail:             meta.StopDetail,
		Failure:                store.CloneSessionFailure(meta.Failure),
		ACPSessionID:           stringValue(meta.ACPSessionID),
		AdvertisedCommands:     store.CloneSessionAdvertisedCommands(meta.AdvertisedCommandsValue()),
		Liveness:               store.CloneSessionLivenessMeta(meta.Liveness),
		SoulSnapshotID:         strings.TrimSpace(meta.SoulSnapshotID),
		SoulDigest:             strings.TrimSpace(meta.SoulDigest),
		ParentSoulDigest:       strings.TrimSpace(meta.ParentSoulDigest),
		CreatedAt:              meta.CreatedAt,
		UpdatedAt:              meta.UpdatedAt,
	}
}

func sortSessionInfos(infos []*Info) []*Info {
	out := make([]*Info, 0, len(infos))
	for _, info := range infos {
		if info == nil {
			continue
		}
		out = append(out, info)
	}

	slices.SortFunc(out, func(a, b *Info) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})

	return out
}
