// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	mobileCodeTTL        = 2 * time.Minute
	mobileFreshLoginAge  = 60 * time.Second
	mobileCodePrefix     = "mc_"
	mobileClientStateMax = 512
)

// DefaultMobileRedirectURI is the app link that receives mobile sign-in codes.
const DefaultMobileRedirectURI = "https://app.compozy.com/auth/callback"

// MobileAuthorizeRequest is the query of GET /v1/mobile/authorize.
type MobileAuthorizeRequest struct {
	Provider, Purpose, RedirectURI, CodeChallenge, ChallengeMethod, State string
}

// BeginMobileOAuth starts a provider sign-in for the mobile app. The attempt has no cookie.
// The hashed provider state finds it, and the app PKCE challenge binds the issued code.
func (s *Service) BeginMobileOAuth(ctx context.Context, request MobileAuthorizeRequest) (string, error) {
	if err := s.validMobileRedirect(request.RedirectURI); err != nil {
		return "", err
	}
	if !SupportedProvider(request.Provider) || !validMobilePurpose(request.Purpose) ||
		request.ChallengeMethod != "S256" || !ValidSecret(request.CodeChallenge) ||
		len(request.State) > mobileClientStateMax || strings.ContainsAny(request.State, "\r\n") {
		return "", ErrInvalidRequest
	}
	if request.Provider == Apple && !s.AppleEnabled() {
		return "", ErrInvalidRequest
	}
	now := s.now()
	state, verifier, nonce := Secret(), Secret(), Secret()
	attempt := store.MobileOAuthAttempt{
		OAuthAttempt: store.OAuthAttempt{
			StateHash: hashSecret(state), NonceHash: hashSecret(nonce), Provider: request.Provider,
			CreatedAt: now, ExpiresAt: now.Add(oauthAttemptTTL),
		},
		RedirectURI: request.RedirectURI, CodeChallenge: request.CodeChallenge, Purpose: request.Purpose,
		ClientState: request.State,
	}
	// #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce.
	attempt.EncryptedVerifier = s.seal.Seal(nil, nil, []byte(verifier), attempt.StateHash)
	if err := s.db.CreateMobileOAuthAttempt(ctx, attempt); err != nil {
		return "", err
	}
	reauth := request.Purpose == remoteproto.MobilePurposeReauth
	next := s.oauth.authorize(s.issuer, request.Provider, state, verifier, nonce, reauth)
	if reauth && request.Provider == Google {
		next += "&prompt=login"
	}
	return next, nil
}

func validMobilePurpose(purpose string) bool {
	return purpose == remoteproto.MobilePurposeEnroll || purpose == remoteproto.MobilePurposeReauth
}

func (s *Service) validMobileRedirect(redirect string) error {
	allowed := s.cfg.MobileRedirectURIs
	if len(allowed) == 0 {
		allowed = []string{DefaultMobileRedirectURI}
	}
	if redirect == "" || !slices.Contains(allowed, redirect) {
		return errInvalidRedirectURI
	}
	return nil
}

// completeMobileOAuth finishes the callback of a mobile attempt. handled is false when state
// names no mobile attempt, so the caller continues with the cookie-bound flows.
func (s *Service) completeMobileOAuth(ctx context.Context, cb Callback) (CallbackResult, bool, error) {
	attempt, err := s.db.ConsumeMobileOAuthAttempt(ctx, hashSecret(cb.State), cb.Provider, s.now())
	if errors.Is(err, store.ErrAuthNotFound) {
		return CallbackResult{}, false, nil
	}
	if err != nil {
		return CallbackResult{}, true, err
	}
	code, err := s.finishMobileOAuth(ctx, attempt, cb)
	if err != nil {
		failed := url.Values{"error": {s.failMobileOAuth(ctx, attempt, err)}}
		return CallbackResult{MobileRedirect: mobileRedirect(attempt, failed)}, true, nil
	}
	return CallbackResult{MobileRedirect: mobileRedirect(attempt, url.Values{oauthCodeField: {code}})}, true, nil
}

func (s *Service) finishMobileOAuth(
	ctx context.Context, attempt store.MobileOAuthAttempt, cb Callback,
) (string, error) {
	if cb.Denied {
		return "", errDenied
	}
	verifier, err := s.seal.Open(nil, nil, attempt.EncryptedVerifier, attempt.StateHash)
	if err != nil || !ValidSecret(string(verifier)) {
		return "", errOAuthState
	}
	verified, err := s.oauth.exchange(
		ctx, s.issuer, attempt.OAuthAttempt, cb.Code, string(verifier), cb.Apple, s.now(),
	)
	if err != nil {
		return "", err
	}
	verified.Identity.Locale = cb.Locale
	code, err := s.issueMobileCode(ctx, attempt, verified)
	if err != nil {
		return "", err
	}
	return code, s.saveProviderCredential(ctx, verified)
}

