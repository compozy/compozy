// SPDX-License-Identifier: FSL-1.1-MIT

package push

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	maxIdentifier   = 256
	relayMetricName = "push_relay_requests_total"
)

// routing is stored with the outbox row until a terminal state. It never holds plaintext.
type routing struct {
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
	JWE         string    `json:"jwe,omitempty"`
	WorkspaceID string    `json:"workspace_id"`
	Silent      bool      `json:"silent,omitempty"`
}

// Relay applies Business Rule 33 to one computer notification and returns the stored state per phone.
func (s *Service) Relay(
	ctx context.Context, computer store.ControlComputer, input remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	if !validRelay(input) {
		s.countRelay("invalid")
		return remoteproto.PushRelayResult{}, ErrInvalidInput
	}
	if input.Kind == remoteproto.PushKindNotice {
		// Separate provider collapse IDs even if a client sends the session group for a notice.
		sum := sha256.Sum256([]byte(string(computer.ID) + "\x00" + input.GroupKey))
		input.GroupKey = "notice:" + hex.EncodeToString(sum[:16])
	}
	now := s.config.Now()
	result := remoteproto.PushRelayResult{Results: make([]remoteproto.PushDeviceResult, 0, len(input.Envelopes))}
	err := s.db.Transaction(ctx, func(q *store.Queries) error {
		result.Results = result.Results[:0]
		if err := lockAccount(ctx, q, computer.AccountID); err != nil {
			return err
		}
		current, err := admitComputer(ctx, q, computer)
		if err != nil {
			return err
		}
		entitled, err := s.config.Entitled(ctx, q, computer.AccountID, now)
		if err != nil {
			return err
		}
		if input.Kind == remoteproto.PushKindResolved {
			if err := q.ResolvePushRequest(
				ctx, computer.AccountID, computer.ID, input.RequestID, now, now.Add(ResolvedMarkerTTL),
			); err != nil {
				return err
			}
		}
		ids := make([]remoteproto.DeviceID, 0, len(input.Envelopes))
		for _, envelope := range input.Envelopes {
			ids = append(ids, envelope.DeviceID)
		}
		devices, err := q.PushRelayDevices(ctx, ids)
		if err != nil {
			return err
		}
		relay := relayContext{q: q, computer: current, input: input, devices: devices, entitled: entitled, now: now}
		for _, envelope := range input.Envelopes {
			state, reason, err := relay.enqueue(ctx, envelope)
			if err != nil {
				return err
			}
			result.Results = append(result.Results, remoteproto.PushDeviceResult{
				DeviceID: envelope.DeviceID, State: state, Reason: reason,
			})
		}
		return nil
	})
	if err != nil {
		s.countRelay("error")
		return remoteproto.PushRelayResult{}, err
	}
	s.countRelay("ok")
	for _, device := range result.Results {
		if device.State == remoteproto.PushStateDropped {
			s.logDrop(ctx, input.EventID, device.DeviceID, device.Reason)
		}
	}
	s.notify()
	return result, nil
}

// admitComputer returns the current row of a computer that is still linked to its active account.
func admitComputer(
	ctx context.Context, q *store.Queries, computer store.ControlComputer,
) (store.ControlComputer, error) {
	current, err := q.ControlComputer(ctx, computer.ID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && (current.AccountID != computer.AccountID ||
		!current.UnlinkedAt.IsZero() || current.Key != computer.Key)) {
		return store.ControlComputer{}, ErrComputerNotLinked
	}
	if err != nil {
		return store.ControlComputer{}, err
	}
	account, err := q.ControlAccount(ctx, computer.AccountID)
	if err != nil {
		return store.ControlComputer{}, err
	}
	if account.State != accountActive {
		return store.ControlComputer{}, ErrAccountSuspended
	}
	return current, nil
}

// Outcome returns the stored per-phone state of one event of the calling computer.
func (s *Service) Outcome(
	ctx context.Context, computer store.ControlComputer, eventID string,
) (remoteproto.PushOutcome, error) {
	if eventID == "" || len(eventID) > maxIdentifier {
		return remoteproto.PushOutcome{}, ErrInvalidInput
	}
	results, err := s.db.PushOutcome(ctx, computer.ID, eventID)
	if err != nil {
		return remoteproto.PushOutcome{}, err
	}
	for index := range results {
		if results[index].Platform == "" {
			results[index].Platform = unregisteredPlatform(results[index].ProviderCode)
		}
	}
	return remoteproto.PushOutcome{EventID: eventID, Results: results}, nil
}

