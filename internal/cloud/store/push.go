// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
	"github.com/compozy/compozy/internal/remoteproto"
)

// PushDevice is the device state the push registration and relay checks read.
type PushDevice struct {
	ID         remoteproto.DeviceID
	AccountID  string
	Kind       remoteproto.DeviceKind
	Revoked    bool
	JKTs       []string
	Registered bool
	Prefs      remoteproto.PushPrefs
}

type PushRegistration struct {
	DeviceID    remoteproto.DeviceID
	Platform    string
	Token       string
	Environment string
	Attestation string
	KeyID       string
	Prefs       remoteproto.PushPrefs
	UpdatedAt   time.Time
}

// PushOutboxEntry is one relay row. Payload holds the JWE and is nil for fallback and resolved rows.
type PushOutboxEntry struct {
	ID         string
	EventID    string
	DeviceID   remoteproto.DeviceID
	AccountID  string
	ComputerID remoteproto.ComputerID
	SessionID  string
	RequestID  string
	GroupKey   string
	Seq        int64
	Kind       string
	Fallback   string
	Payload    []byte
	State      string
	Reason     string
	Attempts   int32
	CreatedAt  time.Time
	TerminalAt time.Time
}

type PushDeliveryTarget struct {
	Platform     string
	Token        string
	Environment  string
	ComputerName string
}

func (q *Queries) PushRegistrationDevice(ctx context.Context, id remoteproto.DeviceID) (PushDevice, error) {
	row, err := q.generated.PushRegistrationDevice(ctx, string(id))
	if err != nil {
		return PushDevice{}, err
	}
	return PushDevice{
		ID: remoteproto.DeviceID(row.ID), AccountID: row.AccountID, Kind: remoteproto.DeviceKind(row.Kind),
		Revoked: row.Revoked, JKTs: row.Jkts,
	}, nil
}

func (q *Queries) PushRegistration(ctx context.Context, id remoteproto.DeviceID) (PushRegistration, error) {
	row, err := q.generated.GetPushRegistration(ctx, string(id))
	if err != nil {
		return PushRegistration{}, err
	}
	return PushRegistration{
		DeviceID: remoteproto.DeviceID(row.DeviceID), Platform: row.Platform, Token: row.Token,
		Environment: row.Environment, Attestation: row.PushAttestation.String, KeyID: row.PushKid.String,
		Prefs: pushPrefs(row.NeedsYou, row.Finished, row.Notices, row.MutedComputers), UpdatedAt: row.UpdatedAt.Time,
	}, nil
}

func (q *Queries) UpsertPushRegistration(ctx context.Context, registration PushRegistration) error {
	muted := make([]string, 0, len(registration.Prefs.MutedComputers))
	for _, id := range registration.Prefs.MutedComputers {
		muted = append(muted, string(id))
	}
	return q.generated.UpsertPushRegistration(ctx, sqlcgen.UpsertPushRegistrationParams{
		DeviceID: string(registration.DeviceID), Platform: registration.Platform, Token: registration.Token,
		Environment: registration.Environment, PushAttestation: dbText(registration.Attestation),
		PushKid: dbText(registration.KeyID), NeedsYou: registration.Prefs.NeedsYou,
		Finished: registration.Prefs.Finished, Notices: registration.Prefs.Notices,
		MutedComputers: muted, UpdatedAt: timestamp(registration.UpdatedAt),
	})
}

// DeletePushRegistrationToken removes a registration only while it still holds the rejected token.
func (q *Queries) DeletePushRegistrationToken(
	ctx context.Context,
	id remoteproto.DeviceID,
	token string,
) (bool, error) {
	deleted, err := q.generated.DeletePushRegistrationToken(ctx, sqlcgen.DeletePushRegistrationTokenParams{
		DeviceID: string(id), Token: token,
	})
	return deleted > 0, err
}

// SignOutDevice ends the access that depended on the session of a device. It removes the push rows, and it
// advances the security epoch for a phone, because the snapshot admits a phone only while its session is active.
// A device has at most one active session, so no other session needs the rows.
// The caller holds the account lock and revoked the session in the same transaction.
func (q *Queries) SignOutDevice(
	ctx context.Context, account string, id remoteproto.DeviceID, now time.Time,
) error {
	device, err := q.PushRegistrationDevice(ctx, id)
	if err != nil {
		return err
	}
	if err := q.deleteDevicePush(ctx, id, remoteproto.PushReasonNotRegistered, now); err != nil {
		return err
	}
	if device.Kind != remoteproto.DeviceKindMobile {
		return nil
	}
	_, err = q.AdvanceSecurity(ctx, ControlEvent{Type: remoteproto.ControlSnapshot, AccountID: account})
	return err
}

