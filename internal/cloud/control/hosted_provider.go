// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cloud/cloudflare"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
)

const (
	// hostedLease is longer than each provider operation.
	hostedLease       = time.Minute
	hostedCallTimeout = 17 * time.Second
	hostedSaveTimeout = 5 * time.Second
)

var errHostedLeased = errors.New("another request changes this hosted route")

// leaseHostedTunnel reserves the provider work of a locked row. The caller commits before it calls Cloudflare,
// so a slow provider holds no connection and no lock. After a stop, the lease ends and the work can repeat.
func leaseHostedTunnel(
	ctx context.Context, q *store.Queries, tunnel store.HostedTunnel, now time.Time,
) (store.HostedTunnel, error) {
	if now.Before(tunnel.LeaseUntil) {
		return tunnel, errHostedLeased
	}
	tunnel.LeaseUntil = now.Add(hostedLease)
	return q.UpdateHostedTunnel(ctx, tunnel)
}

// lockLeasedTunnel returns the row of a finished provider call without its lease.
func lockLeasedTunnel(
	ctx context.Context, q *store.Queries, leased store.HostedTunnel,
) (store.HostedTunnel, error) {
	tunnel, err := q.LockHostedTunnel(ctx, leased.ComputerID)
	if err != nil {
		return tunnel, err
	}
	if tunnel.Generation != leased.Generation || !tunnel.LeaseUntil.Equal(leased.LeaseUntil) {
		return tunnel, errHostedLeased
	}
	tunnel.LeaseUntil = time.Time{}
	return tunnel, nil
}

func (s *Service) connectorToken(ctx context.Context, tunnel store.HostedTunnel) (string, error) {
	if token := s.tokens.get(tunnel, s.config.Now()); token != "" {
		return token, nil
	}
	token, err := s.config.HostedTunnels.Credentials(
		ctx, tunnel.Hostname, tunnel.Generation, tunnel.CloudflareID, "",
	)
	if err != nil {
		s.hostedProviderFailed(ctx, tunnel, err)
		if errors.Is(err, cloudflare.ErrTunnelMissing) {
			return "", cloudflare.ErrTunnelMissing
		}
		return "", errHostedUnavailable
	}
	s.tokens.put(tunnel, token, s.config.Now())
	return token, nil
}

func (s *Service) changeHostedRoute(
	ctx context.Context, computer store.ControlComputer, leased store.HostedTunnel, origin string,
) (string, error) {
	id, token, callErr := s.callHostedProvider(ctx, leased, origin)
	if callErr != nil {
		s.hostedProviderFailed(ctx, leased, callErr)
	}
	// The result must reach the database after the provider used the time of the request.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), hostedSaveTimeout)
	defer cancel()
	leased.CloudflareID = id
	tunnel, err := s.saveHostedRoute(save, computer, leased, origin, callErr)
	if errors.Is(err, errHostedLeased) {
		return "", errHostedUnavailable
	}
	if err != nil {
		return "", err
	}
	if tunnel.State == tunnelActive && errors.Is(callErr, cloudflare.ErrTunnelMissing) {
		return "", cloudflare.ErrTunnelMissing
	}
	if callErr != nil || tunnel.State != tunnelActive {
		return "", errHostedUnavailable
	}
	s.tokens.put(tunnel, token, s.config.Now())
	return token, nil
}

func (s *Service) callHostedProvider(
	ctx context.Context, tunnel store.HostedTunnel, origin string,
) (id, token string, err error) {
	provider := s.config.HostedTunnels
	call, cancel := context.WithTimeout(ctx, hostedCallTimeout)
	defer cancel()
	id = tunnel.CloudflareID
	if tunnel.State == tunnelActive {
		token, err = provider.Credentials(call, tunnel.Hostname, tunnel.Generation, id, origin)
		return id, token, err
	}
	for range 3 {
		var found string
		found, token, err = provider.Provision(call, tunnel.Hostname, tunnel.Generation, id, origin)
		id = cmp.Or(found, id)
		if err == nil || call.Err() != nil || errors.Is(err, cloudflare.ErrOutsideDomain) ||
			cloudflare.RateLimited(err) {
			break
		}
	}
	return id, token, err
}

// saveHostedRoute ends the lease. A temporary failure keeps the route in provisioning with its tunnel, so the
// next request continues. A permanent failure lets the next request start a new generation.
func (s *Service) saveHostedRoute(
	ctx context.Context, computer store.ControlComputer, leased store.HostedTunnel, origin string, callErr error,
) (tunnel store.HostedTunnel, err error) {
	err = s.accountTransaction(ctx, computer.AccountID, func(q *store.Queries, _ store.ControlAccount) error {
		tunnel, err = lockLeasedTunnel(ctx, q, leased)
		if err != nil {
			return err
		}
		tunnel.CloudflareID = leased.CloudflareID
		var event string
		switch {
		case tunnel.State != tunnelActive && tunnel.State != tunnelProvisioning:
			// The route was removed during the call. The sweeper deletes the tunnel that this call left.
			if tunnel.CloudflareID != "" {
				tunnel.State = tunnelDeleting
			}
		case callErr == nil:
			if tunnel.State == tunnelProvisioning {
				event = "hosted_tunnel_provisioned"
			}
			tunnel.State, tunnel.Origin = tunnelActive, origin
		case tunnel.State == tunnelProvisioning && !cloudflare.Temporary(callErr):
			tunnel.State, event = tunnelFailed, "hosted_tunnel_failed"
		}
		if tunnel, err = q.UpdateHostedTunnel(ctx, tunnel); err != nil || event == "" {
			return err
		}
		if err := s.hostedAudit(ctx, q, computer, tunnel, event); err != nil || tunnel.State != tunnelActive {
			return err
		}
		return notifyHostedChanged(ctx, q, computer)
	})
	return tunnel, err
}

func (s *Service) hostedProviderFailed(ctx context.Context, tunnel store.HostedTunnel, err error) {
	reason := "refused"
	switch {
	case cloudflare.RateLimited(err):
		reason = "rate_limited"
	case cloudflare.Temporary(err):
		reason = "temporary"
	}
	s.config.Metrics.Count("cloud_hosted_provider_failures_total", observe.Labels{"reason": reason})
	s.config.Logger.WarnContext(ctx, "Cloudflare hosted route request failed",
		auditComputerID, tunnel.ComputerID, "cause", observe.ErrorClass(err))
}
