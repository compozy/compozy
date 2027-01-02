//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	apispec "github.com/compozy/compozy/internal/api/spec"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/contentscan"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	"github.com/compozy/compozy/internal/tools"
	tomltree "github.com/pelletier/go-toml"
)

const (
	transportApprovalAgentName = "transport-approver"
	transportAutomationAgent   = "transport-automation-runner"
	transportFaultyAgent       = "transport-faulty-runner"
	transportOverrideProvider  = "qa-transport-override"
)

func TestRoutineSuggestionTransportParity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	clients, err := h.TransportClients()
	if err != nil {
		t.Fatal(err)
	}
	db, err := globaldb.OpenGlobalDB(ctx, h.HomePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	base := "/api/workspaces/" + h.WorkspaceID + "/automation/suggestions"
	profile := store.DefaultProfileID
	// Both transports share a workspace. The first accepted schedule suppresses
	// later suggestions for the same request, including minor wording changes.
	for _, tc := range []struct{ transport, prompt string }{
		{"http", "Prepare the weekly sales report."},
		{"uds", "Review open deployment alerts."},
	} {
		transport := tc.transport
		id := "routine-" + transport
		name := "Report " + transport
		now := time.Now().UTC()
		s := automationpkg.Suggestion{
			ID:          id,
			ProfileID:   profile,
			WorkspaceID: h.WorkspaceID,
			Source:      automationpkg.SuggestionSourceUsage,
			DedupKey:    "usage:v1:" + id,
			Status:      automationpkg.SuggestionStatusPending,
			Evidence: []automationpkg.SuggestionEvidence{
				{SessionID: "a", MessageID: id + "-message-a", OccurredAt: now},
				{SessionID: "b", MessageID: id + "-message-b", OccurredAt: now.Add(-time.Hour)},
			},
			Payload: automationpkg.Job{
				ID:                  "job-" + id,
				ProfileID:           profile,
				Scope:               automationpkg.AutomationScopeWorkspace,
				WorkspaceID:         h.WorkspaceID,
				TargetKind:          automationpkg.TargetKindAgentInstance,
				TargetInstanceScope: h.WorkspaceID,
				AgentName:           "coder",
				DeliveryMode:        automationpkg.DeliveryModeAct,
				Name:                name,
				Prompt:              tc.prompt,
				Enabled:             true,
				Schedule: &automationpkg.ScheduleSpec{
					Mode:          automationpkg.ScheduleModeCron,
					Expr:          "0 9 * * 1",
					CatchUpPolicy: automationpkg.SchedulerCatchUpPolicyRunOnce,
				},
				Source:    automationpkg.JobSourceDynamic,
				Retry:     automationpkg.DefaultRetryConfig(),
				FireLimit: automationpkg.DefaultFireLimitConfig(),
			},
		}
		if _, err := db.CreateSuggestion(ctx, &s, 5); err != nil {
			t.Fatal(err)
		}
		path := base + "/" + id + "/accept"
		body := []byte(
			`{"job":{"name":"` + name + `","scope":"workspace","agent_name":"coder","target_kind":"agent_instance","delivery_mode":"act","prompt":"` + tc.prompt + `","schedule":{"mode":"cron","expr":"0 9 * * 3"}}}`,
		)
		p := autonomyParity{t, h}
		p.both(
			"POST",
			path,
			string(body),
			map[string]string{agentidentity.HeaderSessionID: "caller"},
			403,
			"person_only",
		)
		const unscheduled = `{"job":{"name":"Report","target_kind":"agent_instance","agent_name":"coder","delivery_mode":"act","prompt":"Prepare the report"}}`
		p.both(
			"POST",
			path,
			unscheduled,
			map[string]string{agentidentity.HeaderSessionID: "caller"},
			403,
			"person_only",
		)
		p.both("POST", path, unscheduled, nil, 400, "act_mode_requires_schedule")
		invalidMode := strings.Replace(string(body), `"cron"`, `"unsupported"`, 1)
		p.both("POST", path, invalidMode, nil, 400, "job.schedule.mode")
		client, target := clients.HTTPClient, h.HTTPURL(path)
		if transport == "uds" {
			client, target = clients.UDSClient, h.UDSURL(path)
		}
		response := mustHTTPRequest(t, client, http.MethodPost, target, body, nil)
		raw := readAndCloseHTTPBody(t, response)
		var accepted compozycontract.AutomationSuggestionAcceptanceResponse
		if err := json.Unmarshal(
			raw,
			&accepted,
		); err != nil || response.StatusCode != 200 || len(accepted.Suggestion.Evidence) != 2 || accepted.Job.Schedule == nil ||
			accepted.Job.Schedule.Expr != "0 9 * * 3" || accepted.Suggestion.Payload.Schedule == nil || accepted.Suggestion.Payload.Schedule.Expr != accepted.Job.Schedule.Expr ||
			accepted.Job.JobAuthorPayload == nil ||
			accepted.Job.AuthoredBy != "operator" ||
			accepted.Suggestion.Status != automationpkg.SuggestionStatusAccepted {
			t.Fatalf("%s %d %s, %v", transport, response.StatusCode, raw, err)
		}
		if accepted.Job.Name != name {
			t.Fatalf("%s job name = %q, want %q", transport, accepted.Job.Name, name)
		}
		if accepted.Job.Prompt != tc.prompt || accepted.Suggestion.Payload.Prompt != tc.prompt {
			t.Fatalf(
				"%s accepted job prompt = %q, suggestion prompt = %q, want %q",
				transport,
				accepted.Job.Prompt,
				accepted.Suggestion.Payload.Prompt,
				tc.prompt,
			)
		}
		p.both("POST", path, string(body), nil, 409, "already resolved")
	}
}

func TestInstanceActivityTransportParity(t *testing.T) {
	t.Parallel()
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	clients, err := harness.TransportClients()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/agent-instances/ainst-missing/operations"},
		{http.MethodPost, "/api/agent-instances/ainst-missing/operations/op_missing/resolve"},
		{http.MethodGet, "/api/agent-instances/ainst-missing/decisions"},
		{http.MethodGet, "/api/agent-instances/ainst-missing/always-ask"},
		{http.MethodPut, "/api/agent-instances/ainst-missing/always-ask"},
		{http.MethodDelete, "/api/agent-instances/ainst-missing/always-ask"},
		{http.MethodGet, "/api/agent-instances/ainst-missing/proposal-kinds"},
		{http.MethodGet, "/api/agent-instances/ainst-missing/follow-ups"},
		{http.MethodPost, "/api/agent-instances/ainst-missing/follow-ups"},
		{http.MethodPatch, "/api/agent-instances/ainst-missing/follow-ups/fup_missing"},
		{http.MethodPost, "/api/agent-instances/ainst-missing/proposal-kinds/source%2Fcalendar/release"},
	} {
		a := mustHTTPRequest(t, clients.HTTPClient, r.method, harness.HTTPURL(r.path), nil, nil)
		b := mustHTTPRequest(t, clients.UDSClient, r.method, harness.UDSURL(r.path), nil, nil)
		left, right := readAndCloseHTTPBody(t, a), readAndCloseHTTPBody(t, b)
		if a.StatusCode != http.StatusNotFound || b.StatusCode != a.StatusCode || !reflect.DeepEqual(left, right) {
			t.Fatalf("%s: HTTP %d %s, UDS %d %s", r.path, a.StatusCode, left, b.StatusCode, right)
		}
	}
}

func TestSuspiciousContentTransportParity(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
	clients, err := harness.TransportClients()
	if err != nil {
		t.Fatal(err)
	}
	db, err := globaldb.OpenGlobalDB(ctx, harness.HomePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	repo := db.Instances()
	instance, _, err := repo.AdmitCreate(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, AgentName: "coder", CreatedByKind: "human", PermissionCeiling: "{}",
	}, 10)
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/agent-instances/" + instance.ID + "/suspicious-content"
	both := func(method, path, body string, headers map[string]string, status int, fragment string) {
		t.Helper()
		a := mustHTTPRequest(t, clients.HTTPClient, method, harness.HTTPURL(path), []byte(body), headers)
		b := mustHTTPRequest(t, clients.UDSClient, method, harness.UDSURL(path), []byte(body), headers)
		left, right := readAndCloseHTTPBody(t, a), readAndCloseHTTPBody(t, b)
		if a.StatusCode != status || b.StatusCode != status || !reflect.DeepEqual(left, right) ||
			!strings.Contains(string(left), fragment) {
			t.Fatalf("%s: HTTP %d %s, UDS %d %s", path, a.StatusCode, left, b.StatusCode, right)
		}
	}
	both(http.MethodGet, base, "", nil, 200, `"items":[]`)
	both(http.MethodPost, base+"/missing/release", `{"decision":"release"}`, nil, 404, "suspicious_content_not_found")
	for _, decision := range []string{"release", "dismiss"} {
		var previous compozycontract.SuspiciousContentItem
		for _, transport := range []string{"http", "uds"} {
			held, created, err := repo.HoldContent(ctx, contentscan.Item{
				InstanceID:      instance.ID,
				Source:          "mail",
				SourceRef:       transport + decision,
				Rule:            "override",
				ContentRedacted: "stored preview",
			})
			if err != nil || !created {
				t.Fatalf("hold = %t, %v", created, err)
			}
			both(http.MethodGet, base, "", nil, 200, `"content_redacted":"stored preview"`)
			path := base + "/" + held.ID + "/release"
			body := `{"decision":"` + decision + `"}`
			both(
				http.MethodPost,
				path,
				body,
				map[string]string{agentidentity.HeaderSessionID: "caller"},
				403,
				"person_only",
			)
			both(
				http.MethodPost,
				path,
				`{"decision":"release","text":"replacement"}`,
				nil,
				422,
				"invalid_content_decision",
			)
			client, target := clients.HTTPClient, harness.HTTPURL(path)
			if transport == "uds" {
				client, target = clients.UDSClient, harness.UDSURL(path)
			}
			response := mustHTTPRequest(t, client, http.MethodPost, target, []byte(body), nil)
			data := readAndCloseHTTPBody(t, response)
			var result compozycontract.SuspiciousContentReleaseResponse
			if response.StatusCode != http.StatusOK || json.Unmarshal(data, &result) != nil ||
				result.Item.ID != held.ID || result.Item.ContentRedacted != held.ContentRedacted ||
				result.Item.ContentDigest != held.ContentDigest || result.Item.SourceRef != held.SourceRef ||
				(decision == "release" && result.Item.State != "released") || (decision == "dismiss" && result.Item.State != "dismissed") {
				t.Fatalf("%s decision = %d %s", transport, response.StatusCode, data)
			}
			item := result.Item
			item.ID, item.SourceRef, item.CreatedAt, item.ClearedAt = "", "", time.Time{}, nil
			if transport == "uds" && item != previous {
				t.Fatalf("HTTP and UDS results differ: %+v / %+v", previous, item)
			}
			previous = item
			both(http.MethodPost, path, body, nil, 409, "suspicious_content_conflict")
			both(http.MethodGet, base, "", nil, 200, `"items":[]`)
		}
	}
}

