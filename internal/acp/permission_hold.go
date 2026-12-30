package acp

import (
	"context"
	"log/slog"
	"time"
)

const permissionActorDeferred = "deferred"

// ProviderHold writes the durable request under the live permission lock.
// The notification must run outside that lock because it can call the session manager.
type ProviderHold struct {
	Approved bool
	Delay    time.Duration
	Begin    func(context.Context) (notify func(), err error)
}

func (p *AgentProcess) awaitProviderHold(
	ctx context.Context,
	pending *pendingPermission,
	actor string,
	hold *ProviderHold,
	announce func(),
) (permissionDecision, string) {
	wait := max(time.Until(pending.expiresAt), 0)
	if hold == nil || hold.Begin == nil || hold.Delay >= wait {
		announce()
		return p.awaitPendingPermission(ctx, pending, wait, actor)
	}
	if hold.Delay > 0 {
		announce()
		timer := time.NewTimer(hold.Delay)
		defer timer.Stop()
		select {
		case decision := <-pending.response:
			return decision, pending.resolvedBy
		case <-timer.C:
		case <-ctx.Done():
		case <-p.permissionConnectionDone():
		}
	}
	if notify, ok := p.transferPermission(ctx, pending, hold); ok {
		if notify != nil {
			notify()
		}
		if _, offered := pending.supportedDecisions[decisionRejectOnce]; offered {
			return decisionRejectOnce, permissionActorDeferred
		}
		return decisionCanceled, permissionActorDeferred
	}
	if hold.Delay <= 0 {
		announce()
	}
	// A concurrent answer, a closed connection or a failed insert retains the original deadline.
	return p.awaitPendingPermission(ctx, pending, max(time.Until(pending.expiresAt), 0), actor)
}

func (p *AgentProcess) transferPermission(
	ctx context.Context,
	pending *pendingPermission,
	hold *ProviderHold,
) (func(), bool) {
	p.pendingPermissionMu.Lock()
	defer p.pendingPermissionMu.Unlock()
	if p.pendingPermissions[pending.requestID] != pending || ctx.Err() != nil || p.permissionConnectionClosed() ||
		!timeNowUTC().Before(pending.expiresAt) {
		return nil, false
	}
	if _, ok := pending.supportedDecisions[decisionAllowOnce]; !ok {
		return nil, false
	}
	notify, err := hold.Begin(ctx)
	if err != nil {
		slog.WarnContext(ctx, "acp: could not save the provider request", "request_id", pending.requestID)
		return nil, false
	}
	delete(p.pendingPermissions, pending.requestID)
	return notify, true
}
