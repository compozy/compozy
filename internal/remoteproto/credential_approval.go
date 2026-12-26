package remoteproto

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"encoding/json/v2"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
)

const credentialApprovalType = "compozy-credential-approval+jwt" // #nosec G101 -- Public JWS media type.
const approvalRegistrationType = "compozy-approval-key+jwt"

var (
	ErrCredentialProof  = errors.New("credential_approval_invalid")
	ErrCredentialClock  = errors.New("credential_clock_skew")
	ErrCredentialOrigin = errors.New("credential_origin_unsupported")
	ErrCredentialSync   = errors.New("credential_approver_synced_key")
)

type CredentialStatement struct {
	Version       int      `json:"v"`
	Purpose       string   `json:"purpose"`
	SubjectID     string   `json:"subject_id"`
	SubjectDigest string   `json:"subject_digest"`
	AuthorityID   string   `json:"authority_id"`
	DeviceID      DeviceID `json:"device_id"`
	KeyID         string   `json:"key_id"`
	Scope         string   `json:"scope"`
	Seconds       int64    `json:"seconds"`
	IssuedAt      int64    `json:"iat"`
	JTI           string   `json:"jti"`
}

type ApprovalProof struct {
	JWS      string             `json:"jws,omitzero"`
	WebAuthn *WebAuthnAssertion `json:"webauthn,omitzero"`
}

type ApprovalKey struct {
	KeyID        string
	DeviceID     DeviceID
	AuthorityID  string
	PublicKey    []byte
	CredentialID string
	Origin       string
	RPID         string
}

type CredentialRegistration struct {
	Version     int        `json:"v"`
	Type        string     `json:"type"`
	AuthorityID string     `json:"authority_id"`
	Generation  int64      `json:"generation"`
	DeviceID    DeviceID   `json:"device_id"`
	Kind        DeviceKind `json:"kind"`
	Nonce       string     `json:"nonce"`
	ExpiresAt   int64      `json:"expires_at"`
}

func CredentialDigest(data []byte) string { return hashBase64(data) }

func ComparisonCode(subject []byte) string {
	digest := sha256.Sum256(subject)
	return base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").EncodeToString(digest[:8])[:12]
}

func credentialTime(iat int64, now time.Time) error {
	if iat < now.Unix()-120 || iat > now.Unix()+30 {
		return ErrCredentialClock
	}
	return nil
}

func validCredentialJTI(value string) bool {
	b, err := decodeBase64URL(value)
	return err == nil && len(b) == 16
}

func VerifyPhoneRegistration(token string, registration []byte, now time.Time) (ApprovalKey, error) {
	if len(token) > maxProofSize {
		return ApprovalKey{}, ErrCredentialProof
	}
	j, err := parseCompact(token)
	if err != nil || j.header.JWK == nil || j.header.Kid != "" || len(j.body) > 2048 {
		return ApprovalKey{}, ErrCredentialProof
	}
	thumb, err := j.header.JWK.Thumbprint()
	if err != nil || !verifyDeviceSignature(j, approvalRegistrationType, thumb) {
		return ApprovalKey{}, ErrCredentialProof
	}
	var payload struct {
		Version  int    `json:"v"`
		Digest   string `json:"registration_digest"`
		IssuedAt int64  `json:"iat"`
		JTI      string `json:"jti"`
	}
	if json.Unmarshal(j.body, &payload, json.RejectUnknownMembers(true)) != nil || payload.Version != 1 ||
		payload.Digest != hashBase64(registration) || !validCredentialJTI(payload.JTI) {
		return ApprovalKey{}, ErrCredentialProof
	}
	if err := credentialTime(payload.IssuedAt, now); err != nil {
		return ApprovalKey{}, err
	}
	key, err := j.header.JWK.ecKey()
	if err != nil {
		return ApprovalKey{}, ErrCredentialProof
	}
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return ApprovalKey{}, ErrCredentialProof
	}
	return ApprovalKey{PublicKey: der}, nil
}

