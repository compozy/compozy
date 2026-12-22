// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
)

// MobileOAuthAttempt is an OAuth attempt of the mobile app. The state hash and the PKCE challenge bind it.
type MobileOAuthAttempt struct {
	OAuthAttempt
	RedirectURI, CodeChallenge, Purpose, ClientState string
}

func (q *Queries) CreateMobileOAuthAttempt(ctx context.Context, a MobileOAuthAttempt) error {
	return q.generated.InsertMobileOAuthAttempt(ctx, sqlcgen.InsertMobileOAuthAttemptParams{
		StateSha256: a.StateHash, Provider: a.Provider, PkceVerifierEnc: a.EncryptedVerifier,
		NonceSha256: a.NonceHash, MaxAgeZero: a.FreshSignIn, CreatedAt: timestamp(a.CreatedAt),
		ExpiresAt: timestamp(a.ExpiresAt), MobileRedirectUri: a.RedirectURI,
		MobileCodeChallenge: a.CodeChallenge, MobilePurpose: a.Purpose, MobileClientState: authText(a.ClientState),
	})
}

// ConsumeMobileOAuthAttempt claims a cookie-less mobile attempt once.
func (q *Queries) ConsumeMobileOAuthAttempt(
	ctx context.Context, state []byte, provider string, now time.Time,
) (MobileOAuthAttempt, error) {
	a, err := q.generated.ConsumeMobileOAuthAttempt(ctx, sqlcgen.ConsumeMobileOAuthAttemptParams{
		StateSha256: state, Provider: provider, AsOf: timestamp(now),
	})
	return MobileOAuthAttempt{
		StateHash: a.StateSha256, EncryptedVerifier: a.PkceVerifierEnc, NonceHash: a.NonceSha256,
		Provider: a.Provider, FreshSignIn: a.MaxAgeZero, CreatedAt: a.CreatedAt.Time, ExpiresAt: a.ExpiresAt.Time,
		RedirectURI: a.MobileRedirectUri, CodeChallenge: a.MobileCodeChallenge, Purpose: a.MobilePurpose,
		ClientState: a.MobileClientState.String,
	}, authLookupError(err)
}

// MobileAuthCode is a one-time PKCE code that the app redeems at the token or reauth endpoint.
type MobileAuthCode struct {
	Hash                                              []byte
	AccountID, Provider, Purpose, Challenge, Redirect string
	FreshAuth, NewAccount                             bool
	CreatedAt, ExpiresAt                              time.Time
}

func (q *Queries) CreateMobileAuthCode(ctx context.Context, c MobileAuthCode) error {
	return q.generated.InsertMobileAuthCode(ctx, sqlcgen.InsertMobileAuthCodeParams{
		CodeSha256: c.Hash, AccountID: authText(c.AccountID), Provider: c.Provider, Purpose: c.Purpose,
		CodeChallenge: c.Challenge, RedirectUri: c.Redirect, FreshAuth: c.FreshAuth, NewAccount: c.NewAccount,
		CreatedAt: timestamp(c.CreatedAt), ExpiresAt: timestamp(c.ExpiresAt),
	})
}

// UseMobileAuthCode sets used_at in the caller's transaction. A used or expired code is not found.
func (q *Queries) UseMobileAuthCode(
	ctx context.Context, hash []byte, deviceID string, now time.Time,
) (MobileAuthCode, error) {
	row, err := q.generated.UseMobileAuthCode(ctx, sqlcgen.UseMobileAuthCodeParams{
		CodeSha256: hash, DeviceID: authText(deviceID), AsOf: timestamp(now),
	})
	return MobileAuthCode{
		Hash: hash, AccountID: row.AccountID.String, Provider: row.Provider, Purpose: row.Purpose,
		Challenge: row.CodeChallenge, Redirect: row.RedirectUri, FreshAuth: row.FreshAuth, NewAccount: row.NewAccount,
	}, authLookupError(err)
}

// SetDeviceFreshAuth records a server-verified fresh re-authentication of a mobile device.
func (q *Queries) SetDeviceFreshAuth(ctx context.Context, accountID, deviceID string, now time.Time) error {
	return authChanged(q.generated.SetDeviceFreshAuth(ctx, sqlcgen.SetDeviceFreshAuthParams{
		ID: deviceID, AccountID: accountID, AsOf: timestamp(now),
	}))
}

type ReauthEmailCode struct {
	Hash      []byte
	Attempts  int
	ExpiresAt time.Time
}

