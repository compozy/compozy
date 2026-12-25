package automation

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

type webhookDeliveryClaim struct {
	signatureKey string
	deliveryKey  string
	reservedRun  *Run
}

// claimWebhookDelivery reserves the signed message and then its delivery ID. The signature covers
// only the time and the body, so the ID alone cannot stop a captured request with a new ID.
func (e *TriggerEngine) claimWebhookDelivery(
	ctx context.Context,
	trigger Trigger,
	request WebhookRequest,
) (webhookDeliveryClaim, error) {
	mac, err := decodeWebhookSignature(request.Signature)
	if err != nil {
		return webhookDeliveryClaim{}, err
	}
	claim := webhookDeliveryClaim{
		signatureKey: webhookSignatureKey(trigger.ID, mac),
		deliveryKey:  webhookDeliveryKey(trigger.ID, request.DeliveryID),
	}
	// The timestamp check accepts this message until this instant, at a resolution of one second.
	signatureExpiry := request.Timestamp.UTC().Add(e.webhookFreshnessWindow + time.Second)
	if err := e.claimInMemory(claim.signatureKey, signatureExpiry); err != nil {
		return webhookDeliveryClaim{}, err
	}

	if err := e.claimWebhookDeliveryID(ctx, trigger, request, &claim); err != nil {
		// A second message for one delivery stays claimed: it can still be captured and sent again.
		if !errors.Is(err, ErrWebhookReplayDetected) {
			e.releaseInMemory(claim.signatureKey)
		}
		return webhookDeliveryClaim{}, err
	}
	return claim, nil
}

func (e *TriggerEngine) claimWebhookDeliveryID(
	ctx context.Context,
	trigger Trigger,
	request WebhookRequest,
	claim *webhookDeliveryClaim,
) error {
	if request.Verified != nil {
		if err := request.Verified(trigger); err != nil {
			return err
		}
	}
	if e.webhookDeliveries == nil {
		return e.claimInMemory(claim.deliveryKey, e.now().Add(e.webhookFreshnessWindow))
	}
	reserved, err := e.claimPersistentWebhookDelivery(ctx, trigger, request.DeliveryID)
	if err != nil {
		return err
	}
	claim.reservedRun = reserved
	return nil
}

func (e *TriggerEngine) claimInMemory(key string, expiresAt time.Time) error {
	now := e.now()

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopped {
		return ErrTriggerEngineStopped
	}

	e.purgeDeliveriesLocked(now)

	if _, exists := e.deliveries[key]; exists {
		return ErrWebhookReplayDetected
	}

	e.deliveries[key] = expiresAt
	return nil
}

func (e *TriggerEngine) releaseInMemory(keys ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, key := range keys {
		delete(e.deliveries, key)
	}
}

