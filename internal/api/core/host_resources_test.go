package core

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionmove"
	"github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/worktree"
)

func TestHostResources(t *testing.T) {
	t.Parallel()

	t.Run("Should clamp supported CPU load and omit unavailable values [UT-108]", func(t *testing.T) {
		t.Parallel()
		sampledAt := time.Now().UTC()
		resources := hostResources(admission.LoadSnapshot{
			Supported: true, LogicalCPUs: 8, NormalizedLoad: 1.7,
			Memory: admission.MemorySnapshot{Total: 512, Available: 256}, SampledAt: sampledAt,
		})
		if resources.CPUCount != 8 || resources.CPUUtil == nil || *resources.CPUUtil != 1 ||
			resources.MemTotal == nil || *resources.MemTotal != 512 ||
			resources.MemAvailable == nil || *resources.MemAvailable != 256 || !resources.SampledAt.Equal(sampledAt) {
			t.Fatalf("host resources = %+v, want eight CPUs at full utilization and 256 of 512 bytes free", resources)
		}
		resources = hostResources(admission.LoadSnapshot{LogicalCPUs: 8})
		if resources.CPUCount != 8 || resources.CPUUtil != nil || resources.MemTotal != nil ||
			resources.MemAvailable != nil {
			t.Fatalf("unsupported host resources = %+v, want nullable utilization and memory", resources)
		}
	})
}

func TestHostAgentLimits(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		cpus int
		gib  uint64
		want int
	}{
		{"Should cap 30 CPUs and 96 GiB at 12 (UT-001)", 30, 96, 12},
		{"Should give 16 CPUs and 64 GiB eight slots (UT-001)", 16, 64, 8},
		{"Should limit eight CPUs with eight GiB to two slots (UT-001)", 8, 8, 2},
		{"Should keep one slot with four GiB (UT-001)", 2, 4, 1},
		{"Should rely on CPUs with unknown memory (UT-001)", 16, 0, 8},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := hostLimits(tt.cpus, tt.gib<<30, 0, 0)
			if result.Calculated != tt.want || result.Effective != tt.want || result.LimitSource != "calculated" {
				t.Fatal(result)
			}
		})
	}
	t.Run("Should apply the hard limit after an override (UT-002)", func(t *testing.T) {
		t.Parallel()
		got := hostLimits(16, 64<<30, 12, 5)
		if got.Configured != 12 || got.Calculated != 8 || got.MaxConcurrentAgents != 5 || got.Effective != 5 ||
			got.LimitSource != "max_concurrent_agents" {
			t.Fatal(got)
		}
	})
}

type capacityWorkspaces struct{ workspaceServiceStub }

func (w capacityWorkspaces) ResolveForProfile(ctx context.Context, id, _ string) (workspace.ResolvedWorkspace, error) {
	return w.Resolve(ctx, id)
}

type capacityRepositories struct{ WorktreeService }

func (capacityRepositories) RepositoryKey(_ context.Context, root string) (string, error) {
	if root == "/other" {
		return "other", nil
	}
	return "repo", nil
}

