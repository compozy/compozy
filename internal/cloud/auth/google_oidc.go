// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
)

type googleClaims struct {
	Issuer          string         `json:"iss"`
	Audience        jsontext.Value `json:"aud"`
	AuthorizedParty string         `json:"azp"`
	Subject         string         `json:"sub"`
	Nonce           string         `json:"nonce"`
	Email           string         `json:"email"`
	EmailVerified   bool           `json:"email_verified"`
	Name            string         `json:"name"`
	IssuedAt        int64          `json:"iat"`
	ExpiresAt       int64          `json:"exp"`
	AuthTime        int64          `json:"auth_time"`
}

func (o *OAuth) googleIdentity(
	ctx context.Context, token string, a store.OAuthAttempt, now time.Time,
) (providerResult, error) {
	claims, err := o.verifyGoogleToken(ctx, token, now)
	if err != nil {
		return providerResult{}, err
	}
	if !equalHash(hashSecret(claims.Nonce), a.NonceHash) {
		return providerResult{}, errProvider
	}
	if a.FreshSignIn && (claims.AuthTime < a.CreatedAt.Unix() || claims.AuthTime > claims.IssuedAt) {
		return providerResult{}, errFreshAuth
	}
	if !claims.EmailVerified {
		return providerResult{}, errEmailUnverified
	}
	verified, err := identity(Google, claims.Subject, claims.Email, claims.Name)
	result := providerResult{Identity: verified}
	if claims.AuthTime > 0 && claims.AuthTime <= claims.IssuedAt {
		result.LoginTime = time.Unix(claims.AuthTime, 0)
	}
	return result, err
}

func (o *OAuth) verifyGoogleToken(ctx context.Context, token string, now time.Time) (googleClaims, error) {
	body, err := o.verifyRS256(ctx, &o.googleKeys, o.endpoints.GoogleJWKS, token, now)
	var claims googleClaims
	if err != nil || json.Unmarshal(body, &claims) != nil || !o.validGoogleClaims(claims, now) {
		return googleClaims{}, errProvider
	}
	return claims, nil
}

func (o *OAuth) validGoogleClaims(c googleClaims, now time.Time) bool {
	if (c.Issuer != googleIssuer && c.Issuer != "accounts.google.com") || c.ExpiresAt <= now.Unix() ||
		c.IssuedAt <= 0 || c.IssuedAt > now.Add(time.Minute).Unix() || c.IssuedAt >= c.ExpiresAt {
		return false
	}
	if c.AuthorizedParty != "" && c.AuthorizedParty != o.google.ID {
		return false
	}
	var audience string
	if json.Unmarshal(c.Audience, &audience) == nil {
		return audience == o.google.ID
	}
	var audiences []string
	return json.Unmarshal(c.Audience, &audiences) == nil && slices.Contains(audiences, o.google.ID) &&
		(len(audiences) == 1 || c.AuthorizedParty == o.google.ID)
}
