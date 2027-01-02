package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/observe/attention"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/windowmanager"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestBaseHandlersSessionAttentionSurfaces(t *testing.T) {
	t.Parallel()

	// Invariant: every mark-seen selector clears the roster alert for a healthy child.
	// Owner: shared HTTP and UDS handlers with the real Manager and global catalog.
	for _, tc := range []struct {
		name, state, path, body string
	}{
		{"Should mark an idle child through the single route", "active", "/workspaces/ws-1/sessions/child/mark-seen", ""},
		{"Should mark a stopped child without a runtime failure", "stopped", "/workspaces/ws-1/sessions/child/mark-seen", ""},
		{"Should mark an idle child through the family route", "active", "/sessions/mark-seen", `{"root_session_id":"parent"}`},
		{"Should mark a stopped child through the batch route", "stopped", "/sessions/mark-seen", `{"session_ids":["child"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture, db := failedDelegationAttentionFixture(t, tc.state)
			rosterPath := "/workspaces/ws-1/sessions/parent/subagents"
			assertRoster := func(wantSeen bool) {
				t.Helper()
				response := performRequest(t, fixture.Engine, http.MethodGet, rosterPath, nil)
				var payload contract.SubagentListPayload
				testutil.DecodeJSONResponse(t, response, &payload)
				if response.Code != http.StatusOK || len(payload.Subagents) != 1 {
					t.Fatalf("roster = %d %s", response.Code, response.Body)
				}
				row := payload.Subagents[0]
				if row.Status != store.SubagentStatusFailed || row.FailureSeen != wantSeen ||
					row.AttentionDismissible == wantSeen || row.Error == nil || *row.Error != "provider failed" {
					t.Fatalf("roster with failure_seen=%t: %s", wantSeen, response.Body)
				}
				summaries, err := db.VisibleSubagentSummaries(t.Context(), []string{"parent"})
				summary := summaries["parent"]
				if err != nil || summary.Failed != 1 || summary.Total != 1 ||
					(summary.MostUrgent == "failed") == wantSeen {
					t.Fatalf("parent summary = %+v, %v", summary, err)
				}
			}
			assertRoster(false)
			if tc.body != "" {
				preview := strings.TrimSuffix(tc.body, "}") + `,"dry_run":true}`
				report := performRequest(t, fixture.Engine, http.MethodPost, tc.path, []byte(preview))
				var result contract.SessionMarkSeenBatchResponse
				testutil.DecodeJSONResponse(t, report, &result)
				if report.Code != http.StatusOK || !result.DryRun || result.Marked != 1 || result.Skipped != 0 {
					t.Fatalf("preview = %d %s", report.Code, report.Body)
				}
				assertRoster(false)
			}
			for _, wantMarked := range []int{1, 0} {
				response := performRequest(t, fixture.Engine, http.MethodPost, tc.path, []byte(tc.body))
				if response.Code != http.StatusOK {
					t.Fatalf("mark-seen = %d %s", response.Code, response.Body)
				}
				if tc.body != "" {
					var result contract.SessionMarkSeenBatchResponse
					testutil.DecodeJSONResponse(t, response, &result)
					if result.Marked != wantMarked || result.Skipped != 0 || result.Acknowledged != 0 {
						t.Fatalf("batch mark-seen = %s, want %d marks", response.Body, wantMarked)
					}
				}
				assertRoster(true)
			}
		})
	}

	t.Run("Should accept one exact notice ID only from the operator", func(t *testing.T) {
		t.Parallel()
		manager := attentionRouteSessionManager()
		var seen []string
		manager.Attention.NoticeSeenFn = func(_ context.Context, sid, id string) error {
			seen = append(seen, sid+"/"+id)
			return nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		path := "/workspaces/ws-1/sessions/sess-attention/notices/seen"
		body := []byte(`{"notice_id":"card:report:2"}`)
		denied := testutil.PerformRequestWithHeaders(t, fixture.Engine, http.MethodPost, path, body,
			map[string]string{agentidentity.HeaderSessionID: "sess-agent", agentidentity.HeaderAgent: "coder"})
		if denied.Code != 403 || !strings.Contains(denied.Body.String(), "person_only") {
			t.Fatal(denied.Code, denied.Body)
		}
		invalid := performRequest(t, fixture.Engine, http.MethodPost, path, []byte(`{"notice_id":""}`))
		if invalid.Code != 400 || invalid.Body.Len() == 0 {
			t.Fatal(invalid.Code, invalid.Body)
		}
		receipt := performRequest(t, fixture.Engine, http.MethodPost, path, body)
		if receipt.Code != 204 || receipt.Body.Len() != 0 ||
			!slices.Equal(seen, []string{"sess-attention/card:report:2"}) {
			t.Fatal(receipt.Code, receipt.Body, seen)
		}
	})
	t.Run("Should acquire renew and release the caller presence lease", func(t *testing.T) {
		t.Parallel()

		type presenceCall struct {
			leaseID string
			visible bool
		}
		calls := make([]presenceCall, 0, 3)
		manager := attentionRouteSessionManager()
		manager.Attention.PresenceFn = func(
			_ context.Context,
			sessionID string,
			leaseID string,
			visible bool,
		) (string, error) {
			if sessionID != "sess-attention" {
				t.Fatalf("SessionPresence() sessionID = %q, want sess-attention", sessionID)
			}
			calls = append(calls, presenceCall{leaseID: leaseID, visible: visible})
			if leaseID == "" {
				return "lease-1", nil
			}
			return leaseID, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		path := "/workspaces/ws-1/sessions/sess-attention/presence"

		acquire := performRequest(t, fixture.Engine, http.MethodPost, path, []byte(`{"visible":true}`))
		if acquire.Code != http.StatusOK {
			t.Fatalf("presence acquire status = %d, want 200; body=%s", acquire.Code, acquire.Body.String())
		}
		var lease contract.SessionPresenceResponse
		testutil.DecodeJSONResponse(t, acquire, &lease)
		if lease.LeaseID != "lease-1" {
			t.Fatalf("presence lease = %q, want lease-1", lease.LeaseID)
		}

		renew := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			path,
			[]byte(`{"visible":true,"lease_id":"lease-1"}`),
		)
		if renew.Code != http.StatusNoContent {
			t.Fatalf("presence renew status = %d, want 204; body=%s", renew.Code, renew.Body.String())
		}
		release := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			path,
			[]byte(`{"visible":false,"lease_id":"lease-1"}`),
		)
		if release.Code != http.StatusNoContent {
			t.Fatalf("presence release status = %d, want 204; body=%s", release.Code, release.Body.String())
		}
		if len(calls) != 3 || calls[0].leaseID != "" || !calls[0].visible ||
			calls[1].leaseID != "lease-1" || !calls[1].visible ||
			calls[2].leaseID != "lease-1" || calls[2].visible {
			t.Fatalf("presence calls = %#v, want acquire, renew, release", calls)
		}
	})

	t.Run("Should distinguish canceled presence from a server failure", func(t *testing.T) {
		t.Parallel()
		for _, test := range []struct {
			name   string
			err    error
			status int
		}{
			{name: "Should report client cancellation", err: context.Canceled, status: 499},
			{name: "Should preserve genuine server failures", err: fmt.Errorf("presence store unavailable"), status: http.StatusInternalServerError},
		} {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				manager := attentionRouteSessionManager()
				manager.Attention.PresenceFn = func(context.Context, string, string, bool) (string, error) {
					return "", test.err
				}
				fixture := newHandlerFixture(
					t,
					manager,
					testutil.StubObserver{},
					testutil.StubWorkspaceService{},
				)
				response := performRequest(t, fixture.Engine, http.MethodPost,
					"/workspaces/ws-1/sessions/sess-attention/presence", []byte(`{"visible":true}`))
				assertAPIErrorResponse(t, response, test.status, test.err.Error())
			})
		}
	})

	t.Run("Should list a sanitized canonical interaction projection", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.PendingFn = func(
			_ context.Context,
			sessionID string,
			statuses []string,
		) ([]store.PendingInteraction, error) {
			if sessionID != "sess-attention" || len(statuses) != 1 || statuses[0] != "pending" {
				t.Fatalf("PendingInteractions() session/statuses = %q/%#v", sessionID, statuses)
			}
			return []store.PendingInteraction{{
				InteractionID: "interaction-1", SessionID: sessionID,
				Kind: store.PendingInteractionKindPermission, ProviderRequestID: "request-1",
				Title: "Deploy with compozy_claim_secret123", Payload: store.PendingInteractionPayload{
					Choices: []string{"safe", "compozy_claim_secret123"},
					ToolID:  "compozy__terminal_exec", Resource: "deploy.sh",
					Input: &store.PendingActionInput{
						Fields:   map[string]any{"command": "deploy", "env": map[string]any{"TOKEN": "private-value"}},
						Complete: true,
					},
				},
				Status:    store.PendingInteractionStatusPending,
				CreatedAt: time.Date(2026, 8, 15, 20, 0, 0, 0, time.UTC),
			}}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-1/sessions/sess-attention/interactions?status=pending",
			nil,
		)
		if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "compozy_claim_secret123") {
			t.Fatalf("interactions status/body = %d/%s, want sanitized 200", response.Code, response.Body.String())
		}
		var payload contract.SessionInteractionsResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if len(payload.Interactions) != 1 || payload.Interactions[0].InteractionID != "interaction-1" ||
			payload.Interactions[0].Status != store.PendingInteractionStatusPending ||
			payload.Interactions[0].ToolID != "compozy__terminal_exec" {
			t.Fatalf("interactions payload = %#v, want one canonical pending row", payload)
		}
		if row := payload.Interactions[0]; row.Action["command"] != "deploy" || row.Resource != "deploy.sh" ||
			row.ActionComplete || !slices.Equal(row.ActionHiddenFields, []string{"env"}) {
			t.Fatalf("interaction action = %#v, want an incomplete action that names env", row)
		}
	})

	t.Run("Should name the agent that decided only to a reader of that agent", func(t *testing.T) {
		t.Parallel()

		remote := store.InteractionResolver{
			Kind: "computer", AgentName: "reviewer", ComputerID: "cmp_studio", ComputerName: "Studio",
			SessionID: "sess-remote", SessionTitle: "Remote review",
		}
		local := store.InteractionResolver{
			Kind: "session", AgentName: "coder", SessionID: "sess-agent", SessionTitle: "Local review",
		}
		private := store.InteractionResolver{
			Kind: "session", AgentName: "coder", SessionID: "sess-private", SessionTitle: "Private review",
		}
		hidden := store.InteractionResolver{Hidden: true}
		agent := map[string]string{
			agentidentity.HeaderSessionID: "sess-agent",
			agentidentity.HeaderAgent:     "coder",
		}
		for _, tc := range []struct {
			name     string
			headers  map[string]string
			resolver store.InteractionResolver
			want     store.InteractionResolver
		}{
			{name: "a person and a remote agent", resolver: remote, want: remote},
			{name: "a person and an agent of another project", resolver: private, want: private},
			{name: "an agent and a remote agent", headers: agent, resolver: remote, want: hidden},
			{name: "an agent and an agent it can read", headers: agent, resolver: local, want: local},
			{name: "an agent and an agent of another project", headers: agent, resolver: private, want: hidden},
		} {
			t.Run("Should answer "+tc.name, func(t *testing.T) {
				t.Parallel()

				manager := attentionRouteSessionManager()
				status := manager.StatusFn
				manager.StatusFn = func(ctx context.Context, id string) (*session.Info, error) {
					if id == "sess-private" {
						return &session.Info{ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-private"}, nil
					}
					return status(ctx, id)
				}
				manager.Attention.PendingFn = func(
					_ context.Context, sessionID string, _ []string,
				) ([]store.PendingInteraction, error) {
					return []store.PendingInteraction{{
						InteractionID: "interaction-1", SessionID: sessionID,
						Kind: store.PendingInteractionKindPermission, Status: store.PendingInteractionStatusResolved,
						Payload: store.PendingInteractionPayload{Resolver: &tc.resolver},
					}}, nil
				}
				part, err := json.Marshal(transcript.UIAgentEventPayload{
					Type: "permission", RequestID: "request-1", Resolver: &tc.resolver,
				})
				if err != nil {
					t.Fatalf("Marshal(permission part) error = %v", err)
				}
				manager.TranscriptPageFn = func(
					context.Context, string, transcript.PageQuery,
				) (transcript.Page, error) {
					return transcript.Page{Entries: []transcript.Entry{{
						StartSequence: 1, Sequence: 1,
						Message: transcript.UIMessage{
							ID: "msg-1", Role: transcript.UIRoleAssistant,
							Parts: []transcript.UIMessagePart{{Type: "data-compozy-permission", Data: part}},
						},
					}}}, nil
				}
				fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
				fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
					AuthorizeFn: func(
						_ context.Context, req workspaceaccess.Request,
					) (workspaceaccess.Decision, error) {
						return workspaceaccess.Decision{Allowed: req.Target.WorkspaceID != "ws-private"}, nil
					},
				}
				read := func(path string, payload any) {
					t.Helper()
					response := testutil.PerformRequestWithHeaders(t, fixture.Engine, http.MethodGet,
						"/workspaces/ws-1/sessions/sess-attention/"+path, nil, tc.headers)
					if response.Code != http.StatusOK {
						t.Fatalf("%s status = %d, want 200; body=%s", path, response.Code, response.Body.String())
					}
					testutil.DecodeJSONResponse(t, response, payload)
				}
				var interactions contract.SessionInteractionsResponse
				read("interactions?status=resolved", &interactions)
				if len(interactions.Interactions) != 1 || interactions.Interactions[0].Resolver == nil ||
					*interactions.Interactions[0].Resolver != tc.want {
					t.Fatalf("interactions = %#v, want resolver %#v", interactions.Interactions, tc.want)
				}
				var page contract.SessionTranscriptResponse
				read("transcript", &page)
				if len(page.Entries) != 1 || len(page.Entries[0].Message.Parts) != 1 {
					t.Fatalf("transcript = %#v, want one permission part", page.Entries)
				}
				var receipt transcript.UIAgentEventPayload
				if err := json.Unmarshal(page.Entries[0].Message.Parts[0].Data, &receipt); err != nil {
					t.Fatalf("Unmarshal(permission part) error = %v", err)
				}
				if receipt.Resolver == nil || *receipt.Resolver != tc.want {
					t.Fatalf("receipt resolver = %#v, want %#v", receipt.Resolver, tc.want)
				}
			})
		}
	})

	t.Run("Should send an empty working profile list when the tray is idle", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.SummaryFn = func(context.Context, store.ReadScope) (store.SessionAttentionSummary, error) {
			return store.SessionAttentionSummary{WorkingProfileIDs: []string{}}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/attention-summary", nil)
		var payload contract.SessionAttentionSummaryPayload
		testutil.DecodeJSONResponse(t, response, &payload)
		if response.Code != http.StatusOK || payload.WorkingProfileIDs == nil || len(payload.WorkingProfileIDs) != 0 {
			t.Fatalf("idle summary = %d %s, want an empty working profile list", response.Code, response.Body.String())
		}
	})

	t.Run("Should return exact totals and workspace counts", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.SummaryFn = func(
			_ context.Context,
			readScope store.ReadScope,
		) (store.SessionAttentionSummary, error) {
			if readScope.ProfileID != "" || !readScope.AllProfiles {
				t.Fatalf("AttentionSummary() read scope = %#v, want all profiles", readScope)
			}
			return store.SessionAttentionSummary{
				WorkingProfileIDs: []string{"profile-personal"},
				TerminalApprovals: []store.TerminalApprovalCount{
					{WorkspaceID: "ws-1", ProfileID: "profile-work", Count: 110},
					{WorkspaceID: "ws-1", ProfileID: "profile-personal", Count: 3},
				},
				NeedsYou: 101,
				Finished: 17,
				ByWorkspace: []store.WorkspaceAttentionSummary{
					{WorkspaceID: "ws-1", NeedsYou: 60, Finished: 7},
					{WorkspaceID: "ws-2", NeedsYou: 41, Finished: 10},
				},
			}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/attention-summary", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("attention summary status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SessionAttentionSummaryPayload
		testutil.DecodeJSONResponse(t, response, &payload)
		if payload.NeedsYou != 101 || payload.Finished != 17 || len(payload.ByWorkspace) != 2 {
			t.Fatalf("attention summary payload = %#v, want exact aggregate", payload)
		}
		if !slices.Equal(payload.WorkingProfileIDs, []string{"profile-personal"}) {
			t.Fatalf("working profiles = %v, want only profile-personal", payload.WorkingProfileIDs)
		}
		if len(payload.TerminalApprovals) != 2 ||
			payload.TerminalApprovals[0] != (contract.TerminalApprovalCountPayload{WorkspaceID: "ws-1", ProfileID: "profile-work", Count: 110}) ||
			payload.TerminalApprovals[1].ProfileID != "profile-personal" || payload.TerminalApprovals[1].Count != 3 {
			t.Fatalf(
				"terminal approval scopes = %#v, want exact workspace/profile intersections",
				payload.TerminalApprovals,
			)
		}
	})
}

func failedDelegationAttentionFixture(t *testing.T, childState string) (handlerFixture, *globaldb.GlobalDB) {
	t.Helper()
	ctx := t.Context()
	home := testutil.NewTestHomePaths(t)
	db, err := globaldb.OpenGlobalDB(ctx, home.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	const workspace = "ws-1"
	if err := db.InsertWorkspace(
		ctx,
		workspacepkg.Workspace{ID: workspace, Name: "project", RootDir: t.TempDir()},
	); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	register := func(id, state string, lineage *store.SessionLineage) {
		t.Helper()
		if err := db.RegisterSession(ctx, &store.SessionInfo{
			ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: workspace, AgentName: "coder", Provider: "claude",
			SessionType: "user", State: state, RuntimeStatus: store.SessionRuntimeUnbound, Lineage: lineage,
			CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.WriteSessionMeta(store.SessionMetaFile(filepath.Join(home.SessionsDir, id)), &store.SessionMeta{
			ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: workspace, AgentName: "coder", Provider: "claude",
			SessionType: "user", State: state, RuntimeStatus: store.SessionRuntimeUnbound, Lineage: lineage,
			CreatedAt: at, UpdatedAt: at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	register("parent", "stopped", nil)
	register("child", childState, &store.SessionLineage{
		Kind: store.LineageKindSpawn, ParentSessionID: "parent", RootSessionID: "parent", SpawnDepth: 1,
		SpawnRole: store.SubagentSpawnRole,
	})
	if _, _, err := db.ReserveSubagent(ctx, &store.SessionSubagent{
		ID: "delegation", WorkspaceID: workspace, ParentSessionID: "parent", ParentTurnID: "turn",
		Origin: store.SubagentOriginDelegated, IdempotencyKey: "key", RequestFingerprint: "fingerprint",
		Title: "delegate", Depth: 1, WakePolicy: store.SubagentWakePolicySettledOnly, CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.LinkChild(ctx, "delegation", "child", at); err != nil {
		t.Fatal(err)
	}
	activity := store.SubagentChildActivityIdle
	if childState == "stopped" {
		activity = store.SubagentChildActivityStopped
	}
	if _, changed, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
		ID:            "delegation",
		Status:        store.SubagentStatusFailed,
		ChildActivity: activity,
		Error:         new("provider failed"),
		SettledAt:     at,
	}); err != nil || !changed {
		t.Fatalf("finalize delegation = %t, %v", changed, err)
	}
	manager, err := session.NewManager(session.WithHomePaths(home), session.WithSessionCatalog(db))
	if err != nil {
		t.Fatal(err)
	}
	manager.SetMCPAuthorityResolver(emptyAttentionMCPAuthority{})
	t.Cleanup(func() {
		if err := manager.Shutdown(context.WithoutCancel(ctx)); err != nil {
			t.Error(err)
		}
	})
	service, err := session.NewSubagentService(db, manager)
	if err != nil {
		t.Fatal(err)
	}
	manager.SetSubagentService(service)
	fixture := newHandlerFixture(
		t,
		attentionRouteSessionManager(),
		testutil.StubObserver{},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.Sessions = manager
	fixture.Handlers.Subagents = service
	fixture.Engine.GET(
		"/workspaces/:workspace_id/sessions/:session_id/subagents",
		fixture.Handlers.ListSessionSubagents,
	)
	return fixture, db
}

type emptyAttentionMCPAuthority struct{}

func (emptyAttentionMCPAuthority) EffectiveMCPAuthority(
	context.Context, string,
) (store.SessionPermissionPolicy, error) {
	return store.SessionPermissionPolicy{}, nil
}

func TestBaseHandlersSessionWait(t *testing.T) {
	t.Parallel()

	t.Run("Should return the normalized state outcome and revision fence", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.WaitFn = func(
			_ context.Context,
			request session.WaitRequest,
		) (session.WaitOutcome, error) {
			if request.SessionID != "sess-attention" || request.Timeout != 2*time.Minute ||
				request.Epoch != 7 || request.ResumeID != "resume-1" ||
				len(request.Until) != 2 || request.Until[0] != session.BadgeWaitingForInput ||
				request.Until[1] != session.BadgeIdle {
				t.Fatalf("WaitForBadge() request = %#v, want normalized route request", request)
			}
			return session.WaitOutcome{
				Outcome:  session.WaitResultStateReached,
				State:    session.BadgeWaitingForInput,
				Waited:   38 * time.Second,
				Revision: 19,
			}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-1/sessions/sess-attention/wait",
			[]byte(
				`{"until":["waiting-for-input","idle","idle"],"timeout_ms":120000,"epoch":7,"resume_id":"resume-1"}`,
			),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("session wait status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SessionWaitResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if payload.SessionID != "sess-attention" || payload.Outcome != "state-reached" ||
			payload.State != "waiting-for-input" || payload.WaitedMS != 38_000 || payload.Revision != 19 ||
			len(payload.Until) != 2 {
			t.Fatalf("session wait payload = %#v, want state outcome with fence", payload)
		}
	})

	t.Run("Should return timeout as a resumable successful outcome", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.WaitFn = func(
			_ context.Context,
			request session.WaitRequest,
		) (session.WaitOutcome, error) {
			if len(request.Until) != 5 || request.Until[0] != session.BadgeWaitingForInput ||
				request.Until[4] != session.BadgeFailed {
				t.Fatalf("WaitForBadge() default until = %#v, want settled set", request.Until)
			}
			return session.WaitOutcome{
				Outcome:  session.WaitResultTimeout,
				Waited:   request.Timeout,
				Revision: 23,
				ResumeID: "wait-23",
			}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-1/sessions/sess-attention/wait",
			[]byte(`{"timeout_ms":5000}`),
		)
		if response.Code != http.StatusOK {
			t.Fatalf("session wait timeout status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SessionWaitResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if payload.Outcome != "timeout" || payload.WaitedMS != 5_000 ||
			payload.ResumeID != "wait-23" || payload.Revision != 23 || len(payload.Until) != 5 {
			t.Fatalf("session wait timeout payload = %#v, want resumable 200", payload)
		}
	})

	t.Run("Should reject invalid state and timeout before registering", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.WaitFn = func(
			context.Context,
			session.WaitRequest,
		) (session.WaitOutcome, error) {
			t.Fatal("WaitForBadge() called for invalid request")
			return session.WaitOutcome{}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		tests := []struct {
			name string
			body string
			code string
		}{
			{
				name: "Should reject an unknown state",
				body: `{"until":["sleeping"],"timeout_ms":1}`,
				code: "invalid_state",
			},
			{name: "Should reject an omitted timeout", body: `{}`, code: "invalid_wait"},
			{name: "Should reject an oversized timeout", body: `{"timeout_ms":1800001}`, code: "invalid_wait"},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				response := performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/workspaces/ws-1/sessions/sess-attention/wait",
					[]byte(test.body),
				)
				if response.Code != http.StatusUnprocessableEntity {
					t.Fatalf("invalid wait status = %d, want 422; body=%s", response.Code, response.Body.String())
				}
				var payload contract.ErrorPayload
				testutil.DecodeJSONResponse(t, response, &payload)
				if payload.Code != test.code {
					t.Fatalf("invalid wait code = %q, want %q", payload.Code, test.code)
				}
			})
		}
	})

	t.Run("Should distinguish a gone session from an expired resume", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			outcome session.WaitOutcome
			err     error
			code    string
		}{
			{
				name:    "Should return session gone for identity loss",
				outcome: session.WaitOutcome{Outcome: session.WaitResultSessionGone},
				code:    "session_gone",
			},
			{
				name: "Should return wait expired for a stale resume id",
				err:  session.ErrWaitExpired,
				code: "wait_expired",
			},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()

				manager := attentionRouteSessionManager()
				manager.Attention.WaitFn = func(
					context.Context,
					session.WaitRequest,
				) (session.WaitOutcome, error) {
					return test.outcome, test.err
				}
				fixture := newHandlerFixture(
					t,
					manager,
					testutil.StubObserver{},
					testutil.StubWorkspaceService{},
				)
				response := performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/workspaces/ws-1/sessions/sess-attention/wait",
					[]byte(`{"timeout_ms":5000}`),
				)
				if response.Code != http.StatusGone {
					t.Fatalf("gone wait status = %d, want 410; body=%s", response.Code, response.Body.String())
				}
				var payload contract.ErrorPayload
				testutil.DecodeJSONResponse(t, response, &payload)
				if payload.Code != test.code {
					t.Fatalf("gone wait code = %q, want %q", payload.Code, test.code)
				}
			})
		}
	})
}

func TestBaseHandlersAttentionOperatorScope(t *testing.T) {
	t.Parallel()

	t.Run("Should deny agent identity on every operator-only catalog surface", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			attentionRouteSessionManager(),
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Engine.GET("/loop-runs", fixture.Handlers.ListLoopRuns)
		fixture.Engine.GET("/loop-requests", fixture.Handlers.ListLoopRequests)
		fixture.Engine.GET("/loop-nodes", fixture.Handlers.ListLoopNodes)
		fixture.Engine.GET("/loops", fixture.Handlers.ListLoops)
		headers := map[string]string{
			agentidentity.HeaderSessionID: "sess-agent",
			agentidentity.HeaderAgent:     "coder",
		}
		requests := []struct {
			method string
			path   string
			body   []byte
		}{
			{method: http.MethodGet, path: "/sessions?all_workspaces=true"},
			{method: http.MethodGet, path: "/loop-runs?all_workspaces=true"},
			{method: http.MethodGet, path: "/loop-requests?all_workspaces=true"},
			{method: http.MethodGet, path: "/loop-nodes?all_workspaces=true&attention=true"},
			{method: http.MethodGet, path: "/loops?all_workspaces=true"},
			{method: http.MethodGet, path: "/observe/overview?all_workspaces=true"},
			{method: http.MethodGet, path: "/sessions/attention-summary"},
			{
				method: http.MethodPost,
				path:   "/workspaces/ws-1/sessions/sess-attention/presence",
				body:   []byte(`{"visible":true}`),
			},
		}
		for _, request := range requests {
			response := testutil.PerformRequestWithHeaders(
				t,
				fixture.Engine,
				request.method,
				request.path,
				request.body,
				headers,
			)
			if response.Code != http.StatusForbidden {
				t.Fatalf(
					"%s %s status = %d, want 403; body=%s",
					request.method,
					request.path,
					response.Code,
					response.Body.String(),
				)
			}
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, response, &payload)
			if payload.Code != "agent_scope_denied" {
				t.Fatalf("%s %s error = %#v, want agent_scope_denied", request.method, request.path, payload)
			}
		}
	})

	t.Run("Should enforce the policy decision for each aggregate read and write", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			attentionRouteSessionManager(),
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Engine.GET("/test-layout", fixture.Handlers.GetWorkspaceLayout)
		fixture.Engine.POST("/test-layout", fixture.Handlers.CreateWorkspaceFolder)
		var targets []workspaceaccess.Request
		fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
			AuthorizeFn: func(_ context.Context, req workspaceaccess.Request) (workspaceaccess.Decision, error) {
				targets = append(targets, req)
				if req.Target.Kind == workspaceaccess.TargetAggregate && !req.ReadOnly {
					return workspaceaccess.Decision{
						Source: workspaceaccess.SourceDenied, Denial: workspaceaccess.DenialModeDenyAll,
					}, nil
				}
				return workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourcePermissionMode}, nil
			},
		}
		headers := map[string]string{
			agentidentity.HeaderSessionID: "sess-agent",
			agentidentity.HeaderAgent:     "coder",
		}
		read := testutil.PerformRequestWithHeaders(
			t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true", nil, headers,
		)
		if read.Code != http.StatusOK {
			t.Fatalf("approve-all aggregate read status = %d, want 200; body=%s", read.Code, read.Body.String())
		}
		write := testutil.PerformRequestWithHeaders(
			t, fixture.Engine, http.MethodPost, "/test-layout", []byte(`{"name":"x"}`), headers,
		)
		if write.Code != http.StatusForbidden {
			t.Fatalf("approve-all aggregate write status = %d, want 403; body=%s", write.Code, write.Body.String())
		}
		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, write, &payload)
		if payload.Code != "agent_scope_denied" || !strings.Contains(payload.Error, "Deny all") {
			t.Fatalf("aggregate write error = %#v, want agent_scope_denied naming the level", payload)
		}
		if len(targets) < 2 || !targets[0].ReadOnly || targets[len(targets)-1].ReadOnly {
			t.Fatalf("policy requests = %#v, want a read then a write aggregate request", targets)
		}
	})

	t.Run("Should answer a denied agent the same for missing and foreign profile names", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			attentionRouteSessionManager(),
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Profiles = profileExistenceStub{}
		fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
			AuthorizeFn: func(_ context.Context, req workspaceaccess.Request) (workspaceaccess.Decision, error) {
				if req.Target.Kind == workspaceaccess.TargetAggregate {
					return workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourcePermissionMode}, nil
				}
				return workspaceaccess.Decision{
					Source: workspaceaccess.SourceDenied, Denial: workspaceaccess.DenialModeDenyAll,
				}, nil
			},
		}
		fixture.Engine.GET("/test-layout", fixture.Handlers.GetWorkspaceLayout)
		headers := map[string]string{
			agentidentity.HeaderSessionID: "sess-agent",
			agentidentity.HeaderAgent:     "coder",
		}
		foreign := testutil.PerformRequestWithHeaders(
			t, fixture.Engine, http.MethodGet, "/test-layout?profile=marketing", nil, headers,
		)
		if foreign.Code != http.StatusConflict {
			t.Fatalf("denied foreign profile status = %d, want 409; body=%s", foreign.Code, foreign.Body.String())
		}
		for _, name := range []string{"ghost", "archived", "busy"} {
			probe := testutil.PerformRequestWithHeaders(
				t, fixture.Engine, http.MethodGet, "/test-layout?profile="+name, nil, headers,
			)
			if probe.Code != foreign.Code || probe.Body.String() != foreign.Body.String() {
				t.Fatalf("denied profile answers differ:\nforeign: %d %s\n%s: %d %s",
					foreign.Code, foreign.Body.String(), name, probe.Code, probe.Body.String())
			}
		}
		broken := testutil.PerformRequestWithHeaders(
			t, fixture.Engine, http.MethodGet, "/test-layout?profile=broken", nil, headers,
		)
		if broken.Code == http.StatusConflict || broken.Code < http.StatusInternalServerError {
			t.Fatalf("store failure status = %d, want a server error, not the masked conflict; body=%s",
				broken.Code, broken.Body.String())
		}
	})

	t.Run("Should scope agent interaction discovery to the caller workspace", func(t *testing.T) {
		t.Parallel()

		manager := attentionRouteSessionManager()
		manager.Attention.PendingFn = func(
			_ context.Context,
			sessionID string,
			_ []string,
		) ([]store.PendingInteraction, error) {
			return []store.PendingInteraction{{
				InteractionID: "interaction-1",
				SessionID:     sessionID,
				Kind:          store.PendingInteractionKindPermission,
				Status:        store.PendingInteractionStatusPending,
			}}, nil
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		headers := map[string]string{
			agentidentity.HeaderSessionID: "sess-agent",
			agentidentity.HeaderAgent:     "coder",
		}
		sameWorkspace := testutil.PerformRequestWithHeaders(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-1/sessions/sess-attention/interactions",
			nil,
			headers,
		)
		if sameWorkspace.Code != http.StatusOK {
			t.Fatalf(
				"same-workspace interactions status = %d, want 200; body=%s",
				sameWorkspace.Code,
				sameWorkspace.Body.String(),
			)
		}

		foreignWorkspace := testutil.PerformRequestWithHeaders(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-foreign/sessions/sess-attention/interactions",
			nil,
			headers,
		)
		if foreignWorkspace.Code != http.StatusForbidden {
			t.Fatalf(
				"foreign-workspace interactions status = %d, want 403; body=%s",
				foreignWorkspace.Code,
				foreignWorkspace.Body.String(),
			)
		}
		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, foreignWorkspace, &payload)
		if payload.Diagnostic == nil || payload.Diagnostic.Code != contract.CodeIdentityUnauthorized {
			t.Fatalf("foreign-workspace error = %#v, want identity_unauthorized", payload)
		}
	})
}

func attentionRouteSessionManager() *testutil.StubSessionManager {
	return &testutil.StubSessionManager{
		StatusFn: func(_ context.Context, id string) (*session.Info, error) {
			switch id {
			case "sess-attention":
				return &session.Info{
					ID: id, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-1", State: session.StateActive,
				}, nil
			case "sess-agent":
				return &session.Info{
					ID: id, ProfileID: store.DefaultProfileID, AgentName: "coder",
					WorkspaceID: "ws-1", State: session.StateActive,
				}, nil
			default:
				return nil, session.ErrSessionNotFound
			}
		},
	}
}

// The existing API suite owns operator authorization, complete source pagination and receipt reconciliation.
// Source I/O is stubbed; acknowledgement uses real SQLite and source attention is never mutated.
type notificationRouteObserver struct {
	testutil.StubObserver
	attention.Store
	attention.AutomationFailureReader
}

type notificationRouteTerminal struct{ terminalpkg.Manager }

func (notificationRouteTerminal) InputRequestsAggregate(
	context.Context,
	store.ReadScope,
) ([]terminalpkg.PendingInputRequest, error) {
	return nil, nil
}

func (notificationRouteTerminal) InputRequests(
	context.Context,
	string,
	store.ReadScope,
	terminalpkg.ID,
) ([]terminalpkg.PendingInputRequest, error) {
	return nil, nil
}

func TestAttentionNotificationReceipts(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should reconcile exact counts and preserve later session revisions after a frozen bulk acknowledgement",
		func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Errorf("close: %v", err)
				}
			})
			revision := int64(1)
			manager := attentionRouteSessionManager()
			manager.ListPageFn = func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if !query.AllWorkspaces || !query.ReadScope.AllProfiles {
					t.Fatalf("notification read lost global scope: %+v", query)
				}
				if len(query.Badges) == 1 && query.Badges[0] == session.BadgeDone && !query.AttentionOnly {
					return session.ListPage{Sessions: []*session.Info{{
						ID: "sess-finished", Name: "issue-triage", AgentName: "issue-triage",
						Type: session.SessionTypeSystem, ProfileID: store.DefaultProfileID,
						WorkspaceID: "ws-2", State: session.StateActive, LastSettledRevision: revision,
						AttentionRevision: revision, UpdatedAt: time.Date(2026, 9, 10, 13, 0, 0, 0, time.UTC),
					}}}, nil
				}
				if !query.AttentionOnly || len(query.Badges) != 0 {
					t.Fatalf("notification read lost its attention population: %+v", query)
				}
				start, end := 0, 100
				if query.Cursor == "page-two" {
					start, end = 100, 151
				}
				items := make([]*session.Info, 0, end-start)
				for i := start; i < end; i++ {
					items = append(
						items,
						&session.Info{
							ID:                  fmt.Sprintf("sess-%03d", i),
							Name:                "Failed work",
							ProfileID:           store.DefaultProfileID,
							WorkspaceID:         "ws-1",
							PendingClarifyCount: 1,
							InstanceID:          "ainst-triage",
							AttentionRevision:   revision,
							UpdatedAt:           time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC),
						},
					)
				}
				page := session.ListPage{Sessions: items, HasMore: end == 100}
				if page.HasMore {
					page.NextCursor = "page-two"
				}
				return page, nil
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			fixture.Handlers.Observer = notificationRouteObserver{Store: db, AutomationFailureReader: db}
			fixture.Handlers.Loops = &stubLoopService{
				listLoopNodesFn: func(context.Context, string, core.LoopNodeListQuery) (contract.LoopNodeInventoryResponse, error) {
					return contract.LoopNodeInventoryResponse{}, nil
				},
				listLoopRequestsFn: func(context.Context, string, core.LoopRequestListQuery) (contract.LoopRequestsResponse, error) {
					return contract.LoopRequestsResponse{}, nil
				},
			}
			fixture.Handlers.Terminal = notificationRouteTerminal{}
			fixture.Engine.GET("/notifications/attention", fixture.Handlers.AttentionNotifications)
			fixture.Engine.POST(
				"/notifications/attention/acknowledge",
				fixture.Handlers.AcknowledgeAttentionNotifications,
			)
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/notifications/attention?profile=default",
				nil,
			)
			if response.Code != http.StatusOK {
				t.Fatalf("list status=%d body=%s", response.Code, response.Body.String())
			}
			var before contract.AttentionNotificationsResponse
			testutil.DecodeJSONResponse(t, response, &before)
			if before.Total != 152 || before.NeedsYou != 151 || before.Finished != 1 || len(before.Items) != 100 {
				t.Fatalf("incomplete notification count: %+v", before)
			}
			if before.Items[0].DetailSource != "badge" || before.Items[0].Detail != before.Items[0].Badge {
				t.Fatalf("missing session badge provenance: %+v", before.Items[0])
			}
			if before.Items[0].SourceID != "sess-finished" || !before.Items[0].Finished {
				t.Fatalf("finished row missing from the notification snapshot: %+v", before.Items[0])
			}
			// A session row carries its origin so the bell can title an automation run by its job.
			if before.Items[0].SessionType != string(session.SessionTypeSystem) ||
				before.Items[1].InstanceID != "ainst-triage" {
				t.Fatalf("session origin missing from notification rows: %+v / %+v", before.Items[0], before.Items[1])
			}
			body, err := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot})
			if err != nil {
				t.Fatal(err)
			}
			revision++ // Every session has a new meaningful occurrence after the captured response.
			for range 2 {
				response = performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/notifications/attention/acknowledge?profile=default",
					body,
				)
				if response.Code != http.StatusNoContent {
					t.Fatalf("ack status=%d body=%s", response.Code, response.Body.String())
				}
			}
			response = performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/notifications/attention?profile=default",
				nil,
			)
			var after contract.AttentionNotificationsResponse
			testutil.DecodeJSONResponse(t, response, &after)
			if response.Code != http.StatusOK || after.Total != 152 || after.NeedsYou != 151 || after.Finished != 1 ||
				after.Snapshot == before.Snapshot {
				t.Fatalf("new occurrences lost: status=%d total=%d", response.Code, after.Total)
			}
			revision-- // Replay the original source revision: its receipts still suppress the rows.
			response = performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				"/notifications/attention?profile=default",
				nil,
			)
			testutil.DecodeJSONResponse(t, response, &after)
			if response.Code != http.StatusOK || after.Total != 0 || len(after.Items) != 0 {
				t.Fatalf("replay resurrected rows: %+v", after)
			}
		},
	)
}

type bellMigrationNoticeStore struct {
	notices   []store.MigrationNotice
	dismissed []string
}

func (s *bellMigrationNoticeStore) ListMigrationNotices(context.Context) ([]store.MigrationNotice, error) {
	out := make([]store.MigrationNotice, 0, len(s.notices))
	for _, n := range s.notices {
		if !slices.Contains(s.dismissed, n.Key) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *bellMigrationNoticeStore) DismissMigrationNotice(_ context.Context, key string, _ time.Time) error {
	s.dismissed = append(s.dismissed, key)
	return nil
}

// Invariant: quarantined Loop nodes appear in the bell without duplication, and retired safety-hook
// migration notices stay in Needs you across Clear all until individually dismissed (IT-057).
func TestAttentionNotificationQuarantinedAndSafetyHook(t *testing.T) {
	t.Parallel()
	t.Run("Should surface quarantined nodes and keep retired pre_claim hook across clear all", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Errorf("close: %v", err)
			}
		})
		manager := attentionRouteSessionManager()
		manager.ListPageFn = func(context.Context, session.ListQuery) (session.ListPage, error) {
			return session.ListPage{}, nil
		}
		workspaces := testutil.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{{ID: "ws-1", Name: "Alpha"}}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, workspaces)
		at := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
		fixture.Handlers.Observer = notificationRouteObserver{
			Store:                   db,
			AutomationFailureReader: db,
		}
		notices := &bellMigrationNoticeStore{
			notices: []store.MigrationNotice{{
				Key:       store.RetiredPreClaimHookNoticeKey,
				CreatedAt: at,
				RetiredPreClaim: &store.RetiredPreClaimHookNotice{
					Event:       "task.run.pre_claim",
					Replacement: "loop.execution.pre_claim",
					Count:       2,
				},
			}},
		}
		fixture.Handlers.MigrationNotices = notices
		fixture.Handlers.Loops = &stubLoopService{
			listLoopNodesFn: func(
				_ context.Context, _ string, query core.LoopNodeListQuery,
			) (contract.LoopNodeInventoryResponse, error) {
				if query.State == "quarantined" || query.State == "attention" {
					return contract.LoopNodeInventoryResponse{
						Items: []contract.LoopNodeInventoryItem{{
							WorkspaceID: "ws-1",
							State:       contract.LoopNodeInventoryQuarantined,
							LoopRunID:   "run-1",
							LoopName:    "deploy",
							Generation:  1,
							NodeID:      "gate",
							ItemIndex:   0,
							StateAt:     at,
						}},
					}, nil
				}
				return contract.LoopNodeInventoryResponse{}, nil
			},
			listLoopRequestsFn: func(
				context.Context, string, core.LoopRequestListQuery,
			) (contract.LoopRequestsResponse, error) {
				return contract.LoopRequestsResponse{}, nil
			},
		}
		fixture.Handlers.Terminal = notificationRouteTerminal{}
		fixture.Engine.GET("/notifications/attention", fixture.Handlers.AttentionNotifications)
		fixture.Engine.POST("/notifications/attention/ack", fixture.Handlers.AcknowledgeAttentionNotifications)

		response := performRequest(t, fixture.Engine, http.MethodGet, "/notifications/attention?profile=default", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
		}
		var payload contract.AttentionNotificationsResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if len(payload.Items) != 2 || payload.NeedsYou != 2 {
			t.Fatalf("items = %+v, want quarantined node + retired safety hook", payload)
		}
		var safetyID string
		for _, item := range payload.Items {
			if item.Kind == "retired-hook" {
				if item.RetiredHookCount != 2 {
					t.Fatalf("retired hook count = %d, want 2", item.RetiredHookCount)
				}
				safetyID = item.ID
			}
		}
		if safetyID == "" {
			t.Fatalf("missing retired-hook notification in %+v", payload.Items)
		}

		// Clear all acknowledges regular items (quarantined node) and skips the safety hook.
		clearBody, _ := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: payload.Snapshot})
		clearResp := performRequest(t, fixture.Engine, http.MethodPost, "/notifications/attention/ack", clearBody)
		if clearResp.Code != http.StatusNoContent {
			t.Fatalf("clear-all status=%d body=%s", clearResp.Code, clearResp.Body.String())
		}

		afterClear := performRequest(t, fixture.Engine, http.MethodGet, "/notifications/attention?profile=default", nil)
		var afterPayload contract.AttentionNotificationsResponse
		testutil.DecodeJSONResponse(t, afterClear, &afterPayload)
		if len(afterPayload.Items) != 1 || afterPayload.Items[0].ID != safetyID {
			t.Fatalf("after clear-all items = %+v, want safety hook preserved", afterPayload.Items)
		}

		// Individual mark-as-read dismisses the safety hook row.
		dismissBody, _ := json.Marshal(contract.AcknowledgeAttentionRequest{
			Snapshot: afterPayload.Snapshot, ID: safetyID,
		})
		dismissResp := performRequest(t, fixture.Engine, http.MethodPost, "/notifications/attention/ack", dismissBody)
		if dismissResp.Code != http.StatusNoContent {
			t.Fatalf("dismiss status=%d body=%s", dismissResp.Code, dismissResp.Body.String())
		}
		if !slices.Contains(notices.dismissed, store.RetiredPreClaimHookNoticeKey) {
			t.Fatalf("dismissed = %v, want %q", notices.dismissed, store.RetiredPreClaimHookNoticeKey)
		}
	})
}

func TestSessionInteractionDescendants(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve the child identity when descendants are requested", func(t *testing.T) {
		t.Parallel()
		manager := attentionRouteSessionManager()
		manager.Attention.DescendantPendingFn = func(_ context.Context, id string, statuses []string) ([]store.PendingInteraction, error) {
			if id != "sess-attention" || len(statuses) != 1 || statuses[0] != "pending" {
				t.Fatalf("query = %q/%v", id, statuses)
			}
			return []store.PendingInteraction{
				{
					InteractionID:     "child-interaction",
					SessionID:         "child-session",
					ProviderRequestID: "original-request",
					Kind:              store.PendingInteractionKindPermission,
					Status:            store.PendingInteractionStatusPending,
				},
			}, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-1/sessions/sess-attention/interactions?descendants=true&status=pending",
			nil,
		)
		if response.Code != http.StatusOK {
			t.Fatalf("status/body = %d/%s", response.Code, response.Body.String())
		}
		var payload contract.SessionInteractionsResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if len(payload.Interactions) != 1 || payload.Interactions[0].SessionID != "child-session" ||
			payload.Interactions[0].ProviderRequestID != "original-request" {
			t.Fatalf("interactions = %#v", payload.Interactions)
		}
	})
	t.Run("Should reject an invalid descendants parameter", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			attentionRouteSessionManager(),
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		response := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/workspaces/ws-1/sessions/sess-attention/interactions?descendants=invalid",
			nil,
		)
		assertAPIErrorResponse(t, response, http.StatusBadRequest, "api: descendants must be a boolean")
	})
}

// profileExistenceStub knows the default and marketing profiles, an archived and a busy one, and
// binds sessions like
// the profile manager: a session-bound resolution rejects any other name without a lookup.
type profileExistenceStub struct{ sessionProfileServiceStub }

func (profileExistenceStub) Resolve(_ context.Context, in profilepkg.ResolveInput) (profilepkg.Resolution, error) {
	if in.SessionProfileID != "" && in.Flag != "" && in.Flag != "default" {
		return profilepkg.Resolution{}, &profilepkg.Error{
			Code: "profile_session_conflict", Message: `session is bound to profile "default"`,
			Cause: profilepkg.ErrSessionConflict,
		}
	}
	switch in.Flag {
	case "marketing":
		return profilepkg.Resolution{Profile: profilepkg.Profile{
			ID: "profile-marketing", Name: "marketing", State: profilepkg.StateActive,
		}}, nil
	case "archived":
		return profilepkg.Resolution{}, &profilepkg.Error{
			Code: "profile_archived", Message: "profile archived is archived", Cause: profilepkg.ErrArchived,
		}
	case "busy":
		return profilepkg.Resolution{}, &profilepkg.Error{
			Code: "profile_unavailable", Message: "profile busy has lifecycle work op-1",
			Cause: profilepkg.ErrUnavailable,
		}
	case "broken":
		return profilepkg.Resolution{}, errors.New("profile store unavailable")
	case "", "default":
		return profilepkg.Resolution{Profile: profilepkg.Profile{
			ID: store.DefaultProfileID, Name: "default", State: profilepkg.StateActive,
		}}, nil
	default:
		return profilepkg.Resolution{}, &profilepkg.Error{
			Code: "profile_not_found", Message: "profile " + in.Flag + " not found", Cause: profilepkg.ErrNotFound,
		}
	}
}

const bellMarketingProfileID = "01K34MARKETINGPROFILE00000"

type bellReceiptProfiles struct{ profileExistenceStub }

func (bellReceiptProfiles) Resolve(ctx context.Context, input profilepkg.ResolveInput) (profilepkg.Resolution, error) {
	resolved, err := (profileExistenceStub{}).Resolve(ctx, input)
	if err == nil && resolved.Profile.Name == "marketing" {
		resolved.Profile.ID = bellMarketingProfileID
	}
	return resolved, err
}

type bellMigrationSource struct {
	core.WindowManagerProvider
	notices    []windowmanager.MigrationNotice
	workspaces []windowmanager.WorkspaceID
	reads      int
	acked      []windowmanager.MigrationNotice
	// fail makes the next acknowledgement of a partition fail once.
	fail map[windowmanager.WorkspaceID]error
}

func (s *bellMigrationSource) MigrationNotifications(
	_ context.Context, workspaces []windowmanager.WorkspaceID,
) ([]windowmanager.MigrationNotice, error) {
	s.workspaces = workspaces
	s.reads++
	return s.notices, nil
}

func (s *bellMigrationSource) AcknowledgeMigrationNotification(
	_ context.Context,
	notice windowmanager.MigrationNotice,
) error {
	if err := s.fail[notice.WorkspaceID]; err != nil {
		delete(s.fail, notice.WorkspaceID)
		return err
	}
	s.acked = append(s.acked, notice)
	for i := range s.notices {
		if s.notices[i].ProfileID == notice.ProfileID && s.notices[i].WorkspaceID == notice.WorkspaceID {
			s.notices[i].Status.Acknowledged = true
		}
	}
	return nil
}

var _ core.WindowManagerMigrationNotifications = (*bellMigrationSource)(nil)

func newBellMigrationFixture(t *testing.T, source *bellMigrationSource) handlerFixture {
	t.Helper()
	f, _ := newBellNotificationFixture(t, source)
	return f
}

func newBellNotificationFixture(t *testing.T, source *bellMigrationSource) (handlerFixture, *globaldb.GlobalDB) {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.DB().ExecContext(
		t.Context(),
		`INSERT INTO profiles (id, name, color, icon, state, created_at)
		 VALUES (?, 'marketing', '#E8572A', 'briefcase', 'active', ?)`,
		bellMarketingProfileID, store.FormatTimestamp(time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)),
	); err != nil {
		t.Fatal(err)
	}
	manager := attentionRouteSessionManager()
	manager.ListPageFn = func(context.Context, session.ListQuery) (session.ListPage, error) {
		return session.ListPage{}, nil
	}
	f := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
		ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
			return []workspacepkg.Workspace{{ID: "ws-1", Name: "Alpha"}}, nil
		},
	})
	f.Handlers.Observer = notificationRouteObserver{Store: db, AutomationFailureReader: db}
	f.Handlers.Profiles = bellReceiptProfiles{}
	f.Handlers.WindowManager = source
	f.Handlers.Loops = &stubLoopService{
		listLoopNodesFn: func(context.Context, string, core.LoopNodeListQuery) (contract.LoopNodeInventoryResponse, error) {
			return contract.LoopNodeInventoryResponse{}, nil
		},
		listLoopRequestsFn: func(context.Context, string, core.LoopRequestListQuery) (contract.LoopRequestsResponse, error) {
			return contract.LoopRequestsResponse{}, nil
		},
	}
	f.Handlers.Terminal = notificationRouteTerminal{}
	f.Engine.GET("/notifications/attention", f.Handlers.AttentionNotifications)
	f.Engine.POST("/notifications/attention/acknowledge", f.Handlers.AcknowledgeAttentionNotifications)
	return f, db
}

func readBellMigrationNotifications(
	t *testing.T,
	f handlerFixture,
	query string,
) contract.AttentionNotificationsResponse {
	t.Helper()
	response := performRequest(t, f.Engine, http.MethodGet, "/notifications/attention?"+query, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("scope %s: read status=%d body=%s", query, response.Code, response.Body.String())
	}
	var payload contract.AttentionNotificationsResponse
	testutil.DecodeJSONResponse(t, response, &payload)
	return payload
}

func TestAttentionNotificationAutomationFailures(t *testing.T) {
	t.Parallel()
	t.Run("Should group failures before paging and acknowledge only frozen members", func(t *testing.T) {
		t.Parallel()
		f, db := newBellNotificationFixture(t, &bellMigrationSource{})
		at := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
		seedBellAutomationFailures(t, db, at)
		f.Handlers.Automation = testutil.StubAutomationManager{
			GetJobFn: func(context.Context, string) (automationpkg.Job, error) {
				return automationpkg.Job{Name: "Morning briefing"}, nil
			},
			GetTriggerFn: func(context.Context, string) (automationpkg.Trigger, error) {
				return automationpkg.Trigger{Name: "Event briefing"}, nil
			},
		}
		if _, err := db.DB().ExecContext(t.Context(), `WITH RECURSIVE seq(n) AS
			(VALUES(0) UNION ALL SELECT n+1 FROM seq WHERE n < 99)
			INSERT INTO automation_runs (id, profile_id, job_id, status, workspace_id, ended_at)
			SELECT printf('older-%03d', n), ?, printf('other-%03d', n), 'failed', 'ws-1', ? FROM seq`,
			store.DefaultProfileID, store.FormatTimestamp(at.Add(-time.Hour))); err != nil {
			t.Fatal(err)
		}
		before := readBellMigrationNotifications(t, f, "profile=default&bell_page=1")
		older := readBellMigrationNotifications(t, f, "profile=default&bell_page=2")
		if before.Total != 103 || before.NeedsYou != before.Total || len(before.Items) != 100 ||
			before.Snapshot != older.Snapshot || len(older.Items) != 3 || older.Items[2].RunID != "older-099" {
			t.Fatalf("first page = %+v, second page = %+v", before, older)
		}
		group := before.Items[2]
		if group.UnreadFailures != 204 || group.RunID != "run-000" || before.Items[1].UnreadFailures != 1 {
			t.Fatalf("failure groups = %+v", before.Items[:3])
		}
		if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO automation_runs
			(id, profile_id, job_id, status, workspace_id, ended_at)
			VALUES ('later', ?, 'briefing', 'failed', 'ws-1', ?)`,
			store.DefaultProfileID, store.FormatTimestamp(at.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot, ID: group.ID})
		if err != nil {
			t.Fatal(err)
		}
		response := performRequest(t, f.Engine, http.MethodPost,
			"/notifications/attention/acknowledge?profile=default&surface=bell", body)
		if response.Code != http.StatusNoContent {
			t.Fatalf("ack status=%d body=%s", response.Code, response.Body.String())
		}
		after := readBellMigrationNotifications(t, f, "profile=default")
		if after.Total != 103 || after.Items[0].RunID != "later" || after.Items[2].RunID != "run-marketing" {
			t.Fatalf("individual occurrences after group receipt = %+v", after)
		}
	})
	t.Run(
		"Should keep failures from all profiles while isolating acknowledgement receipts",
		func(t *testing.T) {
			t.Parallel()
			f, db := newBellNotificationFixture(t, &bellMigrationSource{})
			at := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
			seedBellAutomationFailures(t, db, at)
			f.Handlers.Automation = testutil.StubAutomationManager{
				GetJobFn: func(context.Context, string) (automationpkg.Job, error) {
					return automationpkg.Job{Name: "Morning briefing"}, nil
				},
				GetTriggerFn: func(context.Context, string) (automationpkg.Trigger, error) {
					return automationpkg.Trigger{Name: "Event briefing"}, nil
				},
			}

			before := readBellMigrationNotifications(t, f, "profile=default")
			if before.Total != 206 || before.NeedsYou != before.Total || before.Finished != 0 ||
				len(before.Items) != 100 {
				t.Fatalf("bell population: total=%d needs_you=%d finished=%d rows=%d",
					before.Total, before.NeedsYou, before.Finished, len(before.Items))
			}
			trigger, foreign, job := before.Items[0], before.Items[1], before.Items[2]
			if foreign.RunID != "run-marketing" || foreign.Detail != "Paused after 5 failed runs" ||
				foreign.FailureStreak != 5 || !foreign.PausedJob {
				t.Fatalf("foreign profile failure = %+v", foreign)
			}
			if trigger.Kind != "automation-trigger-failure" || trigger.Title != "Event briefing" ||
				trigger.WorkspaceLabel != "User" || trigger.SourceID != "event-briefing" || trigger.RunID != "run-trigger" {
				t.Fatalf("trigger notice = %+v", trigger)
			}
			if job.Kind != "automation-job-failure" || job.Title != "Morning briefing" ||
				job.WorkspaceLabel != "Alpha" || job.Detail != "Run failed" || job.SourceID != "briefing" ||
				job.RunID != "run-000" || job.ID == before.Items[3].ID || job.FailureStreak != 0 || job.PausedJob {
				t.Fatalf("job notice = %+v", job)
			}

			marketing := readBellMigrationNotifications(t, f, "profile=marketing&receipt_profile=default")
			if marketing.Total != before.Total || marketing.Snapshot != before.Snapshot {
				t.Fatalf("changing the source profile changed the bell population: total=%d snapshot=%q",
					marketing.Total, marketing.Snapshot)
			}

			body, err := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot})
			if err != nil {
				t.Fatal(err)
			}
			response := performRequest(t, f.Engine, http.MethodPost,
				"/notifications/attention/acknowledge?profile=default&surface=bell", body)
			if response.Code != http.StatusNoContent {
				t.Fatalf("ack status=%d body=%s", response.Code, response.Body.String())
			}
			after := readBellMigrationNotifications(t, f, "profile=default")
			if after.Total != 0 || after.NeedsYou != 0 {
				t.Fatalf("after acknowledgements: total=%d needs_you=%d", after.Total, after.NeedsYou)
			}
			otherReceipts := readBellMigrationNotifications(t, f, "all_profiles=true&receipt_profile=marketing")
			if otherReceipts.Total != before.Total {
				t.Fatalf("marketing receipts in aggregate: total=%d, want %d", otherReceipts.Total, before.Total)
			}
		},
	)
}

