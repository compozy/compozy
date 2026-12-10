package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	compozycontract "github.com/compozy/compozy/internal/api/contract"
	coreapi "github.com/compozy/compozy/internal/api/core"
	automationpkg "github.com/compozy/compozy/internal/automation"
)

func TestSeedAutomationFixturesRegistersDefinitionsWithoutHiddenDefaults(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 16, 18, 0, 0, 0, time.UTC)

	var seenJobRequest compozycontract.CreateJobRequest
	var seenTriggerRequest compozycontract.CreateTriggerRequest

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/automation/jobs":
			if err := json.NewDecoder(r.Body).Decode(&seenJobRequest); err != nil {
				t.Fatalf("Decode(job request) error = %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, compozycontract.JobResponse{
				Job: compozycontract.JobPayload{
					ID:          "job-1",
					Scope:       seenJobRequest.Scope,
					Name:        seenJobRequest.Name,
					AgentName:   seenJobRequest.AgentName,
					WorkspaceID: seenJobRequest.WorkspaceID,
					Prompt:      seenJobRequest.Prompt,
					Schedule:    &seenJobRequest.Schedule,
					Enabled:     true,
					Retry:       automationpkg.DefaultRetryConfig(),
					FireLimit:   automationpkg.DefaultFireLimitConfig(),
					Source:      automationpkg.JobSourceDynamic,
					CreatedAt:   now,
					UpdatedAt:   now,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/automation/triggers":
			if err := json.NewDecoder(r.Body).Decode(&seenTriggerRequest); err != nil {
				t.Fatalf("Decode(trigger request) error = %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, compozycontract.TriggerResponse{
				Trigger: compozycontract.TriggerPayload{
					ID:           "trg-1",
					Scope:        seenTriggerRequest.Scope,
					Name:         seenTriggerRequest.Name,
					AgentName:    seenTriggerRequest.AgentName,
					WorkspaceID:  seenTriggerRequest.WorkspaceID,
					Prompt:       seenTriggerRequest.Prompt,
					Event:        seenTriggerRequest.Event,
					Filter:       seenTriggerRequest.Filter,
					Enabled:      true,
					Retry:        automationpkg.DefaultRetryConfig(),
					FireLimit:    automationpkg.DefaultFireLimitConfig(),
					Source:       automationpkg.JobSourceDynamic,
					WebhookID:    "wbh_deploy-review",
					EndpointSlug: seenTriggerRequest.EndpointSlug,
					CreatedAt:    now,
					UpdatedAt:    now,
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	harness := &RuntimeHarness{
		UDSBaseURL: server.URL,
		UDSClient:  server.Client(),
	}

	seed := AutomationFixtureSeed{
		Jobs: []compozycontract.CreateJobRequest{{
			Scope:       automationpkg.AutomationScopeWorkspace,
			Name:        "triage-deploy",
			AgentName:   "mock-automation-runner",
			WorkspaceID: "ws-1",
			Prompt:      "Investigate deployment drift.",
			Schedule: automationpkg.ScheduleSpec{
				Mode:     automationpkg.ScheduleModeEvery,
				Interval: "1h",
			},
		}},
		Triggers: []compozycontract.CreateTriggerRequest{{
			Scope:              automationpkg.AutomationScopeWorkspace,
			WorkspaceID:        "ws-1",
			Name:               "deploy-review",
			AgentName:          "mock-automation-runner",
			Prompt:             `Review payload {{ index .Data "payload" }} for {{ index .Data "branch" }}`,
			Event:              "webhook",
			EndpointSlug:       "deploy-review",
			WebhookSecretValue: "shared-secret",
			Filter: map[string]string{
				"data.branch": "main",
			},
		}},
	}

	created, err := harness.SeedAutomationFixtures(t.Context(), seed)
	if err != nil {
		t.Fatalf("SeedAutomationFixtures() error = %v", err)
	}

	if got, want := len(created.Jobs), 1; got != want {
		t.Fatalf("len(created.Jobs) = %d, want %d", got, want)
	}
	if got, want := len(created.Triggers), 1; got != want {
		t.Fatalf("len(created.Triggers) = %d, want %d", got, want)
	}

	if got, want := seenJobRequest.AgentName, "mock-automation-runner"; got != want {
		t.Fatalf("seenJobRequest.AgentName = %q, want %q", got, want)
	}
	if got, want := seenJobRequest.WorkspaceID, "ws-1"; got != want {
		t.Fatalf("seenJobRequest.WorkspaceID = %q, want %q", got, want)
	}
	if got, want := seenTriggerRequest.WebhookSecretValue, "shared-secret"; got != want {
		t.Fatalf("seenTriggerRequest.WebhookSecretValue = %q, want %q", got, want)
	}
	if got, want := seenTriggerRequest.Filter["data.branch"], "main"; got != want {
		t.Fatalf("seenTriggerRequest.Filter[data.branch] = %q, want %q", got, want)
	}

	if got, want := created.Triggers[0].EndpointSlug, "deploy-review"; got != want {
		t.Fatalf("created.Triggers[0].EndpointSlug = %q, want %q", got, want)
	}
}

func TestAutomationHelpersUseExpectedPublicSurfaces(t *testing.T) {
	t.Parallel()

	webhookTime := time.Date(2026, 4, 16, 19, 45, 0, 0, time.UTC)
	webhookPayload := []byte(`{"payload":"deploy"}`)
	expectedSignature, err := automationpkg.SignWebhookPayload("shared-secret", webhookTime, webhookPayload)
	if err != nil {
		t.Fatalf("SignWebhookPayload() error = %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/automation/jobs/job-1/trigger":
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, compozycontract.RunResponse{
				Run: compozycontract.RunPayload{
					ID:        "run-1",
					JobID:     "job-1",
					SessionID: "sess-1",
					Status:    automationpkg.RunCompleted,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/automation/runs":
			if got, want := r.URL.RawQuery, "status=completed"; got != want {
				t.Fatalf("automation runs query = %q, want %q", got, want)
			}
			writeJSON(w, compozycontract.RunsResponse{
				Runs: []compozycontract.RunPayload{{
					ID:        "run-1",
					SessionID: "sess-1",
					Status:    automationpkg.RunCompleted,
				}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/automation/runs/run-1":
			writeJSON(w, compozycontract.RunResponse{
				Run: compozycontract.RunPayload{
					ID:        "run-1",
					SessionID: "sess-1",
					Status:    automationpkg.RunCompleted,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/webhooks/global/deploy-hook":
			if got, want := r.Header.Get(
				coreapi.WebhookTimestampHeader,
			), webhookTime.Format(
				time.RFC3339,
			); got != want {
				t.Fatalf("global webhook timestamp = %q, want %q", got, want)
			}
			if got, want := r.Header.Get(coreapi.WebhookSignatureHeader), expectedSignature; got != want {
				t.Fatalf("global webhook signature = %q, want %q", got, want)
			}
			if got, want := r.Header.Get(coreapi.WebhookDeliveryIDHeader), "delivery-1"; got != want {
				t.Fatalf("global webhook delivery id = %q, want %q", got, want)
			}
			if got, want := r.Header.Get("Content-Type"), "application/json"; got != want {
				t.Fatalf("global webhook content type = %q, want %q", got, want)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("io.ReadAll(global webhook body) error = %v", err)
			}
			if got, want := string(body), string(webhookPayload); got != want {
				t.Fatalf("global webhook body = %q, want %q", got, want)
			}
			writeJSON(w, compozycontract.WebhookDeliveryResponse{
				Result: compozycontract.WebhookDeliveryPayload{
					Matched: 1,
					Runs: []compozycontract.RunPayload{{
						ID:        "run-1",
						SessionID: "sess-1",
						Status:    automationpkg.RunCompleted,
					}},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/webhooks/workspaces/ws-1/deploy-hook":
			if got, want := r.Header.Get(coreapi.WebhookDeliveryIDHeader), "delivery-2"; got != want {
				t.Fatalf("workspace webhook delivery id = %q, want %q", got, want)
			}
			writeJSON(w, compozycontract.WebhookDeliveryResponse{
				Result: compozycontract.WebhookDeliveryPayload{
					Matched: 1,
					Runs: []compozycontract.RunPayload{{
						ID:        "run-2",
						SessionID: "sess-2",
						Status:    automationpkg.RunCompleted,
					}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	harness := &RuntimeHarness{
		UDSBaseURL:  server.URL,
		UDSClient:   server.Client(),
		HTTPBaseURL: server.URL,
		HTTPClient:  server.Client(),
	}

	run, err := harness.TriggerAutomationJob(t.Context(), "job-1")
	if err != nil {
		t.Fatalf("TriggerAutomationJob() error = %v", err)
	}
	if got, want := run.SessionID, "sess-1"; got != want {
		t.Fatalf("run.SessionID = %q, want %q", got, want)
	}

	runs, err := harness.ListAutomationRuns(t.Context(), url.Values{"status": {"completed"}})
	if err != nil {
		t.Fatalf("ListAutomationRuns() error = %v", err)
	}
	if got, want := len(runs), 1; got != want {
		t.Fatalf("len(runs) = %d, want %d", got, want)
	}

	storedRun, err := harness.GetAutomationRun(t.Context(), "run-1")
	if err != nil {
		t.Fatalf("GetAutomationRun() error = %v", err)
	}
	if got, want := storedRun.SessionID, "sess-1"; got != want {
		t.Fatalf("storedRun.SessionID = %q, want %q", got, want)
	}

	globalDelivery, err := harness.DeliverGlobalWebhook(
		t.Context(),
		"deploy-hook",
		"shared-secret",
		webhookPayload,
		"delivery-1",
		webhookTime,
	)
	if err != nil {
		t.Fatalf("DeliverGlobalWebhook() error = %v", err)
	}
	if got, want := len(globalDelivery.Runs), 1; got != want {
		t.Fatalf("len(globalDelivery.Runs) = %d, want %d", got, want)
	}

	workspaceDelivery, err := harness.DeliverWorkspaceWebhook(
		t.Context(),
		"ws-1",
		"deploy-hook",
		"shared-secret",
		webhookPayload,
		"delivery-2",
		webhookTime,
	)
	if err != nil {
		t.Fatalf("DeliverWorkspaceWebhook() error = %v", err)
	}
	if got, want := workspaceDelivery.Runs[0].ID, "run-2"; got != want {
		t.Fatalf("workspaceDelivery.Runs[0].ID = %q, want %q", got, want)
	}
}

func TestDeliverWebhookRejectsMissingRequiredFields(t *testing.T) {
	t.Parallel()

	harness := &RuntimeHarness{}
	payload := []byte(`{"payload":"deploy"}`)
	now := time.Now().UTC()

	tests := []struct {
		name       string
		secret     string
		payload    []byte
		deliveryID string
		timestamp  time.Time
		wantErr    string
	}{
		{
			name:       "missing secret",
			payload:    payload,
			deliveryID: "delivery-1",
			timestamp:  now,
			wantErr:    "webhook secret is required",
		},
		{
			name:       "missing payload",
			secret:     "shared-secret",
			deliveryID: "delivery-1",
			timestamp:  now,
			wantErr:    "webhook payload is required",
		},
		{
			name:      "missing delivery id",
			secret:    "shared-secret",
			payload:   payload,
			timestamp: now,
			wantErr:   "webhook delivery id is required",
		},
		{
			name:       "missing timestamp",
			secret:     "shared-secret",
			payload:    payload,
			deliveryID: "delivery-1",
			wantErr:    "webhook timestamp is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := harness.deliverWebhook(
				t.Context(),
				"/api/webhooks/global/deploy-hook",
				tt.secret,
				tt.payload,
				tt.deliveryID,
				tt.timestamp,
			)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("deliverWebhook() error = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}
