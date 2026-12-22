//go:build integration

package remotetest

import (
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/api"
	"github.com/compozy/compozy/internal/cloud/auth"
)

const (
	AppleServicesID = "com.compozy.web.test"
	AppleBundleID   = "com.compozy.mobile.test"
	appleIssuer     = "https://appleid.apple.com"
	appleTeam       = "TEAMTEST01"
	appleKeyID      = "KEYTEST001"
)

// AppleRevocation is one accepted call to the Apple revoke endpoint.
type AppleRevocation struct {
	Client, Token string
}

type appleFixture struct {
	key         *ecdsa.PrivateKey
	revocations []AppleRevocation
	failRevokes int
}

func newAppleFixture(t Fixture) appleFixture {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return appleFixture{key: key}
}

// AppleConfig returns credentials whose client-secret JWT the fake token and revoke endpoints verify.
func (p *IdentityProvider) AppleConfig() auth.AppleConfig {
	return auth.AppleConfig{
		TeamID: appleTeam, KeyID: appleKeyID, ServicesID: AppleServicesID, BundleID: AppleBundleID,
		PrivateKey: p.apple.key,
	}
}

// AppleNative returns the identity token and authorization code of a native iOS sign-in. nonce is the
// value that the app gave to Apple.
func (p *IdentityProvider) AppleNative(t Fixture, profile ProviderProfile, nonce string) (string, string) {
	t.Helper()
	token, err := p.appleJWT(providerExchange{profile: profile, nonce: nonce}, AppleBundleID)
	if err != nil {
		t.Fatal(err)
	}
	return token, p.IssueCode(url.Values{"nonce": {nonce}}, profile)
}

// AppleCallback returns the form that Apple posts to the web callback for an observed authorization
// request: the state, the one-time code, and the identity token of the sign-in.
func (p *IdentityProvider) AppleCallback(t Fixture, query url.Values, profile ProviderProfile) url.Values {
	t.Helper()
	token, err := p.appleJWT(providerExchange{profile: profile, nonce: query.Get("nonce")}, AppleServicesID)
	if err != nil {
		t.Fatal(err)
	}
	// The code exchange issues its own token at the time of the exchange, not at the time of the sign-in.
	exchanged := profile
	exchanged.IssuedAt, exchanged.AuthTime = nil, nil
	return url.Values{"state": {query.Get("state")}, "code": {p.IssueCode(query, exchanged)}, "id_token": {token}}
}

// FailAppleRevokes makes the next count revocations fail.
func (p *IdentityProvider) FailAppleRevokes(count int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.apple.failRevokes = count
}

func (p *IdentityProvider) AppleRevocations() []AppleRevocation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.apple.revocations)
}

// AppleRefreshToken is the refresh token that the fake issues for an authorization code.
func AppleRefreshToken(code string) string {
	return "apple-refresh-" + code
}

func (p *IdentityProvider) appleToken(w http.ResponseWriter, r *http.Request) {
	client, ok := p.appleClient(w, r)
	if !ok {
		return
	}
	code := r.Form.Get("code")
	p.mu.Lock()
	exchange, found := p.exchanges[code]
	delete(p.exchanges, code)
	p.mu.Unlock()
	if !found || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != exchange.redirect {
		api.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	token, err := p.appleJWT(exchange, client)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]string{"id_token": token, "refresh_token": AppleRefreshToken(code)})
}

// appleRevoke answers with an empty body, as Apple does.
func (p *IdentityProvider) appleRevoke(w http.ResponseWriter, r *http.Request) {
	client, ok := p.appleClient(w, r)
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.apple.failRevokes > 0 {
		p.apple.failRevokes--
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	p.apple.revocations = append(p.apple.revocations, AppleRevocation{Client: client, Token: r.Form.Get("token")})
	w.WriteHeader(http.StatusOK)
}

func (p *IdentityProvider) appleClient(w http.ResponseWriter, r *http.Request) (string, bool) {
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return "", false
	}
	client := r.Form.Get("client_id")
	if (client != AppleServicesID && client != AppleBundleID) ||
		p.verifyClientSecret(r.Form.Get("client_secret"), client) != nil {
		api.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client"})
		return "", false
	}
	return client, true
}

// verifyClientSecret applies Apple's rules to the ES256 client-secret JWT.
func (p *IdentityProvider) verifyClientSecret(secret, client string) error {
	parts := strings.Split(secret, ".")
	if len(parts) != 3 {
		return errors.New("client secret is not a compact JWT")
	}
	var decoded [3][]byte
	for i, part := range parts {
		data, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			return err
		}
		decoded[i] = data
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	var claims struct {
		Issuer    string `json:"iss"`
		Audience  string `json:"aud"`
		Subject   string `json:"sub"`
		IssuedAt  int64  `json:"iat"`
		ExpiresAt int64  `json:"exp"`
	}
	if err := errors.Join(json.Unmarshal(decoded[0], &header), json.Unmarshal(decoded[1], &claims)); err != nil {
		return err
	}
	now := p.now().Unix()
	if header.Algorithm != "ES256" || header.KeyID != appleKeyID || claims.Issuer != appleTeam ||
		claims.Audience != appleIssuer || claims.Subject != client || claims.IssuedAt > now || claims.ExpiresAt <= now {
		return errors.New("client secret claims are wrong")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	signature := decoded[2]
	if len(signature) != 64 || !ecdsa.Verify(&p.apple.key.PublicKey, digest[:],
		new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		return errors.New("client secret signature is wrong")
	}
	return nil
}

func (p *IdentityProvider) appleJWT(exchange providerExchange, client string) (string, error) {
	profile := exchange.profile
	issued := p.now()
	if profile.IssuedAt != nil {
		issued = *profile.IssuedAt
	}
	verified := "false"
	if profile.Verified {
		verified = "true"
	}
	claims := map[string]any{
		"iss": cmp.Or(profile.Issuer, appleIssuer), "aud": cmp.Or(profile.Audience, client), "sub": profile.Subject,
		"nonce": cmp.Or(profile.Nonce, exchange.nonce),
		"iat":   issued.Unix(), "exp": issued.Add(time.Hour).Unix(),
	}
	// Apple omits both email claims when the app requests no scope.
	if profile.Email != "" {
		claims["email"], claims["email_verified"] = profile.Email, verified
	}
	if profile.AuthTime != nil {
		claims["auth_time"] = profile.AuthTime.Unix()
	}
	return p.signIdentity(claims)
}