func TestInstanceDecisionTransportParity(t *testing.T) {
	t.Parallel()
	t.Run("Should read decisions and change one command rule through both transports", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		clients, err := harness.TransportClients()
		if err != nil {
			t.Fatal(err)
		}
		db, err := globaldb.OpenGlobalDB(ctx, harness.HomePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		repo := db.Instances()
		instance, _, err := repo.AdmitCreate(
			ctx,
			agentinstance.Instance{
				ProfileID:         store.DefaultProfileID,
				AgentName:         "coder",
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			10,
		)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.RecordActionDecision(
			ctx,
			agentinstance.ActionDecision{
				InstanceID: instance.ID,
				SessionID:  "session",
				ToolID:     "compozy__terminal_exec",
				Summary:    "git push",
				Subject:    "command:git push",
				Reason:     "Operator decision",
				Verdict:    "ask",
				DecidedBy:  "reviewer",
			},
		); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			method, path, body string
			status             int
			fragment           string
		}{
			{http.MethodGet, "decisions", "", 200, "git push"},
			{http.MethodGet, "decisions?limit=101", "", 422, "invalid action decision query"},
			{http.MethodPut, "always-ask", `{"subject":"command:git push --force"}`, 422, "command subject"},
			{http.MethodPut, "always-ask", `{"subject":"command:git push"}`, 200, "command:git push"},
			{http.MethodGet, "always-ask", "", 200, "command:git push"},
			{http.MethodDelete, "always-ask", `{"subject":"command:git push"}`, 200, `"subjects":[]`},
		} {
			path := "/api/agent-instances/" + instance.ID + "/" + tc.path
			a := mustHTTPRequest(t, clients.HTTPClient, tc.method, harness.HTTPURL(path), []byte(tc.body), nil)
			b := mustHTTPRequest(t, clients.UDSClient, tc.method, harness.UDSURL(path), []byte(tc.body), nil)
			left, right := readAndCloseHTTPBody(t, a), readAndCloseHTTPBody(t, b)
			if a.StatusCode != tc.status || b.StatusCode != tc.status || !reflect.DeepEqual(left, right) ||
				!strings.Contains(string(left), tc.fragment) {
				t.Fatalf("%s %s: HTTP %d %s, UDS %d %s", tc.method, path, a.StatusCode, left, b.StatusCode, right)
			}
		}
	})
}

func TestBackgroundRoleTransportParity(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	t.Run(
		"Should expose the same review and background settings and role errors over HTTP and UDS",
		func(t *testing.T) {
			t.Parallel()
			harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
				ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
					cfg.Roles.ActionReview.Model = "review-model"
					cfg.Roles.Background.Enabled = false
				}},
			})
			clients, err := harness.TransportClients()
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				path     string
				status   int
				fragment string
			}{
				{"/api/settings/roles", http.StatusOK, `"model":"review-model"`},
				{"/api/roles/action_review", http.StatusOK, `"model":"review-model"`},
				{"/api/roles/background", http.StatusOK, `"enabled":false`},
				{"/api/roles/not-a-role", http.StatusNotFound, string(compozycontract.CodeRoleUnknown)},
			} {
				httpResp := mustHTTPRequest(t, clients.HTTPClient, http.MethodGet, harness.HTTPURL(tc.path), nil, nil)
				httpBody := readAndCloseHTTPBody(t, httpResp)
				udsResp := mustHTTPRequest(t, clients.UDSClient, http.MethodGet, harness.UDSURL(tc.path), nil, nil)
				udsBody := readAndCloseHTTPBody(t, udsResp)
				if httpResp.StatusCode != tc.status || udsResp.StatusCode != tc.status ||
					!reflect.DeepEqual(httpBody, udsBody) || !strings.Contains(string(httpBody), tc.fragment) {
					t.Fatalf(
						"%s HTTP %d %s, UDS %d %s",
						tc.path,
						httpResp.StatusCode,
						httpBody,
						udsResp.StatusCode,
						udsBody,
					)
				}
			}
		},
	)
}

func TestOperationTransportParity(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should require a verified read from the agent on both transports", func(t *testing.T) {
		ctx := tools.WithApprovalProfile(t.Context(), store.DefaultProfileID)
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath: transportMockFixturePath(
					t,
					"permission_env_fixture.json",
				),
				FixtureAgent: "approver",
				AgentName:    transportApprovalAgentName,
			},
		}})
		clients, err := harness.TransportClients()
		if err != nil {
			t.Fatal(err)
		}
		active, err := harness.CreateSession(
			ctx,
			compozycontract.CreateSessionRequest{
				AgentName:     transportApprovalAgentName,
				WorkspacePath: harness.WorkspaceRoot,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		active = waitForHTTPTransportSessionActive(t, ctx, harness, active)
		db, err := globaldb.OpenGlobalDB(ctx, harness.HomePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, err := db.Instances().
			Adopt(ctx, agentinstance.Instance{ProfileID: store.DefaultProfileID, WorkspaceID: harness.WorkspaceID, AgentName: transportApprovalAgentName, CreatedByKind: "human", PermissionCeiling: "{}"}, active.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		base := "/api/agent-instances/" + instance.ID + "/operations"
		agent := map[string]string{agentidentity.HeaderShellSession: active.ID}
		repo := db.Operations()
		create := func(key string) operations.Operation {
			t.Helper()
			op, err := repo.Prepare(
				ctx,
				operations.Operation{
					InstanceID:   instance.ID,
					SessionID:    active.ID,
					ToolID:       "mcp__mail__send",
					Server:       "mail",
					Account:      "work",
					Target:       "recipient@example.com",
					Content:      "Report",
					EffectDigest: key,
					RequestKey:   key,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.MarkSent(ctx, op.ID); err != nil {
				t.Fatal(err)
			}
			if err := repo.Finish(ctx, op.ID, operations.Receipt{State: operations.Uncertain}); err != nil {
				t.Fatal(err)
			}
			row, err := repo.Get(ctx, op.ID)
			if err != nil {
				t.Fatal(err)
			}
			return row
		}
		parityAt := func(method, path, body string, headers map[string]string, want int, fragments ...string) {
			t.Helper()
			a := mustHTTPRequest(t, clients.HTTPClient, method, harness.HTTPURL(path), []byte(body), headers)
			b := mustHTTPRequest(t, clients.UDSClient, method, harness.UDSURL(path), []byte(body), headers)
			left, right := readAndCloseHTTPBody(t, a), readAndCloseHTTPBody(t, b)
			if a.StatusCode != want || b.StatusCode != want || !reflect.DeepEqual(left, right) {
				t.Fatalf("%s %s HTTP %d %s UDS %d %s", method, path, a.StatusCode, left, b.StatusCode, right)
			}
			for _, fragment := range fragments {
				if !strings.Contains(string(left), fragment) {
					t.Fatalf("%s missing %q in %s", path, fragment, left)
				}
			}
		}

		parity := func(method, path, body string, headers map[string]string, want int, fragments ...string) {
			t.Helper()
			parityAt(method, base+path, body, headers, want, fragments...)
		}
		row := create("verify")
		incomplete := map[string]string{agentidentity.HeaderSessionID: active.ID}
		for _, id := range []string{row.ID, "op_missing"} {
			shorthand := "/api/agent-instances/@operation/operations/" + id + "/resolve"
			parityAt(http.MethodPost, shorthand, `{"sent":false}`, incomplete, http.StatusUnauthorized)
		}
		path := "/" + row.ID + "/resolve"
		parity(http.MethodGet, "?state=uncertain", "", agent, 200, row.ID, "Report")
		parity(http.MethodGet, "?state=bad", "", nil, 400, "invalid operation state")
		parity(http.MethodPost, path, `{"sent":true}`, agent, 400, "operation_proof_required")
		parity(http.MethodPost, path, `{"sent":false}`, agent, 400, "operation_proof_required")
		parity(http.MethodPost, path, `{"sent":true,"person":true}`, agent, 400, "specify sent")
		if err := repo.RecordRead(
			ctx,
			operations.Read{
				InstanceID: instance.ID,
				SessionID:  active.ID,
				Server:     "mail",
				Account:    "work",
				ToolID:     "mcp__mail__list",
				StartedAt:  row.SentAt.Add(time.Second),
				Result: json.RawMessage(
					`{"to":"recipient@example.com","subject":"Report","sent_at":"` + row.SentAt.Add(time.Second).
						Format(time.RFC3339Nano) +
						`"}`,
				),
			},
		); err != nil {
			t.Fatal(err)
		}
		response := mustHTTPRequest(
			t,
			clients.HTTPClient,
			http.MethodPost,
			harness.HTTPURL(base+path),
			[]byte(`{"sent":true}`),
			agent,
		)
		if data := readAndCloseHTTPBody(
			t,
			response,
		); response.StatusCode != 200 ||
			!strings.Contains(string(data), "session:"+active.ID) {
			t.Fatalf("agent resolution %d %s", response.StatusCode, data)
		}
		parity(http.MethodPost, path, `{"sent":true}`, nil, 409, "operation_not_uncertain")
		operator := create("operator")
		response = mustHTTPRequest(
			t,
			clients.UDSClient,
			http.MethodPost,
			harness.UDSURL("/api/agent-instances/@operation/operations/"+operator.ID+"/resolve"),
			[]byte(`{"sent":false}`),
			nil,
		)
		if data := readAndCloseHTTPBody(
			t,
			response,
		); response.StatusCode != 200 ||
			!strings.Contains(string(data), `"sent":false`) {
			t.Fatalf("operator resolution %d %s", response.StatusCode, data)
		}
		parity(http.MethodGet, "?state=resolved", "", nil, 200, row.ID, operator.ID)
	})
}

func TestHeldApprovalTransportParity(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	t.Run("Should restrict held decisions and return the winning state on both transports", func(t *testing.T) {
		ctx := tools.WithApprovalProfile(t.Context(), store.DefaultProfileID)
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{
			{
				FixturePath: transportMockFixturePath(
					t,
					"permission_env_fixture.json",
				),
				FixtureAgent: "approver",
				AgentName:    transportApprovalAgentName,
			},
		}})
		clients, err := harness.TransportClients()
		if err != nil {
			t.Fatal(err)
		}
		active, err := harness.CreateSession(
			ctx,
			compozycontract.CreateSessionRequest{
				AgentName:     transportApprovalAgentName,
				WorkspacePath: harness.WorkspaceRoot,
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		active = waitForHTTPTransportSessionActive(t, ctx, harness, active)
		db, err := globaldb.OpenGlobalDB(ctx, harness.HomePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, err := db.Instances().
			Adopt(ctx, agentinstance.Instance{ProfileID: store.DefaultProfileID, WorkspaceID: harness.WorkspaceID, AgentName: transportApprovalAgentName, CreatedByKind: "human", PermissionCeiling: "{}"}, active.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		const id = "apr_parity"
		request := tools.ApprovalRequest{
			ProfileID:     store.DefaultProfileID,
			WorkspaceID:   harness.WorkspaceID,
			InstanceID:    instance.ID,
			SessionID:     active.ID,
			EditableInput: []tools.EditableField{{Path: "/subject", Kind: "text", Label: "Subject"}},
			InvocationID:  "parity-held",
			Origin:        tools.ApprovalOriginHostedTool,
			Args:          json.RawMessage(`{"subject":"Report"}`),
			ExecutorKey:   "mcp__mail__send",
			Target: tools.ApprovalTarget{
				Kind:    tools.ApprovalTargetTool,
				ToolID:  "mcp__mail__send",
				Payload: json.RawMessage(`{"title":"Send mail","reason":"Confirm address"}`),
			},
			ExpiresAt: now.Add(time.Hour),
		}
		_, err = db.CreateApproval(ctx, id, request, now)
		if err != nil {
			t.Fatal(err)
		}
		agent := map[string]string{agentidentity.HeaderShellSession: active.ID}
		const base = "/api/tools/approvals"
		const resolve = "/" + id + "/resolve"
		parity := func(method, path, body string, headers map[string]string, want int, fragments ...string) {
			t.Helper()
			a := mustHTTPRequest(t, clients.HTTPClient, method, harness.HTTPURL(base+path), []byte(body), headers)
			b := mustHTTPRequest(t, clients.UDSClient, method, harness.UDSURL(base+path), []byte(body), headers)
			left, right := readAndCloseHTTPBody(t, a), readAndCloseHTTPBody(t, b)
			if a.StatusCode != want || b.StatusCode != want || !reflect.DeepEqual(left, right) {
				t.Fatalf("%s %s HTTP %d %s UDS %d %s", method, path, a.StatusCode, left, b.StatusCode, right)
			}
			for _, fragment := range fragments {
				if !strings.Contains(string(left), fragment) {
					t.Fatalf("%s missing %q in %s", path, fragment, left)
				}
			}
		}
		parity(
			http.MethodGet,
			"?instance_id="+instance.ID,
			"",
			agent,
			200,
			id,
			"Send mail",
			"Confirm address",
			`"subject":"Report"`,
		)
		parity(http.MethodGet, "?session_id=unknown", "", nil, 200, `"approvals":[]`)
		parity(http.MethodGet, "?state=invalid", "", nil, 400, "invalid_request")
		parity(http.MethodPost, resolve, `{"decision":"approved"}`, agent, 403, "person_only")
		parity(http.MethodPost, resolve, `{"decision":"denied"}`, agent, 403, "person_only")
		parity(http.MethodGet, "/"+id, "", nil, 200, `"editable":[`, `"path":"/subject"`)
		parity(
			http.MethodPost,
			resolve,
			`{"decision":"approved","edits":{"/subject":42}}`,
			nil,
			400,
			"approval_edit_not_allowed",
			`"/subject":"approval_edit_not_allowed"`,
		)
		parity(
			http.MethodPost,
			resolve,
			`{"decision":"approved","edits":{"/unknown":"value"}}`,
			nil,
			400,
			"approval_edit_not_allowed",
		)
		// The editable field exists, but the harness has no mail tool to dispatch.
		parity(
			http.MethodPost,
			resolve,
			`{"decision":"approved","edits":{"/subject":"Final report"}}`,
			nil,
			409,
			`"error":"approval_no_longer_valid"`,
		)
		parity(http.MethodGet, "/"+id, "", nil, 200, `"approval_status":"pending"`, `"subject":"Report"`)
		canceled := mustHTTPRequest(
			t,
			clients.UDSClient,
			http.MethodPost,
			harness.UDSURL(base+"/"+id+"/cancel"),
			nil,
			agent,
		)
		data := readAndCloseHTTPBody(t, canceled)
		if canceled.StatusCode != 200 || !strings.Contains(string(data), `"approval_status":"canceled"`) {
			t.Fatalf("cancel %d %s", canceled.StatusCode, data)
		}
		parity(
			http.MethodPost,
			resolve,
			`{"decision":"denied"}`,
			nil,
			409,
			"approval_terminal",
			`"approval_status":"canceled"`,
			`"decided_by":"session:`+active.ID+`"`,
			`"edited":false`,
		)
		parity(http.MethodPost, "/"+id+"/cancel", "", nil, 409, "approval_terminal")
		p := autonomyParity{t, harness}
		for _, transport := range []string{"http", "uds"} {
			denyID := "apr_deny_" + transport
			request.InvocationID = "parity-held-" + transport
			request.Args = json.RawMessage(`{"subject":"Report for ` + transport + `"}`)
			if _, err := db.CreateApproval(ctx, denyID, request, now); err != nil {
				t.Fatal(err)
			}
			raw := p.call(
				transport,
				"POST",
				base+"/"+denyID+"/resolve",
				`{"decision":"denied","note":"Check the address"}`,
				nil,
				200,
			)
			var status compozycontract.ToolApprovalStatusResponse
			if err := json.Unmarshal(
				raw,
				&status,
			); err != nil || status.ApprovalID != denyID || status.ApprovalStatus != tools.ApprovalDenied ||
				status.Note != "Check the address" ||
				status.DecidedBy != "human" {
				t.Fatalf("denial: %s %v", raw, err)
			}
			parity("GET", "/"+denyID, "", nil, 200, `"approval_status":"denied"`, `"note":"Check the address"`)
		}
	})
}

func TestHTTPTransportApprovalFlowUsesSharedRuntimeHarness(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "permission_env_fixture.json"),
			FixtureAgent: "approver",
			AgentName:    transportApprovalAgentName,
		}},
	})

	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	session, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportApprovalAgentName,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	session = waitForHTTPTransportSessionActive(t, ctx, runtimeHarness, session)

	var approvedRequestID string
	events, err := runtimeHarness.PromptSessionHTTPWithEvents(
		ctx,
		session.ID,
		"request permission",
		func(record e2etest.SSEEvent) error {
			payload, ok := e2etest.PermissionPayloadFromSSE(record)
			if !ok || payload.Decision != "" || approvedRequestID != "" {
				return nil
			}
			approvedRequestID = payload.RequestID
			return runtimeHarness.ApproveSessionPermission(ctx, session.ID, compozycontract.ApproveSessionRequest{
				RequestID: payload.RequestID,
				Decision:  "allow-always",
			})
		},
	)
	if err != nil {
		t.Fatalf("PromptSessionHTTPWithEvents() error = %v", err)
	}
	if approvedRequestID == "" {
		t.Fatal("approvedRequestID = empty, want pending permission request")
	}

	payloads := e2etest.PermissionPayloads(events)
	if got, want := len(payloads), 2; got != want {
		t.Fatalf("len(permission payloads) = %d, want %d; payloads=%#v", got, want, payloads)
	}
	if got, want := payloads[0].RequestID, approvedRequestID; got != want {
		t.Fatalf("payloads[0].RequestID = %q, want %q", got, want)
	}
	if got := payloads[len(payloads)-1].Decision; got != "allow-always" {
		t.Fatalf("final permission decision = %q, want %q", got, "allow-always")
	}
	if !e2etest.RecordsContainTextDelta(events, "allow-always") {
		t.Fatalf("prompt events = %#v, want allow-always text delta", events)
	}

	sessionResp := mustHTTPRequest(
		t,
		clients.HTTPClient,
		http.MethodGet,
		runtimeHarness.HTTPURL(transportHarnessSessionPath(t, runtimeHarness, session.ID, "")),
		nil,
		nil,
	)
	if sessionResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, sessionResp)
		t.Fatalf("session status = %d, want %d; body=%s", sessionResp.StatusCode, http.StatusOK, string(body))
	}
	var detail struct {
		Session sessionPayload `json:"session"`
	}
	decodeHTTPJSON(t, sessionResp, &detail)
	if got, want := detail.Session.ID, session.ID; got != want {
		t.Fatalf("detail.Session.ID = %q, want %q", got, want)
	}
}

