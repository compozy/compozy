package remoteproto

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"
)

const (
	// PushAttestationType is the JWS typ of a push key attestation.
	PushAttestationType = "compozy-push-key+jwt"
	useEncryption       = "enc"
	maxAttestationSize  = 8 << 10
)

// ErrPushAttestationInvalid reports an attestation that does not bind the push key to an allowed device key.
var ErrPushAttestationInvalid = errors.New("invalid_push_attestation")

// PushKey is a P-256 ECDH public key. It is not a JWK because JWK.PublicKey rejects use=enc.
type PushKey struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	Use string `json:"use"`
}

// PushAttestationClaims is the payload of a push key attestation.
type PushAttestationClaims struct {
	PushJWK  PushKey  `json:"push_jwk"`
	DeviceID DeviceID `json:"device_id"`
	IssuedAt int64    `json:"iat"`
}

// NewPushKey returns the push JWK of a P-256 ECDH public key.
func NewPushKey(key *ecdh.PublicKey) (PushKey, error) {
	if key == nil || key.Curve() != ecdh.P256() {
		return PushKey{}, ErrPushAttestationInvalid
	}
	point := key.Bytes()
	if len(point) != 1+2*coordinateSize {
		return PushKey{}, ErrPushAttestationInvalid
	}
	return PushKey{
		Kty: keyEC, Crv: curveEC, Use: useEncryption,
		X: base64URL.EncodeToString(point[1:p256YStart]),
		Y: base64URL.EncodeToString(point[p256YStart:]),
	}, nil
}

func (k PushKey) point() ([]byte, error) {
	if k.Kty != keyEC || k.Crv != curveEC || (k.Use != "" && k.Use != useEncryption) {
		return nil, ErrPushAttestationInvalid
	}
	x, err := decodeCoordinate(k.X)
	if err != nil {
		return nil, ErrPushAttestationInvalid
	}
	y, err := decodeCoordinate(k.Y)
	if err != nil {
		return nil, ErrPushAttestationInvalid
	}
	point := make([]byte, 0, 1+2*coordinateSize)
	point = append(point, 0x04) // SEC 1 uncompressed point prefix.
	point = append(point, x...)
	return append(point, y...), nil
}

// ECDH returns the key for ECDH-ES key agreement.
func (k PushKey) ECDH() (*ecdh.PublicKey, error) {
	point, err := k.point()
	if err != nil {
		return nil, err
	}
	key, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return nil, ErrPushAttestationInvalid
	}
	return key, nil
}

// ECDSA returns the same point as an ECDSA public key for JOSE libraries that need that type.
func (k PushKey) ECDSA() (*ecdsa.PublicKey, error) {
	point, err := k.point()
	if err != nil {
		return nil, err
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		return nil, ErrPushAttestationInvalid
	}
	return key, nil
}

// Thumbprint hashes crv, kty, x, and y in RFC 7638 order.
func (k PushKey) Thumbprint() (string, error) {
	if _, err := k.ECDH(); err != nil {
		return "", err
	}
	public := struct {
		Crv string `json:"crv"`
		Kty string `json:"kty"`
		X   string `json:"x"`
		Y   string `json:"y"`
	}{Crv: k.Crv, Kty: k.Kty, X: k.X, Y: k.Y}
	data, err := json.Marshal(public)
	if err != nil {
		return "", err
	}
	return hashBase64(data), nil
}

// BuildPushAttestation signs the push key with the device signing key.
func BuildPushAttestation(signer crypto.Signer, push PushKey, deviceID DeviceID, now time.Time) (string, error) {
	if signer == nil || deviceID == "" {
		return "", ErrPushAttestationInvalid
	}
	if _, err := push.ECDH(); err != nil {
		return "", err
	}
	key, err := NewPublicJWK(signer.Public())
	if err != nil || key.Kty != keyEC {
		return "", ErrPushAttestationInvalid
	}
	push.Use = useEncryption
	return signDeviceJWS(signer, key, PushAttestationType, PushAttestationClaims{
		PushJWK: push, DeviceID: deviceID, IssuedAt: now.Unix(),
	})
}

// VerifyPushAttestation checks the ES256 signature with the header jwk, checks that the jwk
// thumbprint is in allowedJKTs, and checks that the payload names deviceID.
func VerifyPushAttestation(jws string, deviceID DeviceID, allowedJKTs []string) (PushKey, error) {
	if len(jws) > maxAttestationSize || deviceID == "" {
		return PushKey{}, ErrPushAttestationInvalid
	}
	parsed, err := parseCompact(jws)
	if err != nil || parsed.header.JWK == nil {
		return PushKey{}, ErrPushAttestationInvalid
	}
	thumbprint, err := parsed.header.JWK.Thumbprint()
	if err != nil || !slices.Contains(allowedJKTs, thumbprint) {
		return PushKey{}, ErrPushAttestationInvalid
	}
	if !verifyDeviceSignature(parsed, PushAttestationType, thumbprint) {
		return PushKey{}, ErrPushAttestationInvalid
	}
	var claims PushAttestationClaims
	if err := json.Unmarshal(parsed.body, &claims); err != nil {
		return PushKey{}, ErrPushAttestationInvalid
	}
	if claims.DeviceID != deviceID || claims.IssuedAt <= 0 || claims.PushJWK.Use != useEncryption {
		return PushKey{}, ErrPushAttestationInvalid
	}
	if _, err := claims.PushJWK.ECDH(); err != nil {
		return PushKey{}, err
	}
	return claims.PushJWK, nil
}
