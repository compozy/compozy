package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func TestSpawnReaperSweepClassifiesReasonsReleasesLeasesAndStopsChildren(t *testing.T) {
	t.Parallel()
	t.Run("Should bound concurrent stops and drain all candidates", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			now := time.Now()
			manager := &blockingSweepManager{
				fakeSessionManager: &fakeSessionManager{
					infos: []*session.Info{rootReaperInfo("parent", session.StateStopped)},
				},
				entered: make(chan struct{}, spawnReaperConcurrency+1),
				release: make(chan struct{}),
			}
			for i := range spawnReaperConcurrency + 1 {
				child := spawnedReaperInfo(fmt.Sprintf("child-%d", i), "parent", now.Add(time.Hour), true)
				manager.infos = append(manager.infos, child)
			}
			r, err := newSpawnReaper(t.Context(), manager, &fakeSpawnLeaseReleaser{}, nil,
				discardLogger(), func() time.Time { return now }, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, sweepErr := r.Sweep(t.Context())
				done <- sweepErr
			}()
			synctest.Wait()
			peak := len(manager.entered)
			close(manager.release)
			if err := <-done; err != nil || peak != spawnReaperConcurrency ||
				len(manager.entered) != spawnReaperConcurrency+1 {
				t.Fatalf("blocked = %d, total = %d, error = %v", peak, len(manager.entered), err)
			}
		})
	})
	t.Run("Should classify reasons, release leases, and stop children", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		expired := now.Add(-time.Minute)
		future := now.Add(time.Hour)
		sequence := make([]string, 0)
		var leases *fakeSpawnLeaseReleaser
		sessions := &fakeSessionManager{
			infos: []*session.Info{
				rootReaperInfo("parent-live", session.StateActive),
				rootReaperInfo("parent-stopped", session.StateStopped),
				spawnedReaperInfo("child-ttl", "parent-live", expired, true),
				spawnedReaperInfo("child-parent", "parent-stopped", future, true),
				spawnedReaperInfo("child-orphan", "missing-parent", future, true),
				rootReaperInfo("manual", session.StateActive),
				provenanceReaperInfo("provenance-child", "parent-stopped"),
				provenanceReaperInfo("provenance-orphan", "missing-parent"),
				// A stopped parent never makes a side a reaper candidate.
				{ID: "side", WorkspaceID: "workspace", State: session.StateActive, Type: session.SessionTypeUser,
					Lineage: &store.SessionLineage{ParentSessionID: "parent-stopped", Kind: store.LineageKindSide}},
			},
			stopWithCauseErr: func(id string, _ session.StopCause, _ string) error {
				leases.mu.Lock()
				defer leases.mu.Unlock()
				sequence = append(sequence, "stop:"+id)
				return nil
			},
		}
		leases = &fakeSpawnLeaseReleaser{
			resultCountBySession: map[string]int{
				"child-ttl":    2,
				"child-parent": 1,
			},
			sequence: &sequence,
		}
		hooks := &recordingSpawnHooks{}

		reaper, err := newSpawnReaper(
			t.Context(),
			sessions,
			leases,
			hooks,
			discardLogger(),
			func() time.Time { return now },
			time.Hour,
		)
		if err != nil {
			t.Fatalf("newSpawnReaper() error = %v", err)
		}

		report, err := reaper.Sweep(t.Context())
		if err != nil {
			t.Fatalf("Sweep() error = %v", err)
		}
		if report.Checked != 3 ||
			report.Reaped != 3 ||
			report.ReleasedLeases != 3 ||
			report.TTLExpired != 1 ||
			report.ParentStopped != 1 ||
			report.Orphaned != 1 {
			t.Fatalf("report = %#v, want three classified reaps and three released leases", report)
		}
		if len(sessions.stopWithCauseCalls) != 3 {
			t.Fatalf(
				"stop calls = %#v, want only spawned children reaped and provenance user sessions left alone",
				sessions.stopWithCauseCalls,
			)
		}
		assertStopWithCause(
			t,
			sessions.stopWithCauseCalls,
			"child-ttl",
			session.CauseTimeout,
			"spawn_reaper:ttl_expired",
		)
		assertStopWithCause(
			t,
			sessions.stopWithCauseCalls,
			"child-parent",
			session.CauseUserRequested,
			"spawn_reaper:parent_stopped",
		)
		assertStopWithCause(
			t,
			sessions.stopWithCauseCalls,
			"child-orphan",
			session.CauseUserRequested,
			"spawn_reaper:orphaned",
		)
		for _, id := range []string{"child-ttl", "child-parent", "child-orphan"} {
			release := slices.Index(sequence, "release:"+id)
			if release < 0 || release >= slices.Index(sequence, "stop:"+id) {
				t.Fatalf("sequence = %v, want release before stop for %s", sequence, id)
			}
		}
		assertReleaseReason(t, leases.releases, "child-ttl", spawnReapReasonTTLExpired)
		assertReleaseReason(t, leases.releases, "child-parent", spawnReapReasonParentStopped)
		assertReleaseReason(t, leases.releases, "child-orphan", spawnReapReasonOrphaned)
		if len(hooks.ttlExpired) != 1 || hooks.ttlExpired[0].ChildSessionID != "child-ttl" {
			t.Fatalf("ttl hooks = %#v, want child-ttl", hooks.ttlExpired)
		}
		if len(hooks.parentStopped) != 1 || hooks.parentStopped[0].ChildSessionID != "child-parent" {
			t.Fatalf("parent stopped hooks = %#v, want child-parent", hooks.parentStopped)
		}
		if len(hooks.reaped) != 3 {
			t.Fatalf("reaped hooks = %#v, want three", hooks.reaped)
		}
	})
}

