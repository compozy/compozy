package cdp

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func testFenceRecovery(t *testing.T) {
	t.Helper()
	const mouse = "Input.dispatchMouseEvent"
	const terminate = "Runtime.terminateExecution"
	const scriptMethod = "Runtime.evaluate"
	const sid = "page"
	for _, tc := range []struct {
		name string
		last int
	}{
		{"Should wait for the last interrupted mutation before a new owner can type", 0},
		{"Should wait for the mouse release after all interrupted commands reply", 1},
		{"Should wait for termination before the new owner can run a script", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c, p := newPeer(t, MaxFrameSize)
				ctx := t.Context()
				call := func(method string, epoch uint64, params any) <-chan error {
					return async(func() error { return c.Call(ctx, sid, epoch, method, params, nil) })
				}
				press := call(mouse, 1, release{Type: "mousePressed", Button: "left"})
				down := p.next(t, mouse)
				script := call(scriptMethod, 1, nil)
				eval := p.next(t, scriptMethod)
				start := time.Now()
				fence := async(func() error { return c.FenceTakeover(ctx, 2) })
				up := p.next(t, mouse)
				stop := p.next(t, terminate)
				wait := requirePendingFence(t, <-fence)
				if time.Since(start) != 300*time.Millisecond {
					t.Fatal("The transfer did not return after the emergency release deadline.")
				}
				if !errors.Is(<-press, ErrControlLost) || !errors.Is(<-script, ErrControlLost) {
					t.Fatal("The previous owner did not lose control.")
				}
				const ack = "Page.screencastFrameAck"
				frame := call(ack, 0, nil)
				p.ack(t, p.next(t, ack))
				if err := <-frame; err != nil {
					t.Fatal(err)
				}
				p.ack(t, down)
				proof := []message{eval, up, stop}
				for i, cmd := range proof {
					if i != tc.last {
						p.ack(t, cmd)
					}
				}
				synctest.Wait()
				if err := c.Call(ctx, sid, 2, scriptMethod, nil, nil); !errors.Is(err, ErrControlLost) {
					t.Fatalf("New script during the drain = %v", err)
				}
				p.ack(t, proof[tc.last])
				if !wait.Wait() {
					t.Fatal("The page did not recover.")
				}
				if err := c.Call(ctx, sid, 1, mouse, nil, nil); !errors.Is(err, ErrControlLost) {
					t.Fatalf("Old press after recovery = %v", err)
				}
				next := call(scriptMethod, 2, nil)
				p.ack(t, p.next(t, scriptMethod))
				if err := <-next; err != nil {
					t.Fatal(err)
				}
				if err := c.FenceTakeover(ctx, 3); err != nil {
					t.Fatal(err)
				}
				requireEmptyFence(t, c)
			})
		})
	}
	t.Run("Should send each release once when the first reply exceeds the deadline", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx := t.Context()
			const key = "Input.dispatchKeyEvent"
			for _, code := range []string{"KeyA", "KeyB"} {
				done := async(func() error {
					return c.Call(ctx, sid, 1, key, release{Type: "keyDown", Code: code}, nil)
				})
				p.ack(t, p.next(t, key))
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			fence := async(func() error { return c.FenceTakeover(ctx, 2) })
			first := p.next(t, key)
			wait := requirePendingFence(t, <-fence)
			p.ack(t, first)
			second := p.next(t, key)
			if string(first.Params) == string(second.Params) {
				t.Fatal("Chromium received the same release twice.")
			}
			p.ack(t, second)
			if !wait.Wait() {
				t.Fatal("The key releases did not restore the page.")
			}
			requireEmptyFence(t, c)
		})
	})
	const openDialog = `{"method":"Page.javascriptDialogOpening","sessionId":"page"}`
	const closeDialog = `{"method":"Page.javascriptDialogClosed","sessionId":"page"}`
	t.Run("Should retire the interrupted press only for a dialog in the same session", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx := t.Context()
			press := async(func() error {
				return c.Call(ctx, sid, 1, mouse, release{Type: "mousePressed", Button: "left"}, nil)
			})
			down := p.next(t, mouse)
			fence := async(func() error { return c.FenceTakeover(ctx, 2) })
			p.ack(t, p.next(t, mouse))
			stop := p.next(t, terminate)
			wait := requirePendingFence(t, <-fence)
			if err := <-press; !errors.Is(err, ErrControlLost) {
				t.Fatal(err)
			}
			p.send(t, `{"method":"Page.javascriptDialogOpening","sessionId":"other"}`)
			p.ack(t, stop)
			requireStillDraining(t, wait)
			p.send(t, openDialog)
			if !wait.Wait() {
				t.Fatal("The press still blocked its own dialog.")
			}
			requireEmptyFence(t, c)
			answer := async(func() error { return c.Call(ctx, sid, 2, answerDialog, nil, nil) })
			cmd := p.next(t, answerDialog)
			p.send(t, closeDialog)
			p.ack(t, down)
			p.ack(t, cmd)
			if err := <-answer; err != nil {
				t.Fatal(err)
			}
			requireEmptyFence(t, c)
		})
	})
	t.Run("Should require termination before the operator can answer an interrupted script", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx := t.Context()
			script := async(func() error { return c.Call(ctx, sid, 1, scriptMethod, nil, nil) })
			eval := p.next(t, scriptMethod)
			fence := async(func() error { return c.FenceTakeover(ctx, 2) })
			stop := p.next(t, terminate)
			wait := requirePendingFence(t, <-fence)
			if err := <-script; !errors.Is(err, ErrControlLost) {
				t.Fatal(err)
			}
			p.send(t, openDialog)
			requireStillDraining(t, wait)
			if err := c.Call(ctx, sid, 2, answerDialog, nil, nil); !errors.Is(err, ErrControlLost) {
				t.Fatalf("Dialog answer before termination = %v", err)
			}
			p.ack(t, stop)
			if !wait.Wait() {
				t.Fatal("The operator cannot answer the dialog after termination.")
			}
			answer := async(func() error { return c.Call(ctx, sid, 2, answerDialog, nil, nil) })
			cmd := p.next(t, answerDialog)
			p.send(t, closeDialog)
			p.ack(t, cmd)
			if err := <-answer; err != nil {
				t.Fatal(err)
			}
			if err := c.Call(ctx, sid, 1, scriptMethod, nil, nil); !errors.Is(err, ErrControlLost) {
				t.Fatalf("Old script after the answer = %v", err)
			}
			next := async(func() error { return c.FenceTakeover(ctx, 3) })
			synctest.Wait()
			select {
			case err := <-next:
				t.Fatalf("The next transfer ignored the resumed slot with %v", err)
			default:
			}
			p.ack(t, eval)
			if err := <-next; err != nil {
				t.Fatal(err)
			}
			requireEmptyFence(t, c)
		})
	})
	t.Run(
		"Should wait for a script that was paused before the transfer and resumed during recovery",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c, p := newPeer(t, MaxFrameSize)
				ctx := t.Context()
				script := async(func() error { return c.Call(ctx, sid, 1, scriptMethod, nil, nil) })
				eval := p.next(t, scriptMethod)
				p.send(t, openDialog)
				synctest.Wait()
				child := async(func() error { return c.Call(ctx, "child", 1, scriptMethod, nil, nil) })
				other := p.next(t, scriptMethod)
				fence := async(func() error { return c.FenceTakeover(ctx, 2) })
				stop := p.next(t, terminate)
				wait := requirePendingFence(t, <-fence)
				if err := <-child; !errors.Is(err, ErrControlLost) || stop.SessionID != "child" {
					t.Fatalf("Interrupted session = %s, error = %v", stop.SessionID, err)
				}
				p.ack(t, other)
				p.send(t, closeDialog)
				p.ack(t, stop)
				requireStillDraining(t, wait)
				p.ack(t, eval)
				if err := <-script; !errors.Is(err, ErrControlLost) {
					t.Fatal(err)
				}
				if !wait.Wait() {
					t.Fatal("The resumed script invalidated the page.")
				}
				requireEmptyFence(t, c)
			})
		},
	)
	t.Run(
		"Should recover after caller cancellation and advance the generation when the target ends",
		func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c, p := newPeer(t, MaxFrameSize)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				press := async(func() error {
					return c.Call(t.Context(), sid, 1, mouse, release{Type: "mousePressed", Button: "left"}, nil)
				})
				down := p.next(t, mouse)
				fence := async(func() error { return c.FenceTakeover(ctx, 2) })
				synctest.Wait()
				cancel()
				up := p.next(t, mouse)
				synctest.Wait()
				select {
				case err := <-fence:
					t.Fatalf("Cancellation skipped the release interval with %v", err)
				default:
				}
				p.ack(t, up)
				stop := p.next(t, terminate)
				err := <-fence
				wait, ok := errors.AsType[*pendingFence](err)
				if !ok || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrControlLost) {
					t.Fatalf("Canceled transfer = %v", err)
				}
				if err := <-press; !errors.Is(err, ErrControlLost) {
					t.Fatal(err)
				}
				p.ack(t, stop)
				requireStillDraining(t, wait)
				p.ack(t, down)
				if !wait.Wait() || c.DriverGeneration() != 2 {
					t.Fatalf("Generation after recovery = %d", c.DriverGeneration())
				}
				requireEmptyFence(t, c)
				if err := c.Close(); err != nil {
					t.Fatal(err)
				}
				if got := c.DriverGeneration(); got != 3 {
					t.Fatalf("Generation after disconnect = %d", got)
				}
				c.EndTarget()
				c.EndTarget()
				if got := c.DriverGeneration(); got != 3 {
					t.Fatalf("Generation after target removal = %d", got)
				}
			})
		},
	)
	const popupDetach = `{"method":"Target.detachedFromTarget","params":{"sessionId":"popup"}}`
	for _, tc := range []struct {
		name string
		late bool
	}{
		{"Should finish an opener transfer when the popup closes during its click", false},
		{"Should retire a closed popup during termination and still wait for the opener", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c, p := newPeer(t, MaxFrameSize)
				ctx := t.Context()
				c.Session = c.NewSession(sid)
				click := async(func() error {
					return c.Call(ctx, "popup", 1, mouse, release{Type: "mouseReleased", Button: "left"}, nil)
				})
				up := p.next(t, mouse)
				title := async(func() error { return c.Call(ctx, sid, 0, scriptMethod, nil, nil) })
				query := p.next(t, scriptMethod)
				fence := async(func() error { return c.FenceTakeover(ctx, 2) })
				synctest.Wait()
				var wait *pendingFence
				want := uint64(1)
				if tc.late {
					wait = requirePendingFence(t, <-fence)
					want = 2
					stop := p.next(t, terminate)
					openerFirst := stop.SessionID == sid
					if openerFirst {
						p.ack(t, stop)
						stop = p.next(t, terminate)
					}
					p.send(t, popupDetach)
					if stop.SessionID != "popup" {
						t.Fatalf("Unexpected termination on %s", stop.SessionID)
					}
					// A detached target cannot acknowledge termination.
					if !openerFirst {
						p.ack(t, p.next(t, terminate))
					}
					requireStillDraining(t, wait)
				} else {
					p.send(t, popupDetach)
				}
				if err := <-click; !errors.Is(err, ErrControlLost) {
					t.Fatal(err)
				}
				p.ack(t, up)
				p.ack(t, query)
				err := <-title
				if tc.late {
					if TakeoverDone(err) != wait.done {
						t.Fatalf("Title lost its fence: %v", err)
					}
				} else if err := <-fence; err != nil {
					t.Fatal(err)
				}
				if gen, ok := WaitForTakeover(ctx, err); !ok || gen != want || gen != c.DriverGeneration() {
					t.Fatalf("Retry = %t, generation = %d, want %d", ok, gen, want)
				}
				requireEmptyFence(t, c)
			})
		})
	}
	type commands struct{ down, up, stop message }
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *Client, *peer, commands)
	}{
		{"Should discard the late replies when the page closes", func(_ *testing.T, c *Client, _ *peer, _ commands) { c.EndTarget() }},
		{"Should discard the wait when another target replaces the page", func(t *testing.T, _ *Client, p *peer, _ commands) {
			p.send(t, `{"method":"Target.detachedFromTarget","params":{"sessionId":"page"}}`)
		}},
		{"Should reject the transfer when the renderer crashes", func(t *testing.T, _ *Client, p *peer, _ commands) {
			p.send(t, `{"method":"Inspector.targetCrashed","sessionId":"page"}`)
		}},
		{"Should discard the wait when the connection closes", func(t *testing.T, c *Client, _ *peer, _ commands) {
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
		}},
		{"Should discard the wait when a newer epoch supersedes the fence", func(t *testing.T, c *Client, _ *peer, _ commands) {
			if !errors.Is(c.FenceTakeover(t.Context(), 3), ErrControlLost) {
				t.Fatal("A newer epoch bypassed the pending release.")
			}
		}},
		{"Should reject a failed release even after the press and termination reply", func(t *testing.T, _ *Client, p *peer, sent commands) {
			p.ack(t, sent.down)
			p.ack(t, sent.stop)
			p.send(t, fmt.Sprintf(`{"id":%d,"sessionId":"page","error":{"code":-1,"message":"rejected"}}`, sent.up.ID))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				c, p := newPeer(t, MaxFrameSize)
				c.Session = c.NewSession(sid)
				press := async(func() error {
					return c.Call(t.Context(), sid, 1, mouse, release{Type: "mousePressed", Button: "left"}, nil)
				})
				down := p.next(t, mouse)
				fence := async(func() error { return c.FenceTakeover(t.Context(), 2) })
				up := p.next(t, mouse)
				stop := p.next(t, terminate)
				wait := requirePendingFence(t, <-fence)
				if !errors.Is(<-press, ErrControlLost) {
					t.Fatal("The old press survived the timeout.")
				}
				read := c.Call(t.Context(), sid, 0, scriptMethod, nil, nil)
				if TakeoverDone(read) != wait.done {
					t.Fatalf("The read did not retain the failed transfer: %v", read)
				}
				tc.end(t, c, p, commands{down, up, stop})
				if wait.Wait() {
					t.Fatal("The page admitted input without a confirmed release.")
				}
				if generation, ok := WaitForTakeover(t.Context(), read); ok || generation != 0 {
					t.Fatalf("Failed transfer allowed a retry at generation %d", generation)
				}
				synctest.Wait()
				requireEmptyFence(t, c)
			})
		})
	}
}

func requireStillDraining(t *testing.T, f *pendingFence) {
	t.Helper()
	synctest.Wait()
	select {
	case <-f.done:
		t.Fatalf("The transfer ended before all commands stopped, success = %t", f.generation != 0)
	default:
	}
}

func requirePendingFence(t *testing.T, err error) *pendingFence {
	t.Helper()
	f, ok := errors.AsType[*pendingFence](err)
	if !ok || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrControlLost) {
		t.Fatalf("Fence error = %v", err)
	}
	return f
}

func requireEmptyFence(t *testing.T, c *Client) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) != 0 || len(c.holders) != 0 || len(c.fences) != 0 || c.fence != nil || c.active != 0 {
		t.Fatalf("Pending requests = %d, holders = %d, mutations = %d", len(c.pending), len(c.holders), c.active)
	}
}
