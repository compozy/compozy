package remoteproto

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPushAttestation(t *testing.T) {
	t.Parallel()
	now := time.Unix(1797078000, 0)
	const deviceID DeviceID = "dev_01JFA3M9K7TR"

	t.Run("Should return the push key from a snapshot attestation (UT-010)", func(t *testing.T) {
		t.Parallel()
		device, jkt := pushDeviceKey(t)
		push, _ := pushKeyPair(t)
		jws, err := BuildPushAttestation(device, push, deviceID, now)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(SnapshotDevice{
			DeviceID: deviceID, JKTs: []string{jkt}, Scopes: []Scope{ScopeSessions},
			Kind: DeviceKindMobile, PushAttestation: jws,
		})
		if err != nil {
			t.Fatal(err)
		}
		var snapshot SnapshotDevice
		if err := json.Unmarshal(encoded, &snapshot); err != nil {
			t.Fatal(err)
		}
		got, err := VerifyPushAttestation(snapshot.PushAttestation, snapshot.DeviceID, snapshot.JKTs)
		if err != nil {
			t.Fatalf("VerifyPushAttestation = %v", err)
		}
		if got.X != push.X || got.Y != push.Y || got.Use != "enc" {
			t.Fatalf("push key = %+v, want %+v", got, push)
		}
	})

	t.Run("Should reject attestations that do not bind the key (UT-010)", func(t *testing.T) {
		t.Parallel()
		device, jkt := pushDeviceKey(t)
		other, otherJKT := pushDeviceKey(t)
		push, _ := pushKeyPair(t)
		valid, err := BuildPushAttestation(device, push, deviceID, now)
		if err != nil {
			t.Fatal(err)
		}
		claims := PushAttestationClaims{PushJWK: push, DeviceID: deviceID, IssuedAt: now.Unix()}
		claims.PushJWK.Use = "enc"
		wrongType := signPushJWS(t, device, device, "dpop+jwt", claims)
		foreignSignature := signPushJWS(t, device, other, PushAttestationType, claims)
		for _, tt := range []struct {
			name    string
			jws     string
			device  DeviceID
			allowed []string
		}{
			{name: "Should reject a header jwk outside the allowed JKTs", jws: valid, device: deviceID,
				allowed: []string{otherJKT}},
			{name: "Should reject a signature by another key", jws: foreignSignature, device: deviceID,
				allowed: []string{jkt}},
			{name: "Should reject a wrong typ", jws: wrongType, device: deviceID, allowed: []string{jkt}},
			{name: "Should reject a device_id mismatch", jws: valid, device: "dev_other", allowed: []string{jkt}},
			{name: "Should reject a malformed token", jws: strings.TrimSuffix(valid, valid[len(valid)-4:]),
				device: deviceID, allowed: []string{jkt}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if _, err := VerifyPushAttestation(
					tt.jws,
					tt.device,
					tt.allowed,
				); !errors.Is(
					err,
					ErrPushAttestationInvalid,
				) {
					t.Fatalf("VerifyPushAttestation = %v, want invalid_push_attestation", err)
				}
			})
		}
	})

	t.Run("Should convert a use=enc key to ECDH with a stable RFC 7638 thumbprint (UT-010)", func(t *testing.T) {
		t.Parallel()
		push, private := pushKeyPair(t)
		key, err := push.ECDH()
		if err != nil {
			t.Fatal(err)
		}
		if !key.Equal(private.PublicKey()) {
			t.Fatal("ECDH key does not match the generated public key")
		}
		first, err := push.Thumbprint()
		if err != nil {
			t.Fatal(err)
		}
		push.Use = ""
		second, err := push.Thumbprint()
		if err != nil || first != second || len(first) != 43 {
			t.Fatalf("thumbprints = %q, %q, %v", first, second, err)
		}
		if _, err := (PushKey{Kty: "EC", Crv: "P-384", X: push.X, Y: push.Y}).ECDH(); err == nil {
			t.Fatal("ECDH accepted a P-384 key")
		}
	})
}

func pushDeviceKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := NewPublicJWK(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	jkt, err := public.Thumbprint()
	if err != nil {
		t.Fatal(err)
	}
	return private, jkt
}

func pushKeyPair(t *testing.T) (PushKey, *ecdh.PrivateKey) {
	t.Helper()
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	push, err := NewPushKey(private.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return push, private
}

// signPushJWS places header's public key in the header and signs with signer.
func signPushJWS(t *testing.T, header, signer *ecdsa.PrivateKey, typ string, claims any) string {
	t.Helper()
	key, err := NewPublicJWK(header.Public())
	if err != nil {
		t.Fatal(err)
	}
	input, err := signingInput(protectedHeader{Alg: algES256, Typ: typ, JWK: &key}, claims)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, signer, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	var raw [64]byte
	r.FillBytes(raw[:32])
	s.FillBytes(raw[32:])
	return input + "." + base64URL.EncodeToString(raw[:])
}
