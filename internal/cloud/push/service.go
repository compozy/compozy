// SPDX-License-Identifier: FSL-1.1-MIT

// Package push stores phone push registrations and relays computer notifications to APNs and FCM.
package push

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	// OutboxLifetime bounds how long the cloud keeps a payload.
	OutboxLifetime = 10 * time.Minute
	// TerminalRetention keeps terminal rows without payload for dedupe and outcome reads.
	TerminalRetention = 24 * time.Hour
	// ResolvedMarkerTTL drops a late alert of a resolved request.
	ResolvedMarkerTTL = 10 * time.Minute
	maxTokenBytes     = 4096
	accountActive     = "active"
)

// Entitlement reports whether an account holds Pro. It runs inside the relay transaction and before each send.
type Entitlement func(ctx context.Context, q *store.Queries, accountID string, now time.Time) (bool, error)

type Config struct {
	Metrics  *observe.Metrics
	Logger   *slog.Logger
	Now      func() time.Time
	Entitled Entitlement
	APNs     Sender
	FCM      Sender
}

type Service struct {
	db      *store.Store
	config  Config
	wake    chan struct{}
	senders map[string]Sender
}

// Principal is the authenticated device that calls a registration route, with the key and the session it used.
type Principal struct {
	AccountID string
	DeviceID  remoteproto.DeviceID
	JKT       string
	SessionID string
}

type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	return e.Code
}

var (
	ErrInvalidInput = &Error{http.StatusBadRequest, "invalid_request", "Invalid request."}
	ErrUnauthorized = &Error{http.StatusUnauthorized, "unauthorized", "Authentication required."}
	ErrNotMobile    = &Error{
		http.StatusForbidden, "device_kind_not_mobile", "Only phones can register for push notifications.",
	}
	ErrAttestation = &Error{
		http.StatusBadRequest, "invalid_push_attestation", "The push key attestation is not valid.",
	}
	ErrComputerNotLinked = &Error{http.StatusNotFound, "computer_not_linked", "This computer is not linked."}
	ErrAccountSuspended  = &Error{
		http.StatusForbidden, "account_suspended", "This account is suspended. Contact support@compozy.com.",
	}
	ErrAccountDeleting = &Error{
		http.StatusConflict, "account_deleting", "Your account is being deleted. Try again in a few minutes.",
	}
)

func New(db *store.Store, config Config) *Service {
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	if config.Entitled == nil {
		config.Entitled = func(context.Context, *store.Queries, string, time.Time) (bool, error) { return false, nil }
	}
	senders := make(map[string]Sender, 2)
	if config.APNs != nil {
		senders[remoteproto.PushPlatformAPNs] = config.APNs
	}
	if config.FCM != nil {
		senders[remoteproto.PushPlatformFCM] = config.FCM
	}
	return &Service{db: db, config: config, wake: make(chan struct{}, 1), senders: senders}
}

// Register upserts the caller's registration. The security epoch moves only when the snapshot attestation
// changes: a new push key, or an attestation whose device key is no longer active. A token belongs to one phone,
// so registering it removes it from every other device, also when a failed sign-out left it in another account.
func (s *Service) Register(ctx context.Context, principal Principal, input remoteproto.PushRegistration) error {
	if !validRegistration(input) {
		return ErrInvalidInput
	}
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := lockRegistration(ctx, q, principal, input); err != nil {
			return err
		}
		device, err := registrationDevice(ctx, q, principal)
		if err != nil {
			return err
		}
		key, err := remoteproto.VerifyPushAttestation(input.PushAttestation, principal.DeviceID, device.JKTs)
		if err != nil {
			return ErrAttestation
		}
		kid, err := key.Thumbprint()
		if err != nil {
			return ErrAttestation
		}
		previous, err := q.PushRegistration(ctx, principal.DeviceID)
		exists := err == nil
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		next := store.PushRegistration{
			DeviceID: principal.DeviceID, Platform: input.Platform, Token: input.Token,
			Environment: input.Environment, Attestation: input.PushAttestation, KeyID: kid,
			Prefs: remoteproto.PushPrefs{NeedsYou: true}, UpdatedAt: s.config.Now(),
		}
		if exists {
			next.Prefs = previous.Prefs
			// An older app can register again without preferences after a downgrade.
			next.Prefs.Notices = false
			if previous.KeyID == kid && attestationHolds(previous.Attestation, device) {
				// A fresh signature over an unchanged key must not move the epoch.
				next.Attestation = previous.Attestation
			}
		}
		if input.Prefs != nil {
			next.Prefs = normalizedPrefs(*input.Prefs)
		}
		changed, err := q.DeleteOtherPushTokens(ctx, principal.DeviceID, input.Platform, input.Token)
		if err != nil {
			return err
		}
		if !exists || !sameRegistration(previous, next) {
			if err := q.UpsertPushRegistration(ctx, next); err != nil {
				return err
			}
		}
		if !exists || previous.Attestation != next.Attestation {
			changed = append(changed, principal.AccountID)
		}
		slices.Sort(changed)
		for _, accountID := range slices.Compact(changed) {
			if err := advanceSnapshot(ctx, q, accountID); err != nil {
				return err
			}
		}
		return nil
	})
}