func TestSpawnReaperReapsTTLExpiredStarvationWorkers(t *testing.T) {
	t.Run("Should reap only expired starvation workers", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)
		sessions := &fakeSessionManager{
			infos: []*session.Info{
				starvationReaperInfo("worker-expired", now.Add(-time.Minute)),
				starvationReaperInfo("worker-live", now.Add(time.Hour)),
				roleReaperInfo("role-session"),
			},
			stopWithCauseErr: func(string, session.StopCause, string) error { return nil },
		}
		leases := &fakeSpawnLeaseReleaser{resultCountBySession: map[string]int{"worker-expired": 1}}
		hooks := &recordingSpawnHooks{}

		reaper, err := newSpawnReaper(
			t.Context(),
			sessions,
			leases,
			hooks,
			discardLogger(),
			func() time.Time { return now },
			time.Hour,
		)
		if err != nil {
			t.Fatalf("newSpawnReaper() error = %v", err)
		}

		report, err := reaper.Sweep(t.Context())
		if err != nil {
			t.Fatalf("Sweep() error = %v", err)
		}
		if report.Reaped != 1 || report.TTLExpired != 1 {
			t.Fatalf("report = %#v, want exactly the expired starvation worker reaped", report)
		}
		if len(sessions.stopWithCauseCalls) != 1 {
			t.Fatalf("stop calls = %#v, want only worker-expired (live worker + lineage-less role session untouched)",
				sessions.stopWithCauseCalls)
		}
		assertStopWithCause(
			t,
			sessions.stopWithCauseCalls,
			"worker-expired",
			session.CauseTimeout,
			"spawn_reaper:ttl_expired",
		)
	})
}

func TestSpawnReaperTTLClassification(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 5, 28, 12, 0, 0, 0, time.UTC)
	t.Run("Should use atomic TTL stop and release the lease", func(t *testing.T) {
		t.Parallel()

		hooks := &recordingSpawnHooks{}
		leases := &fakeSpawnLeaseReleaser{resultCountBySession: map[string]int{"child": 1}}
		sessions := &spawnReaperAtomicSessionManager{
			fakeSessionManager: &fakeSessionManager{
				infos: []*session.Info{
					rootReaperInfo("parent", session.StateActive),
					spawnedReaperInfo("child", "parent", now.Add(-time.Minute), true),
				},
			},
		}
		reaper, err := newSpawnReaper(
			t.Context(),
			sessions,
			leases,
			hooks,
			discardLogger(),
			func() time.Time { return now },
			time.Hour,
		)
		if err != nil {
			t.Fatalf("newSpawnReaper() error = %v", err)
		}

		if _, err := reaper.Sweep(t.Context()); err != nil {
			t.Fatalf("Sweep() error = %v", err)
		}
		assertStopWithCause(
			t,
			sessions.ttlStopCalls,
			"child",
			session.CauseCompleted,
			"spawn_reaper:ttl_expired",
		)
		if got := len(sessions.ttlStopCalls); got != 1 {
			t.Fatalf("atomic TTL stop calls = %d, want exactly one", got)
		}
		if got := len(sessions.stopWithCauseCalls); got != 0 {
			t.Fatalf("fallback stop calls = %d, want zero when atomic TTL stop is available", got)
		}
		if got := len(leases.releases); got != 1 {
			t.Fatalf("lease releases = %d, want exactly one", got)
		}
		assertReleaseReason(t, leases.releases, "child", spawnReapReasonTTLExpired)
		if len(hooks.ttlExpired) != 1 || len(hooks.reaped) != 1 {
			t.Fatalf("lifecycle hooks = ttl=%d reaped=%d, want one each", len(hooks.ttlExpired), len(hooks.reaped))
		}
	})
}

