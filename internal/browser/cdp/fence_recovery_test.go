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
	type commands struct{ down, up, stop message }
	for _, tc := range []struct {
		name string
		end  func(*testing.T, *Client, *peer, commands)
	}{
		{"Should discard the late replies when the page closes", func(_ *testing.T, c *Client, _ *peer, _ commands) { c.EndTarget() }},
		{"Should discard the wait when another target replaces the page", func(t *testing.T, _ *Client, p *peer, _ commands) {
			p.send(t, `{"method":"Target.detachedFromTarget","params":{"sessionId":"page"}}`)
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
				tc.end(t, c, p, commands{down, up, stop})
				if wait.Wait() {
					t.Fatal("The page admitted input without a confirmed release.")
				}
				synctest.Wait()
				requireEmptyFence(t, c)
			})
		})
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
	if len(c.pending) != 0 || len(c.holders) != 0 || c.fence != nil || c.active != 0 {
		t.Fatalf("Pending requests = %d, holders = %d, mutations = %d", len(c.pending), len(c.holders), c.active)
	}
}