// unregisteredPlatform names the push service of a token it no longer knows. Its registration is gone, so only
// the provider code still tells the services apart.
func unregisteredPlatform(code string) string {
	switch code {
	case fcmUnregistered:
		return remoteproto.PushPlatformFCM
	case apnsUnregistered, apnsBadToken, apnsGone:
		return remoteproto.PushPlatformAPNs
	default:
		return ""
	}
}

type relayContext struct {
	q        *store.Queries
	computer store.ControlComputer
	input    remoteproto.PushRelayRequest
	devices  map[remoteproto.DeviceID]store.PushDevice
	entitled bool
	now      time.Time
}

func (r *relayContext) enqueue(ctx context.Context, envelope remoteproto.PushEnvelope) (string, string, error) {
	reason, err := r.dropReason(ctx, envelope.DeviceID)
	if err != nil {
		return "", "", err
	}
	device := r.devices[envelope.DeviceID]
	entry := store.PushOutboxEntry{
		ID: "pob_" + rand.Text(), EventID: r.input.EventID, DeviceID: envelope.DeviceID,
		AccountID: r.computer.AccountID, ComputerID: r.computer.ID, SessionID: r.input.SessionID,
		RequestID: r.input.RequestID, GroupKey: r.input.GroupKey, Seq: r.input.Seq, Kind: r.input.Kind,
		Fallback: envelope.Fallback, State: remoteproto.PushStateQueued, CreatedAt: r.now,
	}
	if device.AccountID != r.computer.AccountID {
		// A foreign device row must not reference another account in this account's outbox.
		return remoteproto.PushStateDropped, remoteproto.PushReasonNotSameAccount, nil
	}
	if reason != "" {
		entry.State, entry.Reason, entry.TerminalAt = remoteproto.PushStateDropped, reason, r.now
	} else {
		payload, err := json.Marshal(routing{
			JWE: envelope.JWE, WorkspaceID: r.input.WorkspaceID, Silent: r.input.Silent,
			ExpiresAt: providerDeadline(r.now, r.input.ExpiresAt),
		})
		if err != nil {
			return "", "", err
		}
		entry.Payload = payload
	}
	state, stored, inserted, err := r.q.InsertPushOutbox(ctx, entry)
	if err != nil {
		return "", "", err
	}
	// A retry can carry a newer sequence. It must not supersede its own queued row.
	if inserted && state == remoteproto.PushStateQueued && alertKind(r.input.Kind) {
		if _, err := r.q.SupersedePushAlerts(
			ctx, envelope.DeviceID, r.input.GroupKey, r.input.Seq, r.input.Kind == remoteproto.PushKindNotice, r.now,
		); err != nil {
			return "", "", err
		}
	}
	return state, stored, nil
}

func (r *relayContext) dropReason(ctx context.Context, id remoteproto.DeviceID) (string, error) {
	device, ok := r.devices[id]
	if !ok {
		return remoteproto.PushReasonNotSameAccount, nil
	}
	reason, err := recipientReason(ctx, r.q, device, r.computer, r.input.Kind, r.entitled)
	if err != nil || reason != "" {
		return reason, err
	}
	if !alertKind(r.input.Kind) {
		return "", nil
	}
	if r.input.RequestID != "" {
		resolved, err := r.q.PushRequestResolved(ctx, r.computer.ID, r.input.RequestID, r.now)
		if err != nil || resolved {
			return remoteproto.PushReasonResolved, err
		}
	}
	newer, err := r.q.NewerPushAlertExists(
		ctx, id, r.input.GroupKey, r.input.Seq, r.input.Kind == remoteproto.PushKindNotice,
	)
	if err != nil || newer {
		return remoteproto.PushReasonSuperseded, err
	}
	return "", nil
}