type spawnReaperAtomicSessionManager struct {
	*fakeSessionManager
	ttlStopCalls []fakeStopWithCauseCall
}

func (m *spawnReaperAtomicSessionManager) StopWithSpawnTTL(
	_ context.Context,
	id string,
	detail string,
) error {
	m.ttlStopCalls = append(m.ttlStopCalls, fakeStopWithCauseCall{
		id: id, cause: session.CauseCompleted, detail: detail,
	})
	return nil
}

func starvationReaperInfo(id string, ttl time.Time) *session.Info {
	return &session.Info{
		ID:          id,
		AgentName:   "coder",
		WorkspaceID: "ws-1",
		Workspace:   "/repo",
		Type:        session.SessionTypeSystem,
		State:       session.StateActive,
		Lineage: &store.SessionLineage{
			SpawnRole:    session.DefaultSpawnRole,
			TTLExpiresAt: &ttl,
			SpawnBudget:  store.SessionSpawnBudget{MaxChildren: 5, MaxDepth: 1, TTLSeconds: 900},
		},
	}
}

func roleReaperInfo(id string) *session.Info {
	return &session.Info{
		ID:          id,
		AgentName:   "coder",
		WorkspaceID: "ws-1",
		Workspace:   "/repo",
		Type:        session.SessionTypeSystem,
		State:       session.StateActive,
	}
}

type fakeSpawnLeaseReleaser struct {
	mu                   sync.Mutex
	resultCountBySession map[string]int
	releases             []execution.SessionRelease
	sequence             *[]string
}

func (f *fakeSpawnLeaseReleaser) ReleaseSession(
	_ context.Context,
	release execution.SessionRelease,
	_ actorpkg.Context,
) ([]execution.Key, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases = append(f.releases, release)
	if f.sequence != nil {
		*f.sequence = append(*f.sequence, "release:"+release.SessionID)
	}
	count := f.resultCountBySession[release.SessionID]
	results := make([]execution.Key, 0, count)
	for range count {
		results = append(results, execution.Key{
			ReadScope:   actorpkg.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-1",
			RunID:       release.SessionID + "-loop",
			ExecutionID: release.SessionID + "-exec",
		})
	}
	return results, nil
}

type recordingSpawnHooks struct {
	mu            sync.Mutex
	ttlExpired    []hookspkg.SpawnTTLExpiredPayload
	parentStopped []hookspkg.SpawnParentStoppedPayload
	reaped        []hookspkg.SpawnReapedPayload
}

func (h *recordingSpawnHooks) DispatchSpawnPreCreate(
	_ context.Context,
	payload hookspkg.SpawnPreCreatePayload,
) (hookspkg.SpawnPreCreatePayload, error) {
	return payload, nil
}

func (h *recordingSpawnHooks) DispatchSpawnCreated(
	_ context.Context,
	payload hookspkg.SpawnCreatedPayload,
) (hookspkg.SpawnCreatedPayload, error) {
	return payload, nil
}

func (h *recordingSpawnHooks) DispatchSpawnParentStopped(
	_ context.Context,
	payload hookspkg.SpawnParentStoppedPayload,
) (hookspkg.SpawnParentStoppedPayload, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.parentStopped = append(h.parentStopped, payload)
	return payload, nil
}

func (h *recordingSpawnHooks) DispatchSpawnTTLExpired(
	_ context.Context,
	payload hookspkg.SpawnTTLExpiredPayload,
) (hookspkg.SpawnTTLExpiredPayload, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ttlExpired = append(h.ttlExpired, payload)
	return payload, nil
}

func (h *recordingSpawnHooks) DispatchSpawnReaped(
	_ context.Context,
	payload hookspkg.SpawnReapedPayload,
) (hookspkg.SpawnReapedPayload, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reaped = append(h.reaped, payload)
	return payload, nil
}

func rootReaperInfo(id string, state session.State) *session.Info {
	return &session.Info{
		ID:          id,
		AgentName:   "coder",
		WorkspaceID: "ws-1",
		Workspace:   "/repo",
		Type:        session.SessionTypeUser,
		State:       state,
		Lineage: &store.SessionLineage{
			RootSessionID: id,
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{
				Tools: []string{"read"},
			}),
		},
	}
}

func provenanceReaperInfo(id string, parentID string) *session.Info {
	return &session.Info{
		ID:          id,
		AgentName:   "coder",
		WorkspaceID: "ws-1",
		Workspace:   "/repo",
		Type:        session.SessionTypeSystem,
		State:       session.StateActive,
		Lineage: &store.SessionLineage{
			ParentSessionID: parentID,
			RootSessionID:   parentID,
			SpawnDepth:      1,
		},
	}
}

