package core

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
)

type perfSettingsServiceStub struct {
	SettingsService
	calls        int
	getSectionFn func(context.Context, settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error)
}

func (s *perfSettingsServiceStub) GetSection(
	ctx context.Context, req settingspkg.SectionRequest,
) (settingspkg.SectionEnvelope, error) {
	s.calls++
	return s.getSectionFn(ctx, req)
}

type perfHealthReaderFunc func(context.Context, string) (heartbeat.SessionHealth, error)

func (f perfHealthReaderFunc) GetSessionHealth(ctx context.Context, id string) (heartbeat.SessionHealth, error) {
	return f(ctx, id)
}

func TestLogTailStatusPayloadCachesPerSettingsService(t *testing.T) {
	t.Parallel()

	var failFirst atomic.Bool
	failFirst.Store(true)
	svc := &perfSettingsServiceStub{
		getSectionFn: func(_ context.Context, req settingspkg.SectionRequest) (settingspkg.SectionEnvelope, error) {
			if failFirst.Swap(false) {
				return settingspkg.SectionEnvelope{}, errors.New("temporary failure")
			}
			return settingspkg.SectionEnvelope{
				Section: req.Section,
				Scope:   req.Scope,
				Observability: &settingspkg.ObservabilitySection{
					LogTailSupport: settingspkg.CapabilityStatus{Available: true},
				},
			}, nil
		},
	}
	handlers := &BaseHandlers{Settings: svc}

	// Errors must NOT be cached.
	first := handlers.logTailStatusPayload(t.Context())
	if first.Available || first.Status != statusStateUnavailable {
		t.Fatalf("first logTailStatusPayload = %+v, want unavailable", first)
	}
	if svc.calls != 1 {
		t.Fatalf("GetSection calls after error = %d, want 1", svc.calls)
	}

	// Next call succeeds and populates cache; repeated calls hit cache.
	for i := range 5 {
		got := handlers.logTailStatusPayload(t.Context())
		if !got.Available || got.Status != statusStateAvailable {
			t.Fatalf("call %d logTailStatusPayload = %+v, want available", i, got)
		}
	}
	if svc.calls != 2 {
		t.Fatalf("GetSection calls after 5 cached polls = %d, want 2", svc.calls)
	}
}

type countingSessionDetailStub struct {
	sessionManagerStub
	combinedCalls   int
	linkedWorkCalls int
	prCalls         int
	mcpCalls        int
}

func (s *countingSessionDetailStub) SessionDisplayedPullRequestsAndLinkedWork(
	_ context.Context, infos []*session.Info,
) (map[string]session.PullRequestProjection, map[string]session.LinkedWorkProjection, error) {
	s.combinedCalls++
	prs := make(map[string]session.PullRequestProjection, len(infos))
	linked := make(map[string]session.LinkedWorkProjection, len(infos))
	for _, info := range infos {
		if info != nil {
			prs[info.ID] = session.PullRequestProjection{Branch: "feat/perf"}
			linked[info.ID] = session.LinkedWorkProjection{DirectOpen: true}
		}
	}
	return prs, linked, nil
}

func (s *countingSessionDetailStub) SessionDisplayedLinkedWork(
	context.Context, []*session.Info,
) (map[string]session.LinkedWorkProjection, error) {
	s.linkedWorkCalls++
	return nil, nil
}

func (s *countingSessionDetailStub) SessionPullRequests(
	context.Context, []*session.Info,
) (map[string]session.PullRequestProjection, error) {
	s.prCalls++
	return nil, nil
}

func (s *countingSessionDetailStub) EffectiveMCPAuthority(
	context.Context, string,
) (store.SessionPermissionPolicy, error) {
	s.mcpCalls++
	return store.SessionPermissionPolicy{MCPServers: []string{"github"}}, nil
}

func TestSessionPayloadWithOptionalHealthDeduplicatesLinkedWorkAndMCP(t *testing.T) {
	t.Parallel()

	stub := &countingSessionDetailStub{}
	stub.inputQueueSummary = func(context.Context, string) (session.InputQueueSummary, error) {
		return session.InputQueueSummary{}, nil
	}
	healthReader := perfHealthReaderFunc(func(context.Context, string) (heartbeat.SessionHealth, error) {
		return heartbeat.SessionHealth{
			SessionID: "sess-1",
			State:     heartbeat.SessionHealthStateIdle,
			Health:    heartbeat.SessionHealthHealthy,
		}, nil
	})
	handlers := &BaseHandlers{
		Sessions:      stub,
		SessionHealth: healthReader,
	}
	info := &session.Info{
		ID:          "sess-1",
		WorkspaceID: "ws-1",
		ProfileID:   store.DefaultProfileID,
		State:       session.StateActive,
		Lineage: &store.SessionLineage{
			EffectiveMCPServers: []string{"github"},
		},
	}

	payload, err := handlers.sessionPayloadWithOptionalHealth(t.Context(), info, true)
	if err != nil {
		t.Fatalf("sessionPayloadWithOptionalHealth(includeHealth=true) error = %v", err)
	}
	if payload.Health == nil {
		t.Fatal("expected Health payload when includeHealth=true")
	}
	if payload.Branch != "feat/perf" {
		t.Fatalf("payload.Branch = %q, want feat/perf", payload.Branch)
	}
	if stub.combinedCalls != 1 {
		t.Fatalf("SessionDisplayedPullRequestsAndLinkedWork calls = %d, want 1", stub.combinedCalls)
	}
	if stub.linkedWorkCalls != 0 || stub.prCalls != 0 {
		t.Fatalf("separate linkedWork=%d pr=%d calls, want both 0", stub.linkedWorkCalls, stub.prCalls)
	}
	if stub.mcpCalls != 0 {
		t.Fatalf("EffectiveMCPAuthority calls = %d when already populated on Info, want 0", stub.mcpCalls)
	}
}

