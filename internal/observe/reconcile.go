package observe

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/compozy/compozy/internal/session"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

// reconcileLoadWorkers bounds how many session databases one reconcile holds open.
const reconcileLoadWorkers = 8

// Reconcile scans the sessions directory and reconciles the global session index. A session
// whose files and catalog row are both unchanged since the last reconcile is not read again. A session
// that the catalog refuses keeps its row, and the result names it.
func (o *Observer) Reconcile(ctx context.Context) (store.ReconcileResult, error) {
	startedAt := time.Now()
	watermarks := o.loadReconcileWatermarks(ctx)
	recovered, unchanged, err := o.loadSessionMetadata(ctx, watermarks)
	if err != nil {
		return store.ReconcileResult{}, err
	}

	sessions := make([]store.SessionInfo, 0, len(recovered))
	creationIndexed := make([]string, 0)
	stable := make([]string, 0, len(recovered))
	kept := slices.Clone(unchanged)
	var refused []store.SessionReconcileRefusal
	for index := range recovered {
		recoveredSession := &recovered[index]
		created, err := o.reconcileRecoveredSessionCreation(ctx, recoveredSession)
		if err != nil {
			if ctx.Err() != nil || store.IsStorageUnavailable(err) {
				return store.ReconcileResult{}, err
			}
			refused = append(refused, store.SessionReconcileRefusal{
				SessionID: recoveredSession.ID, WorkspaceID: recoveredSession.WorkspaceID, Err: err,
			})
			kept = append(kept, recoveredSession.ID)
			continue
		}
		if created {
			creationIndexed = append(creationIndexed, recoveredSession.ID)
		}
		if !recoveredSession.unsettled {
			stable = append(stable, recoveredSession.ID)
		}
		sessions = append(sessions, recoveredSession.SessionInfo)
	}

	var result store.ReconcileResult
	if reconciler, ok := o.registry.(store.SessionChangeReconciler); ok {
		var changes store.SessionChangeReconcileResult
		changes, err = reconciler.ReconcileSessionChanges(ctx, sessions, kept)
		result = changes.ReconcileResult
		watermarks.reconciled(changes.Written)
	} else {
		result, err = o.registry.ReconcileSessions(ctx, sessions)
	}
	if err != nil {
		return store.ReconcileResult{}, fmt.Errorf("observe: reconcile sessions: %w", err)
	}
	result.Refused = slices.Concat(refused, result.Refused)
	result.Indexed = append(result.Indexed, creationIndexed...)
	slices.Sort(result.Indexed)
	watermarks.record(ctx, o, stable)
	o.logger.Info("observe: session reconcile complete",
		"read_sessions", len(recovered),
		"unchanged_sessions", len(unchanged),
		"indexed_sessions", len(result.Indexed),
		"orphaned_sessions", len(result.Orphaned),
		"refused_sessions", len(result.Refused),
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)

	return result, nil
}

type recoveredSession struct {
	store.SessionInfo
	// unsettled keeps a session eligible for the next reconcile while recovery needs another read.
	unsettled        bool
	creationProfile  *store.SessionCreationProfile
	creationIdentity *store.SessionCreationIdentity
}

func (o *Observer) reconcileRecoveredSessionCreation(
	ctx context.Context,
	recovered *recoveredSession,
) (bool, error) {
	if recovered == nil {
		return false, errors.New("observe: recovered session is required")
	}
	if recovered.creationProfile == nil && recovered.creationIdentity == nil {
		return false, nil
	}
	if recovered.creationProfile == nil || recovered.creationIdentity == nil {
		return false, fmt.Errorf("observe: incomplete session creation metadata for %q", recovered.ID)
	}
	creationStore, ok := o.registry.(store.SessionCreationStore)
	if !ok {
		return false, fmt.Errorf("observe: session creation store is unavailable for %q", recovered.ID)
	}
	profileRef, err := creationStore.PutSessionCreationProfile(ctx, *recovered.creationProfile)
	if err != nil {
		return false, fmt.Errorf("observe: persist session creation profile for %q: %w", recovered.ID, err)
	}
	if profileRef != recovered.creationIdentity.CreationProfileRef {
		return false, fmt.Errorf("observe: session creation profile ref changed for %q", recovered.ID)
	}
	registration, err := creationStore.RegisterSessionWithCreationIdentity(
		ctx,
		&(recovered.SessionInfo),
		*recovered.creationIdentity,
	)
	if err != nil {
		return false, fmt.Errorf("observe: register session creation identity for %q: %w", recovered.ID, err)
	}
	return registration.Created, nil
}

