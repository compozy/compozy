package remotehost

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"net/http"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/remoteproto"
)

const retryableDetail = "true"

var (
	ErrCallerInvalid = &Failure{
		Status:  http.StatusForbidden,
		Code:    "remote_caller_invalid",
		Message: "The identity of the calling computer could not be confirmed.",
	}
	ErrCallerStale = &Failure{
		Status:  http.StatusConflict,
		Code:    "remote_caller_stale",
		Message: "The target restarted. Read its capability again.",
		Details: map[string]string{"retryable": retryableDetail},
	}
	ErrCallerUnavailable = &Failure{
		Status:  http.StatusServiceUnavailable,
		Code:    "remote_caller_unavailable",
		Message: "The identity of the calling computer can't be checked now. Try again.",
		Details: map[string]string{"retryable": retryableDetail},
	}
)

type CallerKind string

const (
	CallerComputer  CallerKind = "computer"
	CallerDevice    CallerKind = "device"
	maxCallerProofs            = 10_000
)

type VerifiedCaller struct {
	remoteproto.RemoteCaller
	Kind        CallerKind
	DeviceID    remoteproto.DeviceID
	ComputerID  remoteproto.ComputerID
	DisplayName string
}

// RemoteCaller and Input must contain the exact JSON values from the wire.
type CallerRequest struct {
	delegation    bool
	ToolID        string
	RemoteCaller  []byte
	Input         []byte
	ComputerProof string
	// Include workspace, workspace_id and profile in the body or query, even when empty or null.
	HasOuterDestination bool
}

type callerState struct {
	nonce     string
	directory callerDirectory
	mu        sync.Mutex
	seen      map[string]int64
	nextSweep int64
}

func newCallerState() callerState {
	return callerState{nonce: rand.Text(), seen: make(map[string]int64)}
}

func (h *Host) AgentReach() remoteproto.AgentReach {
	return remoteproto.AgentReach{Protocol: remoteproto.AgentReachProtocol, Nonce: h.callers.nonce}
}

func (r CallerRequest) parse() (remoteproto.RemoteCaller, error) {
	if r.HasOuterDestination {
		return remoteproto.RemoteCaller{}, ErrRemoteCallerOverride
	}
	caller, err := remoteproto.ParseRemoteCaller(r.RemoteCaller)
	if err != nil || r.ToolID == "" || strings.ContainsRune(r.ToolID, 0) {
		return remoteproto.RemoteCaller{}, ErrCallerInvalid
	}
	return caller, nil
}

// SignAgentCall returns an empty proof only for a signed-in installation without a computer link.
func (h *Host) SignAgentCall(ctx context.Context, target remoteproto.ComputerID, req CallerRequest) (string, error) {
	if _, err := req.parse(); err != nil {
		return "", err
	}
	return h.signCall(ctx, target, req, "")
}

// A collector keeps the identity of the first message across link changes.
func (h *Host) SignReplyRequest(
	ctx context.Context, target remoteproto.ComputerID, req CallerRequest, sentAs CallerKind,
) (string, error) {
	if sentAs != CallerComputer && sentAs != CallerDevice {
		return "", ErrCallerInvalid
	}
	if _, err := req.replyNonce(); err != nil {
		return "", err
	}
	return h.signCall(ctx, target, req, sentAs)
}

// AgentCallKind selects the owner of a reply before the source stores its request ID.
func (h *Host) AgentCallKind(ctx context.Context) (CallerKind, error) {
	identity, _, err := h.agentSigningIdentity(ctx, "")
	if err != nil {
		return "", err
	}
	if identity.ComputerID == "" {
		return CallerDevice, nil
	}
	return CallerComputer, nil
}