// lockRegistration locks the token, then the caller's account and every account that loses the token. The
// sorted order keeps two phones that swap tokens from blocking each other.
func lockRegistration(
	ctx context.Context, q *store.Queries, principal Principal, input remoteproto.PushRegistration,
) error {
	if principal.AccountID == "" || principal.DeviceID == "" {
		return ErrUnauthorized
	}
	if err := q.LockPushToken(ctx, input.Platform, input.Token); err != nil {
		return err
	}
	accounts, err := q.OtherPushTokenAccounts(ctx, principal.DeviceID, input.Platform, input.Token)
	if err != nil {
		return err
	}
	accounts = append(accounts, principal.AccountID)
	slices.Sort(accounts)
	for _, accountID := range slices.Compact(accounts) {
		err := lockAccount(ctx, q, accountID)
		if errors.Is(err, ErrUnauthorized) && accountID != principal.AccountID {
			continue // A deleted account took its registrations with it.
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func advanceSnapshot(ctx context.Context, q *store.Queries, accountID string) error {
	_, err := q.AdvanceSecurity(ctx, store.ControlEvent{Type: remoteproto.ControlSnapshot, AccountID: accountID})
	return err
}

// Unregister deletes the caller's registration and removes its attestation from the snapshot.
func (s *Service) Unregister(ctx context.Context, principal Principal) error {
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		if principal.AccountID == "" || principal.DeviceID == "" {
			return ErrUnauthorized
		}
		if err := lockAccount(ctx, q, principal.AccountID); err != nil {
			return err
		}
		if _, err := registrationDevice(ctx, q, principal); err != nil {
			return err
		}
		previous, err := q.PushRegistration(ctx, principal.DeviceID)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		deleted, err := q.DeletePushRegistrationToken(ctx, principal.DeviceID, previous.Token)
		if err != nil || !deleted || previous.Attestation == "" {
			return err
		}
		return advanceSnapshot(ctx, q, principal.AccountID)
	})
}

// registrationDevice reads the calling phone. The caller holds the account lock, so a sign-out, a suspension,
// or a deletion that ended after the request authenticated is visible here.
func registrationDevice(ctx context.Context, q *store.Queries, principal Principal) (store.PushDevice, error) {
	account, err := q.ControlAccount(ctx, principal.AccountID)
	if err != nil {
		return store.PushDevice{}, err
	}
	switch account.State {
	case accountActive:
	case "deleting":
		return store.PushDevice{}, ErrAccountDeleting
	default:
		return store.PushDevice{}, ErrAccountSuspended
	}
	device, err := q.PushRegistrationDevice(ctx, principal.DeviceID)
	if errors.Is(err, store.ErrNotFound) {
		return store.PushDevice{}, ErrUnauthorized
	}
	if err != nil {
		return store.PushDevice{}, err
	}
	if device.AccountID != principal.AccountID || device.Revoked {
		return store.PushDevice{}, ErrUnauthorized
	}
	if device.Kind != remoteproto.DeviceKindMobile {
		return store.PushDevice{}, ErrNotMobile
	}
	active, err := q.ControlPrincipalActive(
		ctx, principal.AccountID, principal.DeviceID, principal.JKT, principal.SessionID,
	)
	if err != nil {
		return store.PushDevice{}, err
	}
	if !active {
		return store.PushDevice{}, ErrUnauthorized
	}
	return device, nil
}

func attestationHolds(attestation string, device store.PushDevice) bool {
	_, err := remoteproto.VerifyPushAttestation(attestation, device.ID, device.JKTs)
	return err == nil
}

func validRegistration(input remoteproto.PushRegistration) bool {
	platform := input.Platform == remoteproto.PushPlatformAPNs || input.Platform == remoteproto.PushPlatformFCM
	environment := input.Environment == remoteproto.PushEnvironmentProd ||
		input.Environment == remoteproto.PushEnvironmentSandbox
	return platform && environment && input.Token != "" && len(input.Token) <= maxTokenBytes &&
		input.PushAttestation != "" && (input.Prefs == nil || len(input.Prefs.MutedComputers) <= 256)
}

func normalizedPrefs(prefs remoteproto.PushPrefs) remoteproto.PushPrefs {
	muted := make([]remoteproto.ComputerID, 0, len(prefs.MutedComputers))
	for _, id := range prefs.MutedComputers {
		if id != "" && len(id) <= 128 {
			muted = append(muted, id)
		}
	}
	prefs.MutedComputers = muted
	return prefs
}

func sameRegistration(previous, next store.PushRegistration) bool {
	if previous.Platform != next.Platform || previous.Token != next.Token ||
		previous.Environment != next.Environment || previous.KeyID != next.KeyID ||
		previous.Attestation != next.Attestation || previous.Prefs.NeedsYou != next.Prefs.NeedsYou ||
		previous.Prefs.Finished != next.Prefs.Finished || previous.Prefs.Notices != next.Prefs.Notices ||
		len(previous.Prefs.MutedComputers) != len(next.Prefs.MutedComputers) {
		return false
	}
	for index, id := range previous.Prefs.MutedComputers {
		if next.Prefs.MutedComputers[index] != id {
			return false
		}
	}
	return true
}

// notify wakes the outbox worker after a relay commits.
func (s *Service) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func lockAccount(ctx context.Context, q *store.Queries, accountID string) error {
	err := q.LockPlanAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrUnauthorized
	}
	return err
}
