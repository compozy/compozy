package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	compozycontract "github.com/compozy/compozy/internal/api/contract"
	coreapi "github.com/compozy/compozy/internal/api/core"
	automationpkg "github.com/compozy/compozy/internal/automation"
)

// AutomationFixtureSeed describes one batch of automation definitions seeded
// through the live daemon operator surface.
type AutomationFixtureSeed struct {
	Jobs     []compozycontract.CreateJobRequest
	Triggers []compozycontract.CreateTriggerRequest
}

// AutomationFixtureState reports the created automation resources for one seed batch.
type AutomationFixtureState struct {
	Jobs     []compozycontract.JobPayload
	Triggers []compozycontract.TriggerPayload
}

// SeedAutomationFixtures creates the requested automation jobs and triggers
// through the public daemon UDS surface without mutating caller-supplied
// definitions.
func (h *RuntimeHarness) SeedAutomationFixtures(
	ctx context.Context,
	seed AutomationFixtureSeed,
) (AutomationFixtureState, error) {
	state := AutomationFixtureState{
		Jobs:     make([]compozycontract.JobPayload, 0, len(seed.Jobs)),
		Triggers: make([]compozycontract.TriggerPayload, 0, len(seed.Triggers)),
	}

	for _, request := range seed.Jobs {
		created, err := h.CreateAutomationJob(ctx, request)
		if err != nil {
			return AutomationFixtureState{}, err
		}
		state.Jobs = append(state.Jobs, created)
	}

	for _, request := range seed.Triggers {
		created, err := h.CreateAutomationTrigger(ctx, request)
		if err != nil {
			return AutomationFixtureState{}, err
		}
		state.Triggers = append(state.Triggers, created)
	}

	return state, nil
}

// CreateAutomationJob creates one automation job through the public UDS surface.
func (h *RuntimeHarness) CreateAutomationJob(
	ctx context.Context,
	request compozycontract.CreateJobRequest,
) (compozycontract.JobPayload, error) {
	var response compozycontract.JobResponse
	if err := h.UDSJSON(ctx, http.MethodPost, "/api/automation/jobs", request, &response); err != nil {
		return compozycontract.JobPayload{}, err
	}
	return response.Job, nil
}

// CreateAutomationTrigger creates one automation trigger through the public UDS surface.
func (h *RuntimeHarness) CreateAutomationTrigger(
	ctx context.Context,
	request compozycontract.CreateTriggerRequest,
) (compozycontract.TriggerPayload, error) {
	var response compozycontract.TriggerResponse
	if err := h.UDSJSON(ctx, http.MethodPost, "/api/automation/triggers", request, &response); err != nil {
		return compozycontract.TriggerPayload{}, err
	}
	return response.Trigger, nil
}

// TriggerAutomationJob forces one manual automation run through the public UDS surface.
func (h *RuntimeHarness) TriggerAutomationJob(
	ctx context.Context,
	jobID string,
) (compozycontract.RunPayload, error) {
	var response compozycontract.RunResponse
	path := "/api/automation/jobs/" + url.PathEscape(strings.TrimSpace(jobID)) + "/trigger"
	if err := h.UDSJSON(ctx, http.MethodPost, path, nil, &response); err != nil {
		return compozycontract.RunPayload{}, err
	}
	return response.Run, nil
}

// ListAutomationRuns fetches automation run history through the public UDS surface.
func (h *RuntimeHarness) ListAutomationRuns(
	ctx context.Context,
	query url.Values,
) ([]compozycontract.RunPayload, error) {
	var response compozycontract.RunsResponse
	if err := h.UDSJSON(ctx, http.MethodGet, "/api/automation/runs"+encodeQuery(query), nil, &response); err != nil {
		return nil, err
	}
	return response.Runs, nil
}

// GetAutomationRun fetches one automation run through the public UDS surface.
func (h *RuntimeHarness) GetAutomationRun(
	ctx context.Context,
	runID string,
) (compozycontract.RunPayload, error) {
	var response compozycontract.RunResponse
	path := "/api/automation/runs/" + url.PathEscape(strings.TrimSpace(runID))
	if err := h.UDSJSON(ctx, http.MethodGet, path, nil, &response); err != nil {
		return compozycontract.RunPayload{}, err
	}
	return response.Run, nil
}

