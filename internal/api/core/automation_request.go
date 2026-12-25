package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/gin-gonic/gin"
)

// ParseAutomationRunQuery parses the shared automation run list filters.
func ParseAutomationRunQuery(c *gin.Context, workspaces ...WorkspaceGetter) (automationpkg.RunQuery, error) {
	limit, err := ParseOptionalInt(c.Query("limit"))
	if err != nil {
		return automationpkg.RunQuery{}, err
	}
	since, err := ParseOptionalTime(c.Query("since"))
	if err != nil {
		return automationpkg.RunQuery{}, err
	}
	until, err := ParseOptionalTime(c.Query("until"))
	if err != nil {
		return automationpkg.RunQuery{}, err
	}

	breadth, err := parseWorkspaceBreadth(
		c,
		"",
		breadthEncoding{Selector: workspaceIDKey, OmissionIsAll: true},
		workspaces...)
	if err != nil {
		return automationpkg.RunQuery{}, err
	}
	allWorkspaces, err := ParseOptionalBool(c.Query("all_workspaces"))
	if err != nil {
		return automationpkg.RunQuery{}, err
	}
	query := automationpkg.RunQuery{
		AllWorkspaces: allWorkspaces,
		WorkspaceID:   breadth.WorkspaceID,
		WorkspaceIDs:  breadth.WorkspaceIDs,
		Cursor:        strings.TrimSpace(c.Query("cursor")),
		JobID:         strings.TrimSpace(c.Query("job_id")),
		TriggerID:     strings.TrimSpace(c.Query("trigger_id")),
		Since:         since,
		Until:         until,
		Limit:         limit,
	}
	if rawStatus := strings.TrimSpace(c.Query("status")); rawStatus != "" {
		query.Status = automationpkg.RunStatus(rawStatus)
		if err := query.Status.Validate("status"); err != nil {
			return automationpkg.RunQuery{}, err
		}
	}
	return query, nil
}

func webhookRequestFromHTTP(c *gin.Context, scope automationpkg.Scope) (automationpkg.WebhookRequest, error) {
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	if err := scope.Validate("scope"); err != nil {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(err)
	}
	if err := automationpkg.ValidateScopeBinding(scope, workspaceID, "webhook", "workspace_id"); err != nil {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(err)
	}

	endpoint := strings.TrimSpace(c.Param("endpoint"))
	if _, err := automationpkg.ParseWebhookEndpoint(endpoint); err != nil {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(err)
	}

	timestamp, err := parseWebhookTimestampHeader(c.GetHeader(WebhookTimestampHeader))
	if err != nil {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(err)
	}

	signature := strings.TrimSpace(c.GetHeader(WebhookSignatureHeader))
	if signature == "" {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(
			errors.New("webhook signature header is required"),
		)
	}
	deliveryID := strings.TrimSpace(c.GetHeader(WebhookDeliveryIDHeader))
	if deliveryID == "" {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(
			errors.New("webhook delivery id header is required"),
		)
	}

	payload, err := readWebhookPayload(c)
	if err != nil {
		return automationpkg.WebhookRequest{}, err
	}

	request := automationpkg.WebhookRequest{
		Scope:       scope,
		WorkspaceID: workspaceID,
		Endpoint:    endpoint,
		DeliveryID:  deliveryID,
		Timestamp:   timestamp,
		Signature:   signature,
		Payload:     payload,
		Data:        decodeWebhookPayloadData(payload),
	}
	if err := request.Validate("webhook"); err != nil {
		return automationpkg.WebhookRequest{}, NewAutomationValidationError(err)
	}
	return request, nil
}

// readWebhookPayload bounds the size and the time of a body that no signature protects yet.
func readWebhookPayload(c *gin.Context) ([]byte, error) {
	controller := http.NewResponseController(c.Writer)
	deadlineErr := controller.SetReadDeadline(time.Now().Add(webhookPayloadReadTimeout))
	if deadlineErr != nil && !errors.Is(deadlineErr, http.ErrNotSupported) {
		return nil, fmt.Errorf("%s: bound webhook request body: %w", c.FullPath(), deadlineErr)
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWebhookPayloadSize)
	payload, err := io.ReadAll(c.Request.Body)
	if err != nil {
		// The deadline stays: the server drains an incomplete body before it answers.
		return nil, webhookPayloadError(c.FullPath(), err)
	}
	if deadlineErr == nil {
		// A complete body leaves the connection open while the handler works, so the limit ends here.
		if err := controller.SetReadDeadline(time.Time{}); err != nil {
			return nil, fmt.Errorf("%s: release webhook request body: %w", c.FullPath(), err)
		}
	}
	return payload, nil
}

func webhookPayloadError(route string, err error) error {
	if maxBytesErr, ok := errors.AsType[*http.MaxBytesError](err); ok && maxBytesErr != nil {
		return NewAutomationValidationError(
			fmt.Errorf("webhook request body exceeds %d bytes: %w", maxWebhookPayloadSize, err),
		)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return NewAutomationValidationError(
			fmt.Errorf("webhook request body did not arrive in %s", webhookPayloadReadTimeout),
		)
	}
	return fmt.Errorf("%s: read webhook request body: %w", route, err)
}

func parseWebhookTimestampHeader(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, errors.New("webhook timestamp header is required")
	}

	if parsed, err := ParseOptionalTime(value); err == nil {
		return parsed, nil
	}

	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid webhook timestamp %q", value)
	}
	return time.Unix(seconds, 0).UTC(), nil
}

func decodeWebhookPayloadData(payload []byte) map[string]any {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" {
		return nil
	}

	var data map[string]any
	if err := json.Unmarshal(payload, &data); err != nil {
		return nil
	}
	if len(data) == 0 {
		return nil
	}
	return data
}
