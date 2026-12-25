// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	Apple = "apple"

	appleIssuer          = "https://appleid.apple.com"
	appleSecretTTL       = 5 * time.Minute
	appleUserFieldLimit  = 4 << 10
	appleNameFieldLength = 80
)

// AppleConfig holds the Sign in with Apple credentials. ServicesID is the web client ID and
// BundleID is the iOS app client ID. PrivateKey signs the ES256 client-secret JWT.
type AppleConfig struct {
	TeamID, KeyID, ServicesID, BundleID string
	PrivateKey                          *ecdsa.PrivateKey
}

// ParseApplePrivateKey reads the PKCS #8 PEM key that Apple issues for Sign in with Apple.
func ParseApplePrivateKey(data string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(data)))
	if block == nil {
		return nil, errors.New("invalid Apple private key PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("invalid Apple private key")
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve.Params().Name != "P-256" {
		return nil, errors.New("apple private key must be a P-256 key")
	}
	return key, nil
}

// WithApple enables Sign in with Apple.
func WithApple(config AppleConfig) OAuthOption {
	return func(o *OAuth) {
		if config.PrivateKey != nil && config.TeamID != "" && config.KeyID != "" &&
			(config.ServicesID != "" || config.BundleID != "") {
			o.apple = &config
		}
	}
}

// AppleEnabled reports whether the web Sign in with Apple flow is configured.
func (s *Service) AppleEnabled() bool {
	return s.oauth.apple != nil && s.oauth.apple.ServicesID != ""
}

type appleClaims struct {
	Issuer        string         `json:"iss"`
	Audience      jsontext.Value `json:"aud"`
	Subject       string         `json:"sub"`
	Nonce         string         `json:"nonce"`
	Email         string         `json:"email"`
	EmailVerified jsontext.Value `json:"email_verified"`
	IssuedAt      int64          `json:"iat"`
	ExpiresAt     int64          `json:"exp"`
	AuthTime      int64          `json:"auth_time"`
}

// loginTime is auth_time, or iat when Apple omits auth_time.
func (c appleClaims) loginTime() time.Time {
	if c.AuthTime > 0 {
		return time.Unix(c.AuthTime, 0)
	}
	return time.Unix(c.IssuedAt, 0)
}

// verifyAppleToken checks an Apple identity token for client. nonceMatches receives the token
// nonce and returns whether it binds the token to this sign-in.
func (o *OAuth) verifyAppleToken(
	ctx context.Context, token, client string, nonceMatches func(string) bool, now time.Time,
) (appleClaims, error) {
	if o.apple == nil || client == "" {
		return appleClaims{}, errAppleTokenInvalid
	}
	body, err := o.verifyRS256(ctx, &o.appleKeys, o.endpoints.AppleJWKS, token, now)
	if errors.Is(err, errProvider) {
		return appleClaims{}, err
	}
	var claims appleClaims
	if err != nil || json.Unmarshal(body, &claims) != nil {
		return appleClaims{}, errAppleTokenInvalid
	}
	if claims.Issuer != appleIssuer || claims.ExpiresAt <= now.Unix() || claims.IssuedAt <= 0 ||
		claims.IssuedAt > now.Add(time.Minute).Unix() || !appleAudience(claims.Audience, client) ||
		!nonceMatches(claims.Nonce) {
		return appleClaims{}, errAppleTokenInvalid
	}
	return claims, nil
}

func appleAudience(raw jsontext.Value, client string) bool {
	var audience string
	if json.Unmarshal(raw, &audience) == nil {
		return audience == client
	}
	var audiences []string
	return json.Unmarshal(raw, &audiences) == nil && len(audiences) == 1 && audiences[0] == client
}

// appleTrue accepts Apple's boolean claims, which arrive as JSON booleans or strings.
func appleTrue(raw jsontext.Value) bool {
	var flag bool
	if json.Unmarshal(raw, &flag) == nil {
		return flag
	}
	var text string
	return json.Unmarshal(raw, &text) == nil && text == "true"
}

// nativeNonceHash is the nonce form that the iOS app passes to Apple: hex SHA-256 of the raw nonce.
func nativeNonceHash(raw string) string {
	digest := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(digest[:])
}

// appleName returns the display name from the name parts Apple sends on the first sign-in only.
func appleName(given, family string) string {
	name := strings.TrimSpace(strings.TrimSpace(given) + " " + strings.TrimSpace(family))
	if len(name) > appleNameFieldLength {
		return ""
	}
	return name
}

// AppleForm holds the fields that only Apple's form_post callback sends.
type AppleForm struct {
	// IDToken proves the login. Its times are those of the sign-in, not of the code exchange.
	IDToken string
	// User is a JSON object with the user name. Apple sends it on the first sign-in only.
	User string
}

// appleWebUser reads the user form field of Apple's form_post callback.
func appleWebUser(raw string) string {
	if raw == "" || len(raw) > appleUserFieldLimit {
		return ""
	}
	var user struct {
		Name struct {
			FirstName string `json:"firstName"`
			LastName  string `json:"lastName"`
		} `json:"name"`
	}
	if json.Unmarshal([]byte(raw), &user) != nil {
		return ""
	}
	return appleName(user.Name.FirstName, user.Name.LastName)
}

// appleTokens is the token endpoint response. The refresh token is kept for revocation only.
type appleTokens struct {
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	Error        string `json:"error"`
}

// appleExchange redeems an Apple authorization code for client. redirect is empty for the
// native iOS flow. A code that Apple refuses is errAppleTokenInvalid.
func (o *OAuth) appleExchange(
	ctx context.Context, client, redirect, code string, now time.Time,
) (appleTokens, error) {
	secret, err := o.appleClientSecret(client, now)
	if err != nil {
		return appleTokens{}, err
	}
	form := url.Values{
		clientIDField: {client}, clientSecretField: {secret}, oauthCodeField: {code},
		"grant_type": {"authorization_code"},
	}
	if redirect != "" {
		form.Set(redirectURIField, redirect)
	}
	status, data, err := o.send(ctx, o.endpoints.AppleToken, "", form)
	if err != nil {
		return appleTokens{}, err
	}
	var tokens appleTokens
	if json.Unmarshal(data, &tokens) != nil {
		return appleTokens{}, providerFailed(ctx, o.endpoints.AppleToken, "invalid_answer")
	}
	if status == http.StatusBadRequest && tokens.Error == "invalid_grant" {
		return appleTokens{}, errAppleTokenInvalid
	}
	if status != http.StatusOK || tokens.IDToken == "" {
		return appleTokens{}, providerFailed(ctx, o.endpoints.AppleToken, "http_"+strconv.Itoa(status))
	}
	return tokens, nil
}

// appleRevoke revokes a refresh token that Apple issued to client. Apple answers with an empty body.
func (o *OAuth) appleRevoke(ctx context.Context, client, refreshToken string, now time.Time) error {
	if o.apple == nil {
		return errors.New("sign in with Apple is not configured")
	}
	secret, err := o.appleClientSecret(client, now)
	if err != nil {
		return err
	}
	form := url.Values{
		clientIDField: {client}, clientSecretField: {secret}, "token": {refreshToken},
		"token_type_hint": {"refresh_token"},
	}
	status, _, err := o.send(ctx, o.endpoints.AppleRevoke, "", form)
	if err != nil {
		return fmt.Errorf("revoke Apple token: %w", err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("revoke Apple token: Apple returned status %d", status)
	}
	return nil
}

// appleClientSecret signs the ES256 client-secret JWT that Apple requires on its token and
// revoke endpoints.
func (o *OAuth) appleClientSecret(client string, now time.Time) (string, error) {
	config := o.apple
	if config == nil || (client != config.ServicesID && client != config.BundleID) {
		return "", errProvider
	}
	header, err := json.Marshal(map[string]string{"alg": "ES256", "kid": config.KeyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss": config.TeamID, "iat": now.Unix(), "exp": now.Add(appleSecretTTL).Unix(),
		"aud": appleIssuer, "sub": client,
	})
	if err != nil {
		return "", err
	}
	encoding := base64.RawURLEncoding
	input := encoding.EncodeToString(header) + "." + encoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, config.PrivateKey, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return input + "." + encoding.EncodeToString(signature), nil
}

// appleAuthorize returns the web authorize URL. Apple posts the result to the callback, so the
// browser attempt is bound by the __Host-compozy_apple cookie or by the mobile PKCE challenge.
func (o *OAuth) appleAuthorize(issuer, state, nonce string) string {
	query := url.Values{
		clientIDField: {o.apple.ServicesID}, redirectURIField: {callbackURL(issuer, Apple)},
		"response_type": {"code id_token"}, "response_mode": {"form_post"}, "scope": {"name email"},
		oauthStateField: {state}, "nonce": {nonce},
	}
	return o.endpoints.AppleAuthorize + "?" + query.Encode()
}