// loadSessionMetadata reads every session directory that is not proven unchanged and returns the
// ids of the ones it left unread.
func (o *Observer) loadSessionMetadata(
	ctx context.Context,
	watermarks *reconcileWatermarks,
) ([]recoveredSession, []string, error) {
	entries, err := os.ReadDir(o.homePaths.SessionsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("observe: read sessions directory %q: %w", o.homePaths.SessionsDir, err)
	}

	changed := make([]string, 0, len(entries))
	unchanged := make([]string, 0)
	for _, entry := range entries {
		// The session manager owns the folders of deleted sessions.
		if !entry.IsDir() || session.IsDeleteTombstoneName(entry.Name()) {
			continue
		}
		if watermarks.unchanged(entry.Name()) {
			unchanged = append(unchanged, entry.Name())
			continue
		}
		changed = append(changed, entry.Name())
	}
	sessions, err := o.loadRecoveredSessions(ctx, changed)
	if err != nil {
		return nil, nil, err
	}

	slices.SortFunc(sessions, func(a, b recoveredSession) int {
		return cmp.Compare(a.ID, b.ID)
	})

	return sessions, unchanged, nil
}

// loadRecoveredSessions reads each session on its own: its metadata, its family lease, and the owner
// recorded in its database. A session that cannot be read is logged and left out.
func (o *Observer) loadRecoveredSessions(ctx context.Context, names []string) ([]recoveredSession, error) {
	loaded := make([]*recoveredSession, len(names))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(reconcileLoadWorkers)
	for index, name := range names {
		group.Go(func() error {
			if err := groupCtx.Err(); err != nil {
				return err
			}
			if recovered, ok := o.loadRecoveredSession(groupCtx, name); ok {
				loaded[index] = &recovered
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, fmt.Errorf("observe: read session metadata: %w", err)
	}
	sessions := make([]recoveredSession, 0, len(names))
	for _, recovered := range loaded {
		if recovered != nil {
			sessions = append(sessions, *recovered)
		}
	}
	return sessions, nil
}

func (o *Observer) loadRecoveredSession(ctx context.Context, entryName string) (recoveredSession, bool) {
	sessionDir := filepath.Join(o.homePaths.SessionsDir, entryName)
	metaPath := store.SessionMetaFile(sessionDir)
	meta, err := store.ReadSessionMeta(metaPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			o.logger.Warn(
				"observe: skipping unreadable session metadata",
				"session_id", strings.TrimSpace(entryName),
				"path", metaPath,
				"error", err,
			)
		}
		return recoveredSession{}, false
	}

	sessionID := strings.TrimSpace(meta.ID)
	if reason := session.RecoveryMetadataSkipReason(&meta); reason != "" {
		o.warnSkippedSessionRecovery(&meta, reason)
		return recoveredSession{}, false
	}
	if strings.TrimSpace(meta.Provider) == "" {
		o.logger.Warn(
			"observe: skipping invalid session metadata",
			"session_id", sessionID,
			"path", metaPath,
			"error", "session provider is required",
		)
		return recoveredSession{}, false
	}
	ownerAuthoritative, err := o.verifyRecoveredSessionOwner(ctx, entryName, &meta)
	if err != nil {
		o.logger.Warn(
			"observe: skipping session with unverified durable owner",
			"session_id", sessionID,
			"path", metaPath,
			"error", err,
		)
		return recoveredSession{}, false
	}
	unsettled := false
	if ownerAuthoritative && meta.WorktreeTransition != nil && meta.WorktreeTransition.Pending {
		unsettled = true
		bindingStore, ok := o.registry.(store.SessionWorktreeBindingStore)
		if !ok {
			o.logger.Warn("observe: worktree binding recovery store is unavailable", "session_id", sessionID)
			return recoveredSession{}, false
		}
		if err := store.RecoverSessionWorktreeTransition(ctx, bindingStore, metaPath, &meta); err != nil {
			o.logger.Warn("observe: cannot recover worktree binding", "session_id", sessionID, "error", err)
			return recoveredSession{}, false
		}
	}
	normalized, reclassified := o.normalizeRecoveredMeta(ctx, metaPath, &meta, ownerAuthoritative)
	recovered := recoveredSessionFromMeta(&normalized)
	exitUnverified := normalized.State == string(session.StateStopping) && normalized.StopVerificationFailed
	recovered.unsettled = unsettled || reclassified || exitUnverified
	return recovered, true
}

func (o *Observer) warnSkippedSessionRecovery(meta *store.SessionMeta, reason string) {
	sessionID := strings.TrimSpace(meta.ID)
	o.mu.Lock()
	if o.recoverySkipped == nil {
		o.recoverySkipped = make(map[string]struct{})
	}
	_, logged := o.recoverySkipped[sessionID]
	o.recoverySkipped[sessionID] = struct{}{}
	o.mu.Unlock()
	if logged {
		return
	}
	spawnRole := ""
	if meta.Lineage != nil {
		spawnRole = meta.Lineage.SpawnRole
	}
	o.logger.Warn("observe.session_recovery_skipped",
		"session_id", sessionID,
		"session_type", meta.SessionType,
		"spawn_role", spawnRole,
		"reason", reason,
	)
}

func recoveredSessionFromMeta(meta *store.SessionMeta) recoveredSession {
	stopReason := store.StopReason("")
	if meta.StopReason != nil {
		stopReason = *meta.StopReason
	}
	selectedRuntime, selectionRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	recovered := recoveredSession{
		InitiatorKind:            meta.InitiatorKind,
		InitiatorID:              meta.InitiatorID,
		ID:                       meta.ID,
		ProfileID:                meta.ProfileID,
		Name:                     meta.Name,
		AgentName:                meta.AgentName,
		Provider:                 meta.Provider,
		Model:                    strings.TrimSpace(meta.Model),
		ReasoningEffort:          strings.TrimSpace(meta.ReasoningEffort),
		Speed:                    meta.Speed,
		SpeedResolution:          speedpkg.CloneResolution(meta.SpeedResolution),
		RuntimeStatus:            meta.RuntimeStatus,
		RuntimeTransition:        meta.RuntimeTransition,
		RuntimeFailure:           meta.RuntimeFailureValue(),
		RuntimeGeneration:        meta.RuntimeGeneration,
		SelectedRuntime:          selectedRuntime,
		RuntimeSelectionRevision: selectionRevision,
		WorkspaceID:              meta.WorkspaceID,
		WorktreeID:               meta.WorktreeIDValue(),
		SessionType:              meta.SessionType,
		Lineage:                  store.CloneSessionLineage(meta.Lineage),
		State:                    meta.State,
		ACPSessionID:             meta.ACPSessionID,
		StopActor:                meta.StopActor,
		StopSeq:                  meta.StopSeq,
		StopReason:               stopReason,
		StopEscalated:            meta.StopEscalated,
		StopVerificationFailed:   meta.StopVerificationFailed,
		StopDetail:               meta.StopDetail,
		Failure:                  store.CloneSessionFailure(meta.Failure),
		Liveness:                 store.CloneSessionLivenessMeta(meta.Liveness),

		SoulSnapshotID:   strings.TrimSpace(meta.SoulSnapshotID),
		SoulDigest:       strings.TrimSpace(meta.SoulDigest),
		ParentSoulDigest: strings.TrimSpace(meta.ParentSoulDigest),
		CreatedAt:        meta.CreatedAt,
		UpdatedAt:        meta.UpdatedAt}
	recovered.SetACPOptions(meta.ACPOptionsValue())
	recovered.SetRuntimeRecovery(meta.RuntimeRecoveryValue())
	if meta.CreationProfile != nil {
		profile := store.NormalizeSessionCreationProfile(*meta.CreationProfile)
		identity := store.SessionCreationIdentity{
			CreationProfileRef: strings.TrimSpace(meta.CreationProfileRef),
			PolicySpecDigest:   strings.TrimSpace(meta.PolicySpecDigest),
			CreationDigest:     strings.TrimSpace(meta.CreationDigest),
		}
		recovered.creationProfile = &profile
		recovered.creationIdentity = &identity
	}
	return recovered
}

// normalizeRecoveredMeta classifies inactive metadata and reports whether it had to change.
func (o *Observer) normalizeRecoveredMeta(
	ctx context.Context,
	path string,
	meta *store.SessionMeta,
	ownerAuthoritative bool,
) (store.SessionMeta, bool) {
	normalized, changed := session.ClassifyInactiveMetaForRecovery(ctx, o.now(), o.homePaths.HomeDir, meta)
	if meta == nil || !changed || !ownerAuthoritative {
		return normalized, changed
	}

	normalized.UpdatedAt = o.now()
	if err := store.WriteSessionMeta(path, &normalized); err != nil {
		o.logger.Warn(
			"observe: persist recovered session classification failed",
			"session_id", strings.TrimSpace(meta.ID),
			"path", path,
			"error", err,
		)
		return session.AnnotateUnpersistedRecovery(&normalized, err), true
	}

	return normalized, true
}