func TestHostCapacity(t *testing.T) {
	t.Parallel()
	t.Run("Should check only the selected checkout of the project [IT-001]", func(t *testing.T) {
		t.Parallel()
		roots := []workspace.Workspace{
			{ID: "a", RootDir: "/one"},
			{ID: "b", RootDir: "/two"},
			{ID: "c", RootDir: "/other"},
		}
		cfg := config.DefaultWithHome(config.HomePaths{})
		cfg.Computers.LocalRunAgents = true
		h := BaseHandlers{
			Config:    cfg,
			Worktrees: capacityRepositories{},
			Workspaces: capacityWorkspaces{workspaceServiceStub{
				list: func(context.Context) ([]workspace.Workspace, error) { return roots, nil },
				get: func(_ context.Context, id string) (workspace.Workspace, error) {
					for _, ws := range roots {
						if ws.ID == id {
							return ws, nil
						}
					}
					return workspace.Workspace{}, workspace.ErrWorkspaceNotFound
				},
				resolve: func(_ context.Context, id string) (workspace.ResolvedWorkspace, error) {
					ws := workspace.ResolvedWorkspace{ID: id, Config: cfg}
					if id == "b" {
						ws.Config.Worktrees.SetupCommand = "setup"
						ws.Agents = []config.AgentDef{{Name: "review", Provider: "codex", Prompt: "Review."}}
					}
					return ws, nil
				},
			}},
		}
		req := contract.HostCapacityRequest{RepositoryKey: "repo", AgentName: "review"}
		if got := h.HostCapacity(t.Context(), &req); got.WorkspaceID != "a" || got.State != hostAgentMissing {
			t.Fatalf("origin lookup: %+v", got)
		}
		req.WorkspaceID = "b"
		if got := h.HostCapacity(t.Context(), &req); got.WorkspaceID != "b" || !got.HasSetupCommand ||
			slices.Contains(got.Missing, contract.HostMissingItem{State: hostAgentMissing, Name: "review"}) {
			t.Fatalf("selected checkout: %+v", got)
		}
		req.Profile = "denied"
		if got := h.HostCapacity(t.Context(), &req); got.State != hostNotPermitted || got.HasSetupCommand {
			t.Fatalf("denied profile: %+v", got)
		}
		req.Profile = ""
		for _, id := range []string{"missing", "c"} {
			req.WorkspaceID = id
			if got := h.HostCapacity(t.Context(), &req); got.State != hostProjectMissing || got.WorkspaceID != "" {
				t.Fatalf("invalid checkout %q: %+v", req.WorkspaceID, got)
			}
		}
	})
	t.Run("Should send the checkout ID only to its owner and reject a different answer [IT-001]", func(t *testing.T) {
		t.Parallel()
		var sent contract.HostCapacityRequest
		h := BaseHandlers{Computers: remoteComputerStub{roundTrip: func(r *http.Request) (*http.Response, error) {
			body := `{"capabilities":["placement/1"]}`
			if r.URL.Path == contract.HostCapacityPath {
				sent = contract.HostCapacityRequest{}
				if err := json.UnmarshalRead(r.Body, &sent); err != nil {
					return nil, err
				}
				body = `{"state":"available","workspace_id":"another"}`
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		}}}
		r := computers.PlacementRequest{RepositoryKey: "repo", WorkspaceID: "selected", ProjectComputerID: "owner"}
		owner := computers.PlacementCandidate{ComputerID: "owner"}
		h.placementCapacity(t.Context(), r, &owner)
		if sent.WorkspaceID != "selected" || owner.State != hostProjectMissing || owner.WorkspaceID != "" {
			t.Fatalf("owner: %+v, %+v", sent, owner)
		}
		peer := computers.PlacementCandidate{ComputerID: "peer"}
		h.placementCapacity(t.Context(), r, &peer)
		if sent.WorkspaceID != "" || sent.RepositoryKey != "repo" || peer.State != computers.Available ||
			peer.WorkspaceID != "another" {
			t.Fatalf("peer: %+v, %+v", sent, peer)
		}
	})
	t.Run("Should check only requested names and allow a provisional project skill (UT-037)", func(t *testing.T) {
		t.Parallel()
		ready := &settings.MCPServerRuntimeStatus{State: settings.MCPServerRuntimeStateReady}
		servers := []settings.MCPServerItem{
			{Name: "ok", CallableInSessions: true, RuntimeStatus: ready},
			{Name: "disabled", Disabled: true, CallableInSessions: true, RuntimeStatus: ready},
			{
				Name:          "waiting",
				Approval:      settings.MCPApprovalState{Required: true, State: "waiting"},
				RuntimeStatus: ready,
			},
			{
				Name:               "login",
				CallableInSessions: true,
				RuntimeStatus:      ready,
				AuthStatus:         &mcpauth.Status{Status: mcpauth.StatusNeedsLogin},
			},
			{Name: "unknown", CallableInSessions: true},
			{Name: "other", Disabled: true},
		}
		agent := &config.AgentDef{Skills: config.AgentSkillsConfig{Disabled: []string{"blocked"}}}
		req := contract.HostCapacityRequest{
			Skills: []contract.HostRequiredSkill{
				{Name: "project", InCommit: true},
				{Name: "source"},
				{Name: "blocked", InCommit: true},
				{Name: "inactive"},
			},
			MCPServers: []string{"ok", "disabled", "waiting", "login", "unknown", "absent"},
		}
		var result contract.HostCapacityResponse
		hostToolAvailability(&req, agent, []*skills.Skill{{Meta: skills.SkillMeta{Name: "inactive"}}}, servers, &result)
		want := []contract.HostMissingItem{
			{
				State: hostSkillMissing,
				Name:  "source",
			},
			{State: hostSkillMissing, Name: "blocked"},
			{State: hostSkillMissing, Name: "inactive"},
			{
				State: hostMCPMissing,
				Name:  "disabled",
			},
			{State: hostMCPMissing, Name: "waiting"},
			{State: hostMCPMissing, Name: "login"},
			{State: hostMCPMissing, Name: "unknown"},
			{State: hostMCPMissing, Name: "absent"},
		}
		if !slices.Equal(result.Missing, want) {
			t.Fatalf("missing = %v, want %v", result.Missing, want)
		}
		result = contract.HostCapacityResponse{}
		req = contract.HostCapacityRequest{
			OptionalSkills:     []string{"project"},
			OptionalMCPServers: []string{"login", "ok"},
		}
		hostToolAvailability(&req, agent, nil, servers, &result)
		if len(result.Missing) != 0 || !slices.Equal(result.AbsentSkills, []string{"project"}) ||
			!slices.Equal(result.AbsentMCPServers, []string{"login"}) {
			t.Fatal(result)
		}
	})

	t.Run("Should reject fallback models and omit uncertain accounts (UT-037)", func(t *testing.T) {
		t.Parallel()
		h := BaseHandlers{
			ModelCatalog: &modelCatalogServiceSpy{
				listModelsFn: func(_ context.Context, opts modelcatalog.ListOptions) ([]modelcatalog.Model, error) {
					if opts.Refresh || !opts.SkipRefreshIfEmpty || opts.ExecutionContext.ProfileID != "pf" ||
						opts.ExecutionContext.WorkspaceID != "ws" {
						t.Fatal(opts)
					}
					return []modelcatalog.Model{
						{ProviderID: "requested", ModelID: "fallback"},
						{ProviderID: "other", ModelID: "model"},
					}, nil
				},
			},
			ProviderUsage: &providerUsageStubService{
				envelope: providerusage.Envelope{
					Enabled:   true,
					ProfileID: "pf",
					Targets: []providerusage.Snapshot{
						{
							ProviderID:      "requested",
							Status:          providerusage.StatusStale,
							Account:         &providerusage.Account{Label: "private"},
							AccountVerified: true,
						},
						{
							ProviderID: "agy",
							Status:     providerusage.StatusOK,
							Account:    &providerusage.Account{Label: "old@example.test"},
						},
						{
							ProviderID:      "codex",
							Status:          providerusage.StatusOK,
							Account:         &providerusage.Account{Label: "current@example.test"},
							AccountVerified: true,
						},
					},
				},
			},
		}
		if h.hostModelReady(t.Context(), "pf", "ws", "requested", "model") ||
			!h.hostModelReady(t.Context(), "pf", "ws", "requested", "fallback") {
			t.Fatal("model selection did not match the exact runtime")
		}
		if label := h.hostAccountLabel(t.Context(), "pf", "requested"); label != "" {
			t.Fatal("stale account label")
		}
		for range 2 {
			if label := h.hostAccountLabel(t.Context(), "pf", "agy"); label != "" {
				t.Fatal("a cached account without read evidence reached the host")
			}
			if label := h.hostAccountLabel(t.Context(), "pf", "codex"); label != "cu***@***.test" {
				t.Fatalf("verified account label = %q", label)
			}
		}
	})
	t.Run("Should use the workspace profile and agent without a runtime probe (UT-037)", func(t *testing.T) {
		t.Parallel()
		cache := &hostCapacityCache{}
		h := BaseHandlers{Settings: cache}
		ws := &workspace.ResolvedWorkspace{
			ID: "ws",
			Agents: []config.AgentDef{
				{Name: "review", MCPServers: []config.MCPServer{{Name: "linear", Disabled: new(true)}}},
			},
		}
		req := contract.HostCapacityRequest{AgentName: "review", MCPServers: []string{"linear"}}
		result := contract.HostCapacityResponse{WorkspaceID: "ws"}
		h.hostRuntime(t.Context(), &req, resolvedProfileReadScope{ProfileName: "work"}, ws, &result)
		if !cache.request.CachedRuntimeStatus || cache.request.RefreshRuntimeStatus ||
			cache.request.ProfileName != "work" ||
			cache.request.WorkspaceID != "ws" ||
			!slices.Contains(result.Missing, contract.HostMissingItem{State: hostMCPMissing, Name: "linear"}) {
			t.Fatal(cache.request, result)
		}
	})
	t.Run("Should distinguish unknown and pressured resources [UT-007]", func(t *testing.T) {
		t.Parallel()
		r := contract.HostResourcesResponse{Agents: contract.HostAgentSlots{Limit: 1}}
		if hostResourceState(&r) != hostAvailable {
			t.Fatal(r)
		}
		r.OnBattery = new(true)
		if hostResourceState(&r) != "on_battery" {
			t.Fatal(r)
		}
		r.OnBattery = nil
		r.DiskAvailable = new(uint64(9_999_999_999))
		if hostResourceState(&r) != "low_disk" {
			t.Fatal(r)
		}
		r.DiskAvailable = new(uint64(10_000_000_000))
		r.CPUUtil = new(0.95)
		if hostResourceState(&r) != "cpu_busy" {
			t.Fatal(r)
		}
		r.CPUUtil = nil
		r.MemAvailable, r.MemTotal = new(uint64(5)), new(uint64(100))
		if hostResourceState(&r) != "memory_busy" {
			t.Fatal(r)
		}
	})
}

type hostCapacityCache struct {
	SettingsService
	request settings.CollectionRequest
}

func (s *hostCapacityCache) ListCollection(
	_ context.Context,
	req settings.CollectionRequest,
) (settings.CollectionEnvelope, error) {
	s.request = req
	return settings.CollectionEnvelope{
		MCPServers: []settings.MCPServerItem{
			{
				Name:               "linear",
				CallableInSessions: true,
				RuntimeStatus:      &settings.MCPServerRuntimeStatus{State: settings.MCPServerRuntimeStateReady},
			},
		},
	}, nil
}

func checkDelayedPlacementRetry(t *testing.T, grant string, wait time.Duration) {
	t.Helper()
	sent := time.Unix(8000, 0)
	controllerNow := sent
	targetNow := time.Unix(1000, 0)
	h := BaseHandlers{SessionCreateRegistry: &SessionCreateRegistry{}, Now: func() time.Time { return controllerNow }}
	key := sessionCreateKey{id: "delayed"}
	input := autoSessionRequest{request: contract.CreateSessionRequest{IdempotencyKey: key.id}}
	if wait == worktree.MoveProjectTimeout {
		input.request.NewWorktree = &contract.NewSessionWorktreeRequest{}
	}
	entry, finish, err := h.claimPlacement(t.Context(), key, input.request, h.nowUTC)
	if err != nil {
		t.Fatal(err)
	}
	entry.decision.Chosen = computers.PlacementCandidate{ComputerID: "peer", WorkspaceID: "target"}
	entry.reservationID = grant
	var target sessionCreateReplays
	const firstID = "first-session"
	sends := 0
	send := func(ctx context.Context, _ computers.PlacementDecision, placed *contract.CreateSessionRequest, replay bool) placementAttempt {
		sends++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) != wait || placed.ReservationID != grant {
			t.Fatalf(
				"send %d: want timeout %v and grant %q, got %v, %q",
				sends,
				wait,
				grant,
				deadline,
				placed.ReservationID,
			)
		}
		if !replay {
			if _, owner, err := target.claim(ctx, key, *placed, targetNow); err != nil || !owner {
				t.Fatalf("initial claim: owner %v, error %v", owner, err)
			}
			target.settle(key, &session.Info{ID: firstID}, "", targetNow, sessionCreateTTL(true))
			controllerNow = controllerNow.Add(wait) // The first reply times out.
			return placementAttempt{outcome: placementUnconfirmed}
		}
		// Delay the repeat through nearly the full send timeout, independently of the controller clock.
		arrival := targetNow.Add(controllerNow.Sub(sent) + wait - time.Millisecond)
		record, owner, err := target.claim(ctx, key, *placed, arrival)
		if err != nil {
			t.Fatal(err)
		}
		if owner || record.sessionID != firstID {
			t.Fatalf("duplicate at %v with grant %q and timeout %v", arrival, grant, wait)
		}
		return placementAttempt{outcome: placementUnconfirmed}
	}
	if _, err := h.sendPlacedSession(
		t.Context(),
		send,
		entry,
		input.request,
		computers.Reservation{ID: grant},
		false,
	); err != nil {
		t.Fatal(err)
	}
	finish()
	// Stay in the caller window through consecutive lost answers, including a full first timeout.
	last := sent.Add(sessionCreateTTL(true) - wait)
	for controllerNow.Before(last) {
		controllerNow = controllerNow.Add(sessionCreateReplayTTL - time.Second)
		if controllerNow.After(last) {
			controllerNow = last
		}
		if err := h.placeAutoSession(t.Context(), key, input, "default", send); err != nil {
			t.Fatalf("safe replay at %v: %v", controllerNow.Sub(sent), err)
		}
	}
	before := sends
	controllerNow = last.Add(time.Second)
	err = h.placeAutoSession(t.Context(), key, input, "default", send)
	_, expired := errors.AsType[*placementReplayExpired](err)
	if !expired || sends != before || entry.decision.Chosen.ComputerID != "peer" {
		t.Fatalf("late replay: %v, sends %d, choice %+v", err, sends, entry.decision.Chosen)
	}
}

