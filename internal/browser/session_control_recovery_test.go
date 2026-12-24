package browser

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type delayedFence struct {
	done chan bool
}

func (*delayedFence) Error() string { return context.DeadlineExceeded.Error() }
func (f *delayedFence) Wait() bool  { return <-f.done }
func (f *delayedFence) Cancel()     { close(f.done) }

func testControlRecovery(t *testing.T, agent, human Actor) {
	t.Helper()
	agent.ProfileID, agent.WorkspaceID = "profile", "ws"
	human.ProfileID, human.WorkspaceID = agent.ProfileID, agent.WorkspaceID
	t.Run(
		"Should notify all viewers and start the full operator period when the streamed page recovers",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				f := &delayedFence{done: make(chan bool, 1)}
				c := NewSessionControl(fenceDriver{fence: func(_ context.Context, epoch uint64) error {
					if epoch == 2 {
						return errors.Join(context.DeadlineExceeded, f)
					}
					return nil
				}})
				defer c.Close()
				hub := NewStreamHub(human.ProfileID, human.WorkspaceID, "tab", NewAttachTickets(), c)
				var windows []*wire.FrameWindow
				for _, mode := range []string{AttachRead, AttachOperate} {
					w := wire.NewFrameWindow(nil)
					windows = append(windows, w)
					ticket, err := hub.mintTicket(
						human,
						AttachBinding{human.ProfileID, human.WorkspaceID, hub.tabID, mode},
						false,
					)
					requireOK(t, err)
					_, err = hub.Attach(ticket.Token, mode, w)
					requireOK(t, err)
				}
				c.setOnTransfer(func(context.Context, uint64) {
					if err := hub.BroadcastControl(); err != nil {
						t.Errorf("Control event = %v", err)
					}
				})
				requireOK(t, c.Take(ctx, agent))
				requireCode(t, c.Take(ctx, human), ErrorCodeControlLost)
				time.Sleep(defaultHumanTimeout)
				if !c.Observe().Draining {
					t.Fatal("The idle timer released an unconfirmed fence.")
				}
				f.done <- true
				synctest.Wait()
				for _, w := range windows {
					messages, err := w.Flush(time.Now())
					requireOK(t, err)
					if len(messages) != 1 {
						t.Fatalf("Control messages = %d", len(messages))
					}
					var event struct {
						Type string
						ControlState
					}
					requireOK(t, json.Unmarshal(messages[0].Data, &event))
					if event.Type != opControl || event.Owner != human.OwnerKey() || event.Draining ||
						event.Epoch != 2 {
						t.Fatal(event)
					}
				}
				time.Sleep(defaultHumanTimeout - time.Second)
				if c.Observe().Owner != human.OwnerKey() {
					t.Fatal("The time in the drain reduced the operator period.")
				}
				time.Sleep(time.Second)
				synctest.Wait()
				if c.Observe().Owner != Unclaimed {
					t.Fatal("The operator period did not end.")
				}
			})
		},
	)
	t.Run("Should keep the tab unclaimed after disconnect and admit the next press", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := &delayedFence{done: make(chan bool, 1)}
			c := NewSessionControl(fenceDriver{fence: func(_ context.Context, epoch uint64) error {
				if epoch == 2 {
					return f
				}
				return nil
			}})
			defer c.Close()
			ctx := t.Context()
			v := &Viewer{actor: human, mode: AttachOperate, hub: NewStreamHub("", "", "tab", NewAttachTickets(), c)}
			requireCode(t, c.Take(ctx, human), ErrorCodeControlLost)
			requireOK(t, v.Disconnect(ctx))
			f.done <- true
			synctest.Wait()
			if state := c.Observe(); state.Owner != Unclaimed || state.Draining || state.Epoch != 2 {
				t.Fatal(state)
			}
			requireOK(t, c.takeInput(ctx, human, nil))
			if c.Observe().Owner != human.OwnerKey() {
				t.Fatal("The next press did not take control.")
			}
		})
	})
	t.Run("Should recover a failed viewer handover at the same epoch", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			f := &delayedFence{done: make(chan bool, 1)}
			c := NewSessionControl(fenceDriver{fence: func(context.Context, uint64) error { return f }})
			defer c.Close()
			requireOK(t, c.Take(t.Context(), agent))
			requireCode(t, c.fenceViewer(t.Context(), agent), ErrorCodeControlLost)
			f.done <- true
			synctest.Wait()
			if state := c.Observe(); state.Draining || state.Owner != agent.OwnerKey() || state.Epoch != 1 {
				t.Fatal(state)
			}
		})
	})
	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{"Should cancel the wait on tab close", false},
		{"Should cancel the wait when a new driver takes control", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &delayedFence{done: make(chan bool)}
				c := NewSessionControl(
					fenceDriver{generation: 1, fence: func(context.Context, uint64) error { return f }},
				)
				requireCode(t, c.Take(t.Context(), human), ErrorCodeControlLost)
				if tc.replace {
					requireOK(t, c.Recover(t.Context(), fenceDriver{generation: 2}))
					defer c.Close()
				} else {
					c.Close()
				}
				synctest.Wait()
				select {
				case <-f.done:
				default:
					t.Fatal("The previous driver still has a waiter.")
				}
				if state := c.Observe(); state.Draining == tc.replace || state.Epoch != 3 {
					t.Fatal(state)
				}
			})
		})
	}
}