func spawnedReaperInfo(id string, parentID string, ttl time.Time, autoStop bool) *session.Info {
	return &session.Info{
		ID:          id,
		AgentName:   "coder",
		WorkspaceID: "ws-1",
		Workspace:   "/repo",
		Type:        session.SessionTypeSpawned,
		State:       session.StateActive,
		Lineage: &store.SessionLineage{
			ParentSessionID:  parentID,
			RootSessionID:    "parent-live",
			SpawnDepth:       1,
			SpawnRole:        session.DefaultSpawnRole,
			TTLExpiresAt:     &ttl,
			AutoStopOnParent: autoStop,
			SpawnBudget:      store.SessionSpawnBudget{MaxChildren: 5, MaxDepth: 1, TTLSeconds: 3600},
			PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{Tools: []string{"read"}}),
		},
	}
}

func assertStopWithCause(
	t *testing.T,
	calls []fakeStopWithCauseCall,
	id string,
	cause session.StopCause,
	detail string,
) {
	t.Helper()

	for _, call := range calls {
		if call.id == id {
			if call.cause != cause || call.detail != detail {
				t.Fatalf("stop call for %s = %#v, want cause %v detail %q", id, call, cause, detail)
			}
			return
		}
	}
	t.Fatalf("stop calls = %#v, missing %s", calls, id)
}

func assertReleaseReason(
	t *testing.T,
	releases []execution.SessionRelease,
	sessionID string,
	reason string,
) {
	t.Helper()

	for _, release := range releases {
		if release.SessionID == sessionID {
			if release.Reason != reason {
				t.Fatalf("release for %s = %#v, want reason %q", sessionID, release, reason)
			}
			return
		}
	}
	t.Fatalf("releases = %#v, missing %s", releases, sessionID)
}

func equalStrings(left []string, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// Invariant: subagent lifetime has no TTL but follows parent stop; owner: reaper (IT-016).
func TestSubagentReaper(t *testing.T) {
	t.Parallel()
	t.Run("Should ignore expired TTL and still reap stopped parent", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 10, 8, 0, 0, 0, 0, time.UTC)
		reaper := &spawnReaper{now: func() time.Time { return now }}
		child := &session.Info{
			ID:    "child",
			State: session.StateActive,
			Type:  session.SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				ParentSessionID:  "parent",
				RootSessionID:    "parent",
				SpawnRole:        store.SubagentSpawnRole,
				TTLExpiresAt:     new(now.Add(-time.Hour)),
				AutoStopOnParent: true,
			},
		}
		parent := &session.Info{ID: "parent", State: session.StateActive}
		parents := map[string]*session.Info{"parent": parent}
		if _, reap := reaper.reapSpawnedCandidate(child, parents); reap {
			t.Fatal("subagent selected for TTL")
		}
		parent.State = session.StateStopped
		candidate, reap := reaper.reapSpawnedCandidate(child, parents)
		if !reap || candidate.reason != spawnReapReasonParentStopped {
			t.Fatal(candidate, reap)
		}
	})
}