func TestHTTPTransportSessionProviderLifecycle(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
			FixtureAgent: "automation-runner",
			AgentName:    transportAutomationAgent,
		}},
	})

	registration, ok := runtimeHarness.MockAgentRegistration(transportAutomationAgent)
	if !ok {
		t.Fatalf("MockAgentRegistration(%q) not found", transportAutomationAgent)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	t.Run("Should return an unbound runtime through create and read", func(t *testing.T) {
		var created compozycontract.SessionResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodPost, "/api/sessions", compozycontract.CreateSessionRequest{
			AgentName:     transportAutomationAgent,
			WorkspacePath: runtimeHarness.WorkspaceRoot,
		}, &created); err != nil {
			t.Fatalf("HTTP create session error = %v", err)
		}
		if created.Session.ID == "" {
			t.Fatal("HTTP create session id = empty, want non-empty")
		}
		if created.Session.Runtime.Status != "unbound" || created.Session.Runtime.Effective != nil {
			t.Fatalf("HTTP create runtime = %#v, want unbound without effective selection", created.Session.Runtime)
		}
		created.Session = waitForHTTPTransportSessionActive(t, ctx, runtimeHarness, created.Session)

		var detail compozycontract.SessionResponse
		if err := runtimeHarness.HTTPJSON(
			ctx,
			http.MethodGet,
			transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, ""),
			nil,
			&detail,
		); err != nil {
			t.Fatalf("HTTP get session error = %v", err)
		}
		if detail.Session.Runtime.Status != created.Session.Runtime.Status ||
			detail.Session.Runtime.Effective != nil {
			t.Fatalf(
				"HTTP detail runtime = %#v, want unbound without effective selection",
				detail.Session.Runtime,
			)
		}
	})

	t.Run("Should return conflict when attaching a stopped session", func(t *testing.T) {
		writeTransportProviderOverrideConfig(
			t,
			runtimeHarness.WorkspaceRoot,
			transportOverrideProvider,
			registration.Command,
			true,
		)

		var created compozycontract.SessionResponse
		if err := runtimeHarness.HTTPJSON(ctx, http.MethodPost, "/api/sessions", compozycontract.CreateSessionRequest{
			AgentName:     transportAutomationAgent,
			WorkspacePath: runtimeHarness.WorkspaceRoot,
		}, &created); err != nil {
			t.Fatalf("HTTP create session error = %v", err)
		}
		created.Session = waitForHTTPTransportSessionActive(t, ctx, runtimeHarness, created.Session)

		stopResp := mustHTTPRequest(
			t,
			runtimeHarness.HTTPClient,
			http.MethodPost,
			runtimeHarness.HTTPURL(transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, "/stop")),
			[]byte(`{"wait":true}`),
			map[string]string{"Content-Type": "application/json"},
		)
		body, readErr := io.ReadAll(stopResp.Body)
		closeErr := stopResp.Body.Close()
		if readErr != nil {
			t.Fatalf("read HTTP stop response body error = %v", readErr)
		}
		if closeErr != nil {
			t.Fatalf("close HTTP stop response body error = %v", closeErr)
		}
		if stopResp.StatusCode != http.StatusOK {
			t.Fatalf(
				"HTTP stop session status = %d, want %d; body=%s",
				stopResp.StatusCode,
				http.StatusOK,
				string(body),
			)
		}
		var verifiedStop compozycontract.SessionStopPayload
		if err := json.Unmarshal(
			body,
			&verifiedStop,
		); err != nil || !verifiedStop.Verified ||
			verifiedStop.SessionID != created.Session.ID {
			t.Fatalf("verified stop = %+v, error = %v", verifiedStop, err)
		}

		writeTransportProviderOverrideConfig(
			t,
			runtimeHarness.WorkspaceRoot,
			transportOverrideProvider,
			registration.Command,
			false,
		)

		resumeResp := mustHTTPRequest(
			t,
			runtimeHarness.HTTPClient,
			http.MethodPost,
			runtimeHarness.HTTPURL(
				transportHarnessSessionPath(t, runtimeHarness, created.Session.ID, "/attach"),
			),
			nil,
			nil,
		)
		resumeBody, err := io.ReadAll(resumeResp.Body)
		resumeCloseErr := resumeResp.Body.Close()
		if err != nil {
			t.Fatalf("read HTTP resume body error = %v", err)
		}
		if resumeCloseErr != nil {
			t.Fatalf("close HTTP resume body error = %v", resumeCloseErr)
		}
		if resumeResp.StatusCode != http.StatusConflict {
			t.Fatalf(
				"HTTP attach status = %d, want %d; body=%s",
				resumeResp.StatusCode,
				http.StatusConflict,
				string(resumeBody),
			)
		}

		var payload struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(resumeBody, &payload); err != nil {
			t.Fatalf("Unmarshal(resume body) error = %v; body=%s", err, string(resumeBody))
		}

		if !strings.Contains(payload.Error, created.Session.ID) {
			t.Fatalf("HTTP attach error = %s, want session id %q", payload.Error, created.Session.ID)
		}
		if !strings.Contains(payload.Error, "not attachable") {
			t.Fatalf("HTTP attach error = %s, want attachability context", payload.Error)
		}
	})
}