// failMobileOAuth records a failed mobile callback and returns the error code for the app. The app
// shows only the code, so an internal cause goes to the log.
func (s *Service) failMobileOAuth(ctx context.Context, attempt store.MobileOAuthAttempt, cause error) string {
	if attempt.Purpose == remoteproto.MobilePurposeEnroll {
		s.cfg.Metrics.Count("cloud_sign_ins_total", observe.Labels{
			providerField: attempt.Provider, "result": "error", "new_account": "false",
		})
		s.countMobileSignIn(attempt.Provider, false)
	}
	cause = s.failOAuth(ctx, attempt.OAuthAttempt, cause)
	if f, ok := errors.AsType[*Failure](cause); ok {
		return f.Code
	}
	s.cfg.Logger.ErrorContext(ctx, "Mobile sign-in callback failed",
		providerField, attempt.Provider, "purpose", attempt.Purpose, "error", cause)
	return "server_error"
}

func mobileRedirect(attempt store.MobileOAuthAttempt, values url.Values) string {
	if attempt.ClientState != "" {
		values.Set(oauthStateField, attempt.ClientState)
	}
	separator := "?"
	if strings.Contains(attempt.RedirectURI, "?") {
		separator = "&"
	}
	return attempt.RedirectURI + separator + values.Encode()
}

// issueMobileCode signs in (enroll) or resolves the identity without creating an account (reauth),
// and stores a one-time code bound to the app PKCE challenge.
func (s *Service) issueMobileCode(
	ctx context.Context, attempt store.MobileOAuthAttempt, verified providerResult,
) (string, error) {
	now := s.now()
	code := mobileCodePrefix + Secret()
	record := store.MobileAuthCode{
		Hash: hashSecret(code), Provider: attempt.Provider, Purpose: attempt.Purpose,
		Challenge: attempt.CodeChallenge, Redirect: attempt.RedirectURI,
		CreatedAt: now, ExpiresAt: now.Add(mobileCodeTTL),
	}
	if attempt.Purpose == remoteproto.MobilePurposeEnroll {
		account, err := s.signIn(ctx, verified.Identity, func(*store.Queries, time.Time) (signInCommit, error) {
			return func(account store.AuthAccount, created bool) error {
				record.AccountID, record.NewAccount = account.ID, created
				return nil
			}, nil
		})
		if err != nil {
			return "", err
		}
		record.AccountID = account.ID
	} else {
		account, err := s.db.IdentityAccount(ctx, verified.Identity.Provider, verified.Identity.Subject)
		if err != nil && !errors.Is(err, store.ErrAuthNotFound) {
			return "", err
		}
		record.AccountID = account
		record.FreshAuth = freshLogin(verified, now)
	}
	if err := s.db.CreateMobileAuthCode(ctx, record); err != nil {
		return "", err
	}
	return code, nil
}

// freshLogin reports whether Google or Apple proved a login in the last 60 seconds.
// GitHub proves no login time; its re-authentication needs the email code.
func freshLogin(verified providerResult, now time.Time) bool {
	if verified.Identity.Provider == GitHub || verified.LoginTime.IsZero() {
		return false
	}
	age := now.Sub(verified.LoginTime)
	return age >= -time.Minute && age <= mobileFreshLoginAge
}

// mobileCodeRedeem is one redeem of a mobile code.
type mobileCodeRedeem struct {
	Code, Verifier, Redirect, Purpose, DeviceID string
}

// redeemMobileCode marks a code used once and then checks PKCE, redirect, and purpose. The use
// commits before the checks, so a wrong verifier also ends the code. Every mismatch is invalid_grant.
func redeemMobileCode(
	ctx context.Context, q *store.Queries, redeem mobileCodeRedeem, now time.Time,
) (store.MobileAuthCode, error) {
	if !strings.HasPrefix(redeem.Code, mobileCodePrefix) ||
		!ValidSecret(strings.TrimPrefix(redeem.Code, mobileCodePrefix)) || !validPKCEVerifier(redeem.Verifier) {
		return store.MobileAuthCode{}, errInvalidGrant
	}
	code, err := q.UseMobileAuthCode(ctx, hashSecret(redeem.Code), redeem.DeviceID, now)
	if errors.Is(err, store.ErrAuthNotFound) {
		return code, errInvalidGrant
	}
	if err != nil {
		return code, err
	}
	if code.Purpose != redeem.Purpose || code.Redirect != redeem.Redirect ||
		!equalHash([]byte(challenge(redeem.Verifier)), []byte(code.Challenge)) {
		return code, errInvalidGrant
	}
	return code, nil
}

// validPKCEVerifier applies RFC 7636: 43 to 128 unreserved characters.
func validPKCEVerifier(verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	return strings.Trim(verifier, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~") == ""
}
