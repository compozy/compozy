// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/cloudflare"
	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	tunnelReserved     = "reserved"
	tunnelProvisioning = "provisioning"
	tunnelActive       = "active"
	tunnelFailed       = "failed"
	tunnelDeleting     = "deleting"
	tunnelDeleted      = "deleted"
	hostedWorkTimeout  = 22 * time.Second
)

var errHostedUnavailable = &Error{
	http.StatusServiceUnavailable, "cloud_unavailable", "The hosted route is temporarily unavailable.",
}

var errHostedTakenDown = &Error{
	http.StatusForbidden, "hosted_route_taken_down", "This hosted route was removed. Contact support@compozy.com.",
}

func (s *Service) ProvisionHostedTunnel(
	ctx context.Context,
	computer store.ControlComputer,
	proof ComputerRequestAuth,
	request remoteproto.HostedTunnelRequest,
) (remoteproto.HostedTunnel, error) {
	origin, valid := request.Origin()
	if !valid {
		return remoteproto.HostedTunnel{}, ErrInvalidInput
	}
	if err := s.consumeComputerProof(ctx, computer, proof); err != nil {
		return remoteproto.HostedTunnel{}, err
	}

	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), hostedWorkTimeout)
	defer cancel()
	tunnel, err := s.reserveHostedTunnel(work, computer)
	if err != nil {
		return remoteproto.HostedTunnel{}, err
	}
	if tunnel.State == tunnelDeleting || tunnel.State == tunnelFailed {
		if err := s.DeleteHostedGeneration(work, tunnel.TunnelRef); err != nil {
			return remoteproto.HostedTunnel{}, errHostedUnavailable
		}
		tunnel, err = s.reserveHostedTunnel(work, computer)
		if err != nil {
			return remoteproto.HostedTunnel{}, err
		}
	}
	result, err := s.applyHostedTunnel(work, computer, tunnel.TunnelRef, origin)
	if !errors.Is(err, cloudflare.ErrTunnelMissing) {
		return result, err
	}
	retired, err := s.retireMissingTunnel(work, computer, tunnel.TunnelRef, tunnel.CloudflareID)
	if err != nil || !retired {
		return remoteproto.HostedTunnel{}, errHostedUnavailable
	}
	// Recheck ownership, the plan and the route cap before a single replacement attempt.
	next, err := s.reserveHostedTunnel(work, computer)
	if err != nil {
		return remoteproto.HostedTunnel{}, err
	}
	result, err = s.applyHostedTunnel(work, computer, next.TunnelRef, origin)
	if errors.Is(err, cloudflare.ErrTunnelMissing) {
		return remoteproto.HostedTunnel{}, errHostedUnavailable
	}
	return result, err
}

// A stale credential request must never retire a newer route or interrupt a provider call.
func (s *Service) retireMissingTunnel(
	ctx context.Context,
	computer store.ControlComputer,
	ref store.TunnelRef,
	id string,
) (bool, error) {
	var retire bool
	err := s.accountTransaction(ctx, computer.AccountID, func(q *store.Queries, _ store.ControlAccount) error {
		current, err := q.LockHostedTunnel(ctx, ref.ComputerID)
		if err != nil {
			return err
		}
		if id == "" || current.TunnelRef != ref || current.CloudflareID != id || current.State != tunnelActive ||
			current.TakenDown || s.config.Now().Before(current.LeaseUntil) {
			return nil
		}
		retire = true
		return markHostedDeleting(ctx, q, computer, current)
	})
	if err != nil || !retire {
		return false, err
	}
	// Delete checks the CNAME target before removing a record.
	err = s.DeleteHostedGeneration(ctx, ref)
	return err == nil, err
}

