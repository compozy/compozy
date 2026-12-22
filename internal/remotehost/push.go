package remotehost

import (
	"context"
	"crypto/ed25519"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

// ErrPushRouteOff reports that phones cannot reach this computer now, so no phone is a push recipient.
var ErrPushRouteOff = errors.New("remotehost: hosted route is off")

// PushRecipient is a phone this computer would admit now (Business Rule 27).
type PushRecipient struct {
	DeviceID remoteproto.DeviceID
	// PushKey is nil when the attestation is missing or not signed by an admitted device key.
	PushKey *remoteproto.PushKey
}

type pushCloud interface {
	RelayPush(context.Context, remoteproto.ComputerID, ed25519.PrivateKey, remoteproto.PushRelayRequest) (
		remoteproto.PushRelayResult, error)
	PushOutcome(context.Context, remoteproto.ComputerID, ed25519.PrivateKey, string) (remoteproto.PushOutcome, error)
}

// PushIdentity returns the linked computer ID and its display name. The ID is empty while unlinked.
func (h *Host) PushIdentity() (remoteproto.ComputerID, string) {
	identity, run, _ := h.deviceState()
	if run == nil || run.unlinked.Load() {
		return "", h.Name()
	}
	return identity.ComputerID, h.Name()
}

// PushRecipients applies the mobile admission decision to every phone in the security snapshot.
func (h *Host) PushRecipients(ctx context.Context, now time.Time) ([]PushRecipient, error) {
	identity, run, _ := h.deviceState()
	// The lease says what the plan allows. The operator can still turn the hosted route off here.
	if identity.ComputerID == "" || run == nil || run.unlinked.Load() || !h.hostedRouteEnabled() {
		return nil, ErrPushRouteOff
	}
	return run.sessions.PushRecipients(ctx, now)
}

func (h *Host) hostedRouteEnabled() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.config.CloudRoute.Enabled
}

// HasPushPhones reports whether the account has a phone, so a computer without one can skip push work.
func (h *Host) HasPushPhones() bool {
	_, run, _ := h.deviceState()
	return run != nil && slices.ContainsFunc(
		run.sessions.Snapshot().Devices,
		func(device remoteproto.SnapshotDevice) bool { return device.Kind == remoteproto.DeviceKindMobile },
	)
}

// PushPhones names every phone of the security snapshot, including phones that are not recipients now.
func (h *Host) PushPhones(ctx context.Context) (map[remoteproto.DeviceID]string, error) {
	identity, run, _ := h.deviceState()
	if identity.ComputerID == "" {
		return nil, ErrNotLinked
	}
	snapshot, err := h.deviceSnapshot(ctx, identity, run)
	if err != nil {
		return nil, err
	}
	phones := make(map[remoteproto.DeviceID]string)
	for _, device := range snapshot.Devices {
		if device.Kind == remoteproto.DeviceKindMobile {
			phones[device.DeviceID] = string(device.DeviceID)
		}
	}
	if len(phones) == 0 || h.account.Status().AccountID != identity.AccountID {
		return phones, nil
	}
	// The cloud owns the names. Without it the ID still identifies the phone.
	devices, err := h.account.Devices(ctx)
	if err != nil {
		h.opts.Logger.DebugContext(ctx, "Could not read account device names", "code", hostFailureCode(err))
		return phones, nil
	}
	for _, device := range devices {
		if _, ok := phones[device.ID]; ok && device.Name != "" {
			phones[device.ID] = device.Name
		}
	}
	return phones, nil
}

// RelayPush sends one notification to Compozy Cloud with the computer link key.
func (h *Host) RelayPush(
	ctx context.Context, request remoteproto.PushRelayRequest,
) (remoteproto.PushRelayResult, error) {
	cloud, id, key, err := h.pushRelay()
	if err != nil {
		return remoteproto.PushRelayResult{}, err
	}
	return cloud.RelayPush(ctx, id, key, request)
}

// PushOutcome reads the stored per-phone state of one event.
func (h *Host) PushOutcome(ctx context.Context, eventID string) (remoteproto.PushOutcome, error) {
	cloud, id, key, err := h.pushRelay()
	if err != nil {
		return remoteproto.PushOutcome{}, err
	}
	return cloud.PushOutcome(ctx, id, key, eventID)
}

func (h *Host) pushRelay() (pushCloud, remoteproto.ComputerID, ed25519.PrivateKey, error) {
	cloud, ok := h.cloud.(pushCloud)
	identity, run, _ := h.deviceState()
	if !ok || identity.ComputerID == "" || run == nil || run.unlinked.Load() {
		return nil, "", nil, ErrNotLinked
	}
	return cloud, identity.ComputerID, run.control.key, nil
}

func (s *Sessions) PushRecipients(ctx context.Context, now time.Time) ([]PushRecipient, error) {
	s.serial.Lock()
	defer s.serial.Unlock()
	s.mu.RLock()
	admission := s.admission
	s.mu.RUnlock()
	if admission.blocked || admission.entitled(remoteproto.RouteCloud, now) != nil {
		return nil, ErrPushRouteOff
	}
	// The computer refuses every phone while its access confirmation is stale, so it notifies none.
	if err := accessFresh(remoteproto.DeviceKindMobile, admission.accessConfirmedAt, now); err != nil {
		return nil, err
	}
	recipients := make([]PushRecipient, 0, len(admission.snapshot.Devices))
	ceiling := remoteproto.ScopeCeiling(remoteproto.DeviceKindMobile)
	for _, device := range admission.snapshot.Devices {
		if device.Kind != remoteproto.DeviceKindMobile || s.locallyRevoked[device.DeviceID] ||
			len(effectiveScopes(ceiling, device, admission.policy.maxScopes)) == 0 {
			continue
		}
		allowed, err := s.admittedKeys(ctx, device, admission.policy.requireApproval)
		if err != nil {
			return nil, err
		}
		if len(allowed) == 0 {
			continue
		}
		recipient := PushRecipient{DeviceID: device.DeviceID}
		if device.PushAttestation != "" {
			if key, err := remoteproto.VerifyPushAttestation(
				device.PushAttestation,
				device.DeviceID,
				allowed,
			); err == nil {
				recipient.PushKey = &key
			}
		}
		recipients = append(recipients, recipient)
	}
	return recipients, nil
}

// admittedKeys returns the device keys that pass local approval. Without approval every snapshot key counts.
func (s *Sessions) admittedKeys(
	ctx context.Context, device remoteproto.SnapshotDevice, requireApproval bool,
) ([]string, error) {
	if !requireApproval {
		return slices.Clone(device.JKTs), nil
	}
	var approved []string
	for _, jkt := range device.JKTs {
		approval, err := s.store.RemoteApproval(ctx, device.DeviceID, jkt)
		if errors.Is(err, ErrMissing) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if approval.State == approvalApproved {
			approved = append(approved, jkt)
		}
	}
	return approved, nil
}
