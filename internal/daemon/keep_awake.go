package daemon

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
)

const keepAwakeGrace = 15 * time.Second

type promptActivitySource interface {
	PromptActivity() (int, <-chan struct{})
}

type idleInhibitor struct {
	active *atomic.Bool
	hold   func(context.Context) (<-chan error, func() error, error)
	logger *slog.Logger
}

// KeepAwakeActive reports the live assertion, including the grace period between turns.
func (d *Daemon) KeepAwakeActive() bool { return d.keepAwakeActive.Load() }

func (d *Daemon) bootKeepAwake(ctx context.Context, state *bootState, cleanup *bootCleanup) {
	mode := state.cfg.Daemon.KeepAwake
	if mode != compozyconfig.KeepAwakeAlways && mode != compozyconfig.KeepAwakeWorking {
		return
	}
	source, ok := state.sessions.(promptActivitySource)
	if mode == compozyconfig.KeepAwakeWorking && !ok {
		return
	}
	work, cancel := context.WithCancel(ctx)
	group := newOwnedWorkerGroup(cancel)
	state.runtimeWorkers.keepAwake = group
	cleanup.add(func(ctx context.Context) error { return stopOwnedWorker(ctx, "keep awake", group) })
	finish, _ := group.Begin()
	inhibitor := idleInhibitor{active: &d.keepAwakeActive, hold: procutil.HoldIdleSleep, logger: state.logger}
	go func() {
		defer finish()
		inhibitor.run(work, mode, source)
	}()
}

// A turn can end while another starts. One owner reads the latest count and serializes all OS calls.
func (i idleInhibitor) run(ctx context.Context, mode string, source promptActivitySource) {
	var changed <-chan struct{}
	var done <-chan error
	var release func() error
	var expiry, retry <-chan time.Time
	stop := func() {
		if release != nil {
			if err := release(); err != nil {
				i.logger.WarnContext(ctx, "Cannot release idle sleep prevention.", "error", err)
			}
		}
		i.active.Store(false)
		release, done, expiry = nil, nil, nil
	}
	defer stop()
	for ctx.Err() == nil {
		requested := mode == compozyconfig.KeepAwakeAlways
		if mode == compozyconfig.KeepAwakeWorking {
			var count int
			count, changed = source.PromptActivity()
			requested = count > 0
		}
		if requested {
			expiry = nil
			if release == nil && retry == nil {
				var err error
				done, release, err = i.hold(ctx)
				if err != nil {
					i.logger.WarnContext(ctx, "Cannot prevent idle sleep.", "error", err)
					retry = time.After(time.Minute)
				} else {
					i.active.Store(true)
				}
			}
		} else if release != nil && expiry == nil {
			expiry = time.After(keepAwakeGrace)
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
		case <-expiry:
			stop()
		case <-retry:
			retry = nil
		case err := <-done:
			i.active.Store(false)
			release, done, expiry = nil, nil, nil
			i.logger.WarnContext(ctx, "Idle sleep prevention stopped.", "error", err)
			retry = time.After(time.Minute)
		}
	}
}
