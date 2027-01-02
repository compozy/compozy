package remoteproto

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/json/v2"
)

const (
	AgentInstanceMoveProtocol = "agent_instance_move/1"
	AgentMoveReserved         = "reserved"
	AgentMoveConfirmed        = "confirmed"
	AgentMoveActive           = "active"
	AgentMoveReleased         = "released"
	AgentMovePreflight        = "preflight"
	AgentMoveEligible         = "eligible"
	AgentMoveReserve          = "reserve"
	AgentMoveActivate         = "activate"
	AgentMoveRelease          = "release"
	AgentMoveRestore          = "restore-here"
	AgentMovePrepare          = "prepare"
	AgentMoveConfirm          = "confirm"
	AgentMoveSuperseded       = "move_superseded"
	AgentMoveInProgress       = "move_in_progress"
	agentMoveProofType        = "compozy-agent-instance-move+jwt"
)

// AgentMoveRef is a secret. Send it in the request body only. Generate Token with crypto/rand.Text.
type AgentMoveRef struct {
	AccountID string `json:"account_id"`
	OriginID  string `json:"origin_id"`
	MoveID    string `json:"move_id"`
	Token     string `json:"token"`
}

type AgentMoveRequest struct {
	AgentMoveRef
	// Reserve uses the source's current generation, not the next unused number.
	OwnerGeneration  int64      `json:"owner_generation,omitzero"`
	TargetComputerID ComputerID `json:"target_computer_id,omitempty"`
	// Only the source and Cloud share this installation credential. Never send it to the target.
	SourceToken string `json:"source_token,omitempty"`
	BindSource  bool   `json:"bind_source,omitzero"`
	// Confirm uses the signed confirmation. Restore before reserve uses the signed preparation.
	Proof            string     `json:"proof,omitempty"`
	SourceComputerID ComputerID `json:"source_computer_id,omitempty"`
}

// AgentMoveDecision separates the requested decision from the current owner.
// Only a higher OwnerGeneration supersedes a running copy.
type AgentMoveDecision struct {
	Generation         int64  `json:"generation"`
	OwnerGeneration    int64  `json:"owner_generation"`
	State              string `json:"state"`
	ConfirmationDigest string `json:"confirmation_digest,omitempty"`
}

// AgentMoveProof binds the exported copy to both computers. It has no clock deadline.
type AgentMoveProof struct {
	Protocol         string     `json:"protocol"`
	Phase            string     `json:"phase"`
	AccountID        string     `json:"account_id"`
	OriginID         string     `json:"origin_id"`
	MoveID           string     `json:"move_id"`
	SourceComputerID ComputerID `json:"source_computer_id"`
	TargetComputerID ComputerID `json:"target_computer_id"`
	Generation       int64      `json:"generation"`
	TokenDigest      string     `json:"token_digest"`
	PayloadDigest    string     `json:"payload_digest"`
}

// AgentMoveDigest returns the unpadded base64url SHA-256 digest of the exact token or proof bytes.
func AgentMoveDigest(value string) string { return hashBase64([]byte(value)) }

func (p AgentMoveProof) Matches(ref AgentMoveRef, phase string, source, target ComputerID) bool {
	return p.Protocol == AgentInstanceMoveProtocol && p.Phase == phase &&
		p.AccountID == ref.AccountID && p.OriginID == ref.OriginID && p.MoveID == ref.MoveID &&
		p.SourceComputerID == source && p.TargetComputerID == target && source != target &&
		p.Generation > 1 && p.PayloadDigest != "" &&
		subtle.ConstantTimeCompare([]byte(p.TokenDigest), []byte(AgentMoveDigest(ref.Token))) == 1
}

func SignAgentMoveProof(key ed25519.PrivateKey, proof AgentMoveProof) (string, error) {
	if len(key) != ed25519.PrivateKeySize || proof.Protocol != AgentInstanceMoveProtocol ||
		(proof.Phase != AgentMovePrepare && proof.Phase != AgentMoveConfirm) {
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
	signer := Signer{kid: kid, key: key}
	return signer.sign(agentMoveProofType, proof)
}

// VerifyAgentMoveProof authenticates the source. Call Matches before accepting the proof for a move.
func VerifyAgentMoveProof(token string, jwk JWK) (AgentMoveProof, error) {
	public, err := jwk.PublicKey()
	key, ok := public.(ed25519.PublicKey)
	if err != nil || !ok || len(token) > maxProofSize {
		return AgentMoveProof{}, ErrMoveDecisionInvalid
	}
	kid, err := jwk.Thumbprint()
	if err != nil {
		return AgentMoveProof{}, ErrMoveDecisionInvalid
	}
	jws, err := parseCompact(token)
	if err != nil || jws.header.Alg != algEdDSA || jws.header.Typ != agentMoveProofType ||
		jws.header.Kid != kid || jws.header.JWK != nil || !ed25519.Verify(key, []byte(jws.input), jws.signature) {
		return AgentMoveProof{}, ErrMoveDecisionInvalid
	}
	var p AgentMoveProof
	if json.Unmarshal(jws.body, &p, json.RejectUnknownMembers(true)) != nil || p.Protocol != AgentInstanceMoveProtocol {
		return AgentMoveProof{}, ErrMoveDecisionInvalid
	}
	return p, nil
}