func seedBellAutomationFailures(t *testing.T, db *globaldb.GlobalDB, at time.Time) {
	t.Helper()
	stamp := store.FormatTimestamp(at)
	if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO automation_triggers
		(id, profile_id, scope, name, agent_name, prompt, event, retry, fire_limit, created_at, updated_at)
		VALUES ('event-briefing', ?, 'global', 'Event briefing', 'briefing', '', 'session.done', '{}', '{}', ?, ?)`,
		store.DefaultProfileID, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(t.Context(), `
		WITH RECURSIVE seq(n) AS (VALUES(0) UNION ALL SELECT n+1 FROM seq WHERE n < 203)
		INSERT INTO automation_runs (id, profile_id, job_id, status, workspace_id, ended_at)
		SELECT printf('run-%03d', n), ?, 'briefing', 'failed', 'ws-1', ? FROM seq`,
		store.DefaultProfileID, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(t.Context(), `INSERT INTO automation_runs
		(id, profile_id, job_id, trigger_id, status, workspace_id, ended_at) VALUES
		('run-trigger', ?, NULL, 'event-briefing', 'failed', NULL, ?),
		('run-marketing', ?, 'briefing', NULL, 'failed', '', ?),
		('run-excluded-project', ?, 'briefing', NULL, 'failed', 'unregistered', ?),
		('run-owner-unknown', ?, 'owner-missing', NULL, 'failed', NULL, ?),
		('run-completed', ?, 'briefing', NULL, 'completed', 'ws-1', ?)`,
		store.DefaultProfileID, store.FormatTimestamp(at.Add(time.Minute)),
		bellMarketingProfileID, store.FormatTimestamp(at.Add(30*time.Second)), store.DefaultProfileID, stamp,
		store.DefaultProfileID, stamp,
		store.DefaultProfileID, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().ExecContext(t.Context(), `UPDATE automation_runs
		SET metadata_json = '{"failure_streak":5,"paused_job":true}' WHERE id = 'run-marketing'`); err != nil {
		t.Fatal(err)
	}
}

// Invariant: all-profile conversion occurrences obey the bell's scope, frozen membership and copy contract.
// Owner: core attention handler; canonical suite: session_attention_test.go.
func TestAttentionNotificationLayoutUpgrades(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	notice := func(profile string) windowmanager.MigrationNotice {
		return windowmanager.MigrationNotice{WorkspaceID: "ws-1", ProfileID: profile,
			Status: windowmanager.MigrationStatus{State: "migrated", At: at}}
	}
	t.Run(
		"Should include all source profiles with stable identities and only pending registered conversions",
		func(t *testing.T) {
			t.Parallel()
			source := &bellMigrationSource{notices: []windowmanager.MigrationNotice{
				notice(
					store.DefaultProfileID,
				),
				notice(bellMarketingProfileID),
				notice("gone"),
				notice("read"),
				notice("failed"),
				notice("none"),
			}}
			source.notices[2].WorkspaceID = "unregistered"
			source.notices[3].Status.Acknowledged = true
			source.notices[4].Status.State = "failed"
			source.notices[5].Status.State = "none"
			f := newBellMigrationFixture(t, source)
			for _, query := range []string{"profile=default", "profile=marketing&receipt_profile=default", "all_profiles=true&receipt_profile=marketing"} {
				payload := readBellMigrationNotifications(t, f, query)
				if payload.Total != 2 || payload.Finished != 2 || payload.NeedsYou != 0 {
					t.Fatalf("scope %s: payload=%+v", query, payload)
				}
				seen := make(map[string]bool)
				for _, item := range payload.Items {
					seen[item.ID] = true
					if item.Kind != "layout-upgrade" || item.Title != "Your windows are now tabs" ||
						item.SourceID != "ws-1" ||
						item.WorkspaceID != "ws-1" ||
						item.WorkspaceLabel != "Alpha" ||
						!item.OccurredAt.Equal(at) {
						t.Fatalf("item=%+v", item)
					}
					wantDefault := attention.Identity(
						"layout-upgrade",
						"ws-1",
						store.DefaultProfileID,
						at.Format(time.RFC3339Nano),
					)
					wantMarketing := attention.Identity(
						"layout-upgrade",
						"ws-1",
						bellMarketingProfileID,
						at.Format(time.RFC3339Nano),
					)
					if item.ID != wantDefault && item.ID != wantMarketing {
						t.Fatalf("identity=%q", item.ID)
					}
				}
				if len(seen) != 2 {
					t.Fatal("profile occurrences shared an identity")
				}
			}
			if source.reads != 3 {
				t.Fatalf("source reads=%d, want one per request", source.reads)
			}
		},
	)
	// Invariant: reserved desktop conversions share the project read and preserve their ack partition.
	for _, single := range []bool{true, false} {
		name := "Should clear reserved desktop conversions without registered projects"
		if single {
			name = "Should acknowledge one reserved desktop conversion alongside registered projects"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := &bellMigrationSource{}
			for _, partition := range []windowmanager.WorkspaceID{
				windowmanager.UserDesktopWorkspaceID, windowmanager.GlobalDesktopWorkspaceID, "unregistered",
			} {
				n := notice(store.DefaultProfileID)
				n.WorkspaceID = partition
				source.notices = append(source.notices, n)
			}
			f := newBellMigrationFixture(t, source)
			wantPartitions := map[windowmanager.WorkspaceID]bool{
				windowmanager.UserDesktopWorkspaceID: true, windowmanager.GlobalDesktopWorkspaceID: true,
			}
			if single {
				wantPartitions["ws-1"] = true
			} else {
				f.Handlers.Workspaces = testutil.StubWorkspaceService{
					ListFn: func(context.Context) ([]workspacepkg.Workspace, error) { return nil, nil },
				}
			}
			before := readBellMigrationNotifications(t, f, "profile=default")
			if before.Total != 2 || before.Finished != 2 || len(before.Items) != 2 {
				t.Fatalf("before=%+v", before)
			}
			gotPartitions := make(map[windowmanager.WorkspaceID]bool)
			for _, partition := range source.workspaces {
				gotPartitions[partition] = true
			}
			if source.reads != 1 || len(source.workspaces) != len(wantPartitions) ||
				!reflect.DeepEqual(gotPartitions, wantPartitions) {
				t.Fatalf("aggregate reads=%d partitions=%v want=%v", source.reads, source.workspaces, wantPartitions)
			}
			labels := map[string]string{"user": "User", "global": "All projects"}
			request := contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot}
			for _, item := range before.Items {
				if labels[item.WorkspaceID] == "" || item.WorkspaceLabel != labels[item.WorkspaceID] ||
					item.SourceID != item.WorkspaceID ||
					item.ID != attention.Identity(
						"layout-upgrade",
						item.WorkspaceID,
						store.DefaultProfileID,
						at.Format(time.RFC3339Nano),
					) {
					t.Fatalf("reserved item=%+v", item)
				}
				delete(labels, item.WorkspaceID)
				if single && item.WorkspaceID == string(windowmanager.UserDesktopWorkspaceID) {
					request.ID = item.ID
				}
			}
			body, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			response := performRequest(t, f.Engine, http.MethodPost,
				"/notifications/attention/acknowledge?profile=default&surface=bell", body)
			if response.Code != http.StatusNoContent {
				t.Fatalf("ack status=%d body=%s", response.Code, response.Body.String())
			}
			wantAcked, wantRemaining := 2, 0
			if single {
				wantAcked, wantRemaining = 1, 1
			}
			if len(source.acked) != wantAcked || source.notices[2].Status.Acknowledged {
				t.Fatalf("acked=%+v notices=%+v", source.acked, source.notices)
			}
			for _, acked := range source.acked {
				if acked.ProfileID != store.DefaultProfileID || !acked.Status.At.Equal(at) ||
					!windowmanager.IsReservedDesktopPartition(acked.WorkspaceID) ||
					(single && acked.WorkspaceID != windowmanager.UserDesktopWorkspaceID) {
					t.Fatalf("acknowledged wrong source=%+v", acked)
				}
			}
			after := readBellMigrationNotifications(t, f, "profile=marketing&receipt_profile=marketing")
			if after.Total != wantRemaining || source.reads != 3 {
				t.Fatalf("remaining=%d want=%d aggregate reads=%d", after.Total, wantRemaining, source.reads)
			}
		})
	}
	// Invariant: the receipts commit the whole frozen population before any source write, so a
	// failing source never leaves the reader's bell partly read, and the reader's next bell read
	// finishes the source it left pending.
	t.Run("Should commit every receipt before sources and finish a failed source on the next read", func(t *testing.T) {
		t.Parallel()
		source := &bellMigrationSource{fail: map[windowmanager.WorkspaceID]error{
			windowmanager.UserDesktopWorkspaceID: errors.New("window store unavailable"),
		}}
		for _, partition := range []windowmanager.WorkspaceID{
			windowmanager.UserDesktopWorkspaceID, windowmanager.GlobalDesktopWorkspaceID, "ws-1",
		} {
			n := notice(store.DefaultProfileID)
			n.WorkspaceID = partition
			source.notices = append(source.notices, n)
		}
		f := newBellMigrationFixture(t, source)
		before := readBellMigrationNotifications(t, f, "profile=default")
		if before.Total != 3 {
			t.Fatalf("before=%+v", before)
		}
		body, err := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot})
		if err != nil {
			t.Fatal(err)
		}
		ack := func() *httptest.ResponseRecorder {
			return performRequest(t, f.Engine, http.MethodPost,
				"/notifications/attention/acknowledge?profile=default&surface=bell", body)
		}
		assertAPIErrorResponse(t, ack(), http.StatusInternalServerError, "window store unavailable")
		if len(source.acked) != 2 {
			t.Fatalf("a failing source stopped the others: acked=%+v", source.acked)
		}
		other := readBellMigrationNotifications(t, f, "profile=marketing&receipt_profile=marketing")
		if other.Total != 1 || other.Items[0].WorkspaceID != string(windowmanager.UserDesktopWorkspaceID) {
			t.Fatalf("other bell=%+v, want only the failed source", other)
		}
		if len(source.acked) != 2 {
			t.Fatalf("a reader without the receipt acknowledged a source: acked=%+v", source.acked)
		}
		if reader := readBellMigrationNotifications(t, f, "profile=default"); reader.Total != 0 {
			t.Fatalf("reader bell partly read: %+v", reader)
		}
		if len(source.acked) != 3 || source.acked[2].WorkspaceID != windowmanager.UserDesktopWorkspaceID {
			t.Fatalf("the reader's next read did not finish the failed source: acked=%+v", source.acked)
		}
		other = readBellMigrationNotifications(t, f, "profile=marketing&receipt_profile=marketing")
		if other.Total != 0 {
			t.Fatalf("other bell after repair=%+v", other)
		}
		if response := ack(); response.Code != http.StatusNoContent || len(source.acked) != 3 {
			t.Fatalf("same-snapshot retry status=%d acked=%d", response.Code, len(source.acked))
		}
	})
	for _, tc := range []struct {
		name    string
		summary *windowmanager.MigrationSummary
		want    string
	}{
		{"Should describe an absent summary", nil, "Floating and minimized windows are tabs now."},
		{"Should describe one floating window", &windowmanager.MigrationSummary{FloatingToTabs: 1}, "1 floating window is a tab now."},
		{"Should describe several floating windows", &windowmanager.MigrationSummary{FloatingToTabs: 2}, "2 floating windows are tabs now."},
		{"Should describe one minimized window", &windowmanager.MigrationSummary{MinimizedToTabs: 1}, "1 minimized window is a tab now."},
		{"Should describe several minimized windows", &windowmanager.MigrationSummary{MinimizedToTabs: 2}, "2 minimized windows are tabs now."},
		{"Should join moved window counts and describe one dropped pin", &windowmanager.MigrationSummary{FloatingToTabs: 1, MinimizedToTabs: 2, PinsDropped: 1}, "1 floating window and 2 minimized windows are tabs now. 1 pin inside a split was removed."},
		{"Should describe several dropped pins with no moved windows", &windowmanager.MigrationSummary{PinsDropped: 2}, "Floating and minimized windows are tabs now. 2 pins inside splits were removed."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			n := notice(store.DefaultProfileID)
			n.Status.Summary = tc.summary
			f := newBellMigrationFixture(t, &bellMigrationSource{notices: []windowmanager.MigrationNotice{n}})
			payload := readBellMigrationNotifications(t, f, "profile=default")
			if len(payload.Items) != 1 || payload.Items[0].Detail != tc.want {
				t.Fatalf("payload=%+v, want detail %q", payload, tc.want)
			}
			item := payload.Items[0]
			if tc.summary != nil && (item.FloatingToTabs != tc.summary.FloatingToTabs ||
				item.MinimizedToTabs != tc.summary.MinimizedToTabs || item.PinsDropped != tc.summary.PinsDropped) {
				t.Fatalf("migration counts in %+v do not match %+v", item, tc.summary)
			}
		})
	}
	for _, single := range []bool{true, false} {
		name := "Should clear only frozen conversions including rows beyond the displayed page"
		if single {
			name = "Should acknowledge one conversion across receipt profiles"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := &bellMigrationSource{}
			for i := range 102 {
				source.notices = append(source.notices, notice(fmt.Sprintf("profile-%03d", i)))
			}
			f := newBellMigrationFixture(t, source)
			before := readBellMigrationNotifications(t, f, "profile=default")
			if before.Total != 102 || len(before.Items) != 100 {
				t.Fatalf("before=%+v", before)
			}
			request := contract.AcknowledgeAttentionRequest{Snapshot: before.Snapshot, ID: "not-in-snapshot"}
			ack := func(want int) {
				t.Helper()
				body, err := json.Marshal(request)
				if err != nil {
					t.Fatal(err)
				}
				response := performRequest(
					t,
					f.Engine,
					http.MethodPost,
					"/notifications/attention/acknowledge?profile=default&surface=bell",
					body,
				)
				if response.Code != want {
					t.Fatalf("ack status=%d body=%s", response.Code, response.Body.String())
				}
			}
			ack(http.StatusConflict)
			if len(source.acked) != 0 {
				t.Fatal("invalid member mutated migration state")
			}
			request.ID = ""
			if single {
				request.ID = before.Items[0].ID
			}
			// A later successful retry of an existing source cannot be cleared by the older snapshot.
			changed := 0
			if single &&
				attention.Identity(
					"layout-upgrade",
					"ws-1",
					source.notices[0].ProfileID,
					at.Format(time.RFC3339Nano),
				) == request.ID {
				changed = 1
			}
			source.notices[changed].Status.At = at.Add(time.Hour)
			source.notices = append(source.notices, notice("later"))
			ack(http.StatusNoContent)
			wantAcked, wantRemaining := 101, 2
			if single {
				wantAcked, wantRemaining = 1, 102
			}
			if len(source.acked) != wantAcked {
				t.Fatalf("acked=%d want %d", len(source.acked), wantAcked)
			}
			ack(http.StatusNoContent)
			if len(source.acked) != wantAcked {
				t.Fatal("retry repeated a source mutation")
			}
			after := readBellMigrationNotifications(t, f, "profile=marketing&receipt_profile=marketing")
			if after.Total != wantRemaining {
				t.Fatalf("other profile total=%d want %d", after.Total, wantRemaining)
			}
		})
	}
}

// The core route owns the MCP bell's repair payload and existing acknowledgement receipts.
func TestAttentionNotificationMCPAuthGrantRejection(t *testing.T) {
	t.Parallel()

	t.Run("Should acknowledge the exact rejected grant and keep a later rejection unread", func(t *testing.T) {
		t.Parallel()
		f, db := newBellNotificationFixture(t, &bellMigrationSource{})
		f.Handlers.Observer = struct {
			notificationRouteObserver
			*globaldb.VaultRepo
		}{notificationRouteObserver{Store: db, AutomationFailureReader: db}, db.VaultRepo}
		ctx := t.Context()
		target := mcpauth.Target{Scope: mcpauth.ScopeWorkspaceProfile, WorkspaceID: "ws-1@pf:marketing",
			Owner: "extension:linear", ServerName: "linear"}
		failure := mcpauth.RefreshFailure{
			Class: "invalid_grant", GrantRejected: true, HTTPStatus: 400, OAuthError: "invalid_grant", Attempts: 1,
			OccurredAt: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		}
		reject := func() *mcpauth.GrantRejection {
			t.Helper()
			if err := db.SaveMCPAuthToken(ctx, mcpauth.TokenRecord{
				Target: target, Issuer: "https://issuer.example", ClientID: "public-client",
				DefinitionFingerprint: "sha256:" + strings.Repeat("a", 64),
				AccessToken:           "fixture-access", RefreshToken: "fixture-refresh",
			}); err != nil {
				t.Fatal(err)
			}
			notice, err := db.RejectMCPAuthGrant(ctx, target, failure)
			if err != nil || notice == nil || notice.ProfileID != bellMarketingProfileID {
				t.Fatalf("reject grant: %+v, %v", notice, err)
			}
			return notice
		}
		notice := reject()
		const query = "profile=default"
		bell := readBellMigrationNotifications(t, f, query)
		if bell.Total != 1 || bell.NeedsYou != 1 || len(bell.Items) != 1 {
			t.Fatalf("expected one needs-you row: %+v", bell)
		}
		item := bell.Items[0]
		want := contract.MCPAuthNoticePayload{Target: contract.MCPAuthNoticeTarget{
			Owner:      target.Owner,
			ServerName: target.ServerName,
			Scope:      string(target.Scope),
			ScopeID:    target.WorkspaceID,
		}, HTTPStatus: 400, OAuthError: "invalid_grant"}
		if item.Kind != "mcp-auth-grant-rejected" || item.ID != notice.ID || item.WorkspaceID != "ws-1" ||
			item.MCPAuth == nil || *item.MCPAuth != want {
			t.Fatalf("unexpected MCP OAuth bell item: %+v, payload = %+v", item, item.MCPAuth)
		}
		body, err := json.Marshal(contract.AcknowledgeAttentionRequest{Snapshot: bell.Snapshot, ID: item.ID})
		if err != nil {
			t.Fatal(err)
		}
		response := performRequest(t, f.Engine, http.MethodPost, "/notifications/attention/acknowledge?"+query, body)
		if response.Code != http.StatusNoContent {
			t.Fatalf("ack status=%d body=%s", response.Code, response.Body.String())
		}
		if after := readBellMigrationNotifications(t, f, query); after.Total != 0 {
			t.Fatalf("acknowledgement left an unread row: %+v", after)
		}
		later := reject()
		if after := readBellMigrationNotifications(t, f, query); later.ID == notice.ID || after.Total != 1 ||
			len(after.Items) != 1 || after.Items[0].ID != later.ID {
			t.Fatalf("second grant rejection has no new unread identity: %+v", after)
		}
		if err := db.DeleteMCPAuthorizationState(ctx, target); err != nil {
			t.Fatal(err)
		}
		if after := readBellMigrationNotifications(t, f, query); after.Total != 0 {
			t.Fatalf("logout left an unread grant: %+v", after)
		}
	})
}

// operatorNoticeSessions reads the queued notices from the real outbox, as the session manager does.
type operatorNoticeSessions struct {
	core.SessionManager
	core.SessionPageManager
	outbox *globaldb.GlobalDB
}

func (s operatorNoticeSessions) ListUnreadOperatorNotices(
	ctx context.Context,
	scope attention.Scope,
) ([]notifications.OperatorNotice, error) {
	return s.outbox.ListUnreadOperatorNotices(ctx, scope)
}

func TestAttentionNotificationOperatorNotices(t *testing.T) {
	t.Parallel()

	t.Run("Should send the subject of a notice and omit it for a notice without one", func(t *testing.T) {
		t.Parallel()
		f, db := newBellNotificationFixture(t, &bellMigrationSource{})
		pages, ok := f.Handlers.Sessions.(core.SessionPageManager)
		if !ok {
			t.Fatal("The session stub has no pages.")
		}
		f.Handlers.Sessions = operatorNoticeSessions{
			SessionManager: f.Handlers.Sessions, SessionPageManager: pages, outbox: db,
		}
		at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		for _, notice := range []notifications.OperatorNotice{
			{NotificationID: "notice-plain", Title: "Needs help", At: at},
			{
				NotificationID: "notice-logins", Kind: "browser_login_import", Action: "source_change",
				Resource: "browser_logins", Title: "Logins imported from a different Chrome profile", At: at,
			},
		} {
			notice.ProfileID = store.DefaultProfileID
			if err := db.EnqueueOperatorNotice(t.Context(), notice); err != nil {
				t.Fatal(err)
			}
		}

		response := performRequest(t, f.Engine, http.MethodGet, "/notifications/attention?profile=default", nil)
		if response.Code != http.StatusOK {
			t.Fatalf("read status=%d body=%s", response.Code, response.Body.String())
		}
		var bell struct {
			Items []map[string]any `json:"items"`
		}
		testutil.DecodeJSONResponse(t, response, &bell)
		if len(bell.Items) != 2 {
			t.Fatalf("bell items = %+v, want two notices", bell.Items)
		}
		for _, item := range bell.Items {
			if item["kind"] != "operator-notice" || item["source_id"] != "" {
				t.Errorf("notice = %+v, want an operator notice without a session", item)
			}
			action, hasAction := item["action"]
			resource, hasResource := item["resource"]
			if item["id"] == "notice-plain" {
				if hasAction || hasResource {
					t.Errorf("plain notice = %+v, want no action and no resource", item)
				}
				continue
			}
			if action != "source_change" || resource != "browser_logins" {
				t.Errorf("login notice = %+v, want its action and its resource", item)
			}
		}
	})
}

// Invariant: an answer response names the actor that settled the request. A caller that lost, or
// whose answer did not settle anything, is never reported as the resolver (Safety Invariant 18).
// Owning layer: api/core interaction outcome.
func TestSessionInteractionResolution(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 3, 12, 0, 1, 0, time.UTC)
	settledAt := now.Add(-time.Minute)
	row := func(status, by string, at *time.Time) store.PendingInteraction {
		return store.PendingInteraction{
			InteractionID: "int-1", SessionID: "sess-attention", Kind: store.PendingInteractionKindPermission,
			ProviderRequestID: "request-1", Status: status, CreatedAt: now.Add(-time.Hour),
			ResolvedBy: by, ResolvedAt: at, Resolution: "allow-once",
		}
	}
	settled := row(store.PendingInteractionStatusResolved, "operator", &settledAt)
	open := row(store.PendingInteractionStatusPending, "", nil)
	reused := settled
	reused.InteractionID, reused.ProviderRequestID = "int-reused", "int-1"

	for _, test := range []struct {
		name     string
		identity string
		outcome  string
		rows     []store.PendingInteraction
		wantBy   string
		wantAt   *time.Time
	}{
		{
			name: "Should name the stored winner to a caller that lost", identity: "request-1",
			outcome: store.PendingInteractionOutcomeAlreadyResolved, rows: []store.PendingInteraction{settled},
			wantBy: "operator", wantAt: &settledAt,
		},
		{
			name: "Should name nobody when the settled row is gone", identity: "request-1",
			outcome: store.PendingInteractionOutcomeAlreadyResolved,
		},
		{
			name: "Should name nobody when a full queue refused the answer", identity: "request-1",
			outcome: store.PendingInteractionOutcomeQueueFull, rows: []store.PendingInteraction{open},
		},
		{
			name: "Should name the caller while its winning answer settles", identity: "request-1",
			outcome: store.PendingInteractionOutcomeApplied, rows: []store.PendingInteraction{open},
			wantBy: "device:dev_phone", wantAt: &now,
		},
		{
			name: "Should prefer the exact interaction over a reused request id", identity: "int-1",
			outcome: store.PendingInteractionOutcomeApplied, rows: []store.PendingInteraction{reused, open},
			wantBy: "device:dev_phone", wantAt: &now,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			manager := attentionRouteSessionManager()
			manager.Attention.PendingFn = func(context.Context, string, []string) ([]store.PendingInteraction, error) {
				return test.rows, nil
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			by, at := fixture.Handlers.InteractionResolution(
				session.WithActingDevice(t.Context(), "dev_phone"), "sess-attention", test.identity, test.outcome,
			)
			if by != test.wantBy {
				t.Fatalf("resolved by = %q, want %q", by, test.wantBy)
			}
			if (at == nil) != (test.wantAt == nil) || at != nil && !at.Equal(*test.wantAt) {
				t.Fatalf("resolved at = %v, want %v", at, test.wantAt)
			}
		})
	}

	read := func(t *testing.T, rows ...store.PendingInteraction) *httptest.ResponseRecorder {
		t.Helper()
		manager := attentionRouteSessionManager()
		manager.Attention.PendingFn = func(context.Context, string, []string) ([]store.PendingInteraction, error) {
			return rows, nil
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		return performRequest(t, fixture.Engine, http.MethodGet,
			"/workspaces/ws-1/sessions/sess-attention/interactions/request-1", nil)
	}

	t.Run("Should read the open request with its answer mode", func(t *testing.T) {
		t.Parallel()
		question := open
		question.Kind = store.PendingInteractionKindClarify
		question.Payload = store.PendingInteractionPayload{Choices: []string{"API", "Web"}, Multiple: true}
		response := read(t, question)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SessionInteractionOutcomeResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if payload.RequestID != "request-1" || payload.Status != store.PendingInteractionStatusPending ||
			payload.Request == nil || !payload.Request.Multiple || payload.ResolvedBy != "" {
			t.Fatalf("open outcome = %#v, want the multiple-choice request", payload)
		}
	})

	t.Run("Should read the decision and the resolver of a settled request", func(t *testing.T) {
		t.Parallel()
		// The phone names the other device by this ID, so a random ID must stay readable.
		const resolver = "device:dev_Kq7ZpX2mVt9RbW4sHn6LcY1uJd8FgA3eTo5QxNi0PwE"
		answered := settled
		answered.ResolvedBy = resolver
		response := read(t, answered)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", response.Code, response.Body.String())
		}
		var payload contract.SessionInteractionOutcomeResponse
		testutil.DecodeJSONResponse(t, response, &payload)
		if payload.Decision != "allow-once" || payload.Answer != "" || payload.ResolvedBy != resolver ||
			payload.ResolvedAt == nil || !payload.ResolvedAt.Equal(settledAt) || payload.Request != nil {
			t.Fatalf("settled outcome = %#v", payload)
		}
	})

	for _, test := range []struct {
		name string
		age  time.Duration
		want int
	}{
		{"Should keep a settled request for 24 hours", core.InteractionOutcomeRetention, http.StatusOK},
		{
			"Should drop a settled request after 24 hours",
			core.InteractionOutcomeRetention + time.Second, http.StatusNotFound,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			at := now.Add(-test.age)
			response := read(t, row(store.PendingInteractionStatusResolved, "operator", &at))
			if response.Code != test.want {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.want, response.Body.String())
			}
			if test.want == http.StatusNotFound && !strings.Contains(response.Body.String(), "interaction_not_found") {
				t.Fatalf("body = %s, want interaction_not_found", response.Body.String())
			}
		})
	}
}