func TestSpawnReaperLiveInventory(t *testing.T) {
	t.Parallel()
	t.Run("Should resolve only missing parents without listing stopped history", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		parent := rootReaperInfo("stopped-parent", session.StateStopped)
		child := spawnedReaperInfo("live-child", parent.ID, now.Add(time.Hour), true)
		manager := &liveInventoryReaperManager{
			fakeSessionManager: &fakeSessionManager{infos: []*session.Info{parent, child}},
			live:               []*session.Info{child},
		}
		reaper, err := newSpawnReaper(
			t.Context(), manager, &fakeSpawnLeaseReleaser{}, nil, discardLogger(),
			func() time.Time { return now }, time.Hour,
		)
		if err != nil {
			t.Fatal(err)
		}
		report, err := reaper.Sweep(t.Context())
		// One read resolves the missing parent; one rereads it right before the reap.
		if err != nil || report.ParentStopped != 1 || manager.parentsRead != 2 || manager.allReads != 0 {
			t.Fatalf("report=%#v parents=%d all=%d error=%v", report, manager.parentsRead, manager.allReads, err)
		}
	})
	t.Run("Should skip a child resumed after its parent stopped since the sweep snapshot", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		parent := rootReaperInfo("stopped-parent", session.StateStopped)
		snapshot := spawnedReaperInfo("resumed-child", parent.ID, now.Add(time.Hour), true)
		// The resume released the parent-stop binding after the sweep listed the child.
		current := spawnedReaperInfo("resumed-child", parent.ID, now.Add(time.Hour), false)
		leases := &fakeSpawnLeaseReleaser{}
		hooks := &recordingSpawnHooks{}
		manager := &liveInventoryReaperManager{
			fakeSessionManager: &fakeSessionManager{infos: []*session.Info{parent, current}},
			live:               []*session.Info{snapshot},
		}
		reaper, err := newSpawnReaper(
			t.Context(), manager, leases, hooks, discardLogger(),
			func() time.Time { return now }, time.Hour,
		)
		if err != nil {
			t.Fatal(err)
		}
		report, err := reaper.Sweep(t.Context())
		if err != nil || report.Reaped != 0 || len(manager.stopWithCauseCalls) != 0 ||
			len(leases.releases) != 0 || len(hooks.parentStopped) != 0 || len(hooks.reaped) != 0 {
			t.Fatalf("report=%#v stops=%#v releases=%#v error=%v",
				report, manager.stopWithCauseCalls, leases.releases, err)
		}
	})
	for _, tc := range []struct {
		name         string
		role         string
		current      func(child *session.Info) *session.Info
		parent       *session.Info
		parentErr    error
		wantReleases int
		wantErr      bool
	}{
		{name: "Should skip a child taken over since the sweep snapshot",
			parent: rootReaperInfo("parent", session.StateStopped),
			current: func(child *session.Info) *session.Info {
				taken := *child
				taken.Type = session.SessionTypeUser
				taken.Lineage = &store.SessionLineage{RootSessionID: child.ID}
				return &taken
			}},
		{name: "Should skip a child whose parent resumed since the sweep snapshot",
			parent: rootReaperInfo("parent", session.StateActive)},
		{name: "Should skip a subagent whose parent stopped again for shutdown since the sweep snapshot",
			role: store.SubagentSpawnRole,
			parent: func() *session.Info {
				parent := rootReaperInfo("parent", session.StateStopped)
				parent.StopReason = store.StopShutdown
				return parent
			}()},
		{name: "Should release only the leases of a child that stopped since the sweep snapshot",
			parent: rootReaperInfo("parent", session.StateStopped), wantReleases: 1,
			current: func(child *session.Info) *session.Info {
				stopped := *child
				stopped.State = session.StateStopped
				return &stopped
			}},
		{name: "Should keep the child when the parent reread fails",
			parentErr: errors.New("parent catalog unavailable"), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
			snapshotParent := rootReaperInfo("parent", session.StateStopped)
			child := func() *session.Info {
				info := spawnedReaperInfo("child", snapshotParent.ID, now.Add(time.Hour), true)
				if tc.role != "" {
					info.Lineage.SpawnRole = tc.role
				}
				return info
			}
			currentChild := child()
			if tc.current != nil {
				currentChild = tc.current(currentChild)
			}
			sessions := &swappingReaperManager{
				fakeSessionManager: &fakeSessionManager{infos: []*session.Info{snapshotParent, child()}},
				current:            map[string]*session.Info{"child": currentChild},
				parentErr:          tc.parentErr,
			}
			if tc.parent != nil {
				sessions.current["parent"] = tc.parent
			}
			leases := &fakeSpawnLeaseReleaser{resultCountBySession: map[string]int{"child": 1}}
			hooks := &recordingSpawnHooks{}
			reaper, err := newSpawnReaper(
				t.Context(), sessions, leases, hooks, discardLogger(),
				func() time.Time { return now }, time.Hour,
			)
			if err != nil {
				t.Fatal(err)
			}
			report, err := reaper.Sweep(t.Context())
			if (err != nil) != tc.wantErr || report.Reaped != 0 || len(sessions.stopWithCauseCalls) != 0 ||
				len(leases.releases) != tc.wantReleases || len(hooks.parentStopped) != 0 || len(hooks.reaped) != 0 {
				t.Fatalf("report=%#v stops=%#v releases=%#v hooks=%d/%d error=%v",
					report, sessions.stopWithCauseCalls, leases.releases,
					len(hooks.parentStopped), len(hooks.reaped), err)
			}
		})
	}
	// Invariant: a parent that cannot be read is unknown. Its child is no orphan, the time limit of a
	// child still applies, and the sweep reaches the children after it.
	t.Run("Should keep the child of an unreadable parent until its time limit", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		children := []*session.Info{
			spawnedReaperInfo("child-waiting", "parent", now.Add(time.Hour), true),
			spawnedReaperInfo("child-expired", "parent", now.Add(-time.Minute), true),
		}
		manager := &liveInventoryReaperManager{
			fakeSessionManager: &fakeSessionManager{infos: children},
			live:               children,
			parentErr:          errors.New("parent catalog unavailable"),
		}
		reaper, err := newSpawnReaper(
			t.Context(), manager, &fakeSpawnLeaseReleaser{}, nil, discardLogger(),
			func() time.Time { return now }, time.Hour,
		)
		if err != nil {
			t.Fatal(err)
		}
		report, err := reaper.Sweep(t.Context())
		if err != nil || report.Reaped != 1 || report.TTLExpired != 1 || len(manager.stopWithCauseCalls) != 1 {
			t.Fatalf("report=%#v stops=%#v error=%v; want only the expired child reaped",
				report, manager.stopWithCauseCalls, err)
		}
		assertStopWithCause(
			t, manager.stopWithCauseCalls, "child-expired", session.CauseTimeout, "spawn_reaper:ttl_expired",
		)
	})
}

