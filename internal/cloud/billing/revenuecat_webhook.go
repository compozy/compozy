// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
)

var errRevenueCatAuthorization = newFailure(http.StatusUnauthorized, "unauthorized", "Invalid webhook authorization.")

// revenueCatEvent holds the webhook fields the cloud reads. The cloud never trusts the event's
// purchase state: it fetches the subscriber and uses the event only to find the row's key.
// A TRANSFER event names its customers in transferred_from and transferred_to, with no app_user_id
// and no transaction.
type revenueCatEvent struct {
	ID                    string   `json:"id"`
	Type                  string   `json:"type"`
	AppUserID             string   `json:"app_user_id"`
	TransferredFrom       []string `json:"transferred_from"`
	TransferredTo         []string `json:"transferred_to"`
	Store                 string   `json:"store"`
	ProductID             string   `json:"product_id"`
	FamilyShare           bool     `json:"is_family_share"`
	Environment           string   `json:"environment"`
	OriginalTransactionID string   `json:"original_transaction_id"`
	ExpirationAtMs        int64    `json:"expiration_at_ms"`
}

type revenueCatEnvelope struct {
	Event revenueCatEvent `json:"event"`
}

// RevenueCatWebhook applies one RevenueCat event (Business Rule 10, Safety Invariant 15).
// A repeated event with applied_at returns at once. Otherwise every live account the event names
// is fetched first; a failed fetch records nothing and returns 500, so RevenueCat retries.
// The receipt and the apply commit in one transaction, and a failed apply also returns 500 with
// nothing recorded. Unknown, deleted, and deleting accounts (orphan tombstones) return 200 and
// change nothing.
func (s *Service) RevenueCatWebhook(ctx context.Context, authorization string, raw []byte) error {
	if s.cfg.RevenueCat == nil {
		return ErrUnavailable
	}
	if !s.cfg.RevenueCat.authorized(authorization) {
		return errRevenueCatAuthorization
	}
	var envelope revenueCatEnvelope
	if json.Unmarshal(raw, &envelope) != nil || envelope.Event.ID == "" || envelope.Event.Type == "" ||
		len(envelope.Event.ID) > 200 {
		return ErrInvalidRequest
	}
	event := envelope.Event
	err := s.applyRevenueCatEvent(ctx, event)
	s.countWebhook(event.Type, err)
	if err != nil && !errors.Is(err, errStoreSync) {
		s.cfg.Logger.WarnContext(ctx, "store.webhook_failed", "event_id", event.ID, "type", event.Type, "error", err)
		return errStoreSync
	}
	return err
}

func (s *Service) applyRevenueCatEvent(ctx context.Context, event revenueCatEvent) error {
	applied, err := s.db.RevenueCatEventApplied(ctx, event.ID)
	if err != nil || applied {
		return err
	}
	accounts, err := s.liveEventAccounts(ctx, event)
	if err != nil {
		return err
	}
	subscribers := make(map[string]Subscriber, len(accounts))
	for _, accountID := range accounts {
		subscribers[accountID], err = s.fetchSubscriber(ctx, accountID)
		if err != nil {
			return err
		}
	}
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		var live []string
		for _, accountID := range accounts {
			// A deletion can start between the fetch and this lock.
			ok, err := lockLiveAccount(ctx, q, accountID)
			if err != nil {
				return err
			}
			if ok {
				live = append(live, accountID)
			}
		}
		recorded, err := q.ApplyRevenueCatEvent(ctx, event.ID, event.AppUserID, event.Type, s.cfg.Now())
		if err != nil || !recorded {
			return err
		}
		for _, accountID := range live {
			err := s.applySubscriberLocked(ctx, q, accountID, subscribers[accountID], event.hint(accountID))
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// liveEventAccounts returns the sorted CompozyOS accounts the event names that still exist and
// are not being deleted. Sorted order keeps the account locks deadlock free.
func (s *Service) liveEventAccounts(ctx context.Context, event revenueCatEvent) ([]string, error) {
	refs := append([]string{event.AppUserID}, event.TransferredFrom...)
	refs = append(refs, event.TransferredTo...)
	slices.Sort(refs)
	refs = slices.Compact(refs)
	var accounts []string
	for _, ref := range refs {
		if ref == "" || strings.HasPrefix(ref, "$RCAnonymousID:") {
			continue
		}
		state, err := s.db.StoreAccountState(ctx, ref)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if liveAccountState(state) {
			accounts = append(accounts, ref)
		}
	}
	return accounts, nil
}

// hint returns the purchase identity the event reports for accountID. An event of another customer,
// another product, or a family-shared purchase gives none.
func (e revenueCatEvent) hint(accountID string) storeHint {
	source := storeSource(e.Store)
	if source == "" || accountID != e.AppUserID || e.FamilyShare || storeProductInterval(e.ProductID) == "" {
		return storeHint{}
	}
	hint := storeHint{
		Source: source, TransactionID: e.OriginalTransactionID, Environment: strings.ToLower(e.Environment),
	}
	if e.ExpirationAtMs > 0 {
		hint.ExpiresAt = time.UnixMilli(e.ExpirationAtMs).UTC()
	}
	return hint
}

func (s *Service) countWebhook(kind string, err error) {
	result := "applied"
	if err != nil {
		result = "failed"
	}
	if len(kind) > 40 {
		kind = "other"
	}
	s.cfg.Metrics.Count("store_webhook_total", observe.Labels{"event": kind, "result": result})
}