func (p ApprovalProof) statement() (CredentialStatement, []byte, error) {
	var st CredentialStatement
	var body []byte
	switch {
	case p.WebAuthn != nil && p.JWS == "":
		var err error
		body, err = boundedBuffer(p.WebAuthn.Statement, 2048)
		if err != nil {
			return st, nil, err
		}
	case p.WebAuthn == nil && p.JWS != "" && len(p.JWS) <= maxProofSize:
		j, err := parseCompact(p.JWS)
		if err != nil || j.header.JWK != nil || j.header.Alg != algES256 || j.header.Typ != credentialApprovalType ||
			j.header.Kid == "" {
			return st, nil, ErrCredentialProof
		}
		body = j.body
	default:
		return st, nil, ErrCredentialProof
	}
	return decodeCredentialStatement(body)
}

func decodeCredentialStatement(body []byte) (CredentialStatement, []byte, error) {
	var st CredentialStatement
	var members map[string]any
	if len(body) > 2048 || json.Unmarshal(body, &st, json.RejectUnknownMembers(true)) != nil ||
		json.Unmarshal(
			body,
			&members,
		) != nil || len(members) != 11 || st.Version != 1 || st.KeyID == "" || !validCredentialJTI(st.JTI) {
		return st, nil, ErrCredentialProof
	}
	for _, v := range members {
		if v == nil {
			return st, nil, ErrCredentialProof
		}
	}
	return st, body, nil
}

// SigningKeyID selects a stored key. The ID has no authority until verification succeeds.
func (p ApprovalProof) SigningKeyID() (string, error) {
	st, _, err := p.statement()
	return st.KeyID, err
}

func verifyCredentialJWS(token string, key ApprovalKey) bool {
	j, err := parseCompact(token)
	if err != nil || j.header.Kid != key.KeyID || len(j.signature) != 64 || key.CredentialID != "" {
		return false
	}
	header, _, _ := strings.Cut(j.input, ".")
	raw, err := decodeBase64URL(header)
	var fields map[string]string
	if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 {
		return false
	}
	parsed, err := x509.ParsePKIXPublicKey(key.PublicKey)
	pub, ok := parsed.(*ecdsa.PublicKey)
	if err != nil || !ok || pub.Curve != elliptic.P256() {
		return false
	}
	d := sha256.Sum256([]byte(j.input))
	return ecdsa.Verify(pub, d[:], new(big.Int).SetBytes(j.signature[:32]), new(big.Int).SetBytes(j.signature[32:]))
}

// AuthenticateApproval verifies identity before the caller checks a durable retry.
func AuthenticateApproval(proof ApprovalProof, key ApprovalKey) (CredentialStatement, error) {
	st, body, err := proof.statement()
	if err != nil {
		return CredentialStatement{}, err
	}
	if proof.WebAuthn != nil {
		if err := proof.WebAuthn.verify(key, body); err != nil {
			return CredentialStatement{}, err
		}
	} else if !verifyCredentialJWS(proof.JWS, key) {
		return CredentialStatement{}, ErrCredentialProof
	}
	if st.DeviceID == "" || st.AuthorityID == "" || st.SubjectID == "" || st.AuthorityID != key.AuthorityID ||
		st.KeyID != key.KeyID ||
		st.DeviceID != key.DeviceID {
		return CredentialStatement{}, ErrCredentialProof
	}
	return st, nil
}

func (s CredentialStatement) Validate(now time.Time, digest string, offered []int64) error {
	if err := credentialTime(s.IssuedAt, now); err != nil {
		return err
	}
	if _, err := decodeCoordinate(digest); err != nil || s.SubjectDigest != digest {
		return ErrCredentialProof
	}
	switch s.Purpose {
	case "device":
		if s.Scope == "" && s.Seconds == 0 {
			return nil
		}
	case "request":
		if (s.Scope == "once" && s.Seconds == 0) ||
			(s.Scope == "session" && s.Seconds > 0 && slices.Contains(offered, s.Seconds)) {
			return nil
		}
	}
	return ErrCredentialProof
}

func VerifyApprovalProof(proof ApprovalProof, key ApprovalKey, now time.Time) (CredentialStatement, error) {
	st, err := AuthenticateApproval(proof, key)
	if err != nil {
		return CredentialStatement{}, err
	}
	return st, st.Validate(now, st.SubjectDigest, []int64{3600, 14400, 28800})
}
