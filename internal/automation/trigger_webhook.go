package automation

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"strings"

	"time"

	modelpkg "github.com/compozy/compozy/internal/automation/model"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
)

// SessionObserver exposes the existing session notifier shape for internal lifecycle ingress.
func (e *TriggerEngine) SessionObserver() session.Notifier {
	return &triggerSessionObserver{engine: e}
}

// HookTelemetrySink exposes the existing hook telemetry sink shape for hook-completion ingress.
func (e *TriggerEngine) HookTelemetrySink() hookspkg.TelemetrySink {
	return &triggerHookTelemetrySink{engine: e}
}

// ParseWebhookEndpoint resolves the human slug and stable webhook id from an endpoint path segment.
func ParseWebhookEndpoint(endpoint string) (ParsedWebhookEndpoint, error) {
	trimmed := strings.TrimSpace(endpoint)
	if trimmed == "" {
		return ParsedWebhookEndpoint{}, ErrWebhookEndpointInvalid
	}

	slug, webhookID, found := strings.CutLast(trimmed, "--")
	if !found || slug == "" || webhookID == "" {
		return ParsedWebhookEndpoint{}, fmt.Errorf("%w: expected <slug>--<webhook_id>", ErrWebhookEndpointInvalid)
	}

	parsed := ParsedWebhookEndpoint{
		EndpointSlug: strings.TrimSpace(slug),
		WebhookID:    strings.TrimSpace(webhookID),
	}
	if parsed.EndpointSlug == "" || parsed.WebhookID == "" {
		return ParsedWebhookEndpoint{}, fmt.Errorf(
			"%w: expected non-empty slug and webhook id",
			ErrWebhookEndpointInvalid,
		)
	}
	if !strings.HasPrefix(parsed.WebhookID, "wbh_") {
		return ParsedWebhookEndpoint{}, fmt.Errorf(
			"%w: webhook id %q must start with \"wbh_\"",
			ErrWebhookEndpointInvalid,
			parsed.WebhookID,
		)
	}

	return parsed, nil
}

// FormatWebhookEndpoint returns the stable public endpoint segment for one webhook registration.
func FormatWebhookEndpoint(endpointSlug string, webhookID string) (string, error) {
	return modelpkg.FormatWebhookEndpoint(endpointSlug, webhookID)
}

// SignWebhookPayload calculates the expected HMAC signature for a webhook request payload.
func SignWebhookPayload(secret string, timestamp time.Time, payload []byte) (string, error) {
	return signWebhook(secret, timestamp, "", payload)
}

// SignWebhookDelivery binds a v2 signature to one delivery ID. The byte count
// keeps IDs that contain dots distinct from the raw request body.
func SignWebhookDelivery(secret string, timestamp time.Time, id string, payload []byte) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", errors.New("automation: webhook delivery id is required")
	}
	return signWebhook(secret, timestamp, strings.TrimSpace(id), payload)
}

func signWebhook(secret string, timestamp time.Time, id string, payload []byte) (string, error) {
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		return "", ErrWebhookSecretRequired
	}
	if timestamp.IsZero() {
		return "", errors.New("automation: webhook timestamp is required")
	}

	prefix := webhookSignaturePrefix
	var message []byte
	if id == "" {
		message = webhookSignaturePayload(timestamp, payload)
	} else {
		prefix = webhookDeliverySignaturePrefix
		header := fmt.Sprintf("v2.%d.%d.%s.", timestamp.Unix(), len(id), id)
		message = append([]byte(header), payload...)
	}
	mac := hmac.New(sha256.New, []byte(trimmedSecret))
	if _, err := mac.Write(message); err != nil {
		return "", fmt.Errorf("automation: sign webhook payload: %w", err)
	}
	return prefix + hex.EncodeToString(mac.Sum(nil)), nil
}

// ValidateWebhookSignature verifies the provided signature before any trigger dispatch occurs.
func ValidateWebhookSignature(secret string, timestamp time.Time, payload []byte, signature string) error {
	if !strings.HasPrefix(strings.TrimSpace(signature), webhookSignaturePrefix) {
		return ErrWebhookSignatureInvalid
	}
	expected, err := SignWebhookPayload(secret, timestamp, payload)
	if err != nil {
		return err
	}

	return compareWebhookSignatures(expected, signature)
}

func validateWebhookDelivery(secret string, request WebhookRequest) error {
	if !strings.HasPrefix(strings.TrimSpace(request.Signature), webhookDeliverySignaturePrefix) {
		return ValidateWebhookSignature(secret, request.Timestamp, request.Payload, request.Signature)
	}
	expected, err := SignWebhookDelivery(secret, request.Timestamp, request.DeliveryID, request.Payload)
	if err != nil {
		return err
	}
	return compareWebhookSignatures(expected, request.Signature)
}

func compareWebhookSignatures(expected, signature string) error {
	expectedMAC, err := decodeWebhookSignature(expected)
	if err != nil {
		return err
	}
	providedMAC, err := decodeWebhookSignature(signature)
	if err != nil {
		return err
	}
	if !hmac.Equal(providedMAC, expectedMAC) {
		return ErrWebhookSignatureInvalid
	}
	return nil
}

// ValidateWebhookTimestamp rejects stale or far-future webhook timestamps.
func ValidateWebhookTimestamp(timestamp time.Time, now time.Time, window time.Duration) error {
	if timestamp.IsZero() {
		return errors.New("automation: webhook timestamp is required")
	}
	if now.IsZero() {
		return errors.New("automation: current time is required")
	}
	if window <= 0 {
		return errors.New("automation: webhook freshness window must be positive")
	}

	delta := now.UTC().Sub(timestamp.UTC())
	if delta < 0 {
		delta = -delta
	}
	if delta > window {
		return ErrWebhookTimestampInvalid
	}
	return nil
}