type fingerprintCommandStreamStub struct {
	sessionManagerStub
	fingerprint       uint64
	hasFingerprint    bool
	catalog           commandpkg.Catalog
	catalogCalls      int
	storedStatusCalls int
	statusCalls       int
}

func (s *fingerprintCommandStreamStub) CommandCatalog(context.Context, string) (commandpkg.Catalog, error) {
	s.catalogCalls++
	return s.catalog, nil
}

func (s *fingerprintCommandStreamStub) SessionCommandStateFingerprint(string) (uint64, bool) {
	return s.fingerprint, s.hasFingerprint
}

func (s *fingerprintCommandStreamStub) StoredStatus(context.Context, string) (*session.Info, error) {
	s.storedStatusCalls++
	return &session.Info{ID: "sess-fp", State: session.StateActive}, nil
}

func (s *fingerprintCommandStreamStub) Status(context.Context, string) (*session.Info, error) {
	s.statusCalls++
	return &session.Info{ID: "sess-fp", State: session.StateActive}, nil
}

func TestTranscriptCommandRefreshSkipsUnchangedFingerprint(t *testing.T) {
	t.Parallel()

	first, err := commandpkg.BuildCatalog(commandpkg.DefaultBuiltins(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := commandpkg.BuildCatalog(
		commandpkg.DefaultBuiltins(),
		[]commandpkg.AgentSpec{{Name: "deploy", SourceID: "coder"}},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	stub := &fingerprintCommandStreamStub{
		fingerprint:    11,
		hasFingerprint: true,
		catalog:        first,
	}
	handlers := &BaseHandlers{Sessions: stub}
	writer := &streamTestFlushWriter{}

	// Initial state captured after startup command check.
	state := transcriptStreamState{
		commandRevision:       first.Revision,
		commandCheckedAt:      time.Now(),
		commandFingerprint:    11,
		commandFingerprintSet: true,
	}

	// Unchanged fingerprint within full-refresh interval skips CommandCatalog completely.
	for range 5 {
		state, err = handlers.maybeUpdateTranscriptCommands(t.Context(), writer, "sess-fp", state)
		if err != nil {
			t.Fatal(err)
		}
	}
	if stub.catalogCalls != 0 {
		t.Fatalf("CommandCatalog calls with unchanged fingerprint = %d, want 0", stub.catalogCalls)
	}

	// Fingerprint change triggers immediate CommandCatalog refresh even within 1s.
	stub.fingerprint = 22
	stub.catalog = second
	state, err = handlers.refreshTranscriptCommands(t.Context(), writer, "sess-fp", state)
	if err != nil {
		t.Fatal(err)
	}
	if stub.catalogCalls != 1 || state.commandRevision != second.Revision || state.commandFingerprint != 22 {
		t.Fatalf(
			"post-change calls=%d revision=%q fp=%d",
			stub.catalogCalls,
			state.commandRevision,
			state.commandFingerprint,
		)
	}

	// Elapsed full-refresh interval runs one safety-net refresh even with unchanged fingerprint.
	state.commandCheckedAt = time.Now().Add(-transcriptCommandFullRefreshInterval - time.Second)
	state, err = handlers.maybeUpdateTranscriptCommands(t.Context(), writer, "sess-fp", state)
	if err != nil {
		t.Fatal(err)
	}
	if stub.catalogCalls != 2 {
		t.Fatalf("post-interval CommandCatalog calls = %d, want 2", stub.catalogCalls)
	}

	// transcriptStreamSessionStatus prefers StoredStatus over Status.
	if _, err := handlers.transcriptStreamSessionStatus(t.Context(), "sess-fp"); err != nil {
		t.Fatal(err)
	}
	if stub.storedStatusCalls != 1 || stub.statusCalls != 0 {
		t.Fatalf("storedStatusCalls=%d statusCalls=%d, want 1/0", stub.storedStatusCalls, stub.statusCalls)
	}
}
