package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func testDialogRelease(t *testing.T) {
	t.Helper()
	t.Run("Should keep a release when the pipe sees the alert before the tab", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			for _, tc := range []struct {
				method   string
				down, up release
			}{
				{"Input.dispatchKeyEvent", release{Type: "keyDown", Code: "Enter"}, release{Type: "keyUp", Code: "Enter"}},
				{"Input.dispatchMouseEvent", release{Type: "mousePressed", Button: "left"},
					release{Type: "mouseReleased", Button: "left", X: 7, Y: 8}},
			} {
				c, p := newPeer(t, MaxFrameSize)
				ctx := t.Context()
				press := async(func() error { return c.Call(ctx, "page", 1, tc.method, tc.down, nil) })
				p.ack(t, p.next(t, tc.method))
				if err := <-press; err != nil {
					t.Fatal(err)
				}
				p.send(t, `{"method":"Page.javascriptDialogOpening","sessionId":"page"}`)
				synctest.Wait()
				if err := c.Call(ctx, "page", 1, tc.method, tc.up, nil); !errors.Is(err, ErrDialogPending) {
					t.Fatalf("Release during the alert = %v", err)
				}
				unmatched := release{Type: tc.up.Type, Code: "Escape"}
				if tc.up.Button != "" {
					unmatched = release{Type: tc.up.Type, Button: "right"}
				}
				if err := c.Call(ctx, "page", 1, tc.method, unmatched, nil); !errors.Is(err, ErrDialogPending) {
					t.Fatalf("Unmatched release during the alert = %v", err)
				}
				answer := async(func() error { return c.Call(ctx, "page", 1, "Page.handleJavaScriptDialog", nil, nil) })
				cmd := p.next(t, "Page.handleJavaScriptDialog")
				p.send(t, `{"method":"Page.javascriptDialogClosed","sessionId":"page"}`)
				p.ack(t, cmd)
				up := p.next(t, tc.method)
				var got release
				if err := json.Unmarshal(up.Params, &got); err != nil || up.SessionID != "page" || got != tc.up {
					t.Fatalf("Release after the answer = %+v in %q, error = %v", got, up.SessionID, err)
				}
				p.ack(t, up)
				if err := <-answer; err != nil {
					t.Fatal(err)
				}
				if err := c.FenceTakeover(ctx, 2); err != nil {
					t.Fatalf("Takeover after the release = %v", err)
				}
			}
		})
	})
	t.Run("Should keep releases in order when a second alert opens after the answer reply", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx := t.Context()
			const key = "Input.dispatchKeyEvent"
			const open = `{"method":"Page.javascriptDialogOpening","sessionId":"page"}`
			const closeAlert = `{"method":"Page.javascriptDialogClosed","sessionId":"page"}`
			for _, code := range []string{"ShiftLeft", "Enter"} {
				press := async(func() error {
					return c.Call(ctx, "page", 1, key, release{Type: "rawKeyDown", Code: code}, nil)
				})
				p.ack(t, p.next(t, key))
				if err := <-press; err != nil {
					t.Fatal(err)
				}
			}
			p.send(t, open)
			synctest.Wait()
			order := []string{"Enter", "ShiftLeft"}
			for _, code := range order {
				err := c.Call(ctx, "page", 1, key, release{Type: keyUp, Code: code}, nil)
				if !errors.Is(err, ErrDialogPending) {
					t.Fatalf("Release of %s during the alert = %v", code, err)
				}
			}
			answer := func() error { return c.Call(ctx, "page", 1, answerDialog, nil, nil) }
			first := async(answer)
			cmd := p.next(t, answerDialog)
			p.send(t, closeAlert)
			// Hold the writer on another page until the second alert reaches the reader.
			const other = "Page.getFrameTree"
			busy := async(func() error { return c.Call(ctx, "other", 1, other, nil, nil) })
			synctest.Wait()
			p.ack(t, cmd)
			synctest.Wait()
			p.send(t, open)
			synctest.Wait()
			p.ack(t, p.next(t, other))
			if err := errors.Join(<-busy, <-first); err != nil {
				t.Fatal(err)
			}
			second := async(answer)
			cmd = p.next(t, answerDialog)
			p.send(t, closeAlert)
			p.ack(t, cmd)
			for _, code := range order {
				up := p.next(t, key)
				var got release
				if err := json.Unmarshal(up.Params, &got); err != nil {
					t.Fatal(err)
				}
				if got.Type != keyUp || got.Code != code || up.SessionID != "page" {
					t.Fatalf("Release of %s = %+v in %q", code, got, up.SessionID)
				}
				p.ack(t, up)
			}
			if err := <-second; err != nil {
				t.Fatal(err)
			}
			if err := c.FenceTakeover(ctx, 2); err != nil {
				t.Fatalf("Takeover after both answers = %v", err)
			}
		})
	})
	t.Run("Should recover when the press opens a dialog during the emergency release", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			const method = "Input.dispatchMouseEvent"
			ctx, cancel := context.WithCancelCause(t.Context())
			press := async(func() error {
				return c.Call(ctx, "child", 1, method, release{Type: "mousePressed", Button: "left"}, nil)
			})
			down := p.next(t, method)
			start := time.Now()
			fence := async(func() error { return c.FenceTakeover(t.Context(), 2) })
			up := p.next(t, method)
			if time.Since(start) != 250*time.Millisecond || up.SessionID != "child" {
				t.Fatalf("Emergency release at %v in %q", time.Since(start), up.SessionID)
			}
			var releases int
			cancel(InterruptInput(func(kind string, params map[string]any) bool {
				// Read the generation under the client lock, as a tab callback can do.
				if c.DriverGeneration() == 1 && kind == method && params["type"] == "mouseReleased" {
					releases++
				}
				return true
			}))
			if err := <-press; !errors.Is(err, context.Canceled) {
				t.Fatalf("Press after takeover = %v", err)
			}
			if err := <-fence; err != nil || releases != 1 || c.DriverGeneration() != 1 {
				t.Fatalf("Takeover = %v, releases = %d, generation = %d", err, releases, c.DriverGeneration())
			}
			p.ack(t, up)
			p.ack(t, down)
			if err := c.Call(t.Context(), "child", 1, method, nil, nil); !errors.Is(err, ErrControlLost) {
				t.Fatalf("Old owner after the late replies = %v", err)
			}
			if err := c.FenceTakeover(t.Context(), 3); err != nil || releases != 1 {
				t.Fatalf("Second takeover = %v, releases = %d", err, releases)
			}
		})
	})
	t.Run("Should retain the timeout when a release succeeds without a dialog", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			const method = "Input.dispatchMouseEvent"
			press := async(func() error {
				return c.Call(t.Context(), "page", 1, method, release{Type: "mousePressed", Button: "left"}, nil)
			})
			down := p.next(t, method)
			fence := async(func() error { return c.FenceTakeover(t.Context(), 2) })
			synctest.Wait()
			read := c.Call(t.Context(), "page", 0, "Runtime.evaluate", nil, nil)
			p.ack(t, p.next(t, method))
			p.ack(t, p.next(t, "Runtime.terminateExecution"))
			if err := <-fence; !errors.Is(err, context.DeadlineExceeded) || c.DriverGeneration() != 2 {
				t.Fatalf("Takeover = %v, generation = %d", err, c.DriverGeneration())
			}
			bounded, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()
			if _, ok := WaitForTakeover(bounded, read); ok || !errors.Is(read, ErrControlLost) ||
				!errors.Is(bounded.Err(), context.DeadlineExceeded) {
				t.Fatalf("The unanswered press allowed a background read to retry: %v", read)
			}
			p.ack(t, down)
			if generation, ok := WaitForTakeover(t.Context(), read); !ok || generation != 2 {
				t.Fatalf("Retry after the late press = %t, generation = %d", ok, generation)
			}
			if err := <-press; !errors.Is(err, ErrControlLost) {
				t.Fatalf("Timed out press = %v", err)
			}
		})
	})
	t.Run("Should repeat a blocked release only when the press opened the dialog", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			for _, pending := range []bool{false, true} {
				c, p := newPeer(t, MaxFrameSize)
				ctx := t.Context()
				const key = "Input.dispatchKeyEvent"
				press := async(func() error {
					return c.Call(ctx, "child", 1, key, release{Type: "keyDown", Code: "Enter"}, nil)
				})
				down := p.next(t, key)
				if !pending {
					p.ack(t, down)
					if err := <-press; err != nil {
						t.Fatal(err)
					}
				}
				fence := async(func() error { return c.FenceTakeover(ctx, 2) })
				up := p.next(t, key)
				p.send(t, `{"method":"Page.javascriptDialogOpening","sessionId":"child"}`)
				if err := <-fence; err != nil || c.DriverGeneration() != 1 {
					t.Fatalf("Pending press = %t, takeover = %v, generation = %d", pending, err, c.DriverGeneration())
				}
				if pending {
					if err := <-press; !errors.Is(err, ErrControlLost) {
						t.Fatalf("Old press = %v", err)
					}
					p.ack(t, down)
				}
				p.ack(t, up)
				answer := async(
					func() error { return c.Call(ctx, "child", 2, "Page.handleJavaScriptDialog", nil, nil) },
				)
				cmd := p.next(t, "Page.handleJavaScriptDialog")
				p.send(t, `{"method":"Page.javascriptDialogClosed","sessionId":"child"}`)
				p.ack(t, cmd)
				if pending {
					retry := p.next(t, key)
					var event release
					if err := json.Unmarshal(retry.Params, &event); err != nil || retry.SessionID != "child" ||
						event.Type != "keyUp" || event.Code != "Enter" {
						t.Fatalf("Deferred release = %+v in %q, error = %v", event, retry.SessionID, err)
					}
					p.ack(t, retry)
				}
				if err := <-answer; err != nil {
					t.Fatal(err)
				}
				if err := c.FenceTakeover(ctx, 3); err != nil {
					t.Fatalf("Takeover after the answer = %v", err)
				}
			}
		})
	})
	t.Run("Should transfer held input to the dialog and ignore the old reply", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			const key, mouse = "Input.dispatchKeyEvent", "Input.dispatchMouseEvent"
			modifier := async(func() error {
				return c.Call(t.Context(), "page", 1, key, release{Type: "rawKeyDown", Code: "ShiftLeft"}, nil)
			})
			p.ack(t, p.next(t, key))
			if err := <-modifier; err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			press := async(func() error {
				return c.Call(ctx, "page", 1, mouse, release{Type: "mousePressed", Button: "left", X: 14, Y: 9}, nil)
			})
			late := p.next(t, mouse)
			releases := make(map[string]map[string]any)
			cancel(InterruptInput(func(method string, params map[string]any) bool {
				releases[method] = params
				return true
			}))
			if err := <-press; !errors.Is(err, context.Canceled) {
				t.Fatalf("Interrupted press = %v", err)
			}
			start := time.Now()
			if err := c.FenceTakeover(t.Context(), 2); err != nil || time.Since(start) != 0 {
				t.Fatalf("Takeover took %v with error %v", time.Since(start), err)
			}
			c.mu.Lock()
			pending, active := len(c.pending), c.active
			c.mu.Unlock()
			if pending != 0 || active != 0 {
				t.Fatalf("Requests after takeover = %d pending, %d active", pending, active)
			}
			if len(releases) != 2 || releases[key]["type"] != "keyUp" || releases[key]["code"] != "ShiftLeft" ||
				releases[mouse]["type"] != "mouseReleased" || releases[mouse]["button"] != "left" ||
				releases[mouse]["x"] != 14.0 || releases[mouse]["y"] != 9.0 {
				t.Fatalf("Deferred releases = %+v", releases)
			}
			if err := c.Call(t.Context(), "page", 1, mouse, nil, nil); !errors.Is(err, ErrControlLost) {
				t.Fatalf("Old owner input = %v", err)
			}
			answer := async(func() error {
				return c.Call(t.Context(), "page", 2, "Page.handleJavaScriptDialog", nil, nil)
			})
			cmd := p.next(t, "Page.handleJavaScriptDialog")
			p.ack(t, late)
			synctest.Wait()
			select {
			case err := <-answer:
				t.Fatalf("The old reply completed the dialog answer with %v", err)
			default:
			}
			p.ack(t, cmd)
			if err := <-answer; err != nil || c.DriverGeneration() != 1 {
				t.Fatalf("Answer after takeover = %v, generation = %d", err, c.DriverGeneration())
			}
		})
	})
}
