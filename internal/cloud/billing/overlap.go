// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/cloud/email"
	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/uilocale"
)

// stripeOverlapStep runs one step of Decision D4: the store subscription stays, and the Stripe
// subscription ends at once with a prorated refund and one owner email.
func (s *Service) stripeOverlapStep(
	ctx context.Context, job store.BillingJob, stripeID, storeID string,
) (string, error) {
	switch job.State {
	case jobPending, jobCanceling:
		return s.cancelOverlap(ctx, job, stripeID, storeID)
	case jobCanceled:
		refunded, err := s.refundOverlap(ctx, stripeID)
		if err != nil {
			return "", err
		}
		if !refunded {
			return s.advanceJob(ctx, job, jobUnrefunded)
		}
		return s.advanceJob(ctx, job, jobRefunded)
	case jobRefunded, jobUnrefunded:
		body := "native_cloud_mail_store_overlap_refund_body"
		if job.State == jobUnrefunded {
			body = "native_cloud_mail_store_overlap_no_refund_body"
		}
		err := s.mailOwner(ctx, job, func(locale uilocale.Locale, rows []plan.Subscription) email.Message {
			return email.Message{
				Subject: locale.Text("native_cloud_mail_store_overlap_refund_subject"),
				Text:    locale.Format(body, map[string]string{"store": storeName(rows, storeID)}),
			}
		})
		if err != nil {
			return "", err
		}
		return s.advanceJob(ctx, job, jobDone)
	default:
		return s.advanceJob(ctx, job, jobSkipped)
	}
}

// cancelOverlap decides and commits the next state under the same locks as every billing writer:
// the Stripe subscription, then the account row, then the job row.
func (s *Service) cancelOverlap(
	ctx context.Context, job store.BillingJob, stripeID, storeID string,
) (string, error) {
	if s.cfg.Stripe == nil {
		return "", ErrUnavailable
	}
	next := ""
	err := s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := q.LockStripeSubscription(ctx, stripeID); err != nil {
			return err
		}
		live, err := lockLiveAccount(ctx, q, job.AccountID)
		if err != nil {
			return err
		}
		held, err := q.LockBillingJob(ctx, job.ID, job.State)
		if err != nil || !held {
			return err
		}
		before, err := q.Subscriptions(ctx, job.AccountID)
		if err != nil {
			return err
		}
		open := live && s.overlapOpen(before, stripeID, storeID)
		if job.State == jobPending {
			next = jobSkipped
			if open {
				next = jobCanceling
			}
		} else if next, err = s.endOverlappingStripe(ctx, q, job, before, stripeID, open); err != nil {
			return err
		}
		_, err = q.AdvanceBillingJob(ctx, job.ID, job.State, next)
		return err
	})
	if err != nil {
		return "", err
	}
	return next, nil
}

func (s *Service) overlapOpen(subscriptions []plan.Subscription, stripeID, storeID string) bool {
	now := s.cfg.Now()
	paid, bought := findSubscription(subscriptions, stripeID), findSubscription(subscriptions, storeID)
	return paid.Source == stripeSource && paid.Entitled(s.cfg.MonthlyPrice, s.cfg.AnnualPrice, now) &&
		bought.IsStore() && bought.Entitled("", "", now)
}

func findSubscription(subscriptions []plan.Subscription, id string) plan.Subscription {
	for _, sub := range subscriptions {
		if sub.ID == id {
			return sub
		}
	}
	return plan.Subscription{}
}

// endOverlappingStripe cancels the Stripe subscription of a canceling job. Stripe decides whether
// an earlier attempt already canceled it. It returns skipped when the overlap ended first or when
// the account deletion job canceled the subscription, because that job owns its own refund.
func (s *Service) endOverlappingStripe(
	ctx context.Context, q *store.Queries, job store.BillingJob, before []plan.Subscription, stripeID string, open bool,
) (string, error) {
	remote, _, err := s.cfg.Stripe.subscription(ctx, stripeID, s.cfg.MonthlyPrice, s.cfg.AnnualPrice)
	if err != nil {
		return "", err
	}
	now := s.cfg.Now()
	endedAt := remote.EndsAt
	if remote.Status == stripeStatusCanceled {
		requestedAt, err := q.AccountDeletionRequestedAt(ctx, job.AccountID)
		if err != nil {
			return "", err
		}
		if !requestedAt.IsZero() && !endedAt.Before(requestedAt.Truncate(time.Second)) {
			return jobSkipped, nil
		}
	} else {
		if !open {
			return jobSkipped, nil
		}
		if err := s.cfg.Stripe.cancelSubscription(ctx, stripeID); err != nil {
			return "", err
		}
		endedAt = now
		s.cfg.Logger.InfoContext(ctx, "billing.overlap_canceled", "account_id", job.AccountID)
	}
	current := findSubscription(before, stripeID)
	if current.ID == "" || current.Status == stripeStatusCanceled {
		return jobCanceled, nil
	}
	current.Status, current.EndsAt, current.CancelAtPeriodEnd = stripeStatusCanceled, endedAt, false
	if err := q.SaveStripeSubscription(ctx, current, now); err != nil {
		return "", err
	}
	return jobCanceled, s.reconcileLocked(ctx, q, job.AccountID, before)
}