func (h *Host) agentSigningIdentity(ctx context.Context, sentAs CallerKind) (Identity, remoteproto.DeviceID, error) {
	status := h.account.Status()
	if status.State != account.SignedIn || status.AccountID == "" || status.Profile.Device.ID == "" {
		return Identity{}, "", ErrCallerUnavailable
	}
	if sentAs == CallerDevice {
		return Identity{}, status.Profile.Device.ID, nil
	}
	identity, err := h.store.RemoteIdentity(ctx)
	if sentAs == "" && errors.Is(err, ErrMissing) && !status.InstallationLinked {
		return Identity{}, status.Profile.Device.ID, nil
	}
	if err != nil || identity.AccountID != status.AccountID || identity.ComputerID == "" ||
		identity.ComputerKeyRef == "" {
		return Identity{}, "", ErrCallerUnavailable
	}
	return identity, status.Profile.Device.ID, nil
}

func (h *Host) signCall(
	ctx context.Context, target remoteproto.ComputerID, req CallerRequest, sentAs CallerKind,
) (string, error) {
	if target == "" || req.ComputerProof != "" {
		return "", ErrCallerInvalid
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	identity, device, err := h.agentSigningIdentity(ctx, sentAs)
	if err != nil || identity.ComputerID == "" {
		return "", err
	}
	key, err := loadSigningKey(h.account, identity.ComputerKeyRef, false)
	if err != nil {
		return "", ErrCallerUnavailable
	}
	defer clear(key)
	sign, protocol := remoteproto.SignAgentCall, remoteproto.AgentReachProtocol
	if req.delegation {
		sign, protocol = remoteproto.SignDelegation, remoteproto.DelegationProtocol
	}
	token, err := sign(key, remoteproto.AgentCallProof{
		Protocol:         protocol,
		AccountID:        identity.AccountID,
		SourceComputerID: identity.ComputerID,
		TargetComputerID: target,
		DeviceID:         device,
		CallDigest:       remoteproto.AgentCallDigest(req.ToolID, req.RemoteCaller, req.Input),
		ID:               rand.Text(),
		IssuedAt:         h.opts.Now().Unix(),
	})
	if err != nil {
		return "", ErrCallerUnavailable
	}
	return token, nil
}

func (h *Host) VerifyCaller(ctx context.Context, p Principal, req CallerRequest) (VerifiedCaller, error) {
	caller, err := req.parse()
	if err != nil {
		return VerifiedCaller{}, err
	}
	verified, err := h.verifyCall(ctx, p, req, caller.Nonce)
	if err != nil {
		return VerifiedCaller{}, err
	}
	verified.RemoteCaller = caller
	return verified, nil
}

// For a reply, Input is the raw request object and RemoteCaller is empty.
func (r CallerRequest) replyNonce() (string, error) {
	if r.HasOuterDestination || len(r.RemoteCaller) != 0 {
		return "", ErrRemoteCallerOverride
	}
	nonce, err := remoteproto.ReplyRequestNonce(r.ToolID, r.Input)
	if err != nil {
		return "", ErrCallerInvalid
	}
	return nonce, nil
}

func (h *Host) VerifyReplyRequest(ctx context.Context, p Principal, req CallerRequest) (string, error) {
	nonce, err := req.replyNonce()
	if err != nil {
		return "", err
	}
	verified, err := h.verifyCall(ctx, p, req, nonce)
	if err != nil {
		return "", err
	}
	if verified.Kind == CallerComputer {
		return "cmp:" + string(verified.ComputerID), nil
	}
	return "dev:" + string(verified.DeviceID), nil
}

func (h *Host) verifyCall(
	ctx context.Context, p Principal, req CallerRequest, nonce string,
) (VerifiedCaller, error) {
	if p.DeviceID == "" || p.SessionID == "" || p.session.DeviceID != p.DeviceID || p.session.ID != p.SessionID {
		return VerifiedCaller{}, ErrCallerInvalid
	}
	if nonce != h.callers.nonce {
		return VerifiedCaller{}, ErrCallerStale
	}
	identity, err := h.store.RemoteIdentity(ctx)
	if err != nil || identity.AccountID == "" || identity.ComputerID == "" {
		return VerifiedCaller{}, ErrCallerUnavailable
	}
	verified := VerifiedCaller{DeviceID: p.DeviceID}
	if req.ComputerProof == "" {
		verified.Kind = CallerDevice
		if len(req.RemoteCaller) != 0 {
			verified.DisplayName = cmp.Or(h.callerDeviceName(ctx, identity.AccountID, p.DeviceID), "Another device")
		}
		if err := ctx.Err(); err != nil {
			return VerifiedCaller{}, err
		}
		return verified, nil
	}
	parse := remoteproto.ParseAgentCall
	if req.delegation {
		parse = remoteproto.ParseDelegation
	}
	parsed, err := parse(req.ComputerProof, remoteproto.AgentCallBinding{
		AccountID:        identity.AccountID,
		TargetComputerID: identity.ComputerID,
		DeviceID:         p.DeviceID,
		CallDigest:       remoteproto.AgentCallDigest(req.ToolID, req.RemoteCaller, req.Input),
	}, h.opts.Now())
	if err != nil {
		return VerifiedCaller{}, ErrCallerInvalid
	}
	source, kid := parsed.KeyHint()
	computer, err := h.callerComputer(ctx, identity.AccountID, source, kid)
	if err != nil {
		return VerifiedCaller{}, err
	}
	proof, err := parsed.Verify(computer.key, h.opts.Now())
	if err != nil {
		return VerifiedCaller{}, ErrCallerInvalid
	}
	if err := h.reserveCall(ctx, proof); err != nil {
		return VerifiedCaller{}, err
	}
	verified.Kind = CallerComputer
	verified.ComputerID = proof.SourceComputerID
	verified.DisplayName = computer.name
	return verified, nil
}

func (h *Host) callerDeviceName(ctx context.Context, accountID string, id remoteproto.DeviceID) string {
	if h.account.Status().AccountID != accountID {
		return ""
	}
	devices, err := h.account.Devices(ctx)
	if err != nil || h.account.Status().AccountID != accountID {
		return ""
	}
	for _, device := range devices {
		if device.ID == id {
			return strings.TrimSpace(device.Name)
		}
	}
	return ""
}

func (h *Host) reserveCall(ctx context.Context, proof remoteproto.AgentCallProof) error {
	state := &h.callers
	state.mu.Lock()
	defer state.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	now := h.opts.Now()
	if !proof.ValidAt(now) {
		return ErrCallerInvalid
	}
	second := now.Unix()
	if second >= state.nextSweep {
		maps.DeleteFunc(state.seen, func(_ string, last int64) bool { return last < second })
		state.nextSweep = second + 1
	}
	if _, seen := state.seen[proof.ID]; seen {
		return ErrCallerInvalid
	}
	if len(state.seen) >= maxCallerProofs {
		return ErrCallerUnavailable
	}
	state.seen[proof.ID] = proof.LastValidSecond()
	return nil
}

func (h *Host) SignDelegation(
	ctx context.Context,
	target remoteproto.ComputerID,
	operation, nonce string,
	input []byte,
) (string, error) {
	return h.signCall(
		ctx,
		target,
		CallerRequest{delegation: true, ToolID: operation, RemoteCaller: []byte(nonce), Input: input},
		CallerComputer,
	)
}

func (h *Host) VerifyDelegation(
	ctx context.Context,
	p Principal,
	operation, nonce, proof string,
	input []byte,
) (VerifiedCaller, error) {
	if proof == "" || p.Browser {
		return VerifiedCaller{}, ErrCallerInvalid
	}
	return h.verifyCall(
		ctx,
		p,
		CallerRequest{
			delegation:    true,
			ToolID:        operation,
			RemoteCaller:  []byte(nonce),
			Input:         input,
			ComputerProof: proof,
		},
		nonce,
	)
}