// DeliverGlobalWebhook submits one signed global webhook through the public HTTP ingress.
func (h *RuntimeHarness) DeliverGlobalWebhook(
	ctx context.Context,
	endpoint string,
	secret string,
	payload []byte,
	deliveryID string,
	timestamp time.Time,
) (compozycontract.WebhookDeliveryPayload, error) {
	path := "/api/webhooks/global/" + url.PathEscape(strings.TrimSpace(endpoint))
	return h.deliverWebhook(ctx, path, secret, payload, deliveryID, timestamp)
}

// DeliverWorkspaceWebhook submits one signed workspace webhook through the public HTTP ingress.
func (h *RuntimeHarness) DeliverWorkspaceWebhook(
	ctx context.Context,
	workspaceID string,
	endpoint string,
	secret string,
	payload []byte,
	deliveryID string,
	timestamp time.Time,
) (compozycontract.WebhookDeliveryPayload, error) {
	workspaceRef := url.PathEscape(strings.TrimSpace(workspaceID))
	endpointRef := url.PathEscape(strings.TrimSpace(endpoint))
	path := "/api/webhooks/workspaces/" + workspaceRef + "/" + endpointRef
	return h.deliverWebhook(ctx, path, secret, payload, deliveryID, timestamp)
}

func (h *RuntimeHarness) deliverWebhook(
	ctx context.Context,
	path string,
	secret string,
	payload []byte,
	deliveryID string,
	timestamp time.Time,
) (_ compozycontract.WebhookDeliveryPayload, err error) {
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		return compozycontract.WebhookDeliveryPayload{}, errors.New("webhook secret is required")
	}
	if len(payload) == 0 {
		return compozycontract.WebhookDeliveryPayload{}, errors.New("webhook payload is required")
	}
	if strings.TrimSpace(deliveryID) == "" {
		return compozycontract.WebhookDeliveryPayload{}, errors.New("webhook delivery id is required")
	}
	if timestamp.IsZero() {
		return compozycontract.WebhookDeliveryPayload{}, errors.New("webhook timestamp is required")
	}

	signature, err := automationpkg.SignWebhookPayload(trimmedSecret, timestamp, payload)
	if err != nil {
		return compozycontract.WebhookDeliveryPayload{}, fmt.Errorf("sign webhook payload: %w", err)
	}

	targetURL := h.HTTPURL(path)
	response, err := doRequestWithHeaders(
		ctx,
		h.HTTPClient,
		targetURL,
		http.MethodPost,
		payload,
		map[string]string{
			coreapi.WebhookTimestampHeader:  timestamp.Format(time.RFC3339),
			coreapi.WebhookSignatureHeader:  signature,
			coreapi.WebhookDeliveryIDHeader: strings.TrimSpace(deliveryID),
		},
	)
	if err != nil {
		return compozycontract.WebhookDeliveryPayload{}, err
	}
	defer mergeHTTPResponseCloseError(&err, response, http.MethodPost, targetURL)

	body, err := io.ReadAll(response.Body)
	if err != nil {
		return compozycontract.WebhookDeliveryPayload{}, fmt.Errorf("read webhook response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return compozycontract.WebhookDeliveryPayload{}, fmt.Errorf(
			"POST %s status %d: %s",
			targetURL,
			response.StatusCode,
			strings.TrimSpace(string(body)),
		)
	}

	var delivery compozycontract.WebhookDeliveryResponse
	if err := json.Unmarshal(body, &delivery); err != nil {
		return compozycontract.WebhookDeliveryPayload{}, fmt.Errorf(
			"decode webhook response: %w; body=%s",
			err,
			strings.TrimSpace(string(body)),
		)
	}
	return delivery.Result, nil
}

func doRequestWithHeaders(
	ctx context.Context,
	client *http.Client,
	targetURL string,
	method string,
	body any,
	headers map[string]string,
) (*http.Response, error) {
	reader, err := requestBody(body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if err != nil {
		return nil, fmt.Errorf("new request %s %s: %w", method, targetURL, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		trimmedKey := strings.TrimSpace(key)
		trimmedValue := strings.TrimSpace(value)
		if trimmedKey == "" || trimmedValue == "" {
			continue
		}
		req.Header.Set(trimmedKey, trimmedValue)
	}

	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("perform %s %s: %w", method, targetURL, err)
	}
	return response, nil
}