func (q *Queries) SaveReauthEmailCode(ctx context.Context, deviceID string, hash []byte, now, expires time.Time) error {
	return q.generated.UpsertReauthEmailCode(ctx, sqlcgen.UpsertReauthEmailCodeParams{
		DeviceID: deviceID, CodeSha256: hash, CreatedAt: timestamp(now), ExpiresAt: timestamp(expires),
	})
}

func (q *Queries) LockReauthEmailCode(ctx context.Context, deviceID string) (ReauthEmailCode, error) {
	row, err := q.generated.LockReauthEmailCode(ctx, deviceID)
	return ReauthEmailCode{Hash: row.CodeSha256, Attempts: int(row.Attempts), ExpiresAt: row.ExpiresAt.Time},
		authLookupError(err)
}

func (q *Queries) CountReauthEmailAttempt(ctx context.Context, deviceID string) error {
	return q.generated.CountReauthEmailAttempt(ctx, deviceID)
}

func (q *Queries) DeleteReauthEmailCode(ctx context.Context, deviceID string) error {
	return q.generated.DeleteReauthEmailCode(ctx, deviceID)
}

// ErrProviderCredentialUnreadable reports a stored credential that this replica cannot open, for example
// because it does not have the new encryption key yet.
var ErrProviderCredentialUnreadable = errors.New("stored provider credential is unreadable")

// ProviderCredential is a sealed provider refresh token kept for revocation at account deletion.
type ProviderCredential struct {
	Provider, Subject, AccountID string
	SealedRefreshToken           []byte
}

// SaveProviderCredential stores a credential for the account that owns the identity. It returns
// ErrAuthNotFound when no account owns the identity or the account is deleting.
func (q *Queries) SaveProviderCredential(
	ctx context.Context, provider, subject string, sealed []byte, now time.Time,
) error {
	return authChanged(q.generated.UpsertProviderCredential(ctx, sqlcgen.UpsertProviderCredentialParams{
		Provider: provider, Subject: subject, RefreshTokenEnc: sealed, CreatedAt: timestamp(now),
	}))
}

func (q *Queries) AccountProviderCredentials(ctx context.Context, accountID string) ([]ProviderCredential, error) {
	rows, err := q.generated.AccountProviderCredentials(ctx, accountID)
	if err != nil {
		return nil, err
	}
	credentials := make([]ProviderCredential, 0, len(rows))
	for _, row := range rows {
		credentials = append(credentials, ProviderCredential{
			Provider: row.Provider, Subject: row.Subject, AccountID: accountID, SealedRefreshToken: row.RefreshTokenEnc,
		})
	}
	return credentials, nil
}

// MarkProviderCredentialUnreadable records that no key opened the credential at now. It returns the time of
// the first such attempt.
func (q *Queries) MarkProviderCredentialUnreadable(
	ctx context.Context, c ProviderCredential, now time.Time,
) (time.Time, error) {
	since, err := q.generated.MarkProviderCredentialUnreadable(ctx, sqlcgen.MarkProviderCredentialUnreadableParams{
		AsOf: timestamp(now), Provider: c.Provider, Subject: c.Subject, AccountID: c.AccountID,
	})
	return since.Time, err
}

func (q *Queries) DeleteProviderCredential(ctx context.Context, c ProviderCredential) error {
	return q.generated.DeleteProviderCredential(ctx, sqlcgen.DeleteProviderCredentialParams{
		Provider: c.Provider, Subject: c.Subject, AccountID: c.AccountID,
	})
}

// ReportComputerControl stores the version and capabilities of a control hello.
// It returns whether the computer gained capability with this report.
func (q *Queries) ReportComputerControl(
	ctx context.Context, computer ControlComputer, version string, capabilities []string, capability string,
) (bool, error) {
	if capabilities == nil {
		capabilities = []string{}
	}
	previous, err := q.generated.ReportComputerControl(ctx, sqlcgen.ReportComputerControlParams{
		ID: string(computer.ID), AccountID: computer.AccountID, ReportedVersion: authText(version),
		Capabilities: capabilities,
	})
	if err != nil {
		return false, authLookupError(err)
	}
	return slices.Contains(capabilities, capability) && !slices.Contains(previous, capability), nil
}

// IdentityAccount returns the account of a provider identity without creating one.
func (q *Queries) IdentityAccount(ctx context.Context, provider, subject string) (string, error) {
	id, err := q.generated.FindIdentityAccount(ctx, sqlcgen.FindIdentityAccountParams{
		Provider: provider, Subject: subject,
	})
	return id, authLookupError(err)
}
