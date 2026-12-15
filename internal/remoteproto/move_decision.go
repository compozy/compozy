package remoteproto

import (
	"crypto/ed25519"
	"encoding/json/v2"
	"errors"
	"fmt"
)

// SessionMoveProtocol identifies the session move wire codec and the base move
// capability advertised by every move-capable computer.
const SessionMoveProtocol = "session_move/1"

// SessionMoveAddDirTokensCapability is advertised by computers that understand
// the portable "add-dir:<base-name>" permission token introduced alongside the
// /1 codec. The wire codec is unchanged; this is a finer capability gate so a
// source carrying extra-directory grants does not send tokens to an older
// target that would store them as literal paths.
const SessionMoveAddDirTokensCapability = "session_move/2"

// MoveCanceledByInputCode identifies a move dismissed by an incoming human message.
const MoveCanceledByInputCode = "move_cancelled_by_input" //nolint:misspell // Existing protocol spelling.

const moveDecisionType = "compozy-move-decision+jwt"

var (
	ErrMoveDecisionInvalid     = errors.New("move_decision_invalid")
	ErrMoveProtocolUnsupported = errors.New("move protocol unsupported")
)

type MoveDecisionSource struct {
	ComputerID ComputerID `json:"computer_id"`
	SessionID  string     `json:"session_id"`
}

type MoveDecisionTarget struct {
	ComputerID ComputerID `json:"computer_id"`
}

// SignedDecision is the authenticated payload of a compact move decision JWS.
type SignedDecision struct {
	Protocol              string             `json:"protocol"`
	AccountID             string             `json:"account_id"`
	MoveID                string             `json:"move_id"`
	Generation            int64              `json:"generation"`
	Decision              string             `json:"decision"`
	Attempt               int64              `json:"attempt"`
	ManifestDigest        string             `json:"manifest_digest"`
	PreparedReceiptDigest string             `json:"prepared_receipt_digest"`
	Source                MoveDecisionSource `json:"source"`
	Target                MoveDecisionTarget `json:"target"`
	Kid                   string             `json:"kid"`
	IssuedAt              int64              `json:"iat"`
}

// MoveProtocol validates a stored or incoming protocol before selecting its codec.
func MoveProtocol(protocol string) (string, error) {
	if protocol != SessionMoveProtocol {
		return "", fmt.Errorf("%w: %q", ErrMoveProtocolUnsupported, protocol)
	}
	return protocol, nil
}

func SignMoveDecision(key ed25519.PrivateKey, decision SignedDecision) (string, error) {
	if len(key) != ed25519.PrivateKeySize {
		return "", ErrMoveDecisionInvalid
	}
	jwk, err := NewPublicJWK(key.Public())
	if err != nil {
		return "", err
	}
	kid, err := jwk.Thumbprint()
	if err != nil {
		return "", err
	}
	if decision.Kid != "" && decision.Kid != kid {
		return "", ErrMoveDecisionInvalid
	}
	decision.Kid = kid
	if err := validateMoveDecision(decision); err != nil {
		return "", err
	}
	signer := Signer{kid: kid, key: key}
	return signer.sign(moveDecisionType, decision)
}

// VerifyMoveDecision uses the caller's trusted directory or persisted prepare key.
func VerifyMoveDecision(token string, jwk JWK) (SignedDecision, error) {
	public, err := jwk.PublicKey()
	key, ok := public.(ed25519.PublicKey)
	if err != nil || !ok {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	kid, err := jwk.Thumbprint()
	if err != nil || (jwk.Kid != "" && jwk.Kid != kid) {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	jws, err := parseCompact(token)
	if err != nil || jws.header.Alg != algEdDSA || jws.header.Typ != moveDecisionType ||
		jws.header.Kid != kid || jws.header.JWK != nil || !ed25519.Verify(key, []byte(jws.input), jws.signature) {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	var decision SignedDecision
	if err := json.Unmarshal(jws.body, &decision); err != nil || decision.Kid != kid {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	if err := validateMoveDecision(decision); err != nil {
		return SignedDecision{}, err
	}
	return decision, nil
}

func validateMoveDecision(decision SignedDecision) error {
	if _, err := MoveProtocol(decision.Protocol); err != nil {
		return err
	}
	if decision.MoveID == "" || decision.AccountID == "" || decision.Generation <= 0 ||
		decision.Source.ComputerID == "" || decision.Source.SessionID == "" || decision.Target.ComputerID == "" ||
		decision.Attempt < 0 || decision.Attempt > 3 || decision.IssuedAt <= 0 {
		return ErrMoveDecisionInvalid
	}
	switch decision.Decision {
	case "abort":
		return nil
	case "commit":
		if decision.Attempt > 0 && decision.ManifestDigest != "" && decision.PreparedReceiptDigest != "" {
			return nil
		}
	}
	return ErrMoveDecisionInvalid
}

// ReadMoveDecisionHint extracts routing fields for public key lookup. It authenticates nothing.
func ReadMoveDecisionHint(token string) (SignedDecision, error) {
	const maxMoveDecisionBytes = 16 << 10
	if len(token) > maxMoveDecisionBytes {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	jws, err := parseCompact(token)
	if err != nil || jws.header.Alg != algEdDSA || jws.header.Typ != moveDecisionType || jws.header.JWK != nil {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	var decision SignedDecision
	if err := json.Unmarshal(jws.body, &decision); err != nil || decision.Kid != jws.header.Kid {
		return SignedDecision{}, ErrMoveDecisionInvalid
	}
	return decision, validateMoveDecision(decision)
}
