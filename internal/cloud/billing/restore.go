// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
)

func (s *Service) ReplayAfterRestore(ctx context.Context, after time.Time) error {
	if s.cfg.Stripe == nil {
		return ErrUnavailable
	}
	params := url.Values{
		"created[gte]":   {strconv.FormatInt(after.Unix(), 10)},
		"created[lte]":   {strconv.FormatInt(s.cfg.Now().Unix(), 10)},
		stripeLimitParam: {"100"},
		"types[]": {
			"customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted",
			"invoice.paid", "invoice.payment_failed", checkoutCompleted, checkoutExpired,
		},
	}
	for {
		var page stripeList[stripeEvent]
		if err := s.cfg.Stripe.request(ctx, http.MethodGet, "/v1/events", params, "", &page); err != nil {
			return err
		}
		for _, event := range page.Data {
			if !validStripeID(event.ID, "evt_") {
				return errors.New("invalid Stripe restore event")
			}
			// Replay fetches current subscription state under the same lock as a live webhook.
			if err := s.applyStripeEvent(ctx, event); err != nil {
				return err
			}
		}
		if !page.HasMore {
			return s.Reconcile(ctx)
		}
		if len(page.Data) == 0 || page.Data[len(page.Data)-1].ID == params.Get("starting_after") {
			return errors.New("Stripe event pagination did not advance")
		}
		params.Set("starting_after", page.Data[len(page.Data)-1].ID)
	}
}

// ReplayStoreAfterRestore includes store purchases that have neither an intent nor a subscription in the backup.
// A RevenueCat lookup creates a customer for an unknown ID. Only query live restored accounts.
func (s *Service) ReplayStoreAfterRestore(
	ctx context.Context,
	events []store.ArchivedEvent,
) ([]store.MissingRestoreAccount, error) {
	accounts, err := s.db.RestoreBillingAccounts(ctx)
	if err != nil {
		return nil, err
	}
	archived, deleted := restoreAccountSources(events)
	known := make(map[string]bool, len(accounts))
	var candidates []string
	for _, account := range accounts {
		known[account.ID] = true
		if !liveAccountState(account.State) || deleted[account.ID] {
			continue
		}
		source := archived[account.ID]
		if !account.StoreCandidate && source == "" {
			continue
		}
		if s.cfg.RevenueCat == nil {
			if account.StoreCandidate || source == "store_archive" {
				return nil, errors.New("restored purchases require the RevenueCat API key and webhook authorization")
			}
			continue
		}
		candidates = append(candidates, account.ID)
	}
	if err := s.replaySubscribers(ctx, candidates); err != nil {
		return nil, err
	}
	missing, err := s.missingStripeAccounts(ctx, known)
	if err != nil {
		return nil, err
	}
	for _, row := range missing {
		if archived[row.AccountID] == "archive" {
			delete(archived, row.AccountID)
		}
	}
	for id, source := range archived {
		if !known[id] && !deleted[id] {
			missing = append(missing, store.MissingRestoreAccount{AccountID: id, Source: source})
		}
	}
	slices.SortFunc(missing, func(a, b store.MissingRestoreAccount) int {
		return cmp.Or(cmp.Compare(a.AccountID, b.AccountID), cmp.Compare(a.SubscriptionID, b.SubscriptionID))
	})
	return missing, nil
}

func restoreAccountSources(events []store.ArchivedEvent) (map[string]string, map[string]bool) {
	archived := make(map[string]string)
	deleted := make(map[string]bool)
	for _, event := range events {
		id := event.AccountID
		if !validStripeID(id, "acc_") {
			continue
		}
		switch event.Type {
		case "account_deleted", "account_deletion_started":
			deleted[id] = true
		case "store_purchase_activated":
			archived[id] = "store_archive"
		default:
			if archived[id] == "" {
				archived[id] = "archive"
			}
		}
	}
	return archived, deleted
}

func (s *Service) replaySubscribers(ctx context.Context, candidates []string) error {
	// Keep requests sequential and limit a restore to five subscriber reads per second.
	pace := time.NewTicker(200 * time.Millisecond)
	defer pace.Stop()
	for i, id := range candidates {
		if i != 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-pace.C:
			}
		}
		subscriber, err := s.fetchSubscriber(ctx, id)
		if err != nil {
			return err
		}
		if err := s.reconcileStoreAccount(ctx, id, subscriber); err != nil {
			return err
		}
	}
	return nil
}

// An active subscription can predate the Stripe replay window. Inspect the active list independently of events.
func (s *Service) missingStripeAccounts(
	ctx context.Context,
	known map[string]bool,
) ([]store.MissingRestoreAccount, error) {
	if s.cfg.Stripe == nil {
		return nil, ErrUnavailable
	}
	var missing []store.MissingRestoreAccount
	params := url.Values{stripeLimitParam: {"100"}, stripeStatusParam: {stripeStatusActive}}
	for {
		var page stripeList[stripeSubscription]
		if err := s.cfg.Stripe.request(ctx, http.MethodGet, "/v1/subscriptions", params, "", &page); err != nil {
			return nil, err
		}
		for _, sub := range page.Data {
			account := sub.Metadata[accountMetadata]
			if known[account] || sub.Status != stripeStatusActive || !validStripeID(account, "acc_") ||
				!validStripeID(sub.ID, "sub_") {
				continue
			}
			for _, item := range sub.Items.Data {
				if item.Price.ID != "" && (item.Price.ID == s.cfg.MonthlyPrice || item.Price.ID == s.cfg.AnnualPrice) {
					missing = append(missing, store.MissingRestoreAccount{
						AccountID: account, SubscriptionID: sub.ID, Source: "stripe",
					})
					break
				}
			}
		}
		if !page.HasMore {
			return missing, nil
		}
		if len(page.Data) == 0 || page.Data[len(page.Data)-1].ID == params.Get("starting_after") {
			return nil, errors.New("Stripe subscription pagination did not advance")
		}
		params.Set("starting_after", page.Data[len(page.Data)-1].ID)
	}
}
