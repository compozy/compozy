// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/cloud/email"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/uilocale"
)

const (
	reauthEmailCodeTTL      = 10 * time.Minute
	reauthEmailCodeAttempts = 5
	reauthEmailCodeDigits   = 6
)

// Mailer sends one transactional email. email.Resend implements it.
type Mailer interface {
	Send(ctx context.Context, key string, message email.Message) error
}

// MobileReauth redeems a reauth code for the calling mobile device. It returns a next step when
// the provider needs a second proof (GitHub). A nil next with a nil error means the device is
// freshly re-authenticated. No path enrolls a device.
func (s *Service) MobileReauth(
	ctx context.Context, principal DevicePrincipal, request remoteproto.MobileReauthRequest,
) (*remoteproto.MobileReauthNext, error) {
	if principal.Kind != remoteproto.DeviceKindMobile {
		return nil, errMobileOnly
	}
	if err := s.validMobileRedirect(request.RedirectURI); err != nil {
		return nil, err
	}
	now := s.now()
	code, err := redeemMobileCode(ctx, s.db.Queries, mobileCodeRedeem{
		Code: request.Code, Verifier: request.CodeVerifier, Redirect: request.RedirectURI,
		Purpose: remoteproto.MobilePurposeReauth, DeviceID: string(principal.DeviceID),
	}, now)
	if err != nil {
		return nil, err
	}
	if code.AccountID != principal.AccountID {
		return nil, errReauthMismatch
	}
	if code.Provider == GitHub {
		return s.sendReauthEmailCode(ctx, principal, now)
	}
	if !code.FreshAuth {
		return nil, errFreshAuthRequired
	}
	return nil, s.finishReauth(ctx, principal, code.Provider, now)
}

// finishReauth records the fresh re-authentication that the caller verified.
func (s *Service) finishReauth(ctx context.Context, principal DevicePrincipal, provider string, now time.Time) error {
	if err := s.db.SetDeviceFreshAuth(ctx, principal.AccountID, string(principal.DeviceID), now); err != nil {
		return err
	}
	s.logReauth(ctx, principal, provider)
	return nil
}

func (s *Service) logReauth(ctx context.Context, principal DevicePrincipal, provider string) {
	s.cfg.Logger.InfoContext(ctx, "mobile.reauth",
		providerField, provider, "account_id", principal.AccountID, deviceIDDetail, principal.DeviceID)
}

// AppleNativeReauth re-authenticates a mobile device with a native Sign in with Apple result.
func (s *Service) AppleNativeReauth(
	ctx context.Context, principal DevicePrincipal, request remoteproto.AppleSignInRequest,
) error {
	if principal.Kind != remoteproto.DeviceKindMobile {
		return errMobileOnly
	}
	now := s.now()
	claims, refreshToken, err := s.appleNativeClaims(ctx, request, now)
	if err != nil {
		return err
	}
	verified := appleProof(claims, s.oauth.apple.BundleID, refreshToken)
	account, err := s.db.IdentityAccount(ctx, Apple, verified.Identity.Subject)
	if errors.Is(err, store.ErrAuthNotFound) || err == nil && account != principal.AccountID {
		return errReauthMismatch
	}
	if err != nil {
		return err
	}
	if !freshLogin(verified, now) {
		return errFreshAuthRequired
	}
	if err := s.saveProviderCredential(ctx, verified); err != nil {
		return err
	}
	return s.finishReauth(ctx, principal, Apple, now)
}

// AppleNativeSignIn enrolls a new mobile device from a native Sign in with Apple result.
func (s *Service) AppleNativeSignIn(
	ctx context.Context, credentials DeviceProof, request remoteproto.AppleSignInRequest, location string,
) (result MobileEnrollment, retErr error) {
	defer func() { s.recordMobileSignIn(ctx, Apple, result, retErr) }()
	if request.PublicJWK == nil {
		return MobileEnrollment{}, ErrInvalidRequest
	}
	device := remoteproto.MobileDevice{
		PublicJWK: *request.PublicJWK, Name: request.Name, Platform: request.Platform, Model: request.Model,
	}
	jkt, err := validMobileDevice(device)
	if err != nil {
		return MobileEnrollment{}, err
	}
	now := s.now()
	if err := s.verifyDeviceProof(ctx, credentials, jkt, "", now); err != nil {
		return MobileEnrollment{}, err
	}
	verified, err := s.appleNativeIdentity(ctx, request, now)
	if err != nil {
		return MobileEnrollment{}, err
	}
	account, err := s.signIn(ctx, verified.Identity, func(*store.Queries, time.Time) (signInCommit, error) {
		return func(store.AuthAccount, bool) error { return nil }, nil
	})
	if err != nil {
		return MobileEnrollment{}, err
	}
	if err := s.saveProviderCredential(ctx, verified); err != nil {
		return MobileEnrollment{}, err
	}
	code := store.MobileAuthCode{AccountID: account.ID, Provider: Apple}
	err = s.db.Transaction(ctx, func(q *store.Queries) error {
		var err error
		result, err = s.enrollMobileDevice(ctx, q, code, device, jkt, location, s.now())
		return err
	})
	return result, err
}

