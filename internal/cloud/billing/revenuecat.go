// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"crypto/subtle"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

const (
	revenueCatTimeout = 10 * time.Second
	// RevenueCatEntitlement is the RevenueCat entitlement that grants Pro.
	RevenueCatEntitlement = "pro"
)

// RevenueCatConfig holds the RevenueCat project keys (COMPOZY_CLOUD_REVENUECAT_*).
type RevenueCatConfig struct {
	// APIKey is a secret REST API v1 key. It reads and deletes subscribers.
	APIKey string
	// WebhookAuthorization is the exact Authorization header value RevenueCat sends with webhooks.
	WebhookAuthorization string
	Endpoint             string
	// SandboxEntitles keeps Decision D3: sandbox purchases entitle any account.
	// COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES=false turns the rule off.
	SandboxEntitles bool
}

type RevenueCat struct {
	config RevenueCatConfig
	client *http.Client
}

func NewRevenueCat(cfg RevenueCatConfig) (*RevenueCat, error) {
	if cfg.APIKey == "" || cfg.WebhookAuthorization == "" {
		return nil, errors.New("RevenueCat API key and webhook authorization are required")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://api.revenuecat.com"
	}
	origin, err := url.Parse(cfg.Endpoint)
	if err != nil || origin.Host == "" || origin.User != nil || origin.Path != "" ||
		origin.RawQuery != "" || origin.Fragment != "" || (origin.Scheme != schemeHTTPS && origin.Scheme != "http") {
		return nil, errors.New("invalid RevenueCat API origin")
	}
	return &RevenueCat{config: cfg, client: &http.Client{
		Timeout:       revenueCatTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type revenueCatFailure struct {
	Status int // Zero when no answer arrived.
}

func (e *revenueCatFailure) Error() string {
	if e.Status == 0 {
		return "cannot reach RevenueCat"
	}
	return fmt.Sprintf("RevenueCat request failed with status %d", e.Status)
}

// ErrorClass names the failure for logs.
func (e *revenueCatFailure) ErrorClass() string { return providerClass("revenuecat", e.Status) }

// authorized compares the webhook Authorization header in constant time.
func (r *RevenueCat) authorized(header string) bool {
	return subtle.ConstantTimeCompare([]byte(header), []byte(r.config.WebhookAuthorization)) == 1
}

// subscriber fetches the current customer info. RevenueCat creates an unknown App User ID,
// so callers fetch only live CompozyOS accounts.
func (r *RevenueCat) subscriber(ctx context.Context, appUserID string) (Subscriber, error) {
	var result Subscriber
	err := r.request(ctx, http.MethodGet, appUserID, &result)
	if err == nil && result.RequestDateMs <= 0 {
		err = errors.New("invalid RevenueCat subscriber response")
	}
	return result, err
}

// deleteSubscriber removes the customer and its purchase history. A missing customer counts as
// deleted, so a retry after an unacknowledged delete succeeds.
func (r *RevenueCat) deleteSubscriber(ctx context.Context, appUserID string) error {
	err := r.request(ctx, http.MethodDelete, appUserID, nil)
	if failure, ok := errors.AsType[*revenueCatFailure](err); ok && failure.Status == http.StatusNotFound {
		return nil
	}
	return err
}

func (r *RevenueCat) request(ctx context.Context, method, appUserID string, out any) (retErr error) {
	if appUserID == "" {
		return errors.New("RevenueCat App User ID is required")
	}
	target := r.config.Endpoint + "/v1/subscribers/" + url.PathEscape(appUserID)
	req, err := http.NewRequestWithContext(ctx, method, target, http.NoBody)
	if err != nil {
		return errors.New("cannot prepare RevenueCat request")
	}
	req.Header.Set("Authorization", "Bearer "+r.config.APIKey)
	req.Header.Set("Accept", "application/json")
	res, err := r.client.Do(req)
	if err != nil {
		return &revenueCatFailure{}
	}
	defer func() {
		_, drainErr := io.Copy(io.Discard, res.Body)
		retErr = errors.Join(retErr, drainErr, res.Body.Close())
	}()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &revenueCatFailure{Status: res.StatusCode}
	}
	if out == nil {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return errors.New("cannot read RevenueCat response")
	}
	if json.Unmarshal(raw, out) != nil {
		return errors.New("invalid RevenueCat response")
	}
	return nil
}
