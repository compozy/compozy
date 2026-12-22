// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

// MobileEnrollment is a new mobile device with its first session.
type MobileEnrollment struct {
	remoteproto.DeviceEnrollResponse
	AccountID string
	ExpiresAt int64
}

// MobileToken redeems an enroll code and enrolls a new mobile device. A mobile device is never
// admin and never takes part in admin recovery.
func (s *Service) MobileToken(
	ctx context.Context, credentials DeviceProof, request remoteproto.MobileTokenRequest, location string,
) (result MobileEnrollment, retErr error) {
	provider := unknownProvider
	defer func() { s.recordMobileSignIn(ctx, provider, result, retErr) }()
	if err := s.validMobileRedirect(request.RedirectURI); err != nil {
		return MobileEnrollment{}, err
	}
	jkt, err := validMobileDevice(request.MobileDevice)
	if err != nil {
		return MobileEnrollment{}, err
	}
	now := s.now()
	if err := s.verifyDeviceProof(ctx, credentials, jkt, "", now); err != nil {
		return MobileEnrollment{}, err
	}
	code, err := redeemMobileCode(ctx, s.db.Queries, mobileCodeRedeem{
		Code: request.Code, Verifier: request.CodeVerifier, Redirect: request.RedirectURI,
		Purpose: remoteproto.MobilePurposeEnroll,
	}, now)
	if code.Provider != "" {
		provider = code.Provider
	}
	if err != nil {
		return MobileEnrollment{}, err
	}
	err = s.db.Transaction(ctx, func(q *store.Queries) error {
		var err error
		result, err = s.enrollMobileDevice(ctx, q, code, request.MobileDevice, jkt, location, s.now())
		return err
	})
	return result, err
}

// unknownProvider labels a sign-in that failed before the cloud knew its provider.
const unknownProvider = "unknown"

func (s *Service) countMobileSignIn(provider string, ok bool) {
	result := "error"
	if ok {
		result = "ok"
	}
	s.cfg.Metrics.Count("mobile_signin_total", observe.Labels{providerField: provider, "result": result})
}

// recordMobileSignIn counts one enrollment and logs a success. The log holds no token.
func (s *Service) recordMobileSignIn(ctx context.Context, provider string, result MobileEnrollment, err error) {
	s.countMobileSignIn(provider, err == nil)
	if err == nil {
		s.cfg.Logger.InfoContext(ctx, "mobile.enrolled",
			providerField, provider, "account_id", result.AccountID, deviceIDDetail, result.DeviceID)
	}
}

func validMobileDevice(device remoteproto.MobileDevice) (string, error) {
	if device.PublicJWK.Kty != "EC" || !validLabel(device.Name, 160) ||
		(device.Platform != remoteproto.MobilePlatformIOS && device.Platform != remoteproto.MobilePlatformAndroid) ||
		(device.Model != "" && !validLabel(device.Model, 160)) {
		return "", ErrInvalidRequest
	}
	jkt, err := device.PublicJWK.Thumbprint()
	if err != nil {
		return "", ErrInvalidRequest
	}
	return jkt, nil
}

func (s *Service) enrollMobileDevice(
	ctx context.Context, q *store.Queries, code store.MobileAuthCode, input remoteproto.MobileDevice,
	jkt, location string, now time.Time,
) (MobileEnrollment, error) {
	account, err := q.LockAuthAccount(ctx, code.AccountID)
	if errors.Is(err, store.ErrAuthNotFound) {
		return MobileEnrollment{}, errInvalidGrant
	}
	if err != nil {
		return MobileEnrollment{}, err
	}
	if err := requireActive(account); err != nil {
		return MobileEnrollment{}, err
	}
	if err := s.writeLimit(account.ID); err != nil {
		return MobileEnrollment{}, err
	}
	// Each phone sign-in creates a new key. A known key is never enrolled again.
	if _, err := q.FindDeviceKey(ctx, jkt); !errors.Is(err, store.ErrAuthNotFound) {
		if err == nil {
			return MobileEnrollment{}, errKeyRevoked
		}
		return MobileEnrollment{}, err
	}
	device := store.AuthDevice{
		ID: "dev_" + Secret(), AccountID: account.ID, Name: input.Name, Kind: string(remoteproto.DeviceKindMobile),
		Platform: input.Platform, Model: input.Model,
	}
	if err := q.CreateAuthDevice(ctx, device, now); err != nil {
		return MobileEnrollment{}, err
	}
	err = q.CreateDeviceKey(ctx, store.AuthDeviceKey{
		JKT: jkt, DeviceID: device.ID, JWK: input.PublicJWK, State: store.KeyActive,
	}, now)
	if errors.Is(err, store.ErrAuthNotFound) {
		return MobileEnrollment{}, errKeyRevoked
	}
	if err != nil {
		return MobileEnrollment{}, err
	}
	if err := q.RecordAuthDeviceChange(ctx, account.ID); err != nil {
		return MobileEnrollment{}, err
	}
	if err := q.RecordDeviceEnrollment(
		ctx, account.ID, remoteproto.DeviceID(device.ID), device.Name, device.Kind, location, false, now,
	); err != nil {
		return MobileEnrollment{}, err
	}
	session := store.AuthDeviceSession{
		ID: "ds_" + Secret(), AccountID: account.ID, DeviceID: device.ID, JKT: jkt, Provider: code.Provider,
	}
	tokens, err := s.issueTokens(session, now)
	if err != nil {
		return MobileEnrollment{}, err
	}
	session.RefreshHash = hashSecret(tokens.RefreshToken)
	if err := q.CreateAuthDeviceSession(ctx, session, now); err != nil {
		return MobileEnrollment{}, err
	}
	if err := touchDeviceActivity(ctx, q, session, now); err != nil {
		return MobileEnrollment{}, err
	}
	return MobileEnrollment{
		DeviceEnrollResponse: remoteproto.DeviceEnrollResponse{
			DeviceID: remoteproto.DeviceID(device.ID), DeviceSessionTokens: tokens,
		},
		AccountID: account.ID,
		ExpiresAt: now.Add(remoteproto.DeviceAccessTTL).Unix(),
	}, nil
}
