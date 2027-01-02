// SPDX-License-Identifier: FSL-1.1-MIT

package push

import (
	"context"
	"encoding/json/v2"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	// One batch is sent concurrently, so its lease covers a single send plus the record of its result.
	claimBatch    = 20
	claimLease    = 30 * time.Second
	recordTimeout = 5 * time.Second
	retryBase     = 5 * time.Second
	pollInterval  = time.Second
	sweepInterval = time.Minute
	sendTimeout   = 10 * time.Second

	sendMetricName    = "push_send_total"
	latencyMetricName = "push_send_latency_seconds"
	// DepthMetricName is the gauge name of queued outbox rows.
	DepthMetricName = "push_outbox_depth"
)

// Run delivers queued outbox rows until ctx ends. A relay wakes it at once; a tick catches retries.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var swept time.Time
	for {
		if now := s.config.Now(); now.Sub(swept) >= sweepInterval {
			if err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
				s.config.Logger.WarnContext(ctx, "push.sweep_failed", "error", err)
			}
			swept = now
		}
		for {
			delivered, err := s.DeliverDue(ctx)
			if err != nil && ctx.Err() == nil {
				s.config.Logger.WarnContext(ctx, "push.claim_failed", "error", err)
			}
			if err != nil || delivered < claimBatch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Sweep drops payloads past the outbox lifetime and purges old terminal rows and markers.
func (s *Service) Sweep(ctx context.Context) error {
	now := s.config.Now()
	return s.db.SweepPushOutbox(ctx, now, now.Add(-OutboxLifetime), now.Add(-TerminalRetention))
}

// Depth returns the gauge sample of rows that wait for delivery.
func (s *Service) Depth(ctx context.Context) (observe.Sample, error) {
	depth, err := s.db.PushOutboxDepth(ctx)
	return observe.Sample{Name: DepthMetricName, Value: float64(depth)}, err
}

// DeliverDue claims one batch of due rows and sends them concurrently. It returns the claimed count.
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	now := s.config.Now()
	entries, err := s.db.ClaimPushOutbox(ctx, now, now.Add(claimLease), claimBatch)
	if err != nil {
		return 0, err
	}
	failures := make([]error, len(entries))
	var group sync.WaitGroup
	for index, entry := range entries {
		group.Go(func() { failures[index] = s.deliver(ctx, entry) })
	}
	group.Wait()
	return len(entries), errors.Join(failures...)
}

func (s *Service) deliver(ctx context.Context, entry store.PushOutboxEntry) error {
	now := s.config.Now()
	if now.Sub(entry.CreatedAt) > OutboxLifetime || entry.Payload == nil {
		return s.drop(ctx, entry, remoteproto.PushReasonExpired)
	}
	target, err := s.db.PushDeliveryTarget(ctx, entry.DeviceID, entry.ComputerID)
	if errors.Is(err, store.ErrNotFound) {
		return s.drop(ctx, entry, remoteproto.PushReasonNotRegistered)
	}
	if err != nil {
		return err
	}
	for _, check := range []func(context.Context, store.PushOutboxEntry, time.Time) (string, error){
		s.accessReason, s.staleReason,
	} {
		reason, err := check(ctx, entry, now)
		if err != nil {
			return err
		}
		if reason != "" {
			return s.drop(ctx, entry, reason)
		}
	}
	var route routing
	if err := json.Unmarshal(entry.Payload, &route); err != nil {
		return s.drop(ctx, entry, remoteproto.PushReasonExpired)
	}
	if !route.ExpiresAt.IsZero() && !route.ExpiresAt.After(now) {
		return s.drop(ctx, entry, remoteproto.PushReasonExpired)
	}
	sender := s.senders[target.Platform]
	if sender == nil {
		s.countSend(target.Platform, "not_configured")
		if entry.Kind == remoteproto.PushKindNotice {
			return s.drop(ctx, entry, remoteproto.PushReasonNotEligible)
		}
		return s.db.FinishPushOutbox(
			ctx, entry.ID, remoteproto.PushStateProviderRejected, "", "not_configured", now,
		)
	}
	message := Message{
		Token:       target.Token,
		Environment: target.Environment,
		Kind:        entry.Kind,
		EventID:     entry.EventID,
		DeviceID:    entry.DeviceID,
		SessionID:   entry.SessionID,
		WorkspaceID: route.WorkspaceID,
		RequestID:   entry.RequestID,
		ComputerID:  entry.ComputerID,
		GroupKey:    entry.GroupKey,
		Seq:         entry.Seq,
		Silent:      route.Silent,
		JWE:         route.JWE,
		ExpiresAt:   providerDeadline(now, route.ExpiresAt),
	}
	if entry.Fallback != remoteproto.PushFallbackAnonymous {
		message.Computer = target.ComputerName
	}
	return s.send(ctx, entry, target, sender, message)
}

func (s *Service) send(
	ctx context.Context, entry store.PushOutboxEntry, target store.PushDeliveryTarget, sender Sender, message Message,
) error {
	var dispatched bool
	if entry.Kind == remoteproto.PushKindNotice {
		message.BeginDispatch = func(ctx context.Context) error {
			err := s.db.BeginNoticeDispatch(ctx, entry.ID, entry.Attempts)
			dispatched = err == nil
			return err
		}
	}
	sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
	started := time.Now()
	result := sender.Send(sendCtx, message)
	cancel()
	s.config.Metrics.Duration(latencyMetricName, time.Since(started))
	// Shutdown must not lose an answer the provider already gave, or the row would be sent twice.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if result.DispatchError != nil {
		return result.DispatchError
	}
	if entry.Kind == remoteproto.PushKindNotice && !dispatched && !result.Retry {
		return s.db.FinishPushOutbox(recordCtx, entry.ID, remoteproto.PushStateDropped,
			remoteproto.PushReasonNotEligible, result.Code, s.config.Now())
	}
	return s.record(recordCtx, entry, target, result)
}