func (s *Service) sendReauthEmailCode(
	ctx context.Context, principal DevicePrincipal, now time.Time,
) (*remoteproto.MobileReauthNext, error) {
	if s.cfg.Mailer == nil {
		return nil, errors.New("reauth email code requires a mail sender")
	}
	code, err := reauthEmailCode()
	if err != nil {
		return nil, err
	}
	var account store.AuthAccount
	err = s.db.Transaction(ctx, func(q *store.Queries) error {
		var err error
		if account, err = q.LockAuthAccount(ctx, principal.AccountID); err != nil {
			return err
		}
		if err := requireActive(account); err != nil {
			return err
		}
		if err := s.writeLimit(account.ID); err != nil {
			return err
		}
		return q.SaveReauthEmailCode(ctx, string(principal.DeviceID),
			reauthCodeHash(principal.DeviceID, code), now, now.Add(reauthEmailCodeTTL))
	})
	if err != nil {
		return nil, err
	}
	locale := uilocale.Locale(account.Locale)
	key := fmt.Sprintf("reauth-code/%s/%d", principal.DeviceID, now.UnixNano())
	if err := s.cfg.Mailer.Send(ctx, key, email.Message{
		To: account.Email, Subject: locale.Text("native_cloud_mail_reauth_code_subject"),
		Text: locale.Format("native_cloud_mail_reauth_code_body", map[string]string{"code": code}),
	}); err != nil {
		return nil, err
	}
	return &remoteproto.MobileReauthNext{
		Next:   remoteproto.MobileReauthNextEmailCode,
		SentTo: maskEmail(account.Email),
	}, nil
}

// MobileReauthEmailCode checks the GitHub re-authentication email code. Five wrong attempts or
// ten minutes end the code.
func (s *Service) MobileReauthEmailCode(ctx context.Context, principal DevicePrincipal, code string) error {
	if principal.Kind != remoteproto.DeviceKindMobile {
		return errMobileOnly
	}
	if len(code) != reauthEmailCodeDigits || strings.Trim(code, "0123456789") != "" {
		return errEmailCodeInvalid
	}
	now := s.now()
	var outcome error
	err := s.db.Transaction(ctx, func(q *store.Queries) error {
		device := string(principal.DeviceID)
		stored, err := q.LockReauthEmailCode(ctx, device)
		if errors.Is(err, store.ErrAuthNotFound) {
			outcome = errEmailCodeInvalid
			return nil
		}
		if err != nil {
			return err
		}
		if !now.Before(stored.ExpiresAt) || stored.Attempts >= reauthEmailCodeAttempts {
			outcome = errEmailCodeInvalid
			return q.DeleteReauthEmailCode(ctx, device)
		}
		if !equalHash(stored.Hash, reauthCodeHash(principal.DeviceID, code)) {
			outcome = errEmailCodeInvalid
			return q.CountReauthEmailAttempt(ctx, device)
		}
		if err := q.DeleteReauthEmailCode(ctx, device); err != nil {
			return err
		}
		return q.SetDeviceFreshAuth(ctx, principal.AccountID, device, now)
	})
	if err != nil {
		return err
	}
	if outcome == nil {
		s.logReauth(ctx, principal, GitHub)
	}
	return outcome
}

func reauthEmailCode() (string, error) {
	limit := big.NewInt(1_000_000)
	value, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", reauthEmailCodeDigits, value.Int64()), nil
}

func reauthCodeHash(device remoteproto.DeviceID, code string) []byte {
	return hashSecret("reauth-email-code:" + string(device) + ":" + code)
}

// maskEmail keeps the first letter of the local part and the domain: p•••@example.com.
func maskEmail(address string) string {
	local, domain, ok := strings.Cut(address, "@")
	if !ok || local == "" {
		return ""
	}
	first, _ := utf8.DecodeRuneInString(local)
	return string(first) + "•••@" + domain
}
