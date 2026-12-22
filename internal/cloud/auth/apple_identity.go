// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const providerCredentialAAD = "compozy-provider-credential-v1:"

// providerCredential is a provider refresh token and the client that received it.
type providerCredential struct {
	Provider     string `json:"-"`
	Subject      string `json:"-"`
	Client       string `json:"client"`
	RefreshToken string `json:"refresh_token"`
}

// appleWebIdentity finishes Apple's form_post web flow for browser, activation, and mobile attempts.
func (o *OAuth) appleWebIdentity(
	ctx context.Context, issuer string, attempt store.OAuthAttempt, code string, form AppleForm, now time.Time,
) (providerResult, error) {
	if o.apple == nil || o.apple.ServicesID == "" {
		return providerResult{}, errProvider
	}
	client := o.apple.ServicesID
	claims, err := o.verifyAppleToken(ctx, form.IDToken, client, func(nonce string) bool {
		return nonce != "" && equalHash(hashSecret(nonce), attempt.NonceHash)
	}, now)
	if err != nil {
		return providerResult{}, err
	}
	refreshToken, err := o.redeemAppleCode(ctx, client, callbackURL(issuer, Apple), code, claims.Subject, now)
	if err != nil {
		return providerResult{}, err
	}
	return appleResult(claims, appleWebUser(form.User), client, refreshToken)
}

// redeemAppleCode exchanges the one-time code that came with a verified identity token and returns
// the refresh token to revoke later. The code must belong to the same Apple user as the token.
func (o *OAuth) redeemAppleCode(
	ctx context.Context, client, redirect, code, subject string, now time.Time,
) (string, error) {
	tokens, err := o.appleExchange(ctx, client, redirect, code, now)
	if err != nil {
		return "", err
	}
	exchanged, err := o.verifyAppleToken(ctx, tokens.IDToken, client, func(string) bool { return true }, now)
	if err != nil {
		return "", err
	}
	if exchanged.Subject != subject {
		return "", errAppleTokenInvalid
	}
	return tokens.RefreshToken, nil
}

// appleResult is the result of a sign-in, which needs a verified email.
func appleResult(claims appleClaims, name, client, refreshToken string) (providerResult, error) {
	if !appleTrue(claims.EmailVerified) {
		return providerResult{}, errEmailUnverified
	}
	verified, err := identity(Apple, claims.Subject, claims.Email, name)
	if err != nil {
		return providerResult{}, err
	}
	result := appleProof(claims, client, refreshToken)
	result.Identity = verified
	return result, nil
}

// appleProof is the result of a re-authentication. It names the Apple user without an email: Apple
// omits the email when the app requests no scope.
func appleProof(claims appleClaims, client, refreshToken string) providerResult {
	result := providerResult{
		Identity:  store.VerifiedIdentity{Provider: Apple, Subject: claims.Subject},
		LoginTime: claims.loginTime(),
	}
	if refreshToken != "" {
		result.Credential = &providerCredential{
			Provider: Apple, Subject: claims.Subject, Client: client, RefreshToken: refreshToken,
		}
	}
	return result
}

// appleNativeClaims verifies the iOS identity token and redeems its one-time authorization
// code. The code exchange proves the token is fresh and returns the refresh token to revoke later.
func (s *Service) appleNativeClaims(
	ctx context.Context, request remoteproto.AppleSignInRequest, now time.Time,
) (appleClaims, string, error) {
	config := s.oauth.apple
	if config == nil || config.BundleID == "" {
		return appleClaims{}, "", ErrInvalidRequest
	}
	if request.Nonce == "" || len(request.Nonce) > 256 || !validLabel(request.AuthorizationCode, 2048) {
		return appleClaims{}, "", ErrInvalidRequest
	}
	expected := nativeNonceHash(request.Nonce)
	claims, err := s.oauth.verifyAppleToken(ctx, request.IdentityToken, config.BundleID, func(nonce string) bool {
		return equalHash([]byte(nonce), []byte(expected))
	}, now)
	if err != nil {
		return appleClaims{}, "", err
	}
	refreshToken, err := s.oauth.redeemAppleCode(
		ctx, config.BundleID, "", request.AuthorizationCode, claims.Subject, now,
	)
	return claims, refreshToken, err
}

// appleNativeIdentity is the verified identity of a native iOS sign-in.
func (s *Service) appleNativeIdentity(
	ctx context.Context, request remoteproto.AppleSignInRequest, now time.Time,
) (providerResult, error) {
	claims, refreshToken, err := s.appleNativeClaims(ctx, request, now)
	if err != nil {
		return providerResult{}, err
	}
	var name string
	if request.FullName != nil {
		name = appleName(request.FullName.Given, request.FullName.Family)
	}
	return appleResult(claims, name, s.oauth.apple.BundleID, refreshToken)
}

// saveProviderCredential keeps a provider refresh token for revocation at account deletion. The
// identity names the account, so every sign-in flow can call it after it commits. When no live
// account owns the identity, no deletion can revoke the token later, so it is revoked now.
func (s *Service) saveProviderCredential(ctx context.Context, verified providerResult) error {
	credential := verified.Credential
	if credential == nil {
		return nil
	}
	data, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	// #nosec G407 -- NewGCMWithRandomNonce generates and prepends the nonce.
	sealed := s.seal.Seal(nil, nil, data, credentialAAD(credential.Provider, credential.Subject))
	now := s.now()
	err = s.db.SaveProviderCredential(ctx, credential.Provider, credential.Subject, sealed, now)
	if !errors.Is(err, store.ErrAuthNotFound) {
		return err
	}
	if err := s.oauth.appleRevoke(ctx, credential.Client, credential.RefreshToken, now); err != nil {
		s.cfg.Logger.WarnContext(ctx, "Unowned provider credential was not revoked",
			providerField, credential.Provider, "error", err)
	}
	return nil
}

// RevokeProviderCredential revokes a stored provider refresh token. It implements
// control.ProviderRevoker for the account deletion step.
func (s *Service) RevokeProviderCredential(ctx context.Context, stored store.ProviderCredential) error {
	var credential providerCredential
	data, err := s.seal.Open(nil, nil, stored.SealedRefreshToken, credentialAAD(stored.Provider, stored.Subject))
	if err == nil {
		err = json.Unmarshal(data, &credential)
	}
	if err != nil || stored.Provider != Apple || credential.RefreshToken == "" {
		// Nothing can revoke a credential that no key opens. Deletion drops it.
		s.cfg.Logger.WarnContext(ctx, "Stored provider credential is unreadable and was not revoked",
			providerField, stored.Provider, "account_id", stored.AccountID)
		return nil
	}
	return s.oauth.appleRevoke(ctx, credential.Client, credential.RefreshToken, s.now())
}

func credentialAAD(provider, subject string) []byte {
	return []byte(providerCredentialAAD + provider + ":" + subject)
}
