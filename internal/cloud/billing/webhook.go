// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
)

const (
	stripeSignatureAge  = 5 * time.Minute
	checkoutCompleted   = "checkout.session.completed"
	checkoutExpired     = "checkout.session.expired"
	subscriptionUpdated = "customer.subscription.updated"
	subscriptionDeleted = "customer.subscription.deleted"
)

var (
	errStripeSignature      = newFailure(http.StatusBadRequest, "stripe_signature_invalid", "Invalid Stripe signature.")
	errUnrelatedStripeEvent = errors.New("Stripe event is outside Compozy billing")
)

type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID           string `json:"id"`
			Customer     string `json:"customer"`
			Subscription string `json:"subscription"`
			Parent       struct {
				SubscriptionDetails struct {
					Subscription string `json:"subscription"`
				} `json:"subscription_details"`
			} `json:"parent"`
		} `json:"object"`
	} `json:"data"`
}

func (s *Service) Webhook(ctx context.Context, signature string, raw []byte) error {
	if s.cfg.Stripe == nil {
		return ErrUnavailable
	}
	now := s.cfg.Now()
	if !verifyStripeSignature(signature, raw, s.cfg.Stripe.config.WebhookSecret, now) {
		return errStripeSignature
	}
	var event stripeEvent
	if err := json.Unmarshal(raw, &event); err != nil || !validStripeID(event.ID, "evt_") {
		return ErrInvalidRequest
	}
	return s.applyStripeEvent(ctx, event)
}

func (s *Service) applyStripeEvent(ctx context.Context, event stripeEvent) error {
	object := event.Data.Object
	var subscription string
	switch event.Type {
	case "customer.subscription.created", subscriptionUpdated, subscriptionDeleted:
		subscription = object.ID
	case "invoice.paid", "invoice.payment_failed":
		subscription = object.Parent.SubscriptionDetails.Subscription
		if subscription == "" {
			subscription = object.Subscription
		}
	case checkoutCompleted:
		subscription = object.Subscription
	case checkoutExpired:
		return s.refreshSubscription(ctx, "", event, "")
	default:
		return nil
	}
	if subscription == "" {
		return nil
	}
	return s.refreshSubscription(ctx, subscription, event, "")
}

func verifyStripeSignature(header string, raw []byte, secret string, now time.Time) bool {
	var timestamp string
	var signatures []string
	for item := range strings.SplitSeq(header, ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(item), "=")
		switch key {
		case "t":
			timestamp = value
		case "v1":
			signatures = append(signatures, value)
		}
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	delta := now.Sub(time.Unix(seconds, 0))
	if err != nil || delta > stripeSignatureAge || delta < -stripeSignatureAge {
		return false
	}
	digest := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(digest, "%s.%s", timestamp, raw) // hash.Hash.Write never returns an error.
	expected := digest.Sum(nil)
	for _, signature := range signatures {
		signature, err := hex.DecodeString(signature)
		if err == nil && hmac.Equal(signature, expected) {
			return true
		}
	}
	return false
}

func (s *Service) finishStripeEvent(ctx context.Context, q *store.Queries, event stripeEvent) (string, error) {
	if event.ID == "" {
		return "", nil
	}
	var interval string
	switch event.Type {
	case checkoutCompleted, checkoutExpired:
		var err error
		interval, err = q.BillingCheckoutInterval(ctx, event.Data.Object.ID)
		if err != nil {
			return "", err
		}
		if interval == "" && event.Type == checkoutExpired {
			return "", errUnrelatedStripeEvent
		}
	}
	return interval, q.MarkStripeEventProcessed(ctx, event.ID, s.cfg.Now())
}

func (s *Service) countCheckout(interval, result string) {
	s.cfg.Metrics.Count("cloud_checkout_sessions_total", observe.Labels{"interval": interval, "result": result})
}
