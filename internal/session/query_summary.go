package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// StatusSummary combines durable counts with authoritative live snapshots without rich hydration.
func (m *Manager) StatusSummary(ctx context.Context) (store.SessionStatusSummary, error) {
	if ctx == nil {
		return store.SessionStatusSummary{}, errors.New("session: status summary context is required")
	}
	if err := ctx.Err(); err != nil {
		return store.SessionStatusSummary{}, err
	}
	reader, ok := m.sessionCatalog.(store.SessionStatusRowsReader)
	if !ok {
		return store.SessionStatusSummary{}, errors.New("session: status summary catalog is required")
	}
	result := store.SessionStatusSummary{ByStatus: make(map[string]int), ByBadge: make(map[string]int)}
	liveIDs, liveSet, pendingCount := m.countLiveStatus(&result)

	dirIdentity, dirErr := statMetaFileIdentity(m.homePaths.SessionsDir)
	dirMissing := errors.Is(dirErr, os.ErrNotExist)
	if dirErr == nil || dirMissing {
		gen := m.statusSummaryGen.Load()
		if durable, hit := m.lookupStatusSummaryCache(gen, dirIdentity, dirMissing, liveIDs, pendingCount); hit {
			mergeStatusSummary(&result, &durable)
			return result, nil
		}
		if dirMissing {
			m.storeStatusSummaryCache(gen, dirIdentity, true, liveIDs, pendingCount, store.SessionStatusSummary{})
			return result, nil
		}
		rows, err := reader.SessionStatusRows(ctx, store.ReadScope{AllProfiles: true})
		if err != nil {
			return store.SessionStatusSummary{}, fmt.Errorf("session: read status rows: %w", err)
		}
		durable := store.SessionStatusSummary{ByStatus: make(map[string]int), ByBadge: make(map[string]int)}
		if err := m.countStatusMetadata(ctx, rows, liveSet, &durable); err != nil {
			return store.SessionStatusSummary{}, fmt.Errorf("session: read status metadata: %w", err)
		}
		m.storeStatusSummaryCache(gen, dirIdentity, false, liveIDs, pendingCount, durable)
		mergeStatusSummary(&result, &durable)
		return result, nil
	}
	return store.SessionStatusSummary{}, fmt.Errorf("session: read status metadata: %w", dirErr)
}

func (m *Manager) countLiveStatus(result *store.SessionStatusSummary) ([]string, map[string]struct{}, int) {
	m.mu.RLock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s != nil {
			sessions = append(sessions, s)
		}
	}
	pendingCount := len(m.pending)
	m.mu.RUnlock()

	liveIDs := make([]string, 0, len(sessions))
	liveSet := make(map[string]struct{}, len(sessions))
	for _, s := range sessions {
		state, badge, id := m.liveSessionStatusTokens(s)
		liveIDs = append(liveIDs, id)
		liveSet[id] = struct{}{}
		result.Total++
		result.ByStatus[state]++
		result.ByBadge[string(badge)]++
		if state == string(StateActive) {
			result.Active++
		}
	}
	slices.Sort(liveIDs)
	return liveIDs, liveSet, pendingCount
}

func (m *Manager) liveSessionStatusTokens(s *Session) (string, Badge, string) {
	s.mu.RLock()
	id := s.ID
	state := s.State
	stopVerificationFailed := s.stopVerificationFailed
	acknowledged := s.Acknowledged()
	supervisionAttention := unseenSupervision(s.supervisionState)
	waitingForQuota := s.quotaWaitLocked().IsActiveWait()
	waiting := waitingForQuota ||
		s.supervisionState != nil && WaitingOnFor(s.supervisionState.WorkSignals) != ""
	failure := s.failure
	pendingPermission := s.process != nil && s.process.HasPendingPermission()
	pendingPermissionCount := s.PendingPermissionCount
	pendingCredential := s.PendingCredentialCount > 0
	pendingClarifyCount := s.PendingClarifyCount
	providerAuthRecovery := s.RuntimeRecovery != nil &&
		s.RuntimeRecovery.Reason == store.SessionRuntimeRecoveryProviderAuth
	stalled := s.Liveness != nil &&
		strings.TrimSpace(s.Liveness.StallState) == store.SessionStallStateDetected
	activePrompt := s.Liveness != nil &&
		s.Liveness.Activity != nil &&
		strings.TrimSpace(s.Liveness.Activity.TurnID) != ""
	endedEarly := strings.TrimSpace(s.EndedEarlyTurnID) != ""
	failureSeen := s.FailureSeenAt != nil
	unseen := s.LastSettledRevision > s.LastSeenRevision
	s.mu.RUnlock()

	if run := m.sessionStartRun(id); run != nil &&
		(state == StateActive || (state == StateStopped && !run.activationCommitted.Load())) {
		state = StateStarting
	}
	badge := CanonicalBadge(BadgeInputs{
		BlockersAcknowledged:   acknowledged,
		State:                  state,
		StopVerificationFailed: stopVerificationFailed,
		SupervisionAttention:   supervisionAttention,
		Failure:                failure,
		PendingCredential:      pendingCredential,
		PendingAuth: pendingPermission || pendingPermissionCount > 0 ||
			failureKindIsAuth(failure) || state != StateStopped && providerAuthRecovery,
		PendingClarify:  pendingClarifyCount > 0,
		Stalled:         stalled,
		Waiting:         waiting,
		WaitingForQuota: waitingForQuota,
		EndedEarly:      endedEarly,
		FailureSeen:     failureSeen,
		Unseen:          unseen,
		ActivePrompt:    activePrompt,
	})
	stateStr := strings.TrimSpace(string(state))
	if stateStr == "" {
		stateStr = string(BadgeUnknown)
	}
	return stateStr, badge, id
}

