// SPDX-License-Identifier: FSL-1.1-MIT

package main

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/compozy/compozy/internal/cloud/billing"
)

func loadStripe(getenv func(string) string) (*billing.Stripe, error) {
	return loadStripeAt(getenv, "")
}

func loadStripeAt(getenv func(string) string, endpoint string) (*billing.Stripe, error) {
	config := billing.StripeConfig{
		Endpoint:       endpoint,
		SecretKey:      getenv("COMPOZY_CLOUD_STRIPE_SECRET_KEY"),
		WebhookSecret:  getenv("COMPOZY_CLOUD_STRIPE_WEBHOOK_SECRET"),
		PortalConfigID: getenv("COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID"),
	}
	if config.SecretKey == "" && config.WebhookSecret == "" {
		return nil, nil
	}
	if getenv("STRIPE_PRICE_PRO_ANNUAL") == "" || getenv("STRIPE_PRICE_PRO_MONTHLY") == "" {
		return nil, errors.New("stripe requires STRIPE_PRICE_PRO_ANNUAL and STRIPE_PRICE_PRO_MONTHLY")
	}
	if config.PortalConfigID == "" {
		return nil, errors.New("stripe requires COMPOZY_CLOUD_STRIPE_PORTAL_CONFIG_ID")
	}
	return billing.NewStripe(config)
}

// loadRevenueCat reads the RevenueCat project keys. Without both keys the store routes report
// unavailable and the store reconcile does nothing.
func loadRevenueCat(getenv func(string) string) (*billing.RevenueCat, error) {
	config := billing.RevenueCatConfig{
		APIKey:               getenv("COMPOZY_CLOUD_REVENUECAT_API_KEY"),
		WebhookAuthorization: getenv("COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION"),
		Endpoint:             getenv("COMPOZY_CLOUD_REVENUECAT_ENDPOINT"),
		SandboxEntitles:      true,
	}
	if config.APIKey == "" && config.WebhookAuthorization == "" {
		return nil, nil
	}
	if config.APIKey == "" || config.WebhookAuthorization == "" {
		return nil, errors.New("RevenueCat requires COMPOZY_CLOUD_REVENUECAT_API_KEY and " +
			"COMPOZY_CLOUD_REVENUECAT_WEBHOOK_AUTHORIZATION")
	}
	if raw := getenv("COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES must be true or false: %w", err)
		}
		config.SandboxEntitles = value
	}
	return billing.NewRevenueCat(config)
}
