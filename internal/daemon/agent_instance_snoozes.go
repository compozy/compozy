package daemon

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func publishProposalChange(manager *session.Manager, instance agentinstance.Instance) {
	manager.PublishInstanceMainChanged(instance.ProfileID, instance.WorkspaceID, instance.MainSessionID)
	manager.PublishInstanceCatalogChanged(instance.ProfileID, instance.WorkspaceID, instance.ID)
}

// Each deleted row returns its owner. Refresh each affected instance once per sweep.
func proposalWakeSweep(repo *globaldb.InstanceRepo, manager *session.Manager) func(context.Context, time.Time) error {
	return func(ctx context.Context, now time.Time) error {
		const batch = 500
		counts := map[string]int{}
		var failures []error
		for {
			ids, err := repo.WakeExpiredProposalSnoozes(ctx, now, batch)
			if err != nil {
				failures = append(failures, err)
				break
			}
			for _, id := range ids {
				counts[id]++
			}
			if len(ids) < batch {
				break
			}
		}
		for id, count := range counts {
			instance, err := repo.Get(ctx, id)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			publishProposalChange(manager, instance)
			slog.InfoContext(ctx, "instance.proposal.snooze_woke", "instance_id", id, "count", count)
		}
		return errors.Join(failures...)
	}
}
