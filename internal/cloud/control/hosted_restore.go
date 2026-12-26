// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/cloud/cloudflare"
)

func (s *Service) SweepAfterRestore(ctx context.Context) error {
	if s.config.HostedTunnels == nil {
		return errors.New("cloud restore requires Cloudflare hosted routes")
	}
	if err := s.SweepHostedTunnels(ctx); err != nil {
		return err
	}
	rows, err := s.db.RestoreKnownTunnels(ctx)
	if err != nil {
		return err
	}
	known := make(map[string]cloudflare.ManagedTunnel, len(rows))
	for _, row := range rows {
		known[row.Hostname] = cloudflare.ManagedTunnel{
			Hostname:   row.Hostname,
			Generation: row.Generation,
			ID:         row.CloudflareID,
		}
	}
	remote, err := s.config.HostedTunnels.ManagedTunnels(ctx)
	if err != nil {
		return err
	}
	for _, item := range remote {
		saved := known[item.Hostname]
		if saved.Generation == item.Generation && (saved.ID == "" || saved.ID == item.ID) {
			delete(known, item.Hostname)
			continue
		}
		if err := s.config.HostedTunnels.DeleteRestoreOrphan(ctx, item); err != nil {
			return err
		}
	}
	// A paged listing may omit a live tunnel. Confirm each missing ID before retiring its generation.
	for _, row := range rows {
		if _, missing := known[row.Hostname]; !missing || row.State != tunnelActive || row.CloudflareID == "" {
			continue
		}
		_, err := s.config.HostedTunnels.Credentials(ctx, row.Hostname, row.Generation, row.CloudflareID, "")
		if err == nil {
			continue
		}
		if !errors.Is(err, cloudflare.ErrTunnelMissing) {
			return err
		}
		computer, err := s.db.ControlComputer(ctx, row.ComputerID)
		if err != nil {
			return err
		}
		retired, err := s.retireMissingTunnel(ctx, computer, row.TunnelRef, row.CloudflareID)
		if err != nil {
			return err
		}
		if !retired {
			s.config.Logger.WarnContext(ctx, "The restore left a protected or changed tunnel in place",
				"computer_id", row.ComputerID, "generation", row.Generation)
		}
	}
	return nil
}