func newPlacementManager(t *testing.T, limit int) *session.Manager {
	t.Helper()
	home, err := config.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := session.NewManager(session.WithHomePaths(home), session.WithAgentLimit(limit))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := m.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return m
}

type placementWorktrees struct{ worktreeServiceStub }

func (placementWorktrees) PlacementBase(context.Context, string, string) (string, bool, error) {
	return "base", false, nil
}

// CheckReceivedWorktreeRetry uses the authenticated desktop fixture from the external API test package.
func CheckReceivedWorktreeRetry(desktop context.Context, t *testing.T) {
	t.Helper()
	now := time.Unix(1000, 0)
	first, disconnect := context.WithCancel(desktop)
	defer disconnect()
	var worktrees, sessions int
	var created *session.Info
	manager := struct {
		sessionManagerStub
		hostSlotLedger
	}{
		sessionManagerStub: sessionManagerStub{
			status: func(context.Context, string) (*session.Info, error) { return created, nil },
		},
		hostSlotLedger: newPlacementManager(t, 2),
	}
	h := BaseHandlers{
		SessionCreateRegistry: &SessionCreateRegistry{},
		Now:                   func() time.Time { return now },
		Sessions:              manager,
		Workspaces: workspaceServiceStub{get: func(_ context.Context, id string) (workspace.Workspace, error) {
			return workspace.Workspace{ID: id}, nil
		}},
		Worktrees: placementWorktrees{
			worktreeServiceStub{
				create: func(ctx context.Context, _ string, _ worktree.CreateOptions) (*worktree.Worktree, error) {
					worktrees++
					disconnect() // The caller loses the answer after the target owns the key.
					if err := ctx.Err(); err != nil {
						t.Fatalf("worktree canceled after claim: %v", err)
					}
					return &worktree.Worktree{ID: "wt"}, nil
				},
			},
		},
		SessionAcceptance: worktreeSessionAcceptanceFunc(
			func(ctx context.Context, opts *session.CreateAcceptedOpts) (*session.Info, error) {
				sessions++
				if ctx.Err() != nil || opts.Session.Worktree != "wt" {
					t.Fatalf("accept worktree %q: %v", opts.Session.Worktree, ctx.Err())
				}
				created = &session.Info{
					ID:          "created",
					WorkspaceID: opts.Session.Workspace,
					ProfileID:   opts.Session.ProfileID,
				}
				return created, nil
			},
		),
	}
	receive := func(ctx context.Context, want int) {
		t.Helper()
		const body = `{"workspace":"ws","new_worktree":{},"placed":{"reason":"all_full"},"idempotency_key":"retry"}`
		response := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(response)
		c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/sessions", strings.NewReader(body))
		h.CreateSession(c)
		if response.Code != want {
			t.Fatalf("create status %d, want %d: %s", response.Code, want, response.Body)
		}
	}
	receive(first, http.StatusCreated)
	expires := now.Add(sessionCreateTTL(true))
	retry, cancel := context.WithCancel(desktop)
	defer cancel()
	h.Now = func() time.Time {
		// The clock read pauses the handler just before claim. The send expires first.
		cancel()
		now = expires.Add(time.Minute)
		return now
	}
	receive(retry, statusClientClosedRequest)
	if worktrees != 1 || sessions != 1 || len(h.sessionCreates.entries) != 1 {
		t.Fatalf(
			"after retry: %d worktrees, %d sessions, %d keys, want one of each",
			worktrees,
			sessions,
			len(h.sessionCreates.entries),
		)
	}
}