// claimPersistentWebhookDelivery stores one scheduled run for the delivery. A sender can use an ID
// again after the earlier run ended and its freshness window passed. The earlier run stays in the
// history, and the new run gets the next identity of the same delivery.
func (e *TriggerEngine) claimPersistentWebhookDelivery(
	ctx context.Context,
	trigger Trigger,
	deliveryID string,
) (*Run, error) {
	if ctx == nil {
		return nil, errors.New("automation: webhook delivery claim context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	e.mu.RLock()
	stopped := e.stopped
	e.mu.RUnlock()
	if stopped {
		return nil, ErrTriggerEngineStopped
	}

	created, err := e.createWebhookDeliveryRun(ctx, trigger, deliveryID, 0)
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, ErrRunAlreadyExists) {
		return nil, fmt.Errorf("automation: claim webhook delivery: %w", err)
	}

	latest, next, err := e.latestWebhookDeliveryRun(ctx, trigger.ID, deliveryID)
	if err != nil {
		return nil, fmt.Errorf("automation: inspect webhook delivery claim: %w", err)
	}
	if latest != nil && webhookDeliveryClaimActive(*latest, e.now(), e.webhookFreshnessWindow) {
		return nil, ErrWebhookReplayDetected
	}
	created, err = e.createWebhookDeliveryRun(ctx, trigger, deliveryID, next)
	if err != nil {
		if errors.Is(err, ErrRunAlreadyExists) {
			return nil, ErrWebhookReplayDetected
		}
		return nil, fmt.Errorf("automation: reclaim webhook delivery: %w", err)
	}
	return created, nil
}

func (e *TriggerEngine) createWebhookDeliveryRun(
	ctx context.Context,
	trigger Trigger,
	deliveryID string,
	sequence int,
) (*Run, error) {
	created, err := e.webhookDeliveries.CreateRun(ctx, Run{
		WorkspaceID: new(trigger.WorkspaceID), Attribution: runAttributionRecorded,
		ProfileID: strings.TrimSpace(trigger.ProfileID),
		ID:        webhookDeliveryRunID(trigger.ID, deliveryID, sequence),
		TriggerID: strings.TrimSpace(trigger.ID),
		FireID:    webhookDeliveryFireID(trigger.ID, deliveryID, sequence),
		Status:    RunScheduled,
		Attempt:   1,
		StartedAt: new(e.now()),
		Metadata: map[string]any{
			triggerDeliveryIDKey: strings.TrimSpace(deliveryID),
		},
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

// latestWebhookDeliveryRun returns the newest run of one delivery ID and the next free sequence.
// Sequences are contiguous, so doubling and then halving the step needs few reads, also for a
// sender that uses one constant ID.
func (e *TriggerEngine) latestWebhookDeliveryRun(
	ctx context.Context,
	triggerID string,
	deliveryID string,
) (*Run, int, error) {
	var latest *Run
	exists := func(sequence int) (bool, error) {
		run, err := e.webhookDeliveries.GetRun(ctx, webhookDeliveryRunID(triggerID, deliveryID, sequence))
		if errors.Is(err, ErrRunNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		latest = &run
		return true, nil
	}

	last, free := -1, 0
	for {
		found, err := exists(free)
		if err != nil {
			return nil, 0, err
		}
		if !found {
			break
		}
		last, free = free, free*2+1
	}
	for free-last > 1 {
		middle := last + (free-last)/2
		found, err := exists(middle)
		if err != nil {
			return nil, 0, err
		}
		if found {
			last = middle
		} else {
			free = middle
		}
	}
	return latest, free, nil
}

func (e *TriggerEngine) releaseWebhookDelivery(ctx context.Context, claim webhookDeliveryClaim) {
	e.releaseInMemory(claim.signatureKey, claim.deliveryKey)
	if claim.reservedRun == nil || e.webhookDeliveries == nil {
		return
	}
	// The claim belongs to the runtime. A route that lost its access must still release it.
	releaseCtx, cancel := persistenceContext(runtimeOwnedContext(ctx))
	defer cancel()
	if err := e.webhookDeliveries.DeleteRun(
		releaseCtx,
		claim.reservedRun.ID,
	); err != nil &&
		!errors.Is(err, ErrRunNotFound) {
		e.logger.Warn(
			"automation.trigger.webhook_delivery_release_failed",
			"run_id", strings.TrimSpace(claim.reservedRun.ID),
			"error", err,
		)
	}
}

func (e *TriggerEngine) purgeDeliveriesLocked(now time.Time) {
	maps.DeleteFunc(e.deliveries, func(_ string, expiresAt time.Time) bool {
		return !expiresAt.After(now)
	})
}

func webhookDeliveryKey(triggerID string, deliveryID string) string {
	return strings.TrimSpace(triggerID) + "\x00" + strings.TrimSpace(deliveryID)
}

// webhookSignatureKey identifies a message by its MAC bytes, because the header accepts two hex cases.
func webhookSignatureKey(triggerID string, mac []byte) string {
	return strings.TrimSpace(triggerID) + "\x00signature\x00" + hex.EncodeToString(mac)
}