func (s *Service) reserveHostedTunnel(
	ctx context.Context, computer store.ControlComputer,
) (tunnel store.HostedTunnel, err error) {
	err = s.accountTransaction(ctx, computer.AccountID, func(q *store.Queries, account store.ControlAccount) error {
		if err := activeAccount(account); err != nil {
			return err
		}
		current, err := ownedComputer(ctx, q, account.ID, computer.ID)
		if err != nil {
			return err
		}
		if !current.RemoteEnabled {
			return errComputerDisabled
		}
		now := s.config.Now()
		tunnel, err = q.LockHostedTunnel(ctx, current.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if tunnel.TakenDown {
			return errHostedTakenDown
		}
		if _, err := s.hostedTunnelMode(ctx, q, account.ID, tunnel, now); err != nil {
			return err
		}
		if s.config.HostedTunnels == nil {
			return errHostedUnavailable
		}
		if tunnel.State != "" && tunnel.State != tunnelDeleted {
			return nil
		}
		if err := admitHostedTunnel(ctx, q, account.ID); err != nil {
			return err
		}
		if tunnel.Generation > 0 {
			tunnel, err = q.ReserveHostedTunnel(ctx, tunnel.TunnelRef, now)
		} else {
			tunnel, err = s.insertHostedTunnel(ctx, q, current, now)
		}
		return err
	})
	return tunnel, err
}

func (s *Service) hostedTunnelMode(
	ctx context.Context, q *store.Queries, accountID string, tunnel store.HostedTunnel, now time.Time,
) (string, error) {
	subscriptions, err := q.Subscriptions(ctx, accountID)
	if err != nil {
		return "", err
	}
	if plan.Derive(subscriptions, s.config.MonthlyPrice, s.config.AnnualPrice, now) == plan.Pro {
		return remoteproto.HostedTunnelActive, nil
	}
	if tunnel.State == tunnelActive && now.Before(tunnel.DeleteAfter) {
		return remoteproto.HostedTunnelEntitlementOnly, nil
	}
	s.config.Metrics.Paywall(errCloudPlanRequired.Code)
	return "", errCloudPlanRequired
}

func admitHostedTunnel(ctx context.Context, q *store.Queries, accountID string) error {
	account, err := q.LockAuthAccount(ctx, accountID)
	if err != nil {
		return err
	}
	used, err := q.AccountHostedRouteUsage(ctx, accountID)
	if err != nil {
		return err
	}
	if used >= int64(account.CloudRoutesMax) {
		return &Error{
			http.StatusPaymentRequired,
			"cloud_routes_limit_reached",
			fmt.Sprintf(
				"Pro includes %d computers on the hosted route. Contact support to raise it.",
				account.CloudRoutesMax,
			),
		}
	}
	return nil
}

func (s *Service) insertHostedTunnel(
	ctx context.Context, q *store.Queries, computer store.ControlComputer, now time.Time,
) (store.HostedTunnel, error) {
	id := strings.TrimPrefix(string(computer.ID), "cmp_")
	for offset := 0; offset+4 <= len(id); offset++ {
		hostname := hostedHostname(computer.Name, id[offset:offset+4], s.config.HostedTunnels.Domain())
		tunnel, err := q.InsertHostedTunnel(ctx, computer.ID, hostname, now)
		if !errors.Is(err, store.ErrNotFound) {
			return tunnel, err
		}
	}
	return store.HostedTunnel{}, errHostedUnavailable
}

// applyHostedTunnel returns the connector token of the route. A route that already has the requested origin
// changes nothing. Any other route takes the provider lease first.
func (s *Service) applyHostedTunnel(
	ctx context.Context, computer store.ControlComputer, ref store.TunnelRef, origin string,
) (remoteproto.HostedTunnel, error) {
	var tunnel store.HostedTunnel
	var mode string
	var leased bool
	err := s.accountTransaction(ctx, computer.AccountID, func(q *store.Queries, account store.ControlAccount) error {
		if err := activeAccount(account); err != nil {
			return err
		}
		current, err := ownedComputer(ctx, q, account.ID, computer.ID)
		if err != nil {
			return err
		}
		if !current.RemoteEnabled {
			return errComputerDisabled
		}
		tunnel, err = q.LockHostedTunnel(ctx, ref.ComputerID)
		if err != nil {
			return err
		}
		now := s.config.Now()
		if tunnel.Generation != ref.Generation {
			return errHostedUnavailable
		}
		switch tunnel.State {
		case tunnelActive:
			leased = tunnel.Origin != origin
		case tunnelReserved, tunnelProvisioning:
			leased = true
		default:
			return errHostedUnavailable
		}
		mode, err = s.hostedTunnelMode(ctx, q, account.ID, tunnel, now)
		if err != nil || !leased {
			return err
		}
		if tunnel.State == tunnelActive {
			// A stop during the change must not leave an origin that Cloudflare does not have.
			tunnel.Origin = ""
		} else {
			tunnel.State = tunnelProvisioning
		}
		tunnel, err = leaseHostedTunnel(ctx, q, tunnel, now)
		return err
	})
	if errors.Is(err, errHostedLeased) {
		return remoteproto.HostedTunnel{}, errHostedUnavailable
	}
	if err != nil {
		return remoteproto.HostedTunnel{}, err
	}
	result := remoteproto.HostedTunnel{Hostname: tunnel.Hostname, Mode: mode}
	if leased {
		result.ConnectorToken, err = s.changeHostedRoute(ctx, computer, tunnel, origin)
	} else {
		result.ConnectorToken, err = s.connectorToken(ctx, tunnel)
	}
	if err != nil {
		return remoteproto.HostedTunnel{}, err
	}
	return result, nil
}

func (s *Service) hostedAudit(
	ctx context.Context, q *store.Queries, computer store.ControlComputer, tunnel store.HostedTunnel, kind string,
) error {
	return s.securityEvent(ctx, q, computer.AccountID, "", kind,
		map[string]any{auditComputerID: computer.ID, "generation": tunnel.Generation, "hostname": tunnel.Hostname})
}

func notifyHostedChanged(ctx context.Context, q *store.Queries, computer store.ControlComputer) error {
	if err := notifyComputerChanged(ctx, q, computer); err != nil {
		return err
	}
	return q.NotifyControlEvent(ctx, store.ControlEvent{Type: remoteproto.ControlPeers, AccountID: computer.AccountID})
}