// refundOverlap refunds the unused part of the last paid Stripe invoice. Every input comes from
// Stripe and stays the same after the cancellation, so a retry sends the same amount under the
// same idempotency key. It reports false when nothing was left to refund.
func (s *Service) refundOverlap(ctx context.Context, stripeID string) (bool, error) {
	if s.cfg.Stripe == nil {
		return false, ErrUnavailable
	}
	sub, _, err := s.cfg.Stripe.subscription(ctx, stripeID, s.cfg.MonthlyPrice, s.cfg.AnnualPrice)
	if err != nil {
		return false, err
	}
	if sub.EndsAt.IsZero() {
		return false, errors.New("Stripe has not reported when the subscription ended")
	}
	invoice, _, err := s.cfg.Stripe.lastPaidInvoice(ctx, stripeID)
	if err != nil || invoice.ID == "" {
		return false, err
	}
	unused, period, err := invoice.unusedAt(sub.EndsAt)
	if err != nil || unused <= 0 {
		return false, err
	}
	payments, err := s.cfg.Stripe.invoicePayments(ctx, invoice.ID)
	if err != nil {
		return false, err
	}
	refunded := false
	for _, payment := range payments {
		amount := payment.AmountPaid * unused / period
		if amount <= 0 {
			continue
		}
		key := "overlap_refund_" + stripeID + "_" + payment.ID
		if err := s.cfg.Stripe.refundPayment(ctx, key, payment, amount); err != nil {
			return false, err
		}
		refunded = true
	}
	return refunded, nil
}

// unusedAt returns the seconds of the paid period left at ended, and the length of that period.
// The unused part is zero when the invoice paid an earlier period, for example while past due.
func (i stripeInvoice) unusedAt(ended time.Time) (unused, period int64, err error) {
	var start, end int64
	for _, line := range i.Lines.Data {
		if line.Period.End > end {
			start, end = line.Period.Start, line.Period.End
		}
	}
	period = end - start
	if period <= 0 {
		return 0, 0, errors.New("Stripe invoice has no paid period")
	}
	return min(period, max(0, end-ended.Unix())), period, nil
}

// storeNoticeStep tells the owner of two store subscriptions how to end the newer one (Business
// Rule 13). It sends nothing when one of them ended or already stops at its period end.
func (s *Service) storeNoticeStep(
	ctx context.Context, job store.BillingJob, keptID, otherID string,
) (string, error) {
	rows, err := s.db.AccountStoreSubscriptions(ctx, job.AccountID)
	if err != nil {
		return "", err
	}
	now := s.cfg.Now()
	if !renewingStoreRow(findSubscription(rows, keptID), now) ||
		!renewingStoreRow(findSubscription(rows, otherID), now) {
		return s.advanceJob(ctx, job, jobSkipped)
	}
	err = s.mailOwner(ctx, job, func(locale uilocale.Locale, rows []plan.Subscription) email.Message {
		return email.Message{
			Subject: locale.Text("native_cloud_mail_store_overlap_notice_subject"),
			Text: locale.Format("native_cloud_mail_store_overlap_notice_body", map[string]string{
				"kept": storeName(rows, keptID), "other": storeName(rows, otherID),
			}),
		}
	})
	if err != nil {
		return "", err
	}
	return s.advanceJob(ctx, job, jobDone)
}

func renewingStoreRow(row plan.Subscription, now time.Time) bool {
	return row.IsStore() && row.Entitled("", "", now) && !row.CancelAtPeriodEnd
}

// mailOwner sends the one owner email of a job. The job ID is the idempotency key, so a retry
// never sends a second email. A deployment with no mailer sends nothing.
func (s *Service) mailOwner(
	ctx context.Context, job store.BillingJob, compose func(uilocale.Locale, []plan.Subscription) email.Message,
) error {
	if s.cfg.Mailer == nil {
		return nil
	}
	contact, err := s.db.BillingMailContact(ctx, job.AccountID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if contact.Email == "" || !liveAccountState(contact.State) {
		return nil
	}
	rows, err := s.db.AccountStoreSubscriptions(ctx, job.AccountID)
	if err != nil {
		return err
	}
	message := compose(uilocale.Locale(contact.Locale), rows)
	message.To = contact.Email
	return s.cfg.Mailer.Send(ctx, fmt.Sprintf("billing-job/%s", job.ID), message)
}

// storeName is the brand name of a store. Brand names are the same in every locale.
func storeName(subscriptions []plan.Subscription, id string) string {
	if findSubscription(subscriptions, id).Source == plan.SourceGooglePlay {
		return "Google Play"
	}
	return "App Store"
}
