package remotehost_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
)

// Invariant: a phone receives notifications only while this computer would admit its session request
// (Business Rule 27). Owning layer: remotehost Sessions admission.
func TestPushRecipients(t *testing.T) {
	t.Parallel()
	const phone remoteproto.DeviceID = "dev_member"

	// newPhoneFixture links dev_member as a phone with a valid push key on a hosted-route plan.
	newPhoneFixture := func(
		t *testing.T, approval bool, plan ...remoteproto.RouteKind,
	) (*sessionFixture, remoteproto.PushKey) {
		t.Helper()
		f := newSessionFixture(t, approval, nil)
		private, err := ecdh.P256().GenerateKey(rand.Reader)
		remoteOK(t, err)
		key, err := remoteproto.NewPushKey(private.PublicKey())
		remoteOK(t, err)
		attestation, err := remoteproto.BuildPushAttestation(f.keys[phone], key, phone, f.clock.Now())
		remoteOK(t, err)
		f.snapshot.SecurityEpoch++
		device := &f.snapshot.Devices[1]
		device.Kind, device.PushAttestation = remoteproto.DeviceKindMobile, attestation
		device.Scopes = remoteproto.ScopeCeiling(remoteproto.DeviceKindMobile)
		_, err = f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
		remoteOK(t, f.sessions.ApplyLease(t.Context(), remoteproto.EntitlementLease{
			ComputerID: f.identity.ComputerID, AccountID: f.identity.AccountID, Plan: "pro", Sequence: 1,
			AllowedRoutes: plan, SecurityEpoch: f.snapshot.SecurityEpoch,
			ValidUntil: f.clock.Now().Add(remoteproto.LeaseTTL).Unix(),
		}))
		return f, key
	}
	applyPhone := func(t *testing.T, f *sessionFixture, change func(device *remoteproto.SnapshotDevice)) {
		t.Helper()
		f.snapshot.SecurityEpoch++
		change(&f.snapshot.Devices[1])
		_, err := f.sessions.ApplySnapshot(t.Context(), f.snapshot)
		remoteOK(t, err)
	}
	recipients := func(t *testing.T, f *sessionFixture) []remotehost.PushRecipient {
		t.Helper()
		got, err := f.sessions.PushRecipients(t.Context(), f.clock.Now())
		remoteOK(t, err)
		return got
	}

	t.Run("Should return only phones and the attested push key", func(t *testing.T) {
		t.Parallel()
		// UT-074.
		f, key := newPhoneFixture(t, false, remoteproto.RouteCloud)
		remoteEqual(t, []remotehost.PushRecipient{{DeviceID: phone, PushKey: &key}}, recipients(t, f))
	})
	t.Run("Should keep a phone without a valid attestation as a recipient without a key", func(t *testing.T) {
		t.Parallel()
		// UT-074. Safety Invariant 12: a key that the device did not sign never seals text.
		f, key := newPhoneFixture(t, false, remoteproto.RouteCloud)
		forged, err := remoteproto.BuildPushAttestation(f.keys["dev_admin"], key, phone, f.clock.Now())
		remoteOK(t, err)
		for _, attestation := range []string{"", forged} {
			applyPhone(t, f, func(device *remoteproto.SnapshotDevice) { device.PushAttestation = attestation })
			remoteEqual(t, []remotehost.PushRecipient{{DeviceID: phone}}, recipients(t, f))
		}
	})
	t.Run("Should exclude a revoked phone", func(t *testing.T) {
		t.Parallel()
		// UT-074.
		f, _ := newPhoneFixture(t, false, remoteproto.RouteCloud)
		_, err := f.sessions.RevokeDevice(t.Context(), phone)
		remoteOK(t, err)
		remoteEqual(t, 0, len(recipients(t, f)))
	})
	t.Run("Should wait for a local approval when the computer requires one", func(t *testing.T) {
		t.Parallel()
		// UT-074.
		f, key := newPhoneFixture(t, true, remoteproto.RouteCloud)
		remoteEqual(t, 0, len(recipients(t, f)))
		_, err := f.sessions.Mint(t.Context(), f.mintInput(
			t,
			phone,
			f.snapshot.SecurityEpoch,
			remoteproto.RouteCloud,
			remotehost.ListenerHosted,
			remoteproto.ScopeSessions,
		))
		remoteEqual(t, "device_pending_approval", remotehost.DescribeError(err).Code)
		remoteEqual(t, 0, len(recipients(t, f)))
		remoteOK(t, f.sessions.DecideLocal(t.Context(), phone, "", true))
		remoteEqual(t, []remotehost.PushRecipient{{DeviceID: phone, PushKey: &key}}, recipients(t, f))
	})
	t.Run("Should exclude a phone without an effective scope", func(t *testing.T) {
		t.Parallel()
		// UT-074. Both the device grant and the ceiling of this computer can empty the scopes.
		f, _ := newPhoneFixture(t, false, remoteproto.RouteCloud)
		remoteOK(t, f.sessions.Reconfigure(t.Context(), false, []remoteproto.Scope{remoteproto.ScopeFilesR}))
		remoteEqual(t, 0, len(recipients(t, f)))
		remoteOK(t, f.sessions.Reconfigure(t.Context(), false, nil))
		remoteEqual(t, 1, len(recipients(t, f)))
		applyPhone(t, f, func(device *remoteproto.SnapshotDevice) { device.Scopes = nil })
		remoteEqual(t, 0, len(recipients(t, f)))
	})
	t.Run("Should notify no phone while the access confirmation is stale", func(t *testing.T) {
		t.Parallel()
		// Business Rule 27. The computer refuses a phone request at this time (Business Rule 19).
		f, key := newPhoneFixture(t, false, remoteproto.RouteCloud)
		f.clock.Advance(remotehost.MobileFreshness + time.Second)
		_, err := f.sessions.PushRecipients(t.Context(), f.clock.Now())
		remoteErrorIs(t, err, remotehost.ErrAccessUnconfirmed)
		f.sessions.ConfirmAccess()
		remoteEqual(t, []remotehost.PushRecipient{{DeviceID: phone, PushKey: &key}}, recipients(t, f))
	})
	t.Run("Should report the route off when the plan has no hosted route or the lease ended", func(t *testing.T) {
		t.Parallel()
		// UT-074.
		f, _ := newPhoneFixture(t, false, remoteproto.RouteDirect, remoteproto.RouteSSH)
		_, err := f.sessions.PushRecipients(t.Context(), f.clock.Now())
		remoteErrorIs(t, err, remotehost.ErrPushRouteOff)
		paid, _ := newPhoneFixture(t, false, remoteproto.RouteCloud)
		paid.clock.Advance(remoteproto.LeaseTTL)
		_, err = paid.sessions.PushRecipients(t.Context(), paid.clock.Now())
		remoteErrorIs(t, err, remotehost.ErrPushRouteOff)
	})
}