// Invariant: one child that cannot be reaped leaves the start and the periodic sweep running. A list of
// live sessions that is unavailable stops the start.
func TestBootSpawnReaper(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
	boot := func(t *testing.T, sessions SessionManager) (*bootState, error) {
		t.Helper()
		state := &bootState{
			sessions: sessions, logger: discardLogger(), loops: &loopRuntime{executions: &execution.Service{}},
		}
		err := (&Daemon{now: func() time.Time { return now }}).bootSpawnReaper(t.Context(), state, nil)
		t.Cleanup(func() {
			if err := state.spawnReaper.shutdown(context.WithoutCancel(t.Context())); err != nil {
				t.Errorf("shutdown() error = %v", err)
			}
		})
		return state, err
	}
	t.Run("Should start the periodic sweep when the first sweep cannot reap one child", func(t *testing.T) {
		t.Parallel()
		parent := rootReaperInfo("parent", session.StateStopped)
		child := spawnedReaperInfo("child", parent.ID, now.Add(time.Hour), true)
		state, err := boot(t, &swappingReaperManager{
			fakeSessionManager: &fakeSessionManager{infos: []*session.Info{parent, child}},
			current:            map[string]*session.Info{"child": child},
			parentErr:          errors.New("parent catalog unavailable"),
		})
		if err != nil || state.spawnReaper == nil {
			t.Fatalf(
				"bootSpawnReaper() = %v, reaper started = %t; want a started reaper",
				err,
				state.spawnReaper != nil,
			)
		}
	})
	t.Run("Should stop the start when the live sessions cannot be listed", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("session catalog unavailable")
		state, err := boot(t, &liveInventoryReaperManager{fakeSessionManager: &fakeSessionManager{}, liveErr: failure})
		if !errors.Is(err, failure) || state.spawnReaper != nil {
			t.Fatalf(
				"bootSpawnReaper() = %v, reaper started = %t; want the start stopped",
				err,
				state.spawnReaper != nil,
			)
		}
	})
	// Invariant: one unreadable parent holds only the decisions that need that parent.
	t.Run("Should reap the other children while one parent cannot be read", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		failure := errors.New("damaged metadata")
		children := []*session.Info{
			spawnedReaperInfo("child-held", "parent-damaged", now.Add(time.Hour), true),
			spawnedReaperInfo("child-expired", "parent-damaged", now.Add(-time.Minute), true),
			spawnedReaperInfo("child-parent", "parent-stopped", now.Add(time.Hour), true),
			spawnedReaperInfo("child-orphan", "parent-removed", now.Add(time.Hour), true),
		}
		manager := &liveInventoryReaperManager{
			fakeSessionManager: &fakeSessionManager{
				infos: append(slices.Clone(children), rootReaperInfo("parent-stopped", session.StateStopped)),
			},
			live:      children,
			parentErr: failure, unreadable: "parent-damaged",
		}
		reaper, err := newSpawnReaper(
			t.Context(), manager, &fakeSpawnLeaseReleaser{}, nil, discardLogger(),
			func() time.Time { return now }, time.Hour,
		)
		if err != nil {
			t.Fatal(err)
		}
		report, err := reaper.Sweep(t.Context())
		if err != nil || report.TTLExpired != 1 || report.ParentStopped != 1 ||
			report.Orphaned != 1 || report.Reaped != 3 {
			t.Fatalf("report=%#v error=%v, want three reaps", report, err)
		}
		for _, call := range manager.stopWithCauseCalls {
			if call.id == "child-held" {
				t.Fatal("stopped a child whose parent could not be read")
			}
		}
	})
}

type liveInventoryReaperManager struct {
	mu sync.Mutex
	*fakeSessionManager
	live        []*session.Info
	liveErr     error
	parentErr   error
	unreadable  string // Limits parentErr to one session.
	parentsRead int
	allReads    int
}