func (m *Manager) lookupStatusSummaryCache(
	gen uint64,
	dirIdentity metaFileIdentity,
	dirMissing bool,
	liveIDs []string,
	pendingCount int,
) (store.SessionStatusSummary, bool) {
	m.statusSummaryMu.RLock()
	defer m.statusSummaryMu.RUnlock()
	c := &m.statusSummaryCache
	if !c.valid || c.generation != gen || c.dirMissing != dirMissing ||
		(!dirMissing && !c.dirIdentity.equal(dirIdentity)) ||
		c.pendingCount != pendingCount ||
		!slices.Equal(c.liveIDs, liveIDs) ||
		time.Since(c.computedAt) >= statusSummaryCacheTTL {
		return store.SessionStatusSummary{}, false
	}
	return c.durable, true
}

func (m *Manager) storeStatusSummaryCache(
	gen uint64,
	dirIdentity metaFileIdentity,
	dirMissing bool,
	liveIDs []string,
	pendingCount int,
	durable store.SessionStatusSummary,
) {
	if m.statusSummaryGen.Load() != gen {
		return
	}
	m.statusSummaryMu.Lock()
	defer m.statusSummaryMu.Unlock()
	if m.statusSummaryGen.Load() != gen {
		return
	}
	m.statusSummaryCache = cachedStatusSummary{
		valid:        true,
		generation:   gen,
		dirIdentity:  dirIdentity,
		dirMissing:   dirMissing,
		liveIDs:      liveIDs,
		pendingCount: pendingCount,
		computedAt:   time.Now(),
		durable:      durable,
	}
}

func mergeStatusSummary(dst, src *store.SessionStatusSummary) {
	dst.Total += src.Total
	dst.Active += src.Active
	for k, v := range src.ByStatus {
		dst.ByStatus[k] += v
	}
	for k, v := range src.ByBadge {
		dst.ByBadge[k] += v
	}
}

// Keep ListAll's metadata population without retaining a rich Info for each session.
func (m *Manager) countStatusMetadata(
	ctx context.Context, rows map[string]*store.SessionStatusRow, liveIDs map[string]struct{},
	result *store.SessionStatusSummary,
) error {
	dir, err := os.Open(m.homePaths.SessionsDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: read status metadata: %w", err)
	}
	entries, err := dir.ReadDir(-1)
	closeErr := dir.Close()
	if err != nil {
		return fmt.Errorf("session: read status metadata: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("session: close status metadata dir: %w", closeErr)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	m.pruneStatusMetaCache(ids)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, live := liveIDs[id]; live || strings.HasPrefix(id, sessionDeleteTombstonePrefix) {
			continue
		}
		if err := m.countStatusEntry(ctx, id, rows[id], result); errors.Is(err, errInventoryHydration) {
			return err
		}
	}
	return nil
}

