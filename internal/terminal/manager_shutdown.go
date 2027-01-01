package terminal

import (
	"context"
	"errors"
	"sync"

	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
)

func (m *Service) shutdownTerminals(ctx context.Context, targets []terminalLifecycleTarget, actorID string) error {
	batch := terminalpty.NewHangupBatch(len(targets))
	failures := make([]error, len(targets))
	var group sync.WaitGroup
	for i, target := range targets {
		group.Go(func() {
			kill, finish := batch.Member()

			actor := Actor{Kind: ActorKindSystem, ID: actorID, ProfileID: target.key.profileID}
			if _, err := target.item.closeWith(ctx, "shutdown", actor, kill, finish); err != nil {
				failures[i] = err
				return
			}
			m.removeWithTombstone(target.key, target.item, m.tombstoneExpiry(target.item))
		})
	}
	group.Wait()
	return errors.Join(failures...)
}