func (m *liveInventoryReaperManager) List() []*session.Info { return m.live }
func (m *liveInventoryReaperManager) ListLive(context.Context) ([]*session.Info, error) {
	return m.live, m.liveErr
}
func (m *liveInventoryReaperManager) ListAll(ctx context.Context) ([]*session.Info, error) {
	m.allReads++
	return m.fakeSessionManager.ListAll(ctx)
}
func (m *liveInventoryReaperManager) Status(ctx context.Context, id string) (*session.Info, error) {
	if !slices.ContainsFunc(m.live, func(info *session.Info) bool { return info.ID == id }) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.parentsRead++
		if m.parentErr != nil && (m.unreadable == "" || m.unreadable == id) {
			return nil, m.parentErr
		}
	}
	return m.fakeSessionManager.Status(ctx, id)
}

// swappingReaperManager lists the sweep snapshot but answers rereads with the
// sessions' current state, as if they changed between the sweep and the reap.
type swappingReaperManager struct {
	*fakeSessionManager
	current   map[string]*session.Info
	parentErr error
	swapped   bool
}

func (m *swappingReaperManager) Status(ctx context.Context, id string) (*session.Info, error) {
	if m.swapped {
		if id == "parent" && m.parentErr != nil {
			return nil, m.parentErr
		}
		if info, ok := m.current[id]; ok {
			return info, nil
		}
	}
	return m.fakeSessionManager.Status(ctx, id)
}

func (m *swappingReaperManager) List() []*session.Info {
	infos := m.fakeSessionManager.List()
	m.swapped = true
	return infos
}

// Invariant: a parent-stop reap has no effect unless the session manager commits
// the stop; owner: reaper. The manager's decision itself is owned by TestStopIfParentStopped.
func TestSpawnReaperParentStopCommit(t *testing.T) {
	t.Parallel()

	t.Run("Should defer a shutdown parent stop until boot decides and still enforce TTL", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
		parent := rootReaperInfo("parent", session.StateStopped)
		parent.StopReason = store.StopShutdown
		child := spawnedReaperInfo("child", parent.ID, now.Add(time.Hour), true)
		expired := spawnedReaperInfo("expired", parent.ID, now.Add(-time.Minute), true)
		var sequence []string
		sessions := &conditionalStopReaperManager{
			fakeSessionManager: &fakeSessionManager{
				infos:  []*session.Info{parent, child, expired},
				onStop: func(string) {},
			},
			sequence: &sequence,
		}
		hooks := &recordingSpawnHooks{}
		reaper, err := newSpawnReaper(ctx, sessions, &fakeSpawnLeaseReleaser{}, hooks,
			discardLogger(), func() time.Time { return now }, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		reaper.recoveringParents.Store(true)
		report, err := reaper.Sweep(ctx)
		if err != nil || report.TTLExpired != 1 || report.ParentStopped != 0 || len(sequence) != 0 ||
			len(hooks.parentStopped) != 0 {
			t.Fatalf("during boot: report = %+v, effects = %v, error = %v", report, sequence, err)
		}
		state := &bootState{sessions: sessions, spawnReaper: reaper}
		if err := resumeBootSessionsAndEnableWakes(ctx, state, session.NewCheckpointResumeFilter(), nil); err != nil {
			t.Fatal(err)
		}
		report, err = reaper.Sweep(ctx)
		if err != nil || report.ParentStopped != 1 || len(hooks.parentStopped) != 1 ||
			!slices.Equal(sequence, []string{"commit:child", "stopped:child"}) {
			t.Fatalf("after refusal: report = %+v, effects = %v, error = %v", report, sequence, err)
		}
	})

	failure := errors.New("parent read failed")
	for _, tc := range []struct {
		name         string
		outcome      session.ParentStopOutcome
		stopErr      error
		wantSequence []string
		wantReaped   int
		wantHooks    int
	}{
		{
			name:         "Should fire hooks and release leases when the stop commits",
			wantSequence: []string{"commit:child", "release:child", "stopped:child"},
			wantReaped:   1,
			wantHooks:    1,
		},
		{
			name:         "Should leave a superseded child untouched and quiet",
			outcome:      session.ParentStopSuperseded,
			wantSequence: []string{},
		},
		{
			name:         "Should only release the leases of a child that ended",
			outcome:      session.ParentStopEnded,
			wantSequence: []string{"release:child"},
		},
		{
			name:         "Should surface an undecided stop without any effect",
			outcome:      session.ParentStopSuperseded,
			stopErr:      failure,
			wantSequence: []string{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Date(2026, 4, 26, 12, 0, 0, 0, time.UTC)
			sequence := make([]string, 0)
			sessions := &conditionalStopReaperManager{
				fakeSessionManager: &fakeSessionManager{infos: []*session.Info{
					rootReaperInfo("parent", session.StateStopped),
					spawnedReaperInfo("child", "parent", now.Add(time.Hour), true),
				}},
				outcome:  tc.outcome,
				stopErr:  tc.stopErr,
				sequence: &sequence,
			}
			leases := &fakeSpawnLeaseReleaser{
				resultCountBySession: map[string]int{"child": 1},
				sequence:             &sequence,
			}
			hooks := &recordingSpawnHooks{}
			reaper, err := newSpawnReaper(
				t.Context(), sessions, leases, hooks, discardLogger(),
				func() time.Time { return now }, time.Hour,
			)
			if err != nil {
				t.Fatal(err)
			}
			report, err := reaper.Sweep(t.Context())
			if !errors.Is(err, tc.stopErr) || (tc.stopErr == nil && err != nil) {
				t.Fatalf("Sweep() error = %v, want %v", err, tc.stopErr)
			}
			if !equalStrings(sequence, tc.wantSequence) {
				t.Fatalf("sequence = %#v, want %#v", sequence, tc.wantSequence)
			}
			if report.Reaped != tc.wantReaped || report.ParentStopped != tc.wantReaped ||
				len(sessions.stopWithCauseCalls) != 0 ||
				len(hooks.parentStopped) != tc.wantHooks || len(hooks.reaped) != tc.wantHooks {
				t.Fatalf("report=%#v stops=%#v hooks=%d/%d", report, sessions.stopWithCauseCalls,
					len(hooks.parentStopped), len(hooks.reaped))
			}
		})
	}
}