func TestPlacementProtocol(t *testing.T) {
	t.Parallel()
	t.Run("Should report a definite HTTP and native refusal after a competing start (UT-051)", func(t *testing.T) {
		t.Parallel()
		m := newPlacementManager(t, 1)
		h := BaseHandlers{Sessions: m, SessionCreateRegistry: &SessionCreateRegistry{}}
		grant, err := m.ReserveSlot(session.SlotRequest{Owner: "local", RequestID: "auto"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		_, release, err := m.BeginSlot(t.Context(), "local", "", 1)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/sessions", nil)
		req := contract.CreateSessionRequest{
			Computer:       computers.AutoPlacement,
			ReservationID:  grant.ID,
			IdempotencyKey: "auto",
		}
		if _, ok, refusal := h.beginHostSession(c, &req); ok || refusal != computers.AutomaticLimitReached {
			t.Fatalf("HTTP admission = %v, refusal = %s", ok, refusal)
		}
		placement := NativeSessionPlacement{Owner: grant.Owner, ReservationID: grant.ID}
		_, err = h.AcceptNativeSession(t.Context(), toolspkg.Scope{}, req, placement, nil, nil)
		if failure, ok := errors.AsType[*toolspkg.ToolError](err); !ok || failure.Code != nativeAutomaticLimit ||
			failure.HTTPStatus != http.StatusConflict {
			t.Fatalf("native admission = %v", err)
		}
		if err := m.ReleaseSlot(grant.Owner, grant.ID); err != nil || m.OccupiedSlots() != 1 {
			t.Fatalf("grant release = %v, occupied = %d", err, m.OccupiedSlots())
		}
	})
	t.Run("Should skip an old identity before it discloses the project [IT-012]", func(t *testing.T) {
		t.Parallel()
		h := BaseHandlers{Computers: remoteComputerStub{roundTrip: func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/status/identity" || r.Body != http.NoBody {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"capabilities":["session_move/1"]}`)),
			}, nil
		}}}
		candidate := computers.PlacementCandidate{ComputerID: "old", Preference: 50}
		h.placementCapacity(t.Context(), computers.PlacementRequest{RepositoryKey: "private"}, &candidate)
		if candidate.State != computers.UpdateRequired {
			t.Fatalf("old computer = %+v", candidate)
		}
	})
	t.Run("Should limit a silent linked computer to one preview deadline [IT-012]", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			h := BaseHandlers{Computers: remoteComputerStub{roundTrip: func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}}}
			service := h.PlacementService()
			service.Candidates = func(context.Context, computers.PlacementRequest) ([]computers.PlacementCandidate, error) {
				return []computers.PlacementCandidate{
					{ComputerID: "offline", Preference: 50},
					{ComputerID: "silent", Preference: 50},
				}, nil
			}
			d, err := service.Preview(t.Context(), computers.PlacementRequest{})
			if err == nil || time.Since(start) != 2*time.Second || d.Candidates[0].State != computers.NoAnswer ||
				d.Candidates[1].State != computers.NoAnswer {
				t.Fatalf("preview after %v: %+v, %v", time.Since(start), d, err)
			}
		})
	})
	t.Run("Should respect reach and retry through the same sender on replay [IT-002]", func(t *testing.T) {
		t.Parallel()
		h := BaseHandlers{SessionCreateRegistry: &SessionCreateRegistry{}}
		key := sessionCreateKey{profileID: "profile", id: "replay"}
		in := autoSessionRequest{request: contract.CreateSessionRequest{
			Computer: computers.AutoPlacement, Workspace: "source", IdempotencyKey: key.id,
			PlacementRuntime: &contract.PlacementRuntime{Provider: "private"},
		}}
		entry, finish, err := h.claimPlacement(t.Context(), key, in.request, h.nowUTC)
		if err != nil {
			t.Fatal(err)
		}
		target := computers.PlacementCandidate{
			ComputerID: "target", WorkspaceID: "destination", State: computers.Available, Preference: 50, Limit: 1,
		}
		entry.decision, err = computers.SelectPlacement([]computers.PlacementCandidate{target})
		if err != nil {
			t.Fatal(err)
		}
		entry.targetUntil = h.nowUTC().Add(sessionCreateTTL(true))
		entry.reservationID = "ended"
		finish()
		var sends int
		send := func(_ context.Context, d computers.PlacementDecision, req *contract.CreateSessionRequest, replay bool) placementAttempt {
			sends++
			if req.PlacementRuntime != nil || req.Workspace != "destination" || req.Computer != "" ||
				req.IdempotencyKey != key.id || req.Placed == nil {
				t.Fatalf("misdirected request: %+v", req)
			}
			if sends == 1 {
				if !replay || req.ReservationID != "ended" {
					t.Fatalf("expected original replay, got %+v", req)
				}
				return placementAttempt{refusal: computers.AutomaticLimitReached}
			}
			if sends != 2 || replay || req.ReservationID != "" || d.Reason != computers.AllFull {
				t.Fatalf("expected one normal admission, got %+v", req)
			}
			return placementAttempt{outcome: placementAccepted}
		}
		in.reach = func(remoteproto.ComputerID) bool { return false }
		if err := h.placeAutoSession(t.Context(), key, in, "default", send); err == nil || sends != 0 {
			t.Fatalf("unreachable replay: %v, sends %d", err, sends)
		}
		in.reach = func(id remoteproto.ComputerID) bool { return id == target.ComputerID }
		if err := h.placeAutoSession(t.Context(), key, in, "default", send); err != nil || sends != 2 {
			t.Fatalf("retry: %v, sends %d", err, sends)
		}
	})
	t.Run("Should keep ten minutes from local acceptance and hold the key during replay [IT-002]", func(t *testing.T) {
		t.Parallel()
		now := time.Unix(1000, 0)
		h := BaseHandlers{
			SessionCreateRegistry: &SessionCreateRegistry{}, Now: func() time.Time { return now },
			Sessions: sessionManagerStub{status: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id}, nil
			}},
		}
		key := sessionCreateKey{id: "slow-local"}
		input := autoSessionRequest{request: contract.CreateSessionRequest{
			IdempotencyKey: key.id, Computer: computers.AutoPlacement, Workspace: "ws",
			NewWorktree: &contract.NewSessionWorktreeRequest{},
		}}
		entry, finish, err := h.claimPlacement(t.Context(), key, input.request, h.nowUTC)
		if err != nil {
			t.Fatal(err)
		}
		entry.decision.Chosen = computers.PlacementCandidate{
			ComputerID:  computers.LocalID,
			WorkspaceID: input.request.Workspace,
		}
		_, _, settle, err := h.claimCreateResult(t.Context(), key, input.request, sessionCreateReplayTTL, true)
		if err != nil || settle == nil {
			t.Fatalf("local claim: %v", err)
		}
		now = now.Add(15 * time.Second)
		settle(&session.Info{ID: "accepted"}, "")
		expires := now.Add(sessionCreateReplayTTL)
		now = now.Add(time.Second)
		finish()
		if !entry.expires.Equal(expires) || !entry.targetUntil.Equal(expires) {
			t.Fatalf("binding expires %v, target %v, want %v", entry.expires, entry.targetUntil, expires)
		}
		now = expires.Add(-10 * time.Second)
		send := func(_ context.Context, d computers.PlacementDecision, placed *contract.CreateSessionRequest, replay bool) placementAttempt {
			if !replay || d.Chosen.ComputerID != computers.LocalID {
				t.Fatal("expected a local replay")
			}
			// Cross the old deadline during caller resolution. A different key triggers pruning.
			now = expires.Add(time.Second)
			other := sessionCreateKey{id: "other"}
			_, owner, err := h.sessionCreates.claim(t.Context(), other, contract.CreateSessionRequest{}, now)
			if err != nil || !owner {
				t.Fatalf("other claim: owner %v, error %v", owner, err)
			}
			h.sessionCreates.settle(other, nil, "", now, sessionCreateReplayTTL)
			placed.Placed = nil
			info, _, create, err := h.claimCreateResult(t.Context(), key, *placed, sessionCreateReplayTTL, true)
			if err != nil || create != nil || info == nil || info.ID != "accepted" {
				t.Fatalf("local replay: %+v, %v", info, err)
			}
			return placementAttempt{outcome: placementAccepted}
		}
		if err := h.placeAutoSession(t.Context(), key, input, "default", send); err != nil {
			t.Fatal(err)
		}
		if !entry.expires.Equal(now.Add(sessionCreateReplayTTL)) || h.sessionCreates.entries[key].heldByPlacement {
			t.Fatalf("local replay did not refresh and release its record: %+v", entry)
		}
	})
	t.Run("Should consume a native worktree grant only on a live claim [IT-002]", func(t *testing.T) {
		t.Parallel()
		m := newPlacementManager(t, 2)
		h := BaseHandlers{Sessions: m, SessionCreateRegistry: &SessionCreateRegistry{}}
		grant, err := m.ReserveSlot(session.SlotRequest{Owner: "device:peer", RequestID: "native"}, 2)
		if err != nil {
			t.Fatal(err)
		}
		p := NativeSessionPlacement{
			Owner: grant.Owner, ReservationID: grant.ID,
			Placed: &contract.SessionPlacementInput{Reason: "local_full"},
		}
		req := contract.CreateSessionRequest{
			IdempotencyKey: "native",
			NewWorktree:    &contract.NewSessionWorktreeRequest{},
		}
		expired, cancel := context.WithCancel(t.Context())
		cancel()
		_, err = h.AcceptNativeSession(expired, toolspkg.Scope{}, req, p, nil, nil)
		if !errors.Is(err, context.Canceled) || len(h.sessionCreates.entries) != 0 {
			t.Fatalf("canceled native claim: %v, keys %d", err, len(h.sessionCreates.entries))
		}

		retry, disconnect := context.WithCancel(t.Context())
		defer disconnect()
		created := false
		create := func(ctx context.Context, _ store.ComputerPlacement, accept func(*session.Info)) (toolspkg.ToolResult, error) {
			disconnect()
			if err := ctx.Err(); err != nil {
				return toolspkg.ToolResult{}, err
			}
			accept(&session.Info{ID: "native-session"})
			created = true
			return toolspkg.ToolResult{}, nil
		}
		_, err = h.AcceptNativeSession(retry, toolspkg.Scope{}, req, p, create, nil)
		if err != nil || !created || m.OccupiedSlots() != 0 {
			t.Fatalf("native retry: created %v, occupied %d, error %v", created, m.OccupiedSlots(), err)
		}
	})
	t.Run("Should fit the whole retry before the target forgets either grant mode [IT-002]", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			for _, grant := range []string{"", "consumed"} {
				for _, wait := range []time.Duration{30 * time.Second, worktree.MoveProjectTimeout} {
					checkDelayedPlacementRetry(t, grant, wait)
				}
			}
		})
	})
	t.Run("Should extend the target window only after confirmed delivery [IT-002]", func(t *testing.T) {
		t.Parallel()
		controllerNow := time.Unix(8000, 0)
		targetNow := time.Unix(1000, 0)
		h := BaseHandlers{
			SessionCreateRegistry: &SessionCreateRegistry{},
			Now:                   func() time.Time { return controllerNow },
		}
		key := sessionCreateKey{id: "lost"}
		input := autoSessionRequest{request: contract.CreateSessionRequest{IdempotencyKey: key.id}}
		entry, finish, err := h.claimPlacement(t.Context(), key, input.request, h.nowUTC)
		if err != nil {
			t.Fatal(err)
		}
		entry.decision.Chosen = computers.PlacementCandidate{ComputerID: "peer", Name: "peer"}
		entry.targetUntil = controllerNow.Add(sessionCreateTTL(true))
		finish()
		target := BaseHandlers{
			SessionCreateRegistry: &SessionCreateRegistry{}, Now: func() time.Time { return targetNow },
			Sessions: sessionManagerStub{status: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id}, nil
			}},
		}
		_, _, settle, err := target.claimCreateResult(t.Context(), key, input.request, sessionCreateTTL(true), true)
		if err != nil || settle == nil {
			t.Fatalf("first target claim: %v", err)
		}
		settle(&session.Info{ID: "first"}, "")
		sends := 0
		send := func(context.Context, computers.PlacementDecision, *contract.CreateSessionRequest, bool) placementAttempt {
			sends++
			if sends == 1 {
				info, _, create, err := target.claimCreateResult(
					t.Context(),
					key,
					input.request,
					sessionCreateTTL(true),
					true,
				)
				if err != nil || create != nil || info == nil || info.ID != "first" {
					t.Fatalf("target replay: session %+v, error %v", info, err)
				}
				return placementAttempt{outcome: placementAccepted}
			}
			return placementAttempt{outcome: placementUnconfirmed}
		}
		for i := range 5 {
			delta := 8 * time.Minute
			controllerNow = controllerNow.Add(delta)
			targetNow = targetNow.Add(delta)
			err := h.placeAutoSession(t.Context(), key, input, "default", send)
			if i < 4 && err != nil {
				t.Fatal(err)
			}
			if i == 4 {
				if _, ok := errors.AsType[*placementReplayExpired](err); !ok || sends != 4 {
					t.Fatalf("expired replay: sends %d, error %v", sends, err)
				}
			}
		}
	})
	t.Run("Should preserve a confirmed session through a lost worktree response [IT-002]", func(t *testing.T) {
		t.Parallel()
		var replays sessionCreateReplays
		now := time.Unix(1000, 0)
		key := sessionCreateKey{deviceID: "controller", id: "key"}
		request := contract.CreateSessionRequest{
			Workspace:   "ws",
			NewWorktree: &contract.NewSessionWorktreeRequest{Name: "topic"},
		}
		_, owner, err := replays.claim(t.Context(), key, request, now)
		if err != nil || !owner {
			t.Fatal(err)
		}
		replays.settle(key, &session.Info{ID: "one"}, "", now, sessionCreateTTL(true))
		retry := now.Add(2*worktree.MoveProjectTimeout + 10*time.Minute - time.Second)
		got, owner, err := replays.claim(t.Context(), key, request, retry)
		if err != nil || owner || got.sessionID != "one" {
			t.Fatalf("late replay = %+v, %v", got, err)
		}
	})
	t.Run("Should distinguish local ineligibility from a queue under pressure [UT-007]", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			reason computers.PlacementReason
			en, pt string
		}{
			{
				computers.LocalUnavailable,
				"This computer cannot run this work.",
				"Este computador não pode executar este trabalho.",
			},
			{
				computers.NoOtherComputer,
				"No other computer can run this now.",
				"Nenhum outro computador pode executar este trabalho agora.",
			},
		} {
			h := BaseHandlers{}
			req := contract.CreateSessionRequest{Placed: &contract.SessionPlacementInput{Reason: string(tc.reason)}}
			stored := h.createdPlacement(&req, materializedSessionWorktree{})
			if placementMessage(uilocale.English, stored) != tc.en ||
				placementMessage(uilocale.Portuguese, stored) != tc.pt {
				t.Errorf("incorrect message for %s", tc.reason)
			}
		}
	})
	t.Run("Should keep only a matching pressure cause on the link [UT-007]", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			reason, cause string
			valid         bool
		}{
			{placementLocalPressure, hostCPUBusy, true}, {placementLocalPressure, hostMemoryBusy, true},
			{placementLocalPressure, "unknown", false}, {"local_full", hostMemoryBusy, false},
			{"local_checkout_state", "no_origin", false},
		} {
			input := &contract.SessionPlacementInput{Reason: tc.reason, Cause: tc.cause}
			if validPlacementCause(input) != tc.valid {
				t.Errorf("cause = %+v", input)
			}
		}
		h := BaseHandlers{}
		req := contract.CreateSessionRequest{
			Placed: &contract.SessionPlacementInput{Reason: placementLocalPressure, Cause: hostMemoryBusy},
		}
		stored := h.createdPlacement(&req, materializedSessionWorktree{})
		english := sessionPlacement(uilocale.English, stored)
		portuguese := sessionPlacement(uilocale.Portuguese, stored)
		if english.Cause != hostMemoryBusy || english.Message != "This computer is low on memory." ||
			portuguese.Message != "Este computador tem pouca memória livre." {
			t.Fatal(english, portuguese)
		}
	})
}

