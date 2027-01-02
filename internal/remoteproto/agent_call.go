package remoteproto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"
)

const (
	DelegationProtocol = "delegation/1"
	AgentReachProtocol = "agent_reach/1"
	ReplyPollToolID    = "remote_replies.poll"
	ReplyFindToolID    = "remote_replies.find"
	ReplyAckToolID     = "remote_replies.ack"
	agentCallType      = "compozy-agent-call+jwt"
	agentCallSeconds   = 30
)

var ErrAgentCallInvalid = errors.New("remote_caller_invalid")

type AgentReach struct {
	Protocol string `json:"protocol"`
	Nonce    string `json:"nonce"`
}

type RemoteCaller struct {
	Nonce       string `json:"nonce"` // of the target daemon
	SessionID   string `json:"session_id"`
	WorkspaceID string `json:"workspace_id"`
	ProfileID   string `json:"profile_id"`
	AgentName   string `json:"agent_name,omitempty"`
	Title       string `json:"title,omitempty"`
	TurnID      string `json:"turn_id,omitempty"`
	ToolCallID  string `json:"tool_call_id,omitempty"`
	Hop         int    `json:"hop"`
	// ReplyRequestID names the collector of the source. It lets the source find a lost admission.
	ReplyRequestID string        `json:"reply_request_id,omitempty"`
	Ceiling        CallerCeiling `json:"ceiling"`
}

type CallerCeiling struct {
	Level           string    `json:"level"`
	WorkspaceAccess string    `json:"workspace_access,omitempty"`
	Tools           *[]string `json:"tools,omitzero"` // Preserve an explicit empty list.
	Approvals       string    `json:"approvals"`      // none, once or any
	InstanceDepth   int       `json:"instance_depth"`
}

type AgentCallProof struct {
	Protocol         string     `json:"protocol"`
	AccountID        string     `json:"account_id"`
	SourceComputerID ComputerID `json:"source_computer_id"`
	TargetComputerID ComputerID `json:"target_computer_id"`
	DeviceID         DeviceID   `json:"device_id"`
	CallDigest       string     `json:"call_digest"`
	ID               string     `json:"jti"`
	Kid              string     `json:"kid"`
	IssuedAt         int64      `json:"iat"`
	ExpiresAt        int64      `json:"exp"` // iat + 30 s
}

// User scope has an empty workspace ID. The field must still be present.
func ParseRemoteCaller(raw []byte) (RemoteCaller, error) {
	caller := RemoteCaller{WorkspaceID: "\x00", Hop: -1, Ceiling: CallerCeiling{InstanceDepth: -1}}
	if err := json.Unmarshal(raw, &caller, json.RejectUnknownMembers(true)); err != nil ||
		caller.Nonce == "" || strings.TrimSpace(caller.SessionID) == "" || strings.TrimSpace(caller.ProfileID) == "" ||
		strings.ContainsRune(caller.WorkspaceID, 0) || caller.Hop < 0 || !caller.Ceiling.valid() || containsNull(raw) {
		return RemoteCaller{}, ErrAgentCallInvalid
	}
	return caller, nil
}

// JSON null would reset a counter to zero or remove an authored tool limit.
func containsNull(raw []byte) bool {
	if !bytes.Contains(raw, []byte("null")) {
		return false
	}
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	for {
		tok, err := dec.ReadToken()
		if err != nil {
			return false
		}
		if tok.Kind() == 'n' {
			return true
		}
	}
}

// The approvals that a caller can give for its own session.
const (
	CallerApprovalsNone = "none"
	CallerApprovalsOnce = "once"
	CallerApprovalsAny  = "any"
)

func (c CallerCeiling) valid() bool {
	switch c.Level {
	case "deny-all", "approve-reads", "approve-edits", "auto", "approve-all":
	default:
		return false
	}
	return c.InstanceDepth >= 0 && (c.WorkspaceAccess == "" || c.WorkspaceAccess == "unrestricted") &&
		(c.Approvals == CallerApprovalsNone || c.Approvals == CallerApprovalsOnce || c.Approvals == CallerApprovalsAny)
}

// The digest binds the transmitted JSON, including its whitespace and member order.
func AgentCallDigest(toolID string, caller, input []byte) string {
	hash := sha256.New()
	hash.Write([]byte(toolID))
	hash.Write([]byte{0})
	hash.Write(caller)
	hash.Write([]byte{0})
	hash.Write(input)
	return base64URL.EncodeToString(hash.Sum(nil))
}

// RemoteID scopes a remote message ID or retry key to its verified sender.
func RemoteID(senderKey, id string) string {
	sum := sha256.Sum256([]byte(senderKey + "\x00" + id))
	return "r." + hex.EncodeToString(sum[:16])
}

