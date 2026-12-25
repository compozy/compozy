// SPDX-License-Identifier: FSL-1.1-MIT

package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"math/big"
	"strings"
	"sync"
	"time"
)

// errTokenSignature means that the provider keys are available but do not verify the token.
var errTokenSignature = errors.New("identity token signature is invalid")

// rsaKeyCache holds the RS256 signing keys of one identity provider.
type rsaKeyCache struct {
	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	loaded    time.Time
	requested time.Time
}

// verifyRS256 verifies a compact RS256 JWS with a key from endpoint and returns its payload.
// A bad token returns errTokenSignature. An unavailable key endpoint returns errProvider.
func (o *OAuth) verifyRS256(
	ctx context.Context, cache *rsaKeyCache, endpoint, token string, now time.Time,
) ([]byte, error) {
	input, encodedSignature, ok := strings.CutLast(token, ".")
	protected, payload, split := strings.Cut(input, ".")
	if !ok || !split || len(token) > 16<<10 || strings.ContainsAny(token, "\r\n") {
		return nil, errTokenSignature
	}
	encoding := base64.RawURLEncoding.Strict()
	header, err := encoding.DecodeString(protected)
	if err != nil {
		return nil, errTokenSignature
	}
	var jws struct {
		Algorithm string   `json:"alg"`
		KeyID     string   `json:"kid"`
		Critical  []string `json:"crit"`
		Unencoded *bool    `json:"b64"`
	}
	if err := json.Unmarshal(header, &jws); err != nil || jws.Algorithm != "RS256" ||
		jws.KeyID == "" || len(jws.KeyID) > 128 || len(jws.Critical) > 0 || jws.Unencoded != nil {
		return nil, errTokenSignature
	}
	signature, err := encoding.DecodeString(encodedSignature)
	if err != nil {
		return nil, errTokenSignature
	}
	key, err := o.rsaKey(ctx, cache, endpoint, jws.KeyID, now)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(input))
	if key == nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return nil, errTokenSignature
	}
	body, err := encoding.DecodeString(payload)
	if err != nil {
		return nil, errTokenSignature
	}
	return body, nil
}

type providerJWK struct {
	Type, Algorithm, Use, KeyID, Modulus, Exponent string
}

// rsaKey returns the key named kid, or nil when the provider does not publish it. While the provider does not answer,
// a known key stays valid for keyMaxAge after its last load.
func (o *OAuth) rsaKey(
	ctx context.Context, cache *rsaKeyCache, endpoint, kid string, now time.Time,
) (*rsa.PublicKey, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	const ttl, keyMaxAge, refreshFloor = time.Hour, 24 * time.Hour, 10 * time.Second
	age, known := now.Sub(cache.loaded), cache.keys[kid]
	if age >= keyMaxAge {
		known = nil
	}
	if known != nil && age < ttl {
		return known, nil
	}
	if !cache.requested.IsZero() && now.Sub(cache.requested) < refreshFloor {
		if known == nil && cache.requested.After(cache.loaded) {
			return nil, errProvider
		}
		return known, nil
	}
	cache.requested = now
	keys, err := o.rsaKeys(ctx, endpoint)
	if err != nil {
		if known != nil {
			return known, nil
		}
		return nil, err
	}
	cache.keys, cache.loaded = keys, now
	return keys[kid], nil
}

// rsaKeys reads the signing keys that endpoint publishes now.
func (o *OAuth) rsaKeys(ctx context.Context, endpoint string) (map[string]*rsa.PublicKey, error) {
	var document struct {
		Keys []struct {
			Type      string `json:"kty"`
			Algorithm string `json:"alg"`
			Use       string `json:"use"`
			KeyID     string `json:"kid"`
			Modulus   string `json:"n"`
			Exponent  string `json:"e"`
		} `json:"keys"`
	}
	if err := o.request(ctx, endpoint, "", nil, &document); err != nil {
		return nil, err
	}
	keys := make(map[string]*rsa.PublicKey)
	for _, raw := range document.Keys {
		k := providerJWK{raw.Type, raw.Algorithm, raw.Use, raw.KeyID, raw.Modulus, raw.Exponent}
		key := k.publicKey()
		if key != nil {
			if keys[k.KeyID] != nil {
				return nil, providerFailed(ctx, endpoint, "duplicate_key")
			}
			keys[k.KeyID] = key
		}
	}
	if len(keys) == 0 {
		return nil, providerFailed(ctx, endpoint, "no_keys")
	}
	return keys, nil
}

func (k providerJWK) publicKey() *rsa.PublicKey {
	if k.Type != "RSA" || k.Algorithm != "RS256" || k.Use != "sig" || k.KeyID == "" {
		return nil
	}
	encoding := base64.RawURLEncoding.Strict()
	modulus, err := encoding.DecodeString(k.Modulus)
	if err != nil || len(modulus) < 256 || len(modulus) > 1024 || modulus[0] == 0 {
		return nil
	}
	exponent, err := encoding.DecodeString(k.Exponent)
	if err != nil || len(exponent) == 0 || len(exponent) > 4 {
		return nil
	}
	e := new(big.Int).SetBytes(exponent).Int64()
	if e < 3 || e > 1<<31-1 || e%2 == 0 {
		return nil
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(e)}
}