func TestSubagentSetupAccess(t *testing.T) {
	t.Parallel()
	t.Run("Should exclude a remote setup script below Full access [UT-017]", func(t *testing.T) {
		t.Parallel()
		h := BaseHandlers{Computers: remoteComputerStub{roundTrip: func(r *http.Request) (*http.Response, error) {
			body := `{"capabilities":["placement/1"]}`
			if r.URL.Path == contract.HostCapacityPath {
				body = `{"state":"available","has_setup_command":true,"workspace_id":"target"}`
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		}}}
		for _, full := range []bool{false, true} {
			candidate := computers.PlacementCandidate{ComputerID: "peer"}
			h.SubagentPlacementService(full).
				Capacity(t.Context(), computers.PlacementRequest{RepositoryKey: "repo"}, &candidate)
			if full && candidate.State != computers.Available ||
				!full && candidate.State != "setup_requires_full_access" {
				t.Fatalf("full=%t candidate=%+v", full, candidate)
			}
		}
	})
}

func TestProjectCapacity(t *testing.T) {
	t.Parallel()
	t.Run("Should return each missing runtime name and preserve Manual only [UT-038]", func(t *testing.T) {
		t.Parallel()
		handlers := &BaseHandlers{
			Computers: remoteComputerStub{roundTrip: func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != contract.HostCapacityPath || req.Method != http.MethodPost {
					t.Fatalf("unexpected request %v", req)
				}
				return &http.Response{
					StatusCode: 200,
					Body: io.NopCloser(
						strings.NewReader(`{"workspace_id":"remote","state":"agent_unavailable","missing":[
    {"state":"agent_unavailable","name":"reviewer"},{"state":"provider_unavailable","name":"claude"},
    {"state":"model_unavailable","name":"sonnet"},{"state":"low_disk"}]}`),
					),
				}, nil
			}},
		}
		result := contract.AddComputerProjectResponse{ComputerID: "cmp_two", WorkspaceID: "remote"}
		want := []contract.ComputerProjectMissing{
			{State: hostAgentMissing, Name: "reviewer"},
			{State: hostProviderMissing, Name: "claude"},
			{State: hostModelMissing, Name: "sonnet"},
		}
		if !handlers.readProjectCapacity(t.Context(), "example.test/org/repo", &result) || result.Preference != 0 ||
			result.Missing == nil || !slices.Equal(*result.Missing, want) {
			t.Fatalf("capacity result = %+v", result)
		}
	})
}