// deleteDevicePush deletes the registration of a device and drops its queued alerts with their payloads.
// A claimed alert is dropped at its next attempt, because its registration is gone.
func (q *Queries) deleteDevicePush(
	ctx context.Context, id remoteproto.DeviceID, reason string, now time.Time,
) error {
	if err := q.generated.DeleteDevicePushRegistration(ctx, string(id)); err != nil {
		return err
	}
	return q.generated.DropDevicePushAlerts(ctx, sqlcgen.DropDevicePushAlertsParams{
		Reason: reason, Now: timestamp(now), DeviceID: string(id),
	})
}

func (q *Queries) deleteAccountPush(ctx context.Context, account string, now time.Time) error {
	if err := q.generated.DeleteAccountPushRegistrations(ctx, account); err != nil {
		return err
	}
	return q.generated.DropAccountPushAlerts(ctx, sqlcgen.DropAccountPushAlertsParams{
		Reason: remoteproto.PushReasonNotRegistered, Now: timestamp(now), AccountID: account,
	})
}

// LockPushToken serializes the registrations of one provider token across accounts. Callers take it before
// any account row lock.
func (q *Queries) LockPushToken(ctx context.Context, platform, token string) error {
	if !q.inTx {
		return errors.New("locking a push token requires a transaction")
	}
	return q.generated.LockPushToken(ctx, sqlcgen.LockPushTokenParams{Platform: platform, Token: token})
}

// OtherPushTokenAccounts returns the accounts of the other devices that hold the token.
func (q *Queries) OtherPushTokenAccounts(
	ctx context.Context, id remoteproto.DeviceID, platform, token string,
) ([]string, error) {
	return q.generated.OtherPushTokenAccounts(ctx, sqlcgen.OtherPushTokenAccountsParams{
		Platform: platform, Token: token, DeviceID: string(id),
	})
}

// DeleteOtherPushTokens removes the token from every other device. It returns the accounts whose security
// snapshot loses an attestation.
func (q *Queries) DeleteOtherPushTokens(
	ctx context.Context, id remoteproto.DeviceID, platform, token string,
) ([]string, error) {
	rows, err := q.generated.DeleteOtherPushTokens(ctx, sqlcgen.DeleteOtherPushTokensParams{
		Platform: platform, Token: token, DeviceID: string(id),
	})
	if err != nil {
		return nil, err
	}
	var accounts []string
	for _, row := range rows {
		if row.Attested {
			accounts = append(accounts, row.AccountID)
		}
	}
	return accounts, nil
}

// AccountPushAttestations returns the attestation of every live registered phone of the account.
func (q *Queries) AccountPushAttestations(
	ctx context.Context,
	account string,
) (map[remoteproto.DeviceID]string, error) {
	rows, err := q.generated.AccountPushAttestations(ctx, account)
	if err != nil {
		return nil, err
	}
	attestations := make(map[remoteproto.DeviceID]string, len(rows))
	for _, row := range rows {
		attestations[remoteproto.DeviceID(row.DeviceID)] = row.PushAttestation
	}
	return attestations, nil
}

func (q *Queries) PushRelayDevices(
	ctx context.Context, ids []remoteproto.DeviceID,
) (map[remoteproto.DeviceID]PushDevice, error) {
	input := make([]string, 0, len(ids))
	for _, id := range ids {
		input = append(input, string(id))
	}
	rows, err := q.generated.PushRelayDevices(ctx, input)
	if err != nil {
		return nil, err
	}
	devices := make(map[remoteproto.DeviceID]PushDevice, len(rows))
	for _, row := range rows {
		devices[remoteproto.DeviceID(row.ID)] = PushDevice{
			ID: remoteproto.DeviceID(row.ID), AccountID: row.AccountID, Kind: remoteproto.DeviceKind(row.Kind),
			Revoked: row.Revoked, Registered: row.Registered,
			Prefs: pushPrefs(row.NeedsYou, row.Finished, row.Notices, row.MutedComputers),
		}
	}
	return devices, nil
}