func (m *Manager) countStatusEntry(
	ctx context.Context, id string, row *store.SessionStatusRow, result *store.SessionStatusSummary,
) error {
	meta, err := m.readStatusMetadata(id)
	if err != nil {
		return err
	}
	if !m.isPending(id) {
		if row == nil {
			return store.ErrSessionNotFound
		}
		if err := m.verifyStatusCatalogOwner(ctx, id, row, &meta); err != nil {
			return err
		}
	}
	var attention store.SessionAttention
	if row != nil {
		attention = row.Attention
	} else {
		var tmp Info
		tmp.ID = id
		if err := m.hydrateSessionInfoAttention(ctx, &tmp); err != nil {
			return errors.Join(errInventoryHydration, err)
		}
		attention = store.SessionAttention{
			PendingCredentialCount: tmp.PendingCredentialCount,
			PendingPermissionCount: tmp.PendingPermissionCount,
			PendingClarifyCount:    tmp.PendingClarifyCount,
			BlockerState:           tmp.BlockerState,
			AttentionRevision:      tmp.AttentionRevision,
			LastSettledRevision:    tmp.LastSettledRevision,
			LastSeenRevision:       tmp.LastSeenRevision,
			EndedEarlyTurnID:       tmp.EndedEarlyTurnID,
			FailureSeenAt:          tmp.FailureSeenAt,
		}
	}
	countStatusFromMeta(result, &meta, &attention, row)
	return nil
}

func (m *Manager) verifyStatusCatalogOwner(
	ctx context.Context, id string, row *store.SessionStatusRow, meta *cachedStatusMeta,
) error {
	rowWorkspace := strings.TrimSpace(row.WorkspaceID)
	rowProfile := strings.TrimSpace(row.ProfileID)
	if rowWorkspace != "" {
		if meta.dbWorkspaceID == "" || meta.dbWorkspaceID != rowWorkspace {
			return store.ErrSessionWorkspaceMismatch
		}
		if meta.profileID != "" && meta.profileID != rowProfile {
			return store.ErrSessionWorkspaceMismatch
		}
		return nil
	}
	synthetic := store.SessionMeta{
		ID:                 id,
		ProfileID:          meta.profileID,
		WorkspaceID:        meta.workspaceID,
		CreationProfileRef: meta.creationProfileRef,
		PolicySpecDigest:   meta.policySpecDigest,
		CreationDigest:     meta.creationDigest,
	}
	if meta.dbWorkspaceID != "" && meta.workspaceID == "" {
		synthetic.CreationProfile = &store.SessionCreationProfile{WorkspaceID: meta.dbWorkspaceID}
	}
	owner := store.SessionInfo{ID: id, ProfileID: row.ProfileID, WorkspaceID: row.WorkspaceID}
	return owner.BindCatalogMetadata(ctx, m.creationStore, &synthetic)
}

func countStatusFromMeta(
	result *store.SessionStatusSummary,
	meta *cachedStatusMeta,
	attention *store.SessionAttention,
	row *store.SessionStatusRow,
) {
	state := strings.TrimSpace(string(meta.state))
	if state == "" {
		state = "unknown"
	}
	var failure *store.SessionFailure
	if meta.failureKind != "" {
		f := store.SessionFailure{Kind: meta.failureKind}
		failure = &f
	}
	var restart *RestartStatus
	if row != nil {
		var interruption *store.SessionInterruption
		if row.RestartPhase != "" {
			interruption = &store.SessionInterruption{State: row.RestartPhase}
		}
		restart = restartProjection(
			&Info{State: meta.state, StopReason: row.StopReason, StopActor: row.StopActor, StopDetail: row.StopDetail},
			interruption,
		)
	}
	badge := CanonicalBadge(BadgeInputs{
		Restart: restart, SuppressRestartAttention: row != nil && row.SuppressRestartAttention,
		WaitingForQuota:        row != nil && row.WaitingForQuota,
		BlockersAcknowledged:   attention.Acknowledged(),
		State:                  meta.state,
		StopVerificationFailed: meta.stopVerificationFailed,
		Failure:                failure,
		PendingCredential:      attention.PendingCredentialCount > 0,
		PendingAuth: attention.PendingPermissionCount > 0 ||
			failureKindIsAuth(failure) || meta.state != StateStopped && meta.providerAuthRecovery,
		PendingClarify: attention.PendingClarifyCount > 0,
		Stalled:        meta.stalled,
		EndedEarly:     strings.TrimSpace(attention.EndedEarlyTurnID) != "",
		FailureSeen:    attention.FailureSeenAt != nil,
		Unseen:         attention.LastSettledRevision > attention.LastSeenRevision,
		ActivePrompt:   meta.activePrompt,
	})
	result.Total++
	result.ByStatus[state]++
	result.ByBadge[string(badge)]++
	if meta.state == StateActive {
		result.Active++
	}
}