func TestHTTPTransportWebhookIngressUsesSharedRuntimeHarness(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{
			DefaultAgent: transportAutomationAgent,
		},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "automation_task_fixture.json"),
			FixtureAgent: "automation-runner",
			AgentName:    transportAutomationAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	trigger, endpoint := seedTransportWebhookTrigger(t, ctx, runtimeHarness)
	payload := []byte(`{"payload":"deploy","branch":"main"}`)
	delivery, err := runtimeHarness.DeliverGlobalWebhook(
		ctx,
		endpoint,
		"shared-secret",
		payload,
		"delivery-http-transport",
		time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("DeliverGlobalWebhook() error = %v", err)
	}
	if got, want := len(delivery.Runs), 1; got != want {
		t.Fatalf("len(delivery.Runs) = %d, want %d; delivery=%#v", got, want, delivery)
	}

	httpRun := waitForHTTPAutomationRun(t, ctx, runtimeHarness, delivery.Runs[0].ID)
	if err := e2etest.ValidateWebhookRunProjection(delivery, httpRun); err != nil {
		t.Fatalf("ValidateWebhookRunProjection() error = %v", err)
	}
	if got, want := httpRun.TriggerID, trigger.ID; got != want {
		t.Fatalf("httpRun.TriggerID = %q, want %q", got, want)
	}
	if httpRun.SessionID == "" {
		t.Fatalf("httpRun.SessionID = %q, want non-empty session linkage", httpRun.SessionID)
	}
}

func TestHTTPTransportPromptFailureProjectionUsesSharedRuntimeHarness(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "driver_fault_fixture.json"),
			FixtureAgent: "faulty",
			AgentName:    transportFaultyAgent,
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	session, err := runtimeHarness.CreateSession(ctx, compozycontract.CreateSessionRequest{
		AgentName:     transportFaultyAgent,
		WorkspacePath: runtimeHarness.WorkspaceRoot,
	})
	if err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	session = waitForHTTPTransportSessionActive(t, ctx, runtimeHarness, session)

	stream, err := runtimeHarness.PromptSessionHTTP(ctx, session.ID, "trigger invalid frame")
	if err != nil {
		t.Fatalf("PromptSessionHTTP() error = %v", err)
	}
	if !e2etest.RecordsContainTextDelta(stream, "partial before invalid frame") {
		t.Fatalf("HTTP prompt stream = %#v, want partial assistant delta", stream)
	}
	if !httpSSEContainsEvent(stream, "error") {
		t.Fatalf("HTTP prompt stream = %#v, want error event", stream)
	}

	var eventsResp compozycontract.SessionEventsResponse
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodGet,
		transportHarnessSessionPath(t, runtimeHarness, session.ID, "/events"),
		nil,
		&eventsResp,
	); err != nil {
		t.Fatalf("HTTP session events error = %v", err)
	}
	if !httpSessionEventsContainType(eventsResp.Events, "error") {
		t.Fatalf("HTTP session events = %#v, want error projection", eventsResp.Events)
	}
}

func waitForHTTPTransportSessionActive(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	accepted compozycontract.SessionPayload,
) compozycontract.SessionPayload {
	t.Helper()
	active, err := harness.WaitForSessionActive(ctx, accepted.ID)
	if err != nil {
		t.Fatalf("WaitForSessionActive(%q) error = %v; accepted=%#v", accepted.ID, err, accepted)
	}
	return active
}

func transportHarnessSessionPath(
	t testing.TB,
	harness *e2etest.RuntimeHarness,
	sessionID string,
	suffix string,
) string {
	t.Helper()

	workspaceID := strings.TrimSpace(harness.WorkspaceID)
	if workspaceID == "" {
		t.Fatal("runtime harness WorkspaceID = empty")
	}
	return "/api/workspaces/" + url.PathEscape(workspaceID) +
		"/sessions/" + url.PathEscape(sessionID) + suffix
}

func TestHTTPTransportExtensionParityMatchesUDS(t *testing.T) {
	t.Run("Should preserve extension behavior across HTTP, UDS, and CLI", testHTTPTransportExtensionParityMatchesUDS)
}

func testHTTPTransportExtensionParityMatchesUDS(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Extensions.Trust.AllowUnverified = true
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	portablePath, err := filepath.Abs(filepath.Join("..", "..", "extension", "testdata", "agent-plugin-conformant"))
	if err != nil {
		t.Fatalf("filepath.Abs(agent-plugin-conformant) error = %v", err)
	}
	installed, err := runtimeHarness.InstallExtension(ctx, compozycontract.InstallExtensionRequest{
		Source:          compozycontract.InstallExtensionSourceLocalPath,
		Ref:             portablePath,
		AllowUnverified: true,
	})
	if err != nil {
		t.Fatalf("InstallExtension(portable) error = %v", err)
	}
	if installed.Format != "agent-plugin" || len(installed.Diagnostics) == 0 {
		t.Fatalf("installed portable extension = %#v, want format and recorded diagnostics", installed)
	}

	clients, err := runtimeHarness.TransportClients()
	if err != nil {
		t.Fatalf("TransportClients() error = %v", err)
	}

	httpListResp := mustHTTPRequest(
		t,
		clients.HTTPClient,
		http.MethodGet,
		runtimeHarness.HTTPURL("/api/extensions"),
		nil,
		nil,
	)
	if httpListResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, httpListResp)
		t.Fatalf(
			"HTTP list extensions status = %d, want %d; body=%s",
			httpListResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var httpList compozycontract.ExtensionsResponse
	decodeHTTPJSON(t, httpListResp, &httpList)

	var udsList compozycontract.ExtensionsResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, "/api/extensions", nil, &udsList); err != nil {
		t.Fatalf("UDS list extensions error = %v", err)
	}
	sortExtensionsByName(httpList.Extensions)
	sortExtensionsByName(udsList.Extensions)
	if !extensionsSemanticallyEqual(httpList.Extensions, udsList.Extensions) {
		t.Fatalf("HTTP extensions = %#v, want UDS parity %#v", httpList.Extensions, udsList.Extensions)
	}
	var cliList []compozycontract.ExtensionPayload
	if err := clients.CLI.RunJSONInDir(
		ctx,
		runtimeHarness.WorkspaceRoot,
		&cliList,
		"extension", "list", "-o", "json",
	); err != nil {
		t.Fatalf("CLI list extensions error = %v", err)
	}
	sortExtensionsByName(cliList)
	if !extensionsSemanticallyEqual(httpList.Extensions, cliList) {
		t.Fatalf("HTTP extensions = %#v, want CLI parity %#v", httpList.Extensions, cliList)
	}

	extensionName := installed.Name

	httpStatusResp := mustHTTPRequest(
		t,
		clients.HTTPClient,
		http.MethodGet,
		runtimeHarness.HTTPURL("/api/extensions/"+url.PathEscape(extensionName)),
		nil,
		nil,
	)
	if httpStatusResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, httpStatusResp)
		t.Fatalf("HTTP extension status = %d, want %d; body=%s", httpStatusResp.StatusCode, http.StatusOK, string(body))
	}
	var httpStatus compozycontract.ExtensionResponse
	decodeHTTPJSON(t, httpStatusResp, &httpStatus)

	var udsStatus compozycontract.ExtensionResponse
	if err := runtimeHarness.UDSJSON(
		ctx,
		http.MethodGet,
		"/api/extensions/"+url.PathEscape(extensionName),
		nil,
		&udsStatus,
	); err != nil {
		t.Fatalf("UDS extension status error = %v", err)
	}
	if !extensionSemanticallyEqual(httpStatus.Extension, udsStatus.Extension) {
		t.Fatalf("HTTP extension = %#v, want UDS parity %#v", httpStatus.Extension, udsStatus.Extension)
	}
	var cliStatus compozycontract.ExtensionPayload
	if err := clients.CLI.RunJSONInDir(
		ctx,
		runtimeHarness.WorkspaceRoot,
		&cliStatus,
		"extension", "status", extensionName, "-o", "json",
	); err != nil {
		t.Fatalf("CLI extension status error = %v", err)
	}
	if !extensionSemanticallyEqual(httpStatus.Extension, cliStatus) {
		t.Fatalf("HTTP extension = %#v, want CLI parity %#v", httpStatus.Extension, cliStatus)
	}

	inventoryPath := "/api/extensions/" + url.PathEscape(extensionName) + "/inventory"
	var httpInventory compozycontract.ExtensionInventoryPayload
	if err := runtimeHarness.HTTPJSON(ctx, http.MethodGet, inventoryPath, nil, &httpInventory); err != nil {
		t.Fatalf("HTTP extension inventory error = %v", err)
	}
	var udsInventory compozycontract.ExtensionInventoryPayload
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, inventoryPath, nil, &udsInventory); err != nil {
		t.Fatalf("UDS extension inventory error = %v", err)
	}
	if !reflect.DeepEqual(httpInventory, udsInventory) {
		t.Fatalf("HTTP extension inventory = %#v, want UDS parity %#v", httpInventory, udsInventory)
	}
	var cliInventory compozycontract.ExtensionInventoryPayload
	if err := clients.CLI.RunJSONInDir(
		ctx,
		runtimeHarness.WorkspaceRoot,
		&cliInventory,
		"extension", "inventory", extensionName, "-o", "json",
	); err != nil {
		t.Fatalf("CLI extension inventory error = %v", err)
	}
	if !reflect.DeepEqual(httpInventory, cliInventory) {
		t.Fatalf("HTTP extension inventory = %#v, want CLI parity %#v", httpInventory, cliInventory)
	}
	if httpInventory.Format != "agent-plugin" || len(httpInventory.Diagnostics) == 0 {
		t.Fatalf("portable inventory = %#v, want format and recorded diagnostics", httpInventory)
	}

	assertTransportErrorParity := func(method, path string) []byte {
		t.Helper()
		httpResponse := mustHTTPRequest(
			t, clients.HTTPClient, method, runtimeHarness.HTTPURL(path), nil, nil,
		)
		udsResponse := mustHTTPRequest(
			t, clients.UDSClient, method, runtimeHarness.UDSURL(path), nil, nil,
		)
		httpBody := readAndCloseHTTPBody(t, httpResponse)
		udsBody := readAndCloseHTTPBody(t, udsResponse)
		if httpResponse.StatusCode < http.StatusBadRequest {
			t.Fatalf("HTTP %s %s status = %d, want error; body=%s", method, path, httpResponse.StatusCode, httpBody)
		}
		if httpResponse.StatusCode != udsResponse.StatusCode || !reflect.DeepEqual(httpBody, udsBody) {
			t.Fatalf(
				"HTTP error = status %d body %s, want UDS parity status %d body %s",
				httpResponse.StatusCode,
				string(httpBody),
				udsResponse.StatusCode,
				string(udsBody),
			)
		}
		return httpBody
	}
	assertCLIErrorParity := func(want []byte, args ...string) {
		t.Helper()
		stdout, stderr, err := clients.CLI.RunInDir(ctx, runtimeHarness.WorkspaceRoot, args...)
		if err == nil {
			t.Fatalf("CLI %q error = nil, want failure", strings.Join(args, " "))
		}
		if strings.TrimSpace(stdout) != "" || strings.TrimSpace(stderr) != strings.TrimSpace(string(want)) {
			t.Fatalf(
				"CLI %q stdout=%q stderr=%q, want structured error %s",
				strings.Join(args, " "),
				stdout,
				stderr,
				string(want),
			)
		}
	}
	missingBody := assertTransportErrorParity(http.MethodGet, "/api/extensions/missing-portable-package")
	assertCLIErrorParity(
		missingBody,
		"extension", "status", "missing-portable-package", "-o", "json",
	)
	for _, legacy := range []string{"enable", "disable"} {
		legacyPath := "/api/extensions/" + url.PathEscape(extensionName) + "/" + legacy
		requests := []struct {
			transport string
			request   func() *http.Response
		}{
			{
				transport: "HTTP",
				request: func() *http.Response {
					return mustHTTPRequest(
						t,
						clients.HTTPClient,
						http.MethodPost,
						runtimeHarness.HTTPURL(legacyPath),
						nil,
						nil,
					)
				},
			},
			{
				transport: "UDS",
				request: func() *http.Response {
					return mustHTTPRequest(
						t,
						clients.UDSClient,
						http.MethodPost,
						runtimeHarness.UDSURL(legacyPath),
						nil,
						nil,
					)
				},
			},
		}
		for _, item := range requests {
			t.Run("Should reject "+item.transport+" legacy "+legacy, func(t *testing.T) {
				response := item.request()
				body := readAndCloseHTTPBody(t, response)
				if response.StatusCode != http.StatusNotFound {
					t.Fatalf(
						"%s legacy %s status = %d, want 404; body=%s",
						item.transport,
						legacy,
						response.StatusCode,
						body,
					)
				}
				var payload compozycontract.ErrorPayload
				if err := json.Unmarshal(body, &payload); err != nil || payload.Code != "route_not_found" {
					t.Fatalf(
						"%s legacy %s error body = %q (%v), want route_not_found",
						item.transport,
						legacy,
						body,
						err,
					)
				}
			})
		}
	}

	enablementPath := "/api/extensions/" + url.PathEscape(extensionName) + "/enablement"
	enablementRequest := compozycontract.SetExtensionEnablementRequest{Profile: "default", Enabled: false}
	var httpEnablement compozycontract.ExtensionEnablementPayload
	if err := runtimeHarness.HTTPJSON(
		ctx,
		http.MethodPut,
		enablementPath,
		enablementRequest,
		&httpEnablement,
	); err != nil {
		t.Fatalf("HTTP disable extension in profile error = %v", err)
	}
	var udsEnablement compozycontract.ExtensionEnablementPayload
	if err := runtimeHarness.UDSJSON(
		ctx,
		http.MethodPut,
		enablementPath,
		enablementRequest,
		&udsEnablement,
	); err != nil {
		t.Fatalf("UDS disable extension in profile error = %v", err)
	}
	if !reflect.DeepEqual(httpEnablement, udsEnablement) {
		t.Fatalf("HTTP enablement = %#v, want UDS parity %#v", httpEnablement, udsEnablement)
	}
	var cliEnablement compozycontract.ExtensionEnablementPayload
	if err := clients.CLI.RunJSONInDir(
		ctx,
		runtimeHarness.WorkspaceRoot,
		&cliEnablement,
		"extension", "disable", extensionName, "--profile", "default", "-o", "json",
	); err != nil {
		t.Fatalf("CLI disable extension in profile error = %v", err)
	}
	if !reflect.DeepEqual(httpEnablement, cliEnablement) {
		t.Fatalf("HTTP enablement = %#v, want CLI parity %#v", httpEnablement, cliEnablement)
	}
	if httpEnablement.Profile != "default" || httpEnablement.Enabled {
		t.Fatalf("profile enablement = %#v, want default disabled", httpEnablement)
	}

	logsPath := "/api/extensions/" + url.PathEscape(extensionName) + "/logs"
	httpLogsResp := mustHTTPRequest(
		t,
		clients.HTTPClient,
		http.MethodGet,
		runtimeHarness.HTTPURL(logsPath),
		nil,
		nil,
	)
	if httpLogsResp.StatusCode != http.StatusOK {
		body := readAndCloseHTTPBody(t, httpLogsResp)
		t.Fatalf(
			"HTTP extension logs status = %d, want %d; body=%s",
			httpLogsResp.StatusCode,
			http.StatusOK,
			string(body),
		)
	}
	var httpLogs compozycontract.ExtensionLogsResponse
	decodeHTTPJSON(t, httpLogsResp, &httpLogs)
	var udsLogs compozycontract.ExtensionLogsResponse
	if err := runtimeHarness.UDSJSON(ctx, http.MethodGet, logsPath, nil, &udsLogs); err != nil {
		t.Fatalf("UDS extension logs error = %v", err)
	}
	if strings.TrimSpace(httpLogs.StreamEpoch) == "" || !reflect.DeepEqual(httpLogs, udsLogs) {
		t.Fatalf("HTTP extension logs = %#v, want identified UDS parity %#v", httpLogs, udsLogs)
	}
	for _, entry := range httpLogs.Logs {
		if entry.StreamEpoch != httpLogs.StreamEpoch {
			t.Fatalf(
				"HTTP extension log epoch = %q, want snapshot epoch %q",
				entry.StreamEpoch,
				httpLogs.StreamEpoch,
			)
		}
	}
}