// recipientReason returns why a phone must not get a notification of a computer now, or an empty string
// (Business Rule 27). The caller passes the current computer row, and the hosted route and the scopes are read
// here, because the computer can hold an older snapshot and an alert can wait for a retry.
func recipientReason(
	ctx context.Context, q *store.Queries, device store.PushDevice, computer store.ControlComputer, kind string,
	entitled bool,
) (string, error) {
	switch {
	case device.AccountID != computer.AccountID:
		return remoteproto.PushReasonNotSameAccount, nil
	case device.Revoked:
		return remoteproto.PushReasonDeviceRevoked, nil
	case device.Kind != remoteproto.DeviceKindMobile || !device.Registered:
		return remoteproto.PushReasonNotRegistered, nil
	case !entitled:
		return remoteproto.PushReasonPlanRequired, nil
	case !computer.RemoteEnabled || computer.PlanLimited:
		return remoteproto.PushReasonNotEligible, nil
	}
	hosted, err := q.HostedRouteOn(ctx, computer.ID)
	if err != nil {
		return "", err
	}
	if !hosted {
		return remoteproto.PushReasonNotEligible, nil
	}
	scopes, err := q.EffectiveControlScopes(
		ctx, store.ControlDevice{ID: device.ID, Kind: string(device.Kind)}, computer.ID,
	)
	if err != nil {
		return "", err
	}
	switch {
	case len(scopes) == 0:
		return remoteproto.PushReasonNotEligible, nil
	case (kind == remoteproto.PushKindNeedsYou || kind == remoteproto.PushKindResolved ||
		kind == remoteproto.PushKindReminder) && !device.Prefs.NeedsYou,
		kind == remoteproto.PushKindFinished && !device.Prefs.Finished,
		kind == remoteproto.PushKindNotice && !device.Prefs.Notices:
		return remoteproto.PushReasonKindDisabled, nil
	case slices.Contains(device.Prefs.MutedComputers, computer.ID):
		return remoteproto.PushReasonComputerMuted, nil
	}
	return "", nil
}

func alertKind(kind string) bool {
	return kind == remoteproto.PushKindNeedsYou || kind == remoteproto.PushKindFinished ||
		kind == remoteproto.PushKindReminder || kind == remoteproto.PushKindNotice
}

func validRelay(input remoteproto.PushRelayRequest) bool {
	if !validIdentifier(input.EventID) || !validIdentifier(input.SessionID) || !validIdentifier(input.GroupKey) ||
		len(input.WorkspaceID) > maxIdentifier || len(input.RequestID) > maxIdentifier || input.Seq <= 0 ||
		len(input.Envelopes) == 0 || len(input.Envelopes) > remoteproto.PushMaxEnvelopes {
		return false
	}
	switch input.Kind {
	case remoteproto.PushKindNeedsYou, remoteproto.PushKindResolved:
		if input.RequestID == "" {
			return false
		}
	case remoteproto.PushKindReminder, remoteproto.PushKindNotice:
		if input.RequestID != "" {
			return false
		}
	case remoteproto.PushKindFinished, remoteproto.PushKindTest:
	default:
		return false
	}
	seen := make(map[remoteproto.DeviceID]bool, len(input.Envelopes))
	for _, envelope := range input.Envelopes {
		if !validIdentifier(string(envelope.DeviceID)) || seen[envelope.DeviceID] ||
			!validEnvelope(input.Kind, envelope) {
			return false
		}
		seen[envelope.DeviceID] = true
	}
	return true
}

func validEnvelope(kind string, envelope remoteproto.PushEnvelope) bool {
	if kind == remoteproto.PushKindResolved {
		return envelope.JWE == "" && envelope.Fallback == ""
	}
	if envelope.JWE != "" {
		return envelope.Fallback == "" && sealed(envelope.JWE)
	}
	return envelope.Fallback == remoteproto.PushFallbackNamed || envelope.Fallback == remoteproto.PushFallbackAnonymous
}

// sealed accepts only a compact JWE with the push algorithms, so readable text can never enter the outbox.
func sealed(value string) bool {
	if len(value) > remoteproto.PushMaxJWEBytes {
		return false
	}
	_, err := jose.ParseEncryptedCompact(
		value, []jose.KeyAlgorithm{jose.ECDH_ES}, []jose.ContentEncryption{jose.A256GCM},
	)
	return err == nil
}

func validIdentifier(value string) bool {
	return value != "" && len(value) <= maxIdentifier
}

func (s *Service) countRelay(result string) {
	s.config.Metrics.Count(relayMetricName, observe.Labels{"result": result})
}