// The route decodes the operation fields. The signature covers the whole request.
func ReplyRequestNonce(toolID string, request []byte) (string, error) {
	switch toolID {
	case ReplyPollToolID, ReplyFindToolID, ReplyAckToolID:
	default:
		return "", ErrAgentCallInvalid
	}
	var body struct {
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(request, &body); err != nil || strings.TrimSpace(body.Nonce) == "" {
		return "", ErrAgentCallInvalid
	}
	return body.Nonce, nil
}

type AgentCallBinding struct {
	AccountID        string
	TargetComputerID ComputerID
	DeviceID         DeviceID
	CallDigest       string
}

func SignAgentCall(key ed25519.PrivateKey, proof AgentCallProof) (string, error) {
	return signComputerCall(key, proof, AgentReachProtocol)
}

func SignDelegation(key ed25519.PrivateKey, proof AgentCallProof) (string, error) {
	return signComputerCall(key, proof, DelegationProtocol)
}

func signComputerCall(key ed25519.PrivateKey, proof AgentCallProof, protocol string) (string, error) {
	if len(key) != ed25519.PrivateKeySize {
		return "", ErrAgentCallInvalid
	}
	jwk, err := NewPublicJWK(key.Public())
	if err != nil {
		return "", ErrAgentCallInvalid
	}
	kid, err := jwk.Thumbprint()
	if err != nil || (proof.Kid != "" && proof.Kid != kid) {
		return "", ErrAgentCallInvalid
	}
	proof.Kid = kid
	proof.ExpiresAt = proof.IssuedAt + agentCallSeconds
	if !proof.valid(protocol) {
		return "", ErrAgentCallInvalid
	}
	signer := Signer{kid: kid, key: key}
	return signer.sign(agentCallType, proof)
}

func (p AgentCallProof) valid(protocol string) bool {
	digest, err := decodeBase64URL(p.CallDigest)
	return err == nil && len(digest) == sha256.Size && p.Protocol == protocol &&
		p.AccountID != "" && p.SourceComputerID != "" && p.TargetComputerID != "" && p.DeviceID != "" &&
		p.ID != "" && len(p.ID) <= 128 && p.Kid != "" && p.IssuedAt > 0 && p.ExpiresAt > p.IssuedAt &&
		p.ExpiresAt-p.IssuedAt == agentCallSeconds
}

func (p AgentCallProof) LastValidSecond() int64 { return p.ExpiresAt + agentCallSeconds }

func (p AgentCallProof) ValidAt(now time.Time) bool {
	return p.IssuedAt-agentCallSeconds <= now.Unix() && now.Unix() <= p.LastValidSecond()
}

// A parsed call supplies only a key hint until Verify authenticates the claims.
type ParsedAgentCall struct {
	jws   compactJWS
	proof AgentCallProof
}

func ParseAgentCall(token string, binding AgentCallBinding, now time.Time) (ParsedAgentCall, error) {
	return parseComputerCall(token, binding, now, AgentReachProtocol)
}

func ParseDelegation(token string, binding AgentCallBinding, now time.Time) (ParsedAgentCall, error) {
	return parseComputerCall(token, binding, now, DelegationProtocol)
}

func parseComputerCall(
	token string,
	binding AgentCallBinding,
	now time.Time,
	protocol string,
) (ParsedAgentCall, error) {
	if len(token) > maxProofSize {
		return ParsedAgentCall{}, ErrAgentCallInvalid
	}
	jws, err := parseCompact(token)
	if err != nil || jws.header.Alg != algEdDSA || jws.header.Typ != agentCallType ||
		len(jws.signature) != ed25519.SignatureSize || !agentCallHeader(jws.input) {
		return ParsedAgentCall{}, ErrAgentCallInvalid
	}
	var p AgentCallProof
	if err := json.Unmarshal(jws.body, &p, json.RejectUnknownMembers(true)); err != nil || !p.valid(protocol) ||
		p.Kid != jws.header.Kid || p.AccountID != binding.AccountID || p.TargetComputerID != binding.TargetComputerID ||
		p.DeviceID != binding.DeviceID || p.CallDigest != binding.CallDigest || !p.ValidAt(now) {
		return ParsedAgentCall{}, ErrAgentCallInvalid
	}
	return ParsedAgentCall{jws: jws, proof: p}, nil
}

// Other JWS types permit extra protected fields. Agent calls permit exactly alg, typ and kid.
func agentCallHeader(input string) bool {
	encoded, _, _ := strings.Cut(input, ".")
	raw, err := decodeBase64URL(encoded)
	var fields map[string]string
	return err == nil && json.Unmarshal(raw, &fields) == nil && len(fields) == 3
}

func (p ParsedAgentCall) KeyHint() (ComputerID, string) { return p.proof.SourceComputerID, p.proof.Kid }

func (p ParsedAgentCall) Verify(jwk JWK, now time.Time) (AgentCallProof, error) {
	public, err := jwk.PublicKey()
	key, ok := public.(ed25519.PublicKey)
	if err != nil || !ok {
		return AgentCallProof{}, ErrAgentCallInvalid
	}
	kid, err := jwk.Thumbprint()
	if err != nil || kid != p.proof.Kid || (jwk.Kid != "" && jwk.Kid != kid) || !p.proof.ValidAt(now) ||
		!ed25519.Verify(key, []byte(p.jws.input), p.jws.signature) {
		return AgentCallProof{}, ErrAgentCallInvalid
	}
	return p.proof, nil
}
