package acp

import (
	"context"

	"errors"
	"fmt"

	"strings"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
)

const maxPendingPermissions = 128

var ErrPermissionQueueFull = errors.New("acp: pending permission queue is full (cap 128)")

func (p *AgentProcess) registerPendingPermission(
	turnID string,
	request acpsdk.RequestPermissionRequest,
) (string, *pendingPermission, error) {
	expiresAt := timeNowUTC().Add(p.permissionTimeoutOrDefault())
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()

	select {
	case <-p.permissionConnectionDone():
		return "", nil, errors.New("acp: permission connection is closed")
	default:
	}
	if len(p.pendingPermissions) >= maxPendingPermissions {
		return "", nil, ErrPermissionQueueFull
	}
	if p.pendingPermissions == nil {
		p.pendingPermissions = make(map[string]*pendingPermission)
	}
	requestID := p.allocatePermissionRequestIDLocked(turnID, request)
	pending := &pendingPermission{
		requestID:          requestID,
		turnID:             permissionEventTurnID(turnID),
		response:           make(chan permissionDecision, 1),
		expiresAt:          expiresAt,
		supportedDecisions: supportedPermissionDecisions(request.Options),
	}
	p.pendingPermissions[requestID] = pending
	return requestID, pending, nil
}

func (p *AgentProcess) nextPermissionRequestID(turnID string, request acpsdk.RequestPermissionRequest) string {
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()

	if p.pendingPermissions == nil {
		p.pendingPermissions = make(map[string]*pendingPermission)
	}
	return p.allocatePermissionRequestIDLocked(turnID, request)
}

func (p *AgentProcess) allocatePermissionRequestIDLocked(
	turnID string,
	request acpsdk.RequestPermissionRequest,
) string {
	base := strings.TrimSpace(permissionRequestIDFromMeta(request.Meta))
	if base == "" {
		toolCallID := strings.TrimSpace(string(request.ToolCall.ToolCallId))
		if toolCallID != "" {
			base = toolCallID
			if strings.TrimSpace(turnID) != "" {
				base = strings.TrimSpace(turnID) + ":" + toolCallID
			}
		}
	}
	if base == "" {
		name := strings.TrimSpace(permissionRequestName(turnID, request))
		if name != "" {
			base = name
		}
	}
	if base == "" {
		base = EventTypePermission
	}

	requestID := base
	for {
		if _, exists := p.pendingPermissions[requestID]; !exists {
			return requestID
		}
		p.permissionRequestSeq++
		requestID = fmt.Sprintf("%s:%d", base, p.permissionRequestSeq)
	}
}

func (p *AgentProcess) clearPendingPermission(pending *pendingPermission) {
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()

	// A provider can repeat its call ID while the first handler reports the transfer.
	if p.pendingPermissions[pending.requestID] == pending {
		delete(p.pendingPermissions, pending.requestID)
	}
}

// CancelPendingPermissions releases interactive requests before the stop grace period.
func (p *AgentProcess) CancelPendingPermissions() {
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()
	for id, pending := range p.pendingPermissions {
		delete(p.pendingPermissions, id)
		pending.resolvedBy = permissionActorSystem
		pending.response <- decisionCanceled
	}
}

// HasPendingPermission reports whether this process is waiting for an
// interactive permission decision.
func (p *AgentProcess) HasPendingPermission() bool {
	if p == nil {
		return false
	}
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()
	return len(p.pendingPermissions) > 0
}

// ResolvePermission delivers a user decision to a waiting permission request.
func (p *AgentProcess) ResolvePermission(req ApproveRequest) error {
	if err := req.Validate(); err != nil {
		return err
	}

	decision, err := parsePermissionDecision(req.Decision)
	if err != nil {
		return err
	}

	p.pendingPermissionMu.Lock()
	requestID, pending, err := p.lookupPendingPermissionLocked(req)
	if err != nil {
		p.pendingPermissionMu.Unlock()
		return err
	}
	if !pending.expiresAt.IsZero() && !timeNowUTC().Before(pending.expiresAt) {
		p.pendingPermissionMu.Unlock()
		return ErrPendingPermissionExpired
	}
	decision, err = pending.offeredDecision(decision)
	if err != nil {
		p.pendingPermissionMu.Unlock()
		return err
	}
	pending.resolvedBy, pending.resolver = strings.TrimSpace(req.ResolvedBy), req.Resolver
	if pending.resolvedBy == "" {
		pending.resolvedBy = "operator"
	}
	delete(p.pendingPermissions, requestID)
	pending.response <- decision
	p.pendingPermissionMu.Unlock()
	return nil
}