func TestHTTPInstallPortableManifestContract(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()

	runtimeHarness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		ConfigSeed: e2etest.ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Extensions.Trust.AllowUnverified = true
		}},
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	database, err := globaldb.OpenGlobalDB(ctx, runtimeHarness.HomePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := database.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	registry := extensionpkg.NewRegistry(database.DB())

	clientLayout := t.TempDir()
	if err := os.MkdirAll(filepath.Join(clientLayout, ".claude-plugin"), 0o700); err != nil {
		t.Fatalf("MkdirAll(.claude-plugin) error = %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(clientLayout, ".claude-plugin", "plugin.json"),
		[]byte(`{}`),
		0o600,
	); err != nil {
		t.Fatalf("WriteFile(.claude-plugin/plugin.json) error = %v", err)
	}
	notManifest := t.TempDir()
	unrelatedManifest := `{"$schema":"https://example.com/other/plugin.schema.json","name":"unrelated"}`
	if err := os.WriteFile(filepath.Join(notManifest, "plugin.json"), []byte(unrelatedManifest), 0o600); err != nil {
		t.Fatalf("WriteFile(plugin.json) error = %v", err)
	}

	for _, testCase := range []struct {
		name string
		path string
		code string
	}{
		{
			name: "Should reject a malformed client manifest",
			path: clientLayout,
			code: "extension_agent_plugin_manifest_invalid",
		},
		{
			name: "Should reject an unrelated directory",
			path: notManifest,
			code: "extension_agent_plugin_not_manifest",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			before, err := registry.List()
			if err != nil {
				t.Fatalf("ListExtensions(before) error = %v", err)
			}
			requestBody, err := json.Marshal(compozycontract.InstallExtensionRequest{
				Source:          compozycontract.InstallExtensionSourceLocalPath,
				Ref:             testCase.path,
				AllowUnverified: true,
			})
			if err != nil {
				t.Fatalf("json.Marshal(install request) error = %v", err)
			}
			response := mustHTTPRequest(
				t,
				runtimeHarness.HTTPClient,
				http.MethodPost,
				runtimeHarness.HTTPURL("/api/extensions"),
				requestBody,
				nil,
			)
			if response.StatusCode != http.StatusUnprocessableEntity {
				body := readAndCloseHTTPBody(t, response)
				t.Fatalf("HTTP install status = %d, want 422; body=%s", response.StatusCode, string(body))
			}
			if testCase.code == "extension_agent_plugin_manifest_invalid" {
				var payload compozycontract.ExtensionValidationErrorPayload
				decodeHTTPJSON(t, response, &payload)
				if payload.Diagnostic == nil || payload.Diagnostic.Code != testCase.code || len(payload.Issues) == 0 {
					t.Fatalf(
						"HTTP manifest validation error = %#v, want %q and validation issues",
						payload,
						testCase.code,
					)
				}
			} else {
				var payload compozycontract.ExtensionOperationErrorPayload
				decodeHTTPJSON(t, response, &payload)
				if payload.Code != testCase.code {
					t.Fatalf("HTTP install error code = %q, want %q", payload.Code, testCase.code)
				}
			}
			installed, err := registry.List()
			if err != nil {
				t.Fatalf("ListExtensions() error = %v", err)
			}
			if !reflect.DeepEqual(installed, before) {
				t.Fatalf("installed extensions = %#v, want registry unchanged from %#v", installed, before)
			}
		})
	}

	for _, layout := range []string{"claude-plugin", "codex-plugin", "cursor-plugin"} {
		t.Run("Should install a valid "+layout+" package with its recorded layout", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			directory := filepath.Join(root, "."+layout)
			if err := os.MkdirAll(directory, 0o700); err != nil {
				t.Fatal(err)
			}
			name := "client-" + layout
			manifest, err := json.Marshal(map[string]any{"name": name, "version": "1.0.0", "hooks": map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(directory, "plugin.json"), manifest, 0o600); err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(
				compozycontract.InstallExtensionRequest{
					Source:          compozycontract.InstallExtensionSourceLocalPath,
					Ref:             root,
					AllowUnverified: true,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			response := mustHTTPRequest(
				t,
				runtimeHarness.HTTPClient,
				http.MethodPost,
				runtimeHarness.HTTPURL("/api/extensions"),
				body,
				nil,
			)
			if response.StatusCode != http.StatusCreated {
				t.Fatalf("client install status = %d: %s", response.StatusCode, readAndCloseHTTPBody(t, response))
			}
			var payload compozycontract.ExtensionResponse
			decodeHTTPJSON(t, response, &payload)
			if payload.Extension.Name != name || payload.Extension.Layout != layout ||
				payload.Extension.Contents.Hooks != 0 {
				t.Fatalf("client payload = %#v", payload)
			}
			found := false
			for _, diagnostic := range payload.Extension.Diagnostics {
				if diagnostic.Code == "client_component_ignored" {
					found = true
				}
			}
			if !found {
				t.Fatalf("ignored hooks diagnostic missing: %#v", payload.Extension.Diagnostics)
			}
			installed, err := registry.Get(name)
			if err != nil {
				t.Fatal(err)
			}
			if installed.Provenance.Layout != layout {
				t.Fatalf("persisted layout = %q", installed.Provenance.Layout)
			}
		})
	}
}

func TestHTTPTransportLoopExecutionSurfaceMatchesDocumentedSpecOperations(t *testing.T) {
	t.Parallel()

	engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)))
	if got := apitest.RoutesFromEngine(engine.Routes(), isDocumentedHTTPTaskRoute); len(got) != 0 {
		t.Fatalf("HTTP retired task routes still registered: %v", got)
	}
	got := apitest.RoutesFromEngine(engine.Routes(), isDocumentedHTTPLoopExecutionOrSchedulerRoute)
	want := apitest.DocumentedRoutesForTransport(apispec.TransportHTTP, isDocumentedHTTPLoopExecutionOrSchedulerRoute)

	if !slices.Equal(got, want) {
		t.Fatalf("HTTP loop-execution routes = %v, want documented routes %v", got, want)
	}
}

