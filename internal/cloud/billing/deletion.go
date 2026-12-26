// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
)

// CancelForDeletion runs after the account enters deleting and before its tombstone. It ends
// Stripe and complimentary access. CleanupStoreForDeletion ends the store side.
func (s *Service) CancelForDeletion(ctx context.Context, accountID string) error {
	if err := s.ExpireCheckouts(ctx, accountID); err != nil {
		return err
	}
	subscriptions, err := s.db.Subscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	requestedAt, err := s.db.AccountDeletionRequestedAt(ctx, accountID)
	if err != nil {
		return err
	}
	if requestedAt.IsZero() {
		requestedAt = s.cfg.Now()
	}
	var failures []error
	var refunds []plan.Subscription
	for _, sub := range subscriptions {
		if sub.Source != stripeSource {
			continue
		}
		if sub.Entitled(s.cfg.MonthlyPrice, s.cfg.AnnualPrice, s.cfg.Now()) {
			sub, err = s.cancelForDeletion(ctx, sub)
			if err != nil {
				failures = append(failures, err)
				continue
			}
		}
		// Stripe's ended_at has whole-second precision and may arrive through a webhook during a retry.
		if sub.Status == stripeStatusCanceled && !sub.EndsAt.Before(requestedAt.Truncate(time.Second)) &&
			requestedAt.Before(sub.RefundEligibleUntil()) {
			refunds = append(refunds, sub)
		}
	}
	if err := errors.Join(failures...); err != nil {
		return err
	}
	for _, sub := range refunds {
		if s.cfg.Stripe == nil {
			return ErrUnavailable
		}
		if err := s.cfg.Stripe.refundInvoice(ctx, sub.LastInvoiceID, sub.ID); err != nil {
			return err
		}
	}
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := q.LockPlanAccount(ctx, accountID); err != nil {
			return err
		}
		now := s.cfg.Now()
		return q.EndComplimentarySubscriptions(ctx, accountID, now)
	})
}

func (s *Service) ExpireCheckouts(ctx context.Context, accountID string) error {
	checkouts, err := s.db.BillingCheckouts(ctx, accountID, true)
	if err != nil {
		return err
	}
	for _, checkout := range checkouts {
		if err := s.finishDeletingCheckout(ctx, checkout); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) finishDeletingCheckout(ctx context.Context, checkout store.BillingCheckout) error {
	if s.cfg.Stripe == nil {
		return ErrUnavailable
	}
	current, err := s.cfg.Stripe.closeCheckout(ctx, checkout.ID)
	if err != nil {
		return err
	}
	switch current.Status {
	case stripeCheckoutExpired:
		return nil
	case stripeCheckoutComplete:
		if current.Subscription != "" {
			return s.refreshSubscription(ctx, current.Subscription, stripeEvent{}, checkout.AccountID)
		}
	}
	return ErrUnavailable
}

// cancelForDeletion cancels at Stripe with no open transaction. A stop between the cancellation and the save
// leaves the row entitled, and the next attempt repeats the request with the same idempotency key.
func (s *Service) cancelForDeletion(ctx context.Context, sub plan.Subscription) (plan.Subscription, error) {
	if s.cfg.Stripe == nil {
		return sub, ErrUnavailable
	}
	current, entitled, err := s.entitledSubscription(ctx, s.db.Queries, sub.ID)
	if err != nil || !entitled {
		return current, err
	}
	if err := s.cfg.Stripe.cancelSubscription(ctx, current.ID); err != nil {
		return current, err
	}
	err = s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := q.LockStripeSubscription(ctx, sub.ID); err != nil {
			return err
		}
		if err := q.LockPlanAccount(ctx, sub.AccountID); err != nil {
			return err
		}
		var err error
		current, entitled, err = s.entitledSubscription(ctx, q, sub.ID)
		if err != nil || !entitled {
			// The webhook of this cancellation can save the final state first.
			return err
		}
		now := s.cfg.Now()
		current.Status, current.EndsAt = stripeStatusCanceled, now
		current.CancelAtPeriodEnd = false
		return q.SaveStripeSubscription(ctx, current, now)
	})
	return current, err
}

func (s *Service) entitledSubscription(
	ctx context.Context, q *store.Queries, id string,
) (plan.Subscription, bool, error) {
	current, err := q.BillingSubscription(ctx, id)
	return current, err == nil && current.Entitled(s.cfg.MonthlyPrice, s.cfg.AnnualPrice, s.cfg.Now()), err
}