// conditionalStopReaperManager answers as the session manager does: it runs the
// commit callback only for a committed stop.
type conditionalStopReaperManager struct {
	*fakeSessionManager
	outcome  session.ParentStopOutcome
	stopErr  error
	sequence *[]string
}

func (m *conditionalStopReaperManager) StopIfParentStopped(
	_ context.Context,
	id string,
	_ string,
	onCommitted func(),
) (session.ParentStopOutcome, error) {
	if m.outcome == session.ParentStopCommitted {
		*m.sequence = append(*m.sequence, "commit:"+id)
		onCommitted()
		*m.sequence = append(*m.sequence, "stopped:"+id)
	}
	return m.outcome, m.stopErr
}

type blockingSweepManager struct {
	*fakeSessionManager
	entered, release chan struct{}
}

func (m *blockingSweepManager) StopIfParentStopped(
	_ context.Context,
	_ string,
	_ string,
	committed func(),
) (session.ParentStopOutcome, error) {
	m.entered <- struct{}{}
	<-m.release
	committed()
	return session.ParentStopCommitted, nil
}

func TestSpawnReaperSkipsWorkersWaitingForProviderQuota(t *testing.T) {
	t.Parallel()

	t.Run("Should skip TTL reaping while a spawned worker waits for provider quota (IT-013)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
		expired := now.Add(-10 * time.Minute)

		waitingChild := spawnedReaperInfo("child-quota-wait", "parent-live", expired, true)
		waitingChild.QuotaWait = &session.QuotaWaitInfo{
			Provider: "claude",
			Since:    now.Add(-20 * time.Minute),
			Attempt:  1,
		}
		normalExpiredChild := spawnedReaperInfo("child-ttl-expired", "parent-live", expired, true)

		sessions := &fakeSessionManager{
			infos: []*session.Info{
				rootReaperInfo("parent-live", session.StateActive),
				waitingChild,
				normalExpiredChild,
			},
		}
		reaper, err := newSpawnReaper(
			t.Context(),
			sessions,
			&fakeSpawnLeaseReleaser{},
			&recordingSpawnHooks{},
			discardLogger(),
			func() time.Time { return now },
			time.Hour,
		)
		if err != nil {
			t.Fatalf("newSpawnReaper() error = %v", err)
		}
		report, err := reaper.Sweep(t.Context())
		if err != nil {
			t.Fatalf("Sweep() error = %v", err)
		}
		if report.Reaped != 1 || report.TTLExpired != 1 {
			t.Fatalf("report = %+v, want only non-waiting expired worker reaped", report)
		}
		if len(sessions.stopWithCauseCalls) != 1 || sessions.stopWithCauseCalls[0].id != "child-ttl-expired" {
			t.Fatalf("stopped = %+v, want only [child-ttl-expired]", sessions.stopWithCauseCalls)
		}
	})
}