// InsertPushOutbox inserts a row once per (event_id, device_id) and returns the stored state.
func (q *Queries) InsertPushOutbox(
	ctx context.Context,
	entry PushOutboxEntry,
) (state, reason string, inserted bool, err error) {
	row, err := q.generated.InsertPushOutbox(ctx, sqlcgen.InsertPushOutboxParams{
		ID: entry.ID, EventID: entry.EventID, DeviceID: string(entry.DeviceID), AccountID: entry.AccountID,
		ComputerID: string(entry.ComputerID), SessionID: entry.SessionID, RequestID: dbText(entry.RequestID),
		GroupKey: entry.GroupKey, Seq: entry.Seq, Kind: entry.Kind, Fallback: dbText(entry.Fallback),
		Payload: dbText(string(entry.Payload)), State: entry.State, Reason: dbText(entry.Reason),
		NextAttemptAt: timestamp(entry.CreatedAt), CreatedAt: timestamp(entry.CreatedAt),
		TerminalAt: timestamp(entry.TerminalAt),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		stored, err := q.generated.PushOutboxState(ctx, sqlcgen.PushOutboxStateParams{
			EventID: entry.EventID, DeviceID: string(entry.DeviceID),
		})
		reason = publicPushReason(stored.State, stored.Reason.String, stored.DispatchPossible)
		return publicPushState(stored.State), reason, false, err
	}
	return row.State, row.Reason.String, err == nil, err
}

func (q *Queries) NewerPushAlertExists(
	ctx context.Context, device remoteproto.DeviceID, group string, seq int64, notice bool,
) (bool, error) {
	return q.generated.NewerPushAlertExists(ctx, sqlcgen.NewerPushAlertExistsParams{
		DeviceID: string(device), GroupKey: group, Seq: seq, Notice: notice,
	})
}

func (q *Queries) SupersedePushAlerts(
	ctx context.Context, device remoteproto.DeviceID, group string, seq int64, notice bool, now time.Time,
) (int64, error) {
	return q.generated.SupersedePushAlerts(ctx, sqlcgen.SupersedePushAlertsParams{
		Now: timestamp(now), DeviceID: string(device), GroupKey: group, Seq: seq, Notice: notice,
	})
}

// ResolvePushRequest drops queued alerts of one request and keeps a marker that drops a late alert.
func (q *Queries) ResolvePushRequest(
	ctx context.Context, account string, computer remoteproto.ComputerID, request string, now, until time.Time,
) error {
	if _, err := q.generated.ResolvePushAlerts(ctx, sqlcgen.ResolvePushAlertsParams{
		Now: timestamp(now), ComputerID: string(computer), RequestID: dbText(request),
	}); err != nil {
		return err
	}
	return q.generated.UpsertPushResolvedMarker(ctx, sqlcgen.UpsertPushResolvedMarkerParams{
		AccountID: account, ComputerID: string(computer), RequestID: request, ExpiresAt: timestamp(until),
	})
}

func (q *Queries) PushRequestResolved(
	ctx context.Context, computer remoteproto.ComputerID, request string, now time.Time,
) (bool, error) {
	return q.generated.PushResolvedMarkerExists(ctx, sqlcgen.PushResolvedMarkerExistsParams{
		ComputerID: string(computer), RequestID: request, ExpiresAt: timestamp(now),
	})
}

// ClaimPushOutbox leases due rows with FOR UPDATE SKIP LOCKED. A lease that ends without a result is claimed again.
func (q *Queries) ClaimPushOutbox(
	ctx context.Context, now, leaseUntil time.Time, limit int32,
) ([]PushOutboxEntry, error) {
	rows, err := q.generated.ClaimPushOutbox(ctx, sqlcgen.ClaimPushOutboxParams{
		LeaseUntil: timestamp(leaseUntil), Now: timestamp(now), BatchSize: limit,
	})
	if err != nil {
		return nil, err
	}
	claimed := make([]PushOutboxEntry, 0, len(rows))
	for _, row := range rows {
		claimed = append(claimed, PushOutboxEntry{
			ID: row.ID, EventID: row.EventID, DeviceID: remoteproto.DeviceID(row.DeviceID), AccountID: row.AccountID,
			ComputerID: remoteproto.ComputerID(row.ComputerID), SessionID: row.SessionID,
			RequestID: row.RequestID.String, GroupKey: row.GroupKey, Seq: row.Seq, Kind: row.Kind,
			Fallback: row.Fallback.String, Payload: row.Payload, State: remoteproto.PushStateSending,
			Attempts: row.Attempts, CreatedAt: row.CreatedAt.Time,
		})
	}
	return claimed, nil
}

func (q *Queries) PushDeliveryTarget(
	ctx context.Context, device remoteproto.DeviceID, computer remoteproto.ComputerID,
) (PushDeliveryTarget, error) {
	row, err := q.generated.PushDeliveryTarget(ctx, sqlcgen.PushDeliveryTargetParams{
		ComputerID: string(computer), DeviceID: string(device),
	})
	return PushDeliveryTarget{
		Platform: row.Platform, Token: row.Token, Environment: row.Environment, ComputerName: row.ComputerName,
	}, err
}

// BeginNoticeDispatch records the possibility of delivery before the provider request.
// Only the worker that still owns this attempt can send the notification.
func (q *Queries) BeginNoticeDispatch(ctx context.Context, id string, attempt int32) error {
	n, err := q.generated.BeginNoticeDispatch(ctx, sqlcgen.BeginNoticeDispatchParams{ID: id, Attempts: attempt})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}

// FinishPushOutbox records a terminal state and clears the payload.
func (q *Queries) FinishPushOutbox(ctx context.Context, id, state, reason, providerCode string, now time.Time) error {
	return q.generated.FinishPushOutbox(ctx, sqlcgen.FinishPushOutboxParams{
		State: state, Reason: dbText(reason), ProviderCode: dbText(providerCode), Now: timestamp(now), ID: id,
	})
}

func (q *Queries) RetryPushOutbox(ctx context.Context, id, providerCode string, next time.Time) error {
	return q.generated.RetryPushOutbox(ctx, sqlcgen.RetryPushOutboxParams{
		NextAttemptAt: timestamp(next), ProviderCode: dbText(providerCode), ID: id,
	})
}

// SweepPushOutbox drops payloads older than the outbox lifetime and deletes old terminal rows and markers.
func (q *Queries) SweepPushOutbox(ctx context.Context, now, payloadCutoff, terminalCutoff time.Time) error {
	if _, err := q.generated.ExpirePushOutbox(ctx, sqlcgen.ExpirePushOutboxParams{
		Now: timestamp(now), Cutoff: timestamp(payloadCutoff),
	}); err != nil {
		return err
	}
	if _, err := q.generated.PurgePushOutbox(ctx, sqlcgen.PurgePushOutboxParams{
		Cutoff: timestamp(terminalCutoff), NoticeCutoff: timestamp(now.Add(-remoteproto.PushNoticeRetention)),
	}); err != nil {
		return err
	}
	_, err := q.generated.PurgePushResolvedMarkers(ctx, timestamp(now))
	return err
}

func (q *Queries) PushOutcome(
	ctx context.Context, computer remoteproto.ComputerID, eventID string,
) ([]remoteproto.PushDeviceOutcome, error) {
	rows, err := q.generated.PushOutcome(ctx, sqlcgen.PushOutcomeParams{ComputerID: string(computer), EventID: eventID})
	if err != nil {
		return nil, err
	}
	outcomes := make([]remoteproto.PushDeviceOutcome, 0, len(rows))
	for _, row := range rows {
		reason := publicPushReason(row.State, row.Reason.String, row.DispatchPossible)
		outcomes = append(outcomes, remoteproto.PushDeviceOutcome{
			DeviceID: remoteproto.DeviceID(row.DeviceID), State: publicPushState(row.State),
			Reason: reason, ProviderCode: row.ProviderCode.String, Platform: row.Platform,
		})
	}
	return outcomes, nil
}

func publicPushReason(state, reason string, dispatchPossible bool) string {
	if state == remoteproto.PushStateDropped && dispatchPossible {
		return remoteproto.PushReasonDeliveryUnknown
	}
	return reason
}

func (q *Queries) PushOutboxDepth(ctx context.Context) (int64, error) {
	return q.generated.PushOutboxDepth(ctx)
}

func pushPrefs(needsYou, finished, notices bool, muted []string) remoteproto.PushPrefs {
	computers := make([]remoteproto.ComputerID, 0, len(muted))
	for _, id := range muted {
		computers = append(computers, remoteproto.ComputerID(id))
	}
	return remoteproto.PushPrefs{NeedsYou: needsYou, Finished: finished, Notices: notices, MutedComputers: computers}
}

// publicPushState maps the internal claim state to the relay contract.
func publicPushState(state string) string {
	if state == remoteproto.PushStateSending {
		return remoteproto.PushStateQueued
	}
	return state
}
