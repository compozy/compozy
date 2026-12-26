package daemon

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
)

type testPromptActivity struct {
	turns   atomic.Int32
	changes chan struct{}
}

func (a *testPromptActivity) PromptActivity() (int, <-chan struct{}) {
	return int(a.turns.Load()), a.changes
}

type observedPromptManager struct {
	*session.Manager
	observed chan (<-chan struct{})
}

func (m *observedPromptManager) PromptActivity() (int, <-chan struct{}) {
	count, changed := m.Manager.PromptActivity()
	select {
	case m.observed <- changed:
	default:
	}
	return count, changed
}

func TestDaemonIdleSleep(t *testing.T) {
	t.Parallel()
	t.Run("Should subscribe to the session manager during boot and stop on cleanup", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			manager := &observedPromptManager{
				Manager: &session.Manager{}, observed: make(chan (<-chan struct{}), 1),
			}
			state := &bootState{sessions: manager, logger: discardLogger()}
			state.cfg.Daemon.KeepAwake = compozyconfig.KeepAwakeWorking
			var d Daemon
			var cleanup bootCleanup
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			d.bootKeepAwake(ctx, state, &cleanup)
			synctest.Wait()
			select {
			case observed := <-manager.observed:
				count, changed := manager.Manager.PromptActivity()
				if count != 0 || changed == nil || observed != changed || d.KeepAwakeActive() {
					t.Fatal("boot did not subscribe to the idle session manager")
				}
			default:
				t.Fatal("boot did not read prompt activity")
			}
			worker := state.runtimeWorkers.keepAwake
			if worker == nil {
				t.Fatal("boot lost the idle sleep worker")
			}
			err := errors.New("boot failed")
			cleanup.run(ctx, &err)
			select {
			case <-worker.done:
			default:
				t.Fatalf("boot cleanup left the worker running: %v", err)
			}
		})
	})

	t.Run("Should share one assertion across concurrent and successive turns", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			active := &atomic.Bool{}
			activity := &testPromptActivity{changes: make(chan struct{}, 1)}
			starts, stops := 0, 0
			hold := func(context.Context) (<-chan error, func() error, error) {
				starts++
				return make(chan error), func() error { stops++; return nil }, nil
			}
			owner := idleInhibitor{active: active, hold: hold, logger: discardLogger()}
			go owner.run(ctx, "working", activity)
			synctest.Wait()
			if active.Load() || starts != 0 {
				t.Fatal("Idle sessions prevented sleep.")
			}
			turns := func(count int32) { activity.turns.Store(count); activity.changes <- struct{}{}; synctest.Wait() }
			turns(1)
			turns(2)
			turns(1)
			turns(0)
			time.Sleep(keepAwakeGrace - time.Second)
			turns(1)
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if !active.Load() || starts != 1 || stops != 0 {
				t.Fatal("A transition between turns dropped the assertion.")
			}
			turns(0)
			time.Sleep(keepAwakeGrace)
			synctest.Wait()
			if active.Load() || stops != 1 {
				t.Fatal("The last turn did not release the assertion.")
			}
			turns(1)
			cancel()
			synctest.Wait()
			if active.Load() || stops != 2 {
				t.Fatal("Shutdown did not release the assertion.")
			}
		})
	})
	t.Run("Should report a missing or terminated helper as inactive", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			active := &atomic.Bool{}
			done := make(chan error, 1)
			attempts := 0
			owner := idleInhibitor{
				active: active,
				logger: discardLogger(),
				hold: func(context.Context) (<-chan error, func() error, error) {
					attempts++
					if attempts == 1 {
						return nil, nil, errors.New("unavailable")
					}
					return done, func() error { return nil }, nil
				},
			}
			go owner.run(ctx, "always", nil)
			synctest.Wait()
			if active.Load() {
				t.Fatal("Reported an unavailable inhibitor as active.")
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			if !active.Load() {
				t.Fatal("Did not acquire an available inhibitor.")
			}
			done <- errors.New("exited")
			synctest.Wait()
			if active.Load() {
				t.Fatal("Reported a terminated helper as active.")
			}
			cancel()
		})
	})
}