func TestHTTPTransportProfileSurfaceMatchesDocumentedSpecOperations(t *testing.T) {
	t.Parallel()
	t.Run("Should match the documented profile surface", func(t *testing.T) {
		t.Parallel()
		engine := newTestRouter(t, newTestHandlers(t, &stubSessionManager{}, stubObserver{}, newTestHomePaths(t)))
		got := apitest.ProfileRoutesFromEngine(engine.Routes())
		want := apitest.DocumentedProfileRoutesForTransport(apispec.TransportHTTP)
		if !slices.Equal(got, want) {
			t.Fatalf("HTTP profile routes = %v, want documented profile routes %v", got, want)
		}
	})
}

func seedTransportWebhookTrigger(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
) (compozycontract.TriggerPayload, string) {
	t.Helper()

	state, err := harness.SeedAutomationFixtures(ctx, e2etest.AutomationFixtureSeed{
		Triggers: []compozycontract.CreateTriggerRequest{{
			Scope:              automationpkg.AutomationScopeGlobal,
			Name:               "deploy-review",
			AgentName:          transportAutomationAgent,
			Prompt:             `Review payload {{ index .Data "payload" }} for {{ index .Data "branch" }}`,
			Event:              "webhook",
			EndpointSlug:       "deploy-review",
			WebhookSecretValue: "shared-secret",
		}},
	})
	if err != nil {
		t.Fatalf("SeedAutomationFixtures() error = %v", err)
	}
	if got, want := len(state.Triggers), 1; got != want {
		t.Fatalf("len(state.Triggers) = %d, want %d", got, want)
	}

	endpoint, err := automationpkg.FormatWebhookEndpoint(
		state.Triggers[0].EndpointSlug,
		state.Triggers[0].WebhookID,
	)
	if err != nil {
		t.Fatalf("FormatWebhookEndpoint() error = %v", err)
	}
	return state.Triggers[0], endpoint
}

func waitForHTTPAutomationRun(
	t testing.TB,
	ctx context.Context,
	harness *e2etest.RuntimeHarness,
	runID string,
) compozycontract.RunPayload {
	t.Helper()

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	var (
		lastErr  error
		lastSeen string
	)
	for {
		var response compozycontract.RunResponse
		err := harness.HTTPJSON(waitCtx, http.MethodGet, "/api/automation/runs/"+url.PathEscape(runID), nil, &response)
		if err == nil && response.Run.ID == runID && response.Run.EndedAt != nil {
			return response.Run
		}
		lastErr = err
		lastSeen = response.Run.ID + " " + string(response.Run.Status)
		select {
		case <-waitCtx.Done():
			t.Fatalf(
				"waitForHTTPAutomationRun(%q) timed out: %v; last error=%v last run=%q",
				runID,
				waitCtx.Err(),
				lastErr,
				lastSeen,
			)
		case <-ticker.C:
		}
	}
}

func sortExtensionsByName(values []compozycontract.ExtensionPayload) {
	slices.SortFunc(values, func(left, right compozycontract.ExtensionPayload) int {
		switch {
		case left.Name < right.Name:
			return -1
		case left.Name > right.Name:
			return 1
		default:
			return 0
		}
	})
}

func extensionsSemanticallyEqual(left, right []compozycontract.ExtensionPayload) bool {
	return slices.EqualFunc(left, right, extensionSemanticallyEqual)
}

func extensionSemanticallyEqual(left, right compozycontract.ExtensionPayload) bool {
	left = normalizeExtensionPayload(left)
	right = normalizeExtensionPayload(right)
	return reflect.DeepEqual(left, right)
}

func normalizeExtensionPayload(value compozycontract.ExtensionPayload) compozycontract.ExtensionPayload {
	value.Capabilities = normalizeStrings(value.Capabilities)
	value.Permissions = normalizeStrings(value.Permissions)
	value.RequiresEnv = normalizeStrings(value.RequiresEnv)
	value.MissingEnv = normalizeStrings(value.MissingEnv)
	return value
}

func normalizeStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return append([]string(nil), values...)
}

func transportMockFixturePath(t testing.TB, name string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) failed")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "testutil", "acpmock", "testdata", name)
}

func writeTransportProviderOverrideConfig(
	t testing.TB,
	workspaceRoot string,
	providerName string,
	command string,
	includeProvider bool,
) {
	t.Helper()

	configDir := filepath.Join(workspaceRoot, compozyconfig.DirName)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatalf("os.MkdirAll(%q) error = %v", configDir, err)
	}

	configPath := filepath.Join(configDir, compozyconfig.ConfigName)
	tree, err := loadTransportProviderOverrideTree(configPath)
	if err != nil {
		t.Fatalf("load transport override config %q error = %v", configPath, err)
	}

	providerPath := []string{"providers", strings.TrimSpace(providerName)}
	if includeProvider {
		if tree.GetPath(providerPath) != nil {
			if err := tree.DeletePath(providerPath); err != nil {
				t.Fatalf("DeletePath(%v) error = %v", providerPath, err)
			}
		}
		tree.SetPath(append(providerPath, "command"), strings.TrimSpace(command))
		tree.SetPath(append(providerPath, "models", "default"), "transport-override-model")
		credentialSlot, err := tomltree.TreeFromMap(map[string]any{
			"name":       "api_key",
			"target_env": "TRANSPORT_OVERRIDE_API_KEY",
			"secret_ref": "env:TRANSPORT_OVERRIDE_API_KEY",
			"kind":       "api_key",
			"required":   false,
		})
		if err != nil {
			t.Fatalf("TreeFromMap(credential slot) error = %v", err)
		}
		tree.SetPath(append(providerPath, "credential_slots"), []*tomltree.Tree{credentialSlot})
	} else {
		if tree.GetPath(providerPath) != nil {
			if err := tree.DeletePath(providerPath); err != nil {
				t.Fatalf("DeletePath(%v) error = %v", providerPath, err)
			}
		}
		if providers, ok := tree.GetPath([]string{"providers"}).(*tomltree.Tree); ok && len(providers.Keys()) == 0 {
			if err := tree.Delete("providers"); err != nil {
				t.Fatalf("Delete(providers) error = %v", err)
			}
		}
	}

	rendered, err := tree.ToTomlString()
	if err != nil {
		t.Fatalf("ToTomlString(%q) error = %v", configPath, err)
	}
	if err := os.WriteFile(configPath, []byte(rendered), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", configPath, err)
	}
}

func loadTransportProviderOverrideTree(configPath string) (*tomltree.Tree, error) {
	contents, err := os.ReadFile(configPath)
	switch {
	case err == nil:
		if strings.TrimSpace(string(contents)) == "" {
			return tomltree.TreeFromMap(map[string]any{})
		}
		return tomltree.LoadBytes(contents)
	case errors.Is(err, os.ErrNotExist):
		return tomltree.TreeFromMap(map[string]any{})
	default:
		return nil, err
	}
}

func httpSSEContainsEvent(records []e2etest.SSEEvent, want string) bool {
	for _, record := range records {
		if record.Event == want {
			return true
		}
	}
	return false
}

type httpSessionEventContent struct {
	Type string `json:"type"`
}

func httpSessionEventsContainType(events []compozycontract.SessionEventPayload, want string) bool {
	for _, event := range events {
		var payload httpSessionEventContent
		if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
			continue
		}
		if payload.Type == want {
			return true
		}
	}
	return false
}

func isDocumentedHTTPTaskRoute(path string) bool {
	return strings.HasPrefix(path, "/api/tasks") ||
		strings.HasPrefix(path, "/api/task-runs") ||
		strings.HasPrefix(path, "/api/observe/tasks")
}

func isDocumentedHTTPLoopExecutionOrSchedulerRoute(path string) bool {
	return strings.HasPrefix(path, "/api/loop-executions") ||
		strings.HasPrefix(path, "/api/loop-nodes") ||
		strings.HasPrefix(path, "/api/scheduler") ||
		path == "/api/sessions/finished-summary"
}

func normalizeSpecRoutePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") && len(part) > 2 {
			parts[i] = ":" + part[1:len(part)-1]
		}
	}
	return strings.Join(parts, "/")
}