// offeredDecision maps a decision to one that the request offers. A request can offer one Reject
// that holds for the session. A client that sends reject-once must still be able to refuse it.
func (p *pendingPermission) offeredDecision(decision permissionDecision) (permissionDecision, error) {
	if len(p.supportedDecisions) == 0 {
		return decision, nil
	}
	if _, ok := p.supportedDecisions[decision]; ok {
		return decision, nil
	}
	if _, ok := p.supportedDecisions[decisionRejectAlways]; ok && decision == decisionRejectOnce {
		return decisionRejectAlways, nil
	}
	return "", fmt.Errorf("%w: %s", ErrPermissionDecisionUnsupported, decision)
}

func (p *AgentProcess) expirePendingPermission(
	pending *pendingPermission,
	decision permissionDecision,
	actor string,
) (permissionDecision, string) {
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()
	if p.pendingPermissions[pending.requestID] == pending {
		delete(p.pendingPermissions, pending.requestID)
		return decision, actor
	}
	return <-pending.response, pending.resolvedBy
}

// RequestPermission reuses the ACP client-side permission path for daemon-originated tool approvals.
// The daemon already routed the request to this process by its Compozy session
// id, which is not the ACP session id, so the inbound bound-session guard that
// quarantines agent callbacks from clone or foreign ids does not apply here.
func (p *AgentProcess) RequestPermission(
	ctx context.Context,
	req RequestPermissionRequest,
) (RequestPermissionResponse, error) {
	if p == nil {
		return RequestPermissionResponse{}, errors.New("acp: agent process is required")
	}
	if ctx == nil {
		return RequestPermissionResponse{}, errors.New("acp: permission context is required")
	}
	select {
	case <-p.Done():
		return RequestPermissionResponse{}, errors.New("acp: agent process is stopped")
	default:
	}
	return p.resolvePermissionRequest(ctx, req, permissionActorSystem)
}

func (p *AgentProcess) permissionTimeoutOrDefault() time.Duration {
	if p.permissionWaitResolver != nil {
		if wait := p.permissionWaitResolver(p.compozySessionID); wait > 0 {
			return wait
		}
	}
	if p.permissionTimeout <= 0 {
		return 5 * time.Minute
	}
	return p.permissionTimeout
}

func (p *AgentProcess) lookupPendingPermissionLocked(req ApproveRequest) (string, *pendingPermission, error) {
	if p.pendingPermissions == nil {
		return "", nil, ErrPendingPermissionNotFound
	}

	if requestID := strings.TrimSpace(req.RequestID); requestID != "" {
		pending, ok := p.pendingPermissions[requestID]
		if !ok {
			return "", nil, fmt.Errorf("%w: %s", ErrPendingPermissionNotFound, requestID)
		}
		return requestID, pending, nil
	}

	turnID := strings.TrimSpace(req.TurnID)
	if turnID == "" {
		return "", nil, ErrPendingPermissionNotFound
	}

	var (
		matchedID string
		matched   *pendingPermission
	)
	for requestID, pending := range p.pendingPermissions {
		if pending == nil || pending.turnID != turnID {
			continue
		}
		if matched != nil {
			return "", nil, fmt.Errorf("%w: %s", ErrPendingPermissionConflict, turnID)
		}
		matchedID = requestID
		matched = pending
	}
	if matched == nil {
		return "", nil, fmt.Errorf("%w: %s", ErrPendingPermissionNotFound, turnID)
	}
	return matchedID, matched, nil
}

func (p *AgentProcess) permissionConnectionDone() <-chan struct{} {
	if p.conn != nil {
		return p.conn.Done()
	}
	return p.Done()
}

// permissionExpiryCountsAsDenial reports whether a pending request that ended
// without an answer suppresses repeats: it expired, or the provider
// canceled it over a live connection. A lost connection is not a denial;
// nobody could answer, so the recovered runtime must be able to ask again.
func (p *AgentProcess) permissionExpiryCountsAsDenial(actor string, decision permissionDecision) bool {
	if actor == permissionActorTimeout {
		return true
	}
	return actor == permissionActorProvider && decision == decisionCanceled && !p.permissionConnectionClosed()
}

func (p *AgentProcess) permissionConnectionClosed() bool {
	select {
	case <-p.permissionConnectionDone():
		return true
	default:
		return false
	}
}
