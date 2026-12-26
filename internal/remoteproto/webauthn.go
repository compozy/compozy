package remoteproto

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json/v2"
	"net/url"
	"strconv"
)

type WebAuthnAssertion struct {
	Statement         string `json:"statement"`
	CredentialID      string `json:"credential_id"`
	AuthenticatorData string `json:"authenticator_data"`
	ClientDataJSON    string `json:"client_data_json"`
	Signature         string `json:"signature"`
}
type WebAuthnRegistration struct {
	CredentialID      string `json:"credential_id"`
	PublicKey         string `json:"public_key"`
	Algorithm         int    `json:"algorithm"`
	AuthenticatorData string `json:"authenticator_data"`
	ClientDataJSON    string `json:"client_data_json"`
}

const httpsScheme = "https"

func boundedBuffer(s string, limit int) ([]byte, error) {
	if s == "" || len(s) > base64URL.EncodedLen(limit) {
		return nil, ErrCredentialProof
	}
	raw, err := decodeBase64URL(s)
	if err != nil || len(raw) > limit {
		return nil, ErrCredentialProof
	}
	return raw, nil
}

func registrationRP(origin, hosted string) string {
	if hosted != "" && origin == httpsScheme+"://"+hosted {
		return hosted
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() != "localhost" || (u.Scheme != httpsScheme && u.Scheme != httpScheme) {
		return ""
	}
	base := u.Scheme + "://localhost"
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return ""
		}
		base += ":" + port
	}
	if origin != base {
		return ""
	}
	return "localhost"
}

func clientOrigin(data []byte, kind string, challenge []byte) (string, error) {
	var client struct {
		Type      string `json:"type"`
		Origin    string `json:"origin"`
		Challenge string `json:"challenge"`
		Cross     bool   `json:"crossOrigin"`
	}
	var members map[string]any
	if json.Unmarshal(data, &client) != nil || client.Type != kind || client.Cross ||
		client.Challenge != hashBase64(challenge) ||
		json.Unmarshal(data, &members) != nil {
		return "", ErrCredentialProof
	}
	if _, ok := members["topOrigin"]; ok {
		return "", ErrCredentialProof
	}
	return client.Origin, nil
}

func checkAuthenticator(data []byte, rp string) error {
	hash := sha256.Sum256([]byte(rp))
	if len(data) < 37 || !bytes.Equal(hash[:], data[:32]) || data[32]&5 != 5 {
		return ErrCredentialProof
	}
	if data[32]&8 != 0 {
		return ErrCredentialSync
	}
	return nil
}

func VerifyWebAuthnRegistration(r WebAuthnRegistration, registration []byte, hosted string) (ApprovalKey, error) {
	id, e1 := boundedBuffer(r.CredentialID, 1024)
	der, e2 := boundedBuffer(r.PublicKey, 1024)
	auth, e3 := boundedBuffer(r.AuthenticatorData, 1024)
	client, e4 := boundedBuffer(r.ClientDataJSON, 2048)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
		return ApprovalKey{}, ErrCredentialProof
	}
	origin, err := clientOrigin(client, "webauthn.create", registration)
	if err != nil {
		return ApprovalKey{}, err
	}
	rp := registrationRP(origin, hosted)
	if rp == "" {
		return ApprovalKey{}, ErrCredentialOrigin
	}
	if err := checkAuthenticator(auth, rp); err != nil {
		return ApprovalKey{}, err
	}
	if len(auth) < 55+len(id) || auth[32]&64 == 0 || int(binary.BigEndian.Uint16(auth[53:55])) != len(id) ||
		!bytes.Equal(id, auth[55:55+len(id)]) {
		return ApprovalKey{}, ErrCredentialProof
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return ApprovalKey{}, ErrCredentialProof
	}
	switch k := parsed.(type) {
	case *ecdsa.PublicKey:
		if r.Algorithm != -7 || k.Curve != elliptic.P256() {
			return ApprovalKey{}, ErrCredentialProof
		}
	case *rsa.PublicKey:
		if r.Algorithm != -257 || k.N.BitLen() < 2048 {
			return ApprovalKey{}, ErrCredentialProof
		}
	default:
		return ApprovalKey{}, ErrCredentialProof
	}
	return ApprovalKey{PublicKey: der, CredentialID: r.CredentialID, Origin: origin, RPID: rp}, nil
}

func (a WebAuthnAssertion) verify(key ApprovalKey, statement []byte) error {
	_, e1 := boundedBuffer(a.CredentialID, 1024)
	sig, e2 := boundedBuffer(a.Signature, 1024)
	auth, e3 := boundedBuffer(a.AuthenticatorData, 1024)
	client, e4 := boundedBuffer(a.ClientDataJSON, 2048)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || a.CredentialID != key.CredentialID {
		return ErrCredentialProof
	}
	origin, err := clientOrigin(client, "webauthn.get", statement)
	if err != nil || origin != key.Origin || key.RPID == "" {
		return ErrCredentialProof
	}
	if err := checkAuthenticator(auth, key.RPID); err != nil {
		return err
	}
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(auth, hash[:]...))
	parsed, err := x509.ParsePKIXPublicKey(key.PublicKey)
	if err != nil {
		return ErrCredentialProof
	}
	switch k := parsed.(type) {
	case *ecdsa.PublicKey:
		if k.Curve == elliptic.P256() && ecdsa.VerifyASN1(k, digest[:], sig) {
			return nil
		}
	case *rsa.PublicKey:
		if k.N.BitLen() >= 2048 && rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], sig) == nil {
			return nil
		}
	}
	return ErrCredentialProof
}