func TestComputerProjectOperator(t *testing.T) {
	t.Parallel()
	t.Run("Should refuse a shell session before project lookup", func(t *testing.T) {
		t.Parallel()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/computers/cmp_B/projects", nil)
		c.Request.Header.Set(agentidentity.HeaderShellSession, "sess_agent")
		new(BaseHandlers).AddComputerProject(c)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "operator_only") {
			t.Fatalf("session result = %d, %s", w.Code, w.Body)
		}
	})
	t.Run("Should keep the original Git message in both languages", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ locale, prefix string }{
			{"en", "devbox could not clone demo"},
			{"pt-BR", "devbox não conseguiu clonar demo"},
		} {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
			c.Request.Header.Set("Accept-Language", tc.locale)
			failure := &sessionmove.Error{
				Status:  http.StatusBadGateway,
				Code:    "move_clone_failed",
				Message: "Git error",
			}
			respondProjectError(c, failure, "devbox", "demo")
			var result contract.ErrorPayload
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil ||
				w.Code != http.StatusBadGateway || result.Error != tc.prefix+": Git error" {
				t.Fatalf("clone result = %d, %s, %v", w.Code, w.Body, err)
			}
		}
	})
}

func TestSubagentProtocolSelection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		caps []string
		full bool
		want computers.CandidateState
	}{
		{nil, false, computers.UpdateRequired},
		{[]string{computers.PlacementProtocol}, true, computers.UpdateRequired},
		{[]string{remoteproto.DelegationProtocol}, true, computers.UpdateRequired},
		{[]string{computers.PlacementProtocol, remoteproto.DelegationProtocol}, false, "setup_requires_full_access"},
		{[]string{computers.PlacementProtocol, remoteproto.DelegationProtocol}, true, computers.Available},
	} {
		probed := false
		h := BaseHandlers{Computers: remoteComputerStub{roundTrip: func(r *http.Request) (*http.Response, error) {
			var body strings.Builder
			switch r.URL.Path {
			case "/api/status/identity":
				if err := json.MarshalWrite(&body, contract.RuntimeIdentityPayload{Capabilities: tc.caps}); err != nil {
					t.Fatal(err)
				}
			case contract.HostCapacityPath:
				probed = true
				body.WriteString(`{"workspace_id":"project","state":"available","has_setup_command":true}`)
			default:
				t.Fatalf("unexpected route %s", r.URL.Path)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body.String()))}, nil
		}}}
		c := computers.PlacementCandidate{ComputerID: "peer", Name: "peer"}
		h.SubagentPlacementService(tc.full).Capacity(t.Context(), computers.PlacementRequest{Kind: "subagent"}, &c)
		if c.State != tc.want || probed != (len(tc.caps) == 2) ||
			(namedSubagentReady(c) == nil) != (tc.want == computers.Available) {
			t.Fatalf("IT-005, IT-016: caps=%v full=%v probed=%v state=%v", tc.caps, tc.full, probed, c.State)
		}
	}
	for _, state := range []computers.CandidateState{hostProjectMissing, hostMCPMissing, "setup_requires_full_access"} {
		if namedSubagentReady(computers.PlacementCandidate{Name: "peer", State: state}) == nil {
			t.Fatalf("IT-005: accepted %s", state)
		}
	}
}
