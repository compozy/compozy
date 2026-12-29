package daemon

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/api/core"
	monitorpkg "github.com/compozy/compozy/internal/monitor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type monitorTargetManager interface {
	Status(context.Context, string) (*session.Info, error)
	InputQueueSummary(context.Context, string) (session.InputQueueSummary, error)
	SubscribeSessionCatalogEvents(
		context.Context,
		session.CatalogScope,
	) (<-chan session.CatalogEvent, func(), error)
}

// monitorSessionTargets gives session monitors read access to their targets. Every state comes from a
// fresh stored status read; catalog events only say when to read again.
type monitorSessionTargets struct {
	sessions func() any
}

func (t monitorSessionTargets) manager() (monitorTargetManager, error) {
	manager, ok := t.sessions().(monitorTargetManager)
	if !ok {
		return nil, errors.New("daemon: session manager cannot serve monitor targets")
	}
	return manager, nil
}

func (t monitorSessionTargets) ReadTargets(ctx context.Context, spec monitorpkg.Spec) []monitorpkg.TargetStatus {
	statuses := make([]monitorpkg.TargetStatus, 0, len(spec.Targets))
	manager, err := t.manager()
	for _, target := range spec.Targets {
		status := monitorpkg.TargetStatus{SessionID: target, State: monitorpkg.TargetStateUnknown}
		if err == nil {
			status = readMonitorTarget(ctx, manager, target, spec)
		}
		statuses = append(statuses, status)
	}
	return statuses
}

func readMonitorTarget(
	ctx context.Context,
	manager monitorTargetManager,
	target string,
	spec monitorpkg.Spec,
) monitorpkg.TargetStatus {
	return core.ReadMonitorTarget(ctx, manager, target, spec)
}

// TargetChanges reduces the workspace catalog to a signal for spec's targets. The catalog closes a
// slow subscriber's channel, which closes the signal and leaves the monitor on its sweep.
func (t monitorSessionTargets) TargetChanges(
	ctx context.Context,
	spec monitorpkg.Spec,
) (<-chan struct{}, func(), error) {
	manager, err := t.manager()
	if err != nil {
		return nil, nil, err
	}
	watchCtx, stop := context.WithCancel(ctx)
	events, cancel, err := manager.SubscribeSessionCatalogEvents(watchCtx, session.CatalogScope{
		ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true, ExcludeOperatorNotifications: true,
	})
	if err != nil {
		stop()
		return nil, nil, err
	}
	changes := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(changes)
		forwardMonitorTargetChanges(watchCtx, events, spec.Targets, changes)
	}()
	return changes, func() {
		stop()
		cancel()
		<-done
	}, nil
}

func forwardMonitorTargetChanges(
	ctx context.Context,
	events <-chan session.CatalogEvent,
	targets []string,
	changes chan<- struct{},
) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, open := <-events:
			if !open {
				return
			}
			if !slices.Contains(targets, event.SessionID) && !slices.Contains(targets, event.SideSessionID) {
				continue
			}
			select {
			case changes <- struct{}{}:
			default:
			}
		}
	}
}
