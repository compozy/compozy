package remotehost

import (
	"context"
	"crypto/ed25519"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

func (h *Host) disableListeners(ctx context.Context, cfg config.RemoteConfig) error {
	turnOffHosted := h.config.CloudRoute.Enabled && !cfg.CloudRoute.Enabled && h.identity.ComputerID != ""
	if h.run != nil {
		run := h.run
		if turnOffHosted {
			if err := h.withdrawHostedRoute(ctx, run); err != nil {
				return err
			}
		}
		if err := h.updateRemoteAccess(ctx, run, false, nil); err != nil {
			if turnOffHosted {
				h.restartHostedRoute(run)
			}
			return err
		}
		h.stopLocked()
	} else if turnOffHosted || h.fault != nil {
		if err := h.withdrawStopped(ctx, turnOffHosted); err != nil {
			return err
		}
	}
	if err := h.clearIngress(ctx); err != nil {
		return err
	}
	h.fault = nil
	return nil
}

// withdrawStopped tells the cloud that remote access or its hosted route is off while nothing runs here. Without its
// keys the computer cannot call the cloud, so the change is local. "Remove computer" of the account clears the rest.
func (h *Host) withdrawStopped(ctx context.Context, hosted bool) error {
	keys, err := loadHostKeys(h.account, h.identity, h.opts.Now())
	if err != nil {
		h.opts.Logger.WarnContext(ctx, "Turned off remote access on this computer only",
			"computer_id", h.identity.ComputerID, "error", err)
		return nil
	}
	if hosted {
		if err := h.deleteHostedTunnel(ctx, keys.signing); err != nil {
			return err
		}
	}
	if h.fault == nil {
		return nil
	}
	return h.cloud.UpdateRemoteAccess(ctx, h.identity.ComputerID, keys.signing, false, nil)
}

func (h *Host) reconfigure(ctx context.Context, cfg config.RemoteConfig) error {
	run := h.run
	previous := h.config
	listenersChanged := previous.Listener != cfg.Listener || previous.HostedListener != cfg.HostedListener ||
		previous.CloudRoute != cfg.CloudRoute || previous.Direct.Enabled != cfg.Direct.Enabled ||
		!slices.Equal(previous.Direct.Addresses, cfg.Direct.Addresses)
	if listenersChanged {
		if err := h.reconfigureListeners(ctx, run, previous, cfg); err != nil {
			return err
		}
	}
	if err := run.sessions.Reconfigure(ctx, cfg.RequireDeviceApproval, cfg.MaxScopes); err != nil {
		if !listenersChanged {
			return err
		}
		rollback, cancel := context.WithTimeout(run.ctx, 30*time.Second)
		defer cancel()
		return errors.Join(err, h.reconfigureListeners(rollback, run, cfg, previous))
	}
	run.setIngressConfig(cfg)
	ingress, cancel := context.WithTimeout(run.ctx, headerTimeout)
	defer cancel()
	run.syncIngress(ingress)
	return nil
}

func (h *Host) reconfigureListeners(
	ctx context.Context, run *hostRun, previous, cfg config.RemoteConfig,
) error {
	off := previous.CloudRoute.Enabled && !cfg.CloudRoute.Enabled
	if off {
		if err := h.withdrawHostedRoute(ctx, run); err != nil {
			return err
		}
	}
	var hosted string
	var initial remoteproto.HostedTunnel
	publish := func(endpoints []string, bound string) error {
		hosted = bound
		if previous.Direct.Enabled || cfg.Direct.Enabled {
			if err := h.updateRemoteAccess(ctx, run, true, endpoints); err != nil {
				return err
			}
		}
		if !previous.CloudRoute.Enabled && cfg.CloudRoute.Enabled {
			var err error
			initial, err = h.provisionHosted(ctx, run, hosted)
			return err
		}
		return nil
	}
	desired, err := h.listenerAddresses(cfg)
	if err == nil {
		// An address that already failed must not refuse this change. The minute sweep opens it later.
		required := slices.DeleteFunc(slices.Clone(desired), func(address listenAddress) bool {
			_, failed := run.listenFaults[address]
			return failed
		})
		err = run.listeners.apply(run.ctx, h.opts.Logger, required, run.handler, publish)
	}
	if err != nil {
		if off {
			h.restartHostedRoute(run)
		}
		return explainStart(err)
	}
	maps.DeleteFunc(run.listenFaults, func(address listenAddress, _ RemoteDiagnosis) bool {
		return !slices.Contains(desired, address)
	})
	if previous.HostedListener != cfg.HostedListener || previous.CloudRoute != cfg.CloudRoute {
		h.replaceHostedRoute(run, hosted, initial)
	}
	return nil
}

func (h *Host) withdrawHostedRoute(ctx context.Context, run *hostRun) error {
	run.stopHostedRoute()
	if err := h.deleteHostedTunnel(ctx, run.control.key); err != nil {
		h.restartHostedRoute(run)
		return err
	}
	return nil
}

func (h *Host) restartHostedRoute(run *hostRun) {
	if addresses := run.listeners.addresses(ListenerHosted); len(addresses) > 0 {
		h.replaceHostedRoute(run, addresses[0], remoteproto.HostedTunnel{})
	}
}

func (h *Host) deleteHostedTunnel(ctx context.Context, key ed25519.PrivateKey) error {
	if cloud, ok := h.cloud.(hostedCloud); ok {
		return cloud.DeleteHostedTunnel(ctx, h.identity.ComputerID, key)
	}
	return nil
}