// accessReason repeats the access checks of the relay before each send. An alert can wait for a retry, and
// the link, the remote access, the hosted route, the scopes, the plan, or the preferences can change in that time
// (Business Rule 27).
func (s *Service) accessReason(ctx context.Context, entry store.PushOutboxEntry, now time.Time) (string, error) {
	account, err := s.db.ControlAccount(ctx, entry.AccountID)
	if err != nil {
		return "", err
	}
	computer, err := s.db.ControlComputer(ctx, entry.ComputerID)
	if err != nil {
		return "", err
	}
	if account.State != accountActive || computer.AccountID != entry.AccountID || !computer.UnlinkedAt.IsZero() {
		return remoteproto.PushReasonNotEligible, nil
	}
	entitled, err := s.config.Entitled(ctx, s.db.Queries, entry.AccountID, now)
	if err != nil {
		return "", err
	}
	devices, err := s.db.PushRelayDevices(ctx, []remoteproto.DeviceID{entry.DeviceID})
	if err != nil {
		return "", err
	}
	return recipientReason(ctx, s.db.Queries, devices[entry.DeviceID], computer, entry.Kind, entitled)
}

// staleReason drops an alert that became obsolete while it was claimed or waited for a retry. The relay
// only clears queued rows, so a claimed row needs this second look.
func (s *Service) staleReason(ctx context.Context, entry store.PushOutboxEntry, now time.Time) (string, error) {
	if !alertKind(entry.Kind) {
		return "", nil
	}
	if entry.RequestID != "" {
		resolved, err := s.db.PushRequestResolved(ctx, entry.ComputerID, entry.RequestID, now)
		if err != nil {
			return "", err
		}
		if resolved {
			return remoteproto.PushReasonResolved, nil
		}
	}
	newer, err := s.db.NewerPushAlertExists(
		ctx, entry.DeviceID, entry.GroupKey, entry.Seq, entry.Kind == remoteproto.PushKindNotice,
	)
	if err != nil || !newer {
		return "", err
	}
	return remoteproto.PushReasonSuperseded, nil
}

func (s *Service) record(
	ctx context.Context, entry store.PushOutboxEntry, target store.PushDeliveryTarget, result Result,
) error {
	now := s.config.Now()
	attrs := []any{"event_id", entry.EventID, "device_id", entry.DeviceID, "platform", target.Platform}
	switch {
	case result.Accepted:
		s.countSend(target.Platform, "accepted")
		s.config.Logger.InfoContext(ctx, "push.sent", attrs...)
		return s.db.FinishPushOutbox(ctx, entry.ID, remoteproto.PushStateProviderAccepted, "", result.Code, now)
	case result.Unregistered:
		s.countSend(target.Platform, "unregistered")
		s.config.Logger.InfoContext(ctx, "push.token_invalid", append(attrs, "code", result.Code)...)
		if err := s.removeToken(ctx, entry, target.Token); err != nil {
			return err
		}
		return s.db.FinishPushOutbox(ctx, entry.ID, remoteproto.PushStateProviderRejected, "", result.Code, now)
	case result.Retry:
		next := now.Add(retryBase << min(max(entry.Attempts-1, 0), 8))
		if next.Sub(entry.CreatedAt) > OutboxLifetime {
			s.countSend(target.Platform, "expired")
			return s.drop(ctx, entry, remoteproto.PushReasonExpired)
		}
		s.countSend(target.Platform, "retry")
		return s.db.RetryPushOutbox(ctx, entry.ID, result.Code, next)
	default:
		s.countSend(target.Platform, "rejected")
		s.config.Logger.InfoContext(ctx, "push.rejected", append(attrs, "code", result.Code)...)
		return s.db.FinishPushOutbox(ctx, entry.ID, remoteproto.PushStateProviderRejected, "", result.Code, now)
	}
}

// removeToken deletes a registration the provider no longer knows and drops its attestation from the snapshot.
func (s *Service) removeToken(ctx context.Context, entry store.PushOutboxEntry, token string) error {
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := lockAccount(ctx, q, entry.AccountID); err != nil {
			return err
		}
		deleted, err := q.DeletePushRegistrationToken(ctx, entry.DeviceID, token)
		if err != nil || !deleted {
			return err
		}
		return advanceSnapshot(ctx, q, entry.AccountID)
	})
}

func (s *Service) drop(ctx context.Context, entry store.PushOutboxEntry, reason string) error {
	s.logDrop(ctx, entry.EventID, entry.DeviceID, reason)
	return s.db.FinishPushOutbox(ctx, entry.ID, remoteproto.PushStateDropped, reason, "", s.config.Now())
}

func (s *Service) logDrop(ctx context.Context, eventID string, device remoteproto.DeviceID, reason string) {
	s.config.Logger.InfoContext(ctx, "push.dropped", "event_id", eventID, "device_id", device, "reason", reason)
}

func (s *Service) countSend(platform, result string) {
	s.config.Metrics.Count(sendMetricName, observe.Labels{"platform": platform, "result": result})
}