func TestMonthlyBudgetTransportParity(t *testing.T) {
	t.Parallel()
	t.Run("Should reserve monthly changes and global resume for the operator", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})
		clients, err := harness.TransportClients()
		if err != nil {
			t.Fatal(err)
		}
		db, err := globaldb.OpenGlobalDB(ctx, harness.HomePaths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().
			AdmitCreate(ctx, agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", CreatedByKind: "human", PermissionCeiling: "{}"}, 10)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/agent-instances/" + instance.ID
		const resume = "/api/agent-instances/monthly-budget/resume"
		agent := map[string]string{agentidentity.HeaderShellSession: "session"}
		both := func(method, path, body string, headers map[string]string, want int, fragment string) {
			t.Helper()
			a := mustHTTPRequest(t, clients.HTTPClient, method, harness.HTTPURL(path), []byte(body), headers)
			b := mustHTTPRequest(t, clients.UDSClient, method, harness.UDSURL(path), []byte(body), headers)
			left, right := readAndCloseHTTPBody(t, a), readAndCloseHTTPBody(t, b)
			if a.StatusCode != want || b.StatusCode != want || !reflect.DeepEqual(left, right) ||
				!strings.Contains(string(left), fragment) {
				t.Fatalf("%s %s HTTP %d %s UDS %d %s", method, path, a.StatusCode, left, b.StatusCode, right)
			}
		}
		both(http.MethodPatch, path, `{"monthly_budget":{"usd":20}}`, agent, 403, "person_only")
		both(http.MethodPatch, path, `{"monthly_budget":{"tokens":-1}}`, nil, 422, "non-negative")
		for _, transport := range []struct {
			client *http.Client
			target string
		}{{clients.HTTPClient, harness.HTTPURL(path)}, {clients.UDSClient, harness.UDSURL(path)}} {
			response := mustHTTPRequest(
				t,
				transport.client,
				http.MethodPatch,
				transport.target,
				[]byte(`{"monthly_budget":{"usd":20}}`),
				nil,
			)
			data := readAndCloseHTTPBody(t, response)
			var result compozycontract.AgentInstanceResponse
			if response.StatusCode != 200 || json.Unmarshal(data, &result) != nil ||
				result.Instance.MonthlyBudget == nil ||
				result.Instance.MonthlyBudget.USD != 20 ||
				result.Instance.DailyBudget != nil {
				t.Fatalf("monthly patch %d %s", response.StatusCode, data)
			}
		}
		now := time.Now()
		const settingsPath = "/api/settings/always-on"
		getSettings := mustHTTPRequest(t, clients.HTTPClient, http.MethodGet, harness.HTTPURL(settingsPath), nil, nil)
		settingsBody := readAndCloseHTTPBody(t, getSettings)
		var settings compozycontract.SettingsAlwaysOnResponse
		if getSettings.StatusCode != 200 || json.Unmarshal(settingsBody, &settings) != nil || settings.Revision == "" {
			t.Fatalf("monthly settings %d %s", getSettings.StatusCode, settingsBody)
		}
		change, err := json.Marshal(
			compozycontract.UpdateSettingsAlwaysOnRequest{
				ExpectedRevision: settings.Revision,
				Config:           compozycontract.SettingsAlwaysOnPatch{MonthlyTokenLimit: new(int64(100))},
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		patchSettings := mustHTTPRequest(
			t,
			clients.UDSClient,
			http.MethodPatch,
			harness.UDSURL(settingsPath),
			change,
			nil,
		)
		saved := readAndCloseHTTPBody(t, patchSettings)
		if patchSettings.StatusCode != 200 {
			t.Fatalf("change monthly settings %d %s", patchSettings.StatusCode, saved)
		}
		global, err := db.Instances().MonthlyBudget(ctx, store.DefaultProfileID, agentinstance.GlobalBudgetScope)
		if err != nil || global.Limits.Tokens != 100 {
			t.Fatalf("applied monthly limits %+v %v", global, err)
		}
		both(http.MethodGet, settingsPath, "", nil, 200, `"monthly_token_limit":100`)
		if _, err := db.DB().
			ExecContext(ctx, `INSERT INTO monthly_budget_state(profile_id,scope,month,paused_at) VALUES (?,?,?,?)`, store.DefaultProfileID, agentinstance.GlobalBudgetScope, agentinstance.BudgetMonth(now), now.UnixMicro()); err != nil {
			t.Fatal(err)
		}
		// A monthly pause keeps the session available to its operator.
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE agent_instances SET state='active' WHERE id=?`, instance.ID); err != nil {
			t.Fatal(err)
		}
		both(http.MethodPost, path+"/resume", "", agent, 403, "person_only")
		individual := mustHTTPRequest(t, clients.HTTPClient, http.MethodPost, harness.HTTPURL(path+"/resume"), nil, nil)
		data := readAndCloseHTTPBody(t, individual)
		var result compozycontract.AgentInstanceResponse
		if individual.StatusCode != 200 || json.Unmarshal(data, &result) != nil ||
			result.Instance.MonthlyBudget == nil ||
			!result.Instance.MonthlyBudget.Resumed ||
			result.Instance.GlobalMonthlyBudget == nil ||
			!result.Instance.GlobalMonthlyBudget.Paused {
			t.Fatalf("individual monthly resume %d %s", individual.StatusCode, data)
		}

		both(http.MethodPost, resume, "", agent, 403, "person_only")
		both(http.MethodPost, resume, "", nil, 200, `"resumed":true`)
		state, err := db.Instances().MonthlyBudget(ctx, store.DefaultProfileID, agentinstance.GlobalBudgetScope)
		if err != nil || state.Paused || !state.Resumed {
			t.Fatalf("monthly status %+v %v", state, err)
		}
	})
}

type autonomyParity struct {
	t *testing.T
	h *e2etest.RuntimeHarness
}

func (p autonomyParity) call(transport, method, path, body string, headers map[string]string, want int) []byte {
	p.t.Helper()
	client, target := p.h.HTTPClient, p.h.HTTPURL(path)
	if transport == "uds" {
		client, target = p.h.UDSClient, p.h.UDSURL(path)
	}
	res := mustHTTPRequest(p.t, client, method, target, []byte(body), headers)
	data := readAndCloseHTTPBody(p.t, res)
	if res.StatusCode != want {
		p.t.Fatalf("%s %s %s: got %d %s, want %d", transport, method, path, res.StatusCode, data, want)
	}
	return data
}

func (p autonomyParity) both(
	method, path, body string,
	headers map[string]string,
	want int,
	fragments ...string,
) []byte {
	p.t.Helper()
	left := p.call("http", method, path, body, headers, want)
	right := p.call("uds", method, path, body, headers, want)
	if !reflect.DeepEqual(left, right) {
		p.t.Fatalf("%s %s: HTTP %s, UDS %s", method, path, left, right)
	}
	for _, fragment := range fragments {
		if !strings.Contains(string(left), fragment) {
			p.t.Fatalf("%s %s: missing %q in %s", method, path, fragment, left)
		}
	}
	return left
}

func TestAlwaysOnInstanceTransportParity(t *testing.T) {
	acpmock.RequireDriver(t)
	t.Parallel()
	ctx := t.Context()
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  transportMockFixturePath(t, "permission_env_fixture.json"),
			FixtureAgent: "approver", AgentName: transportApprovalAgentName,
		}},
	})
	active, err := h.CreateSession(
		ctx,
		compozycontract.CreateSessionRequest{AgentName: transportApprovalAgentName, WorkspacePath: h.WorkspaceRoot},
	)
	if err != nil {
		t.Fatal(err)
	}
	active = waitForHTTPTransportSessionActive(t, ctx, h, active)
	db, err := globaldb.OpenGlobalDB(ctx, h.HomePaths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	instance, err := db.Instances().Adopt(ctx, agentinstance.Instance{
		ProfileID: store.DefaultProfileID, WorkspaceID: h.WorkspaceID, AgentName: transportApprovalAgentName,
		CreatedByKind: "human", PermissionCeiling: "{}",
	}, active.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	root := "/api/agent-instances/" + instance.ID
	agent := map[string]string{
		agentidentity.HeaderSessionID: active.ID,
		agentidentity.HeaderAgent:     transportApprovalAgentName,
	}
	shell := map[string]string{agentidentity.HeaderShellSession: active.ID}

	t.Run("Should keep daily limits and operator pauses under operator control", func(t *testing.T) {
		p := autonomyParity{t, h}
		for _, caller := range []map[string]string{agent, shell} {
			p.both("PATCH", root, `{"daily_budget":{"tokens":5}}`, caller, 403, "agent_instance_forbidden")
			p.both("PATCH", root, `{"daily_budget":{}}`, caller, 403, "agent_instance_forbidden")
		}
		for _, reason := range []string{"manual", "daily_budget", "daily_budget_recovery"} {
			paused, err := db.Instances().Pause(ctx, instance.ID, reason)
			if err != nil || !paused.Changed {
				t.Fatalf("pause for %s: %+v %v", reason, paused, err)
			}
			for _, caller := range []map[string]string{agent, shell} {
				p.both("POST", root+"/resume", "", caller, 403, "agent_instance_forbidden")
			}
			current, err := db.Instances().Get(ctx, instance.ID)
			if err != nil || current.State != "paused" || current.PauseReason != reason {
				t.Fatalf("pause for %s changed: %+v %v", reason, current, err)
			}
			if _, err := db.Instances().Resume(ctx, instance.ID, 10, true); err != nil {
				t.Fatal(err)
			}
		}
	})

	t.Run("Should protect operator settings before a write", func(t *testing.T) {
		p := autonomyParity{t, h}
		seen := "/api/workspaces/" + h.WorkspaceID + "/sessions/" + active.ID + "/notices/seen"
		const receipt = `{"notice_id":"report:fixture"}`
		for _, tc := range []struct{ method, path, body string }{
			{"POST", seen, receipt},
			{"PATCH", "/api/settings/roles", `{"config":{"action_review":{"enabled":false}}}`},
			{"GET", "/api/settings/always-on", ""},
			{"PATCH", "/api/settings/always-on", `{"config":{"auto_accept_per_day":1}}`},
			{"PUT", root + "/always-ask", `{"subject":"command:git push"}`},
			{"DELETE", root + "/always-ask", `{"subject":"command:git push"}`},
			{"POST", root + "/away", `{"items":[]}`},
			{"POST", root + "/proposal-kinds/inspect/release", ""},
			{"PATCH", root, `{"auto_memory_enabled":false}`},
			{"PATCH", root, `{"follow_ups_enabled":false}`},
		} {
			p.both(tc.method, tc.path, tc.body, shell, 403, `"code":"person_only"`)
			p.both(tc.method, tc.path, tc.body, agent, 403, `"code":"person_only"`)
		}
		p.both("POST", seen, receipt, nil, 204)
		p.both("GET", root+"/always-ask", "", agent, 200, `"subjects":[]`)
		p.both("GET", root+"/decisions", "", agent, 200, `"decisions":`)
		p.both("PATCH", root, `{"auto_memory_enabled":true,"follow_ups_enabled":true}`, nil, 422, "exactly one")
		for _, key := range []string{"follow_ups_enabled", "auto_memory_enabled"} {
			for _, transport := range []string{"http", "uds"} {
				value := "false"
				if transport == "uds" {
					value = "true"
				}
				field := `"` + key + `":` + value
				data := p.call(transport, "PATCH", root, "{"+field+"}", nil, 200)
				if !strings.Contains(string(data), field) {
					t.Fatalf("%s setting: %s", transport, data)
				}
				p.both("GET", root, "", nil, 200, field)
			}
		}
	})

	t.Run("Should omit held text from the agent response", func(t *testing.T) {
		p := autonomyParity{t, h}
		item, created, err := db.Instances().HoldContent(ctx, contentscan.Item{
			InstanceID:      instance.ID,
			Source:          "mail",
			SourceRef:       "parity",
			Rule:            "override",
			ContentRedacted: "private preview",
		})
		if err != nil || !created {
			t.Fatalf("hold: %t %v", created, err)
		}
		path := root + "/suspicious-content"
		p.both("GET", path, "", nil, 200, item.ID, "private preview")
		data := p.both("GET", path, "", agent, 200, item.ID)
		if strings.Contains(string(data), "content_redacted") || strings.Contains(string(data), "private preview") {
			t.Fatalf("agent received held text: %s", data)
		}
	})

	t.Run("Should preserve follow-up state and restrict dismissal", func(t *testing.T) {
		p := autonomyParity{t, h}
		path := root + "/follow-ups"
		p.both("GET", path+"?state=invalid", "", agent, 400)
		p.both("POST", path, `{"title":""}`, agent, 400)
		var previous compozycontract.FollowUpResponse
		for _, transport := range []string{"http", "uds"} {
			raw := p.call(transport, "POST", path, `{"title":"Confirm delivery","owner":"agent"}`, agent, 201)
			var created compozycontract.FollowUpResponse
			if err := json.Unmarshal(
				raw,
				&created,
			); err != nil || created.FollowUp.ID == "" || created.FollowUp.InstanceID != instance.ID ||
				created.FollowUp.State != "open" ||
				created.FollowUp.Title != "Confirm delivery" {
				t.Fatalf("create: %s %v", raw, err)
			}
			id := created.FollowUp.ID
			created.FollowUp.ID = ""
			if transport == "uds" && !reflect.DeepEqual(created, previous) {
				t.Fatalf("different follow-ups: %+v / %+v", created, previous)
			}
			previous = created
			item := path + "/" + id
			p.both("GET", path+"?state=open", "", shell, 200, id)
			p.both("GET", path+"?state=open", "", agent, 200, id)
			p.both("PATCH", item, `{"state":"dismissed"}`, agent, 403, "person_only")
			p.both("PATCH", item, `{"state":"dismissed"}`, shell, 403, "person_only")
			for _, caller := range []map[string]string{agent, shell} {
				p.both("PATCH", item, `{"state":"done"}`, caller, 400, `"code":"follow_up_evidence_required"`)
			}
			p.both("GET", path+"?state=open", "", agent, 200, id)
			p.both("PATCH", item, `{"state":"snoozed"}`, agent, 400)
			raw = p.call(transport, "PATCH", item, `{"due_at":"2099-02-01T09:00:00Z"}`, agent, 200)
			if !strings.Contains(string(raw), "2099-02-01") {
				t.Fatalf("date: %s", raw)
			}
			p.both("GET", path, "", nil, 200, id, "2099-02-01")
			raw = p.call(
				transport,
				"PATCH",
				item,
				`{"state":"snoozed","snoozed_until":"2099-02-02T09:00:00Z"}`,
				agent,
				200,
			)
			if !strings.Contains(string(raw), `"state":"snoozed"`) {
				t.Fatalf("snooze: %s", raw)
			}
			p.both("GET", path+"?state=snoozed", "", agent, 200, id)
			raw = p.call(transport, "PATCH", item, `{"state":"dismissed"}`, nil, 200)
			if !strings.Contains(string(raw), `"state":"dismissed"`) {
				t.Fatalf("dismiss: %s", raw)
			}
			p.both("GET", path+"?state=dismissed", "", nil, 200, id)
			p.both("PATCH", item, `{"state":"done"}`, nil, 409)
			raw = p.call(transport, "POST", path, `{"title":"Send the receipt"}`, nil, 201)
			var receipt compozycontract.FollowUpResponse
			if err := json.Unmarshal(raw, &receipt); err != nil || receipt.FollowUp.ID == "" {
				t.Fatalf("receipt: %s %v", raw, err)
			}
			raw = p.call(
				transport,
				"PATCH",
				path+"/"+receipt.FollowUp.ID,
				`{"state":"done","evidence":"Sent receipt 42"}`,
				agent,
				200,
			)
			if !strings.Contains(string(raw), `"state":"done"`) {
				t.Fatalf("complete: %s", raw)
			}
			p.both("GET", path+"?state=done", "", nil, 200, receipt.FollowUp.ID, "Sent receipt 42")
			raw = p.call(transport, "POST", path, `{"title":"Budget","expects":"approval"}`, agent, 201)
			var approval compozycontract.FollowUpResponse
			if err := json.Unmarshal(raw, &approval); err != nil || approval.FollowUp.Expects != "approval" {
				t.Fatalf("approval: %s %v", raw, err)
			}
			target := path + "/" + approval.FollowUp.ID
			for _, fields := range []string{`{"expects":"reply"}`, `{"expects":"item","clear_due":true}`,
				`{"state":"done","evidence":"ok"}`} {
				for _, caller := range []map[string]string{agent, shell} {
					p.both("PATCH", target, fields, caller, 403, `"code":"follow_up_needs_person"`)
				}
			}
			p.both("PATCH", target, `{"expects":"reply"}`, nil, 200, `"expects":"reply"`)
		}
	})

	t.Run("Should count each displayed proposal once and release its kind", func(t *testing.T) {
		p := autonomyParity{t, h}
		path := root + "/proposal-kinds"
		p.both("POST", path+"/missing/release", "", nil, 404, "report_not_found")
		for _, transport := range []string{"http", "uds"} {
			// An explicit visit advances the cursor. Displaying a proposal must preserve it.
			visit := p.call(transport, "POST", root+"/away", "", nil, 200)
			var cursor compozycontract.AgentInstanceSeenResponse
			if err := json.Unmarshal(visit, &cursor); err != nil || cursor.LastSeenAt.IsZero() {
				t.Fatalf("visit: %s %v", visit, err)
			}
			report, err := db.InstanceReports().AppendReport(ctx, instance.ID, agentinstance.ReportInput{
				Kind:      "proposal",
				SourceKey: "occ:" + transport,
				Payload: []byte(
					`{"proposals":[{"title":"Review","body":"Inspect","kind":"` + transport + `","item_keys":["` + transport + `"]}]}`,
				),
			})
			if err != nil {
				t.Fatal(err)
			}
			body := `{"items":[{"report_id":"` + report.ID + `","proposal_index":0}]}`
			p.both("POST", root+"/away", strings.Replace(body, `"proposal_index":0`, `"proposal_index":4`, 1), nil, 422)
			for range 2 {
				raw := p.call(transport, "POST", root+"/away", body, nil, 200)
				var seen compozycontract.AgentInstanceSeenResponse
				if err := json.Unmarshal(raw, &seen); err != nil || !seen.LastSeenAt.Equal(cursor.LastSeenAt) {
					t.Fatalf("impression: %s, want visit %s, error %v", raw, visit, err)
				}
			}
			p.both("GET", path, "", agent, 200, `"kind":"`+transport+`"`, `"seen":1`,
				`"ignored":0`, `"notices_today":`, `"notices_per_day":6`)
			raw := p.call(transport, "POST", path+"/"+transport+"/release", "", nil, 200)
			var response compozycontract.AgentInstanceProposalKindsResponse
			if err := json.Unmarshal(
				raw,
				&response,
			); err != nil ||
				!slices.ContainsFunc(response.Kinds, func(kind agentinstance.ProposalKind) bool {
					return kind.Kind == transport && kind.Seen == 1 && kind.ReleasedAt != nil && kind.HeldUntil == nil
				}) {
				t.Fatalf("release: %s %v", raw, err)
			}
			p.both("GET", path, "", nil, 200, "released_at")
		}
	})
}

func TestAlwaysOnMemoryTransportParity(t *testing.T) {
	t.Parallel()
	home := e2etest.NewHomePaths(t)
	dir := filepath.Join(home.AgentsDir, "parity-memory")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "AGENT.md"),
		[]byte("---\nname: parity-memory\nkind: always_on\n---\nReview deliveries.\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	h := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{HomePaths: home})
	p := autonomyParity{t, h}
	const path = "/api/agents/parity-memory/memory"
	const entries = path + "/entries"
	const edit = `{"text":"Review the release"}`
	p.both("GET", path+"/archive", "", nil, 200, `"entries":[]`)
	for _, transport := range []string{"http", "uds"} {
		p.call(transport, "POST", entries, `{"text":"Review the build for `+transport+`"}`, nil, 200)
		raw := p.both("GET", path, "", nil, 200, "Review the build", `"learned":false`)
		var doc compozycontract.AgentMemoryDocument
		if err := json.Unmarshal(raw, &doc); err != nil || len(doc.Entries) != 1 || doc.Entries[0].EntryDigest == "" {
			t.Fatalf("read: %s %v", raw, err)
		}
		var history compozycontract.AgentMemoryChangesResponse
		raw = p.both("GET", path+"/changes", "", nil, 200, `"kind":"add"`)
		if err := json.Unmarshal(raw, &history); err != nil || len(history.Changes) == 0 {
			t.Fatalf("changes: %s, %v", raw, err)
		}
		undo := path + "/changes/" + history.Changes[0].ID + "/undo"
		old := entries + "/" + doc.Entries[0].EntryDigest
		for _, header := range []string{agentidentity.HeaderSessionID, agentidentity.HeaderShellSession} {
			agent := map[string]string{header: "caller"}
			p.both("POST", undo, "", agent, 403, "person_only")
			p.both("PATCH", old, edit, agent, 403, "person_only")
			p.both("DELETE", old, "", agent, 403, "person_only")
		}
		raw = p.call(transport, "PATCH", old, edit, nil, 200)
		var updated compozycontract.AgentMemoryDocument
		if err := json.Unmarshal(raw, &updated); err != nil || len(updated.Entries) != 1 ||
			updated.Entries[0].EntryDigest == "" || updated.Entries[0].EntryDigest == doc.Entries[0].EntryDigest ||
			!strings.Contains(updated.Entries[0].Text, "Review the release") {
			t.Fatalf("edit: %s %v", raw, err)
		}
		p.both("POST", undo, "", nil, 409, "memory_changed_again")
		p.both("PATCH", old, edit, nil, 409, "agent_memory_conflict")
		p.both("DELETE", old, "", nil, 409, "agent_memory_conflict")
		p.both("GET", path, "", nil, 200, updated.Entries[0].EntryDigest, "Review the release")
		raw = p.call(transport, "DELETE", entries+"/"+updated.Entries[0].EntryDigest, "", nil, 200)
		if !strings.Contains(string(raw), `"entries":[]`) {
			t.Fatalf("forget: %s", raw)
		}
		p.both("GET", path, "", nil, 200, `"entries":[]`)
		p.both("GET", path+"/archive", "", nil, 200, `"entries":[]`)
	}
	db, err := globaldb.OpenGlobalDB(t.Context(), home.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	memory := agentmemory.NewStore(home.HomeDir)
	memory.BindLedger(db.Instances())
	key := agentmemory.Key{ProfileID: store.DefaultProfileID, Origin: "user", Agent: "parity-memory"}
	now := time.Now().UTC()
	learning := agentmemory.Learning{
		Action: "add",
		Text:   "Use the preview environment",
		Quote:  "Use the preview environment",
		TurnID: "turn-parity",
		Until:  now.AddDate(0, 0, 1).Format(time.DateOnly),
	}
	if err := memory.Learn(key, now, "session-parity", learning.Quote, learning, true); err != nil {
		t.Fatal(err)
	}
	source := []string{
		"Use the preview environment",
		`"learned":true`,
		`"session_id":"session-parity"`,
		`"turn_id":"turn-parity"`,
	}
	p.both("GET", path, "", nil, 200, source...)
	if err := memory.ArchiveExpired(key, now.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	p.both("GET", path, "", nil, 200, `"entries":[]`)
	p.both("GET", path+"/archive", "", nil, 200, source...)
}

func TestAlwaysOnRoleUpdateTransportParity(t *testing.T) {
	t.Parallel()
	p := autonomyParity{t, e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{})}
	const path = "/api/settings/roles"
	p.both("PATCH", path, "{}", nil, 400, "roles.config is required")
	p.both("PATCH", "/api/settings/always-on", `{"config":{"approval_timeout":"never"}}`, nil, 400, "approval_timeout")
	read := func() compozycontract.SettingsRolesResponse {
		t.Helper()
		raw := p.both("GET", path, "", nil, 200, "action_review", "background")
		var roles compozycontract.SettingsRolesResponse
		if err := json.Unmarshal(
			raw,
			&roles,
		); err != nil || roles.Revision == "" || roles.Config.ActionReview == nil ||
			roles.Config.Background == nil {
			t.Fatalf("read roles: %s %v", raw, err)
		}
		return roles
	}
	roles := read()
	for _, transport := range []string{"http", "uds"} {
		roles.Config.ActionReview.Enabled = !roles.Config.ActionReview.Enabled
		roles.Config.Background.Enabled = !roles.Config.Background.Enabled
		body, err := json.Marshal(
			compozycontract.UpdateSettingsRolesRequest{ExpectedRevision: roles.Revision, Config: roles.Config},
		)
		if err != nil {
			t.Fatal(err)
		}
		raw := p.call(transport, "PATCH", path, string(body), nil, 200)
		var applied compozycontract.SettingsApplyResponse
		if err := json.Unmarshal(
			raw,
			&applied,
		); err != nil || applied.Revision == "" ||
			applied.Revision == roles.Revision {
			t.Fatalf("%s roles: %s %v", transport, raw, err)
		}
		current := read()
		if current.Revision != applied.Revision || !reflect.DeepEqual(roles.Config, current.Config) {
			t.Fatalf("saved roles: %+v, want %+v", current, roles)
		}
		roles = current
	}
}