type stripeInvoicePayment struct {
	ID         string `json:"id"`
	AmountPaid int64  `json:"amount_paid"`
	Payment    struct {
		Type          string `json:"type"`
		PaymentIntent string `json:"payment_intent"`
		Charge        string `json:"charge"`
	} `json:"payment"`
}

func (s *Stripe) refundInvoice(ctx context.Context, invoice, subscription string) error {
	payments, err := s.invoicePayments(ctx, invoice)
	if err != nil {
		return err
	}
	for _, payment := range payments {
		key := "delete_refund_" + subscription + "_" + payment.ID
		if err := s.refundPayment(ctx, key, payment, payment.AmountPaid); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stripe) invoicePayments(ctx context.Context, invoice string) ([]stripeInvoicePayment, error) {
	if !validStripeID(invoice, "in_") {
		return nil, errors.New("stripe invoice for the refundable payment is missing")
	}
	params := url.Values{"invoice": {invoice}, stripeStatusParam: {stripeStatusPaid}, stripeLimitParam: {"100"}}
	var page stripeList[stripeInvoicePayment]
	if err := s.request(ctx, http.MethodGet, "/v1/invoice_payments", params, "", &page); err != nil {
		return nil, err
	}
	if len(page.Data) == 0 || page.HasMore {
		return nil, errors.New("cannot identify all payments for the refundable Stripe invoice")
	}
	return page.Data, nil
}

// refundPayment refunds amount of one invoice payment under an idempotency key.
func (s *Stripe) refundPayment(ctx context.Context, key string, payment stripeInvoicePayment, amount int64) error {
	params := url.Values{}
	switch payment.Payment.Type {
	case "payment_intent":
		params.Set("payment_intent", payment.Payment.PaymentIntent)
	case "charge":
		params.Set("charge", payment.Payment.Charge)
	default:
		return errors.New("Stripe invoice payment cannot be refunded through its payment method")
	}
	if !validStripeID(payment.ID, "inpay_") || payment.AmountPaid <= 0 || amount <= 0 || amount > payment.AmountPaid {
		return errors.New("Stripe invoice payment has no refundable amount or identity")
	}
	params.Set("amount", strconv.FormatInt(amount, 10))
	var refund struct {
		Status string `json:"status"`
	}
	err := s.request(ctx, http.MethodPost, "/v1/refunds", params, key, &refund)
	if stripeCode(err, "charge_already_refunded") {
		return nil
	}
	if err != nil {
		return err
	}
	if refund.Status != "succeeded" && refund.Status != "pending" {
		return errors.New("Stripe has not accepted the full refund")
	}
	return nil
}

func (s *Stripe) cancelSubscription(ctx context.Context, id string) error {
	path := "/v1/subscriptions/" + url.PathEscape(id)
	var current stripeSubscription
	err := s.request(ctx, http.MethodDelete, path, nil, "delete_cancel_"+id, &current)
	if err != nil {
		// A retry after an unacknowledged cancellation must observe Stripe's terminal state.
		if readErr := s.request(ctx, http.MethodGet, path, nil, "", &current); readErr != nil {
			return errors.Join(err, readErr)
		}
	}
	if current.ID != id || current.Status != stripeStatusCanceled {
		return errors.Join(err, errors.New("Stripe has not confirmed immediate cancellation"))
	}
	return nil
}

func (s *Service) RedactDeletingCustomer(ctx context.Context, accountID string) error {
	subscriptions, err := s.db.Subscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	customers := make(map[string]struct{})
	for _, sub := range subscriptions {
		if sub.Source == "stripe" && sub.CustomerID != "" {
			customers[sub.CustomerID] = struct{}{}
		}
	}
	for customer := range customers {
		if s.cfg.Stripe == nil {
			return ErrUnavailable
		}
		if err := s.cfg.Stripe.deleteCustomer(ctx, customer); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stripe) deleteCustomer(ctx context.Context, id string) error {
	if !validStripeID(id, "cus_") {
		return errors.New("invalid Stripe customer for account deletion")
	}
	var result struct {
		ID      string `json:"id"`
		Deleted bool   `json:"deleted"`
	}
	err := s.request(ctx, http.MethodDelete, "/v1/customers/"+url.PathEscape(id), nil, "delete_customer_"+id, &result)
	if stripeCode(err, "resource_missing") {
		return nil
	}
	if err != nil {
		return err
	}
	if result.ID != id || !result.Deleted {
		return errors.New("Stripe has not confirmed customer redaction")
	}
	return nil
}
