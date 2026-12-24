package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestFenceTakeover(t *testing.T) {
	testFenceRecovery(t)
	t.Run("Should release held inputs and reject stale mutations only on this page", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		done := async(func() error {
			return c.Call(
				ctx,
				"page",
				1,
				"Input.dispatchKeyEvent",
				map[string]string{"type": "keyDown", "key": "A"},
				nil,
			)
		})
		key := p.next(t, "Input.dispatchKeyEvent")
		p.ack(t, key)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		fence := async(func() error { return c.FenceTakeover(ctx, 2) })
		up := p.next(t, key.Method)
		var releaseEvent release
		if err := json.Unmarshal(
			up.Params,
			&releaseEvent,
		); err != nil || releaseEvent.Type != "keyUp" ||
			releaseEvent.Key != "A" {
			t.Fatal(releaseEvent, err)
		}
		if err := c.Call(ctx, "page", 2, "Input.insertText", nil, nil); !errors.Is(err, ErrControlLost) {
			t.Fatal(err)
		}
		p.ack(t, up)
		if err := <-fence; err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{
			"Input.insertText", "Page.navigate", "Page.navigateToHistoryEntry", "Page.reload",
			"Page.handleJavaScriptDialog", "Page.setWebLifecycleState", "Runtime.evaluate", "Runtime.callFunctionOn",
			"DOM.focus", "DOM.scrollIntoViewIfNeeded", "DOM.setFileInputFiles",
			"Emulation.setDeviceMetricsOverride", "Emulation.setEmulatedMedia",
			"Emulation.clearDeviceMetricsOverride", "Emulation.setTouchEmulationEnabled",
		} {
			if err := c.Call(ctx, "page", 1, method, nil, nil); !errors.Is(err, ErrControlLost) {
				t.Fatalf("%s: %v", method, err)
			}
		}
		other := async(func() error { return c.NewSession("other").Call(ctx, "other", 1, "Page.navigate", nil, nil) })
		p.ack(t, p.next(t, "Page.navigate"))
		if err := <-other; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should transfer control while the first document waits for a response", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			call := async(func() error { return c.Call(ctx, "page", 1, "Page.navigate", nil, nil) })
			nav := p.next(t, "Page.navigate")
			cancel(ErrOpenPublished)
			if err := <-call; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			start := time.Now()
			if err := c.FenceTakeover(
				t.Context(),
				2,
			); err != nil || time.Since(start) != 0 ||
				c.DriverGeneration() != 1 {
				t.Fatalf("Takeover took %v with error %v", time.Since(start), err)
			}
			stop := async(func() error { return c.Call(t.Context(), "page", 2, "Page.stopLoading", nil, nil) })
			cmd := p.next(t, "Page.stopLoading")
			p.ack(t, nav)
			p.ack(t, cmd)
			if err := <-stop; err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should transfer control during sign-in and ignore the old navigation reply", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			call := async(func() error { return c.Call(ctx, "page", 1, "Page.navigate", nil, nil) })
			nav := p.next(t, "Page.navigate")
			p.send(t, `{"method":"Fetch.authRequired","sessionId":"page",`+
				`"params":{"requestId":"a","resourceType":"Document"}}`)
			synctest.Wait()
			cancel()
			if err := <-call; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			start := time.Now()
			if err := c.FenceTakeover(
				t.Context(),
				2,
			); err != nil || time.Since(start) != 0 ||
				c.DriverGeneration() != 1 {
				t.Fatalf("Takeover took %v with error %v", time.Since(start), err)
			}
			if err := c.Call(t.Context(), "page", 1, "Page.navigate", nil, nil); !errors.Is(err, ErrControlLost) {
				t.Fatalf("Stale navigation = %v", err)
			}
			answer := async(func() error {
				return c.Call(
					t.Context(),
					"page",
					2,
					"Fetch.continueWithAuth",
					map[string]string{"requestId": "a"},
					nil,
				)
			})
			cmd := p.next(t, "Fetch.continueWithAuth")
			p.ack(t, nav)
			synctest.Wait()
			select {
			case err := <-answer:
				t.Fatalf("The navigation reply completed the answer with %v", err)
			default:
			}
			p.ack(t, cmd)
			if err := <-answer; err != nil {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should fence other mutations when sign-in starts during takeover", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx := t.Context()
			nav := async(func() error { return c.Call(ctx, "page", 1, "Page.navigate", nil, nil) })
			p.next(t, "Page.navigate")
			script := async(func() error { return c.Call(ctx, "page", 1, "Runtime.evaluate", nil, nil) })
			cmd := p.next(t, "Runtime.evaluate")
			fence := async(func() error { return c.FenceTakeover(ctx, 2) })
			synctest.Wait()
			challenge := func(sid, resource string) {
				t.Helper()
				p.send(t, fmt.Sprintf(`{"method":"Fetch.authRequired","sessionId":%q,`+
					`"params":{"resourceType":%q,"requestId":"a"}}`, sid, resource))
				synctest.Wait()
			}
			challenge("other", "Document")
			challenge("page", "Image")
			select {
			case err := <-nav:
				t.Fatalf("An unrelated challenge released the navigation with %v", err)
			default:
			}
			challenge("page", "Document")
			if err := <-nav; !errors.Is(err, ErrControlLost) {
				t.Fatal(err)
			}
			select {
			case err := <-fence:
				t.Fatalf("Takeover ignored the script with %v", err)
			default:
			}
			p.ack(t, cmd)
			if err := <-script; !errors.Is(err, ErrControlLost) {
				t.Fatal(err)
			}
			if err := <-fence; err != nil || c.DriverGeneration() != 1 {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should pause a script fence only until its dialog closes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			ctx := t.Context()
			var replies []<-chan error
			var old []message
			for _, method := range []string{"Runtime.evaluate", "Runtime.callFunctionOn", "Page.navigate"} {
				replies = append(replies, async(func() error { return c.Call(ctx, "page", 1, method, nil, nil) }))
				old = append(old, p.next(t, method))
			}
			p.send(t, `{"method":"Page.javascriptDialogOpening","sessionId":"page"}`)
			synctest.Wait()
			start := time.Now()
			if err := c.FenceTakeover(ctx, 2); err != nil || time.Since(start) != 0 {
				t.Fatalf("Takeover took %v with error %v", time.Since(start), err)
			}
			if err := c.Call(ctx, "page", 2, "Runtime.evaluate", nil, nil); !errors.Is(err, ErrDialogPending) {
				t.Fatalf("Script during the dialog = %v", err)
			}
			answer := async(func() error { return c.Call(ctx, "page", 2, "Page.handleJavaScriptDialog", nil, nil) })
			cmd := p.next(t, "Page.handleJavaScriptDialog")
			p.send(t, `{"method":"Page.javascriptDialogClosed","sessionId":"page"}`)
			p.ack(t, cmd)
			if err := <-answer; err != nil {
				t.Fatal(err)
			}
			fence := async(func() error { return c.FenceTakeover(ctx, 3) })
			synctest.Wait()
			select {
			case err := <-fence:
				t.Fatalf("Takeover ignored a resumed script: %v", err)
			default:
			}
			for i, command := range old {
				p.ack(t, command)
				if err := <-replies[i]; !errors.Is(err, ErrControlLost) {
					t.Fatalf("Old %s reply = %v", command.Method, err)
				}
			}
			if err := <-fence; err != nil || c.DriverGeneration() != 1 {
				t.Fatalf("Takeover after the answer = %v, generation = %d", err, c.DriverGeneration())
			}
		})
	})
	t.Run("Should keep the opener usable when a popup closes before the click reply", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			page := c.NewSession("home")
			ctx := t.Context()
			const mouse = "Input.dispatchMouseEvent"
			click := async(func() error {
				return page.Call(ctx, "popup", 1, mouse, release{Type: "mouseReleased", Button: "left"}, nil)
			})
			up := p.next(t, mouse)
			const read = "Runtime.evaluate"
			title := async(func() error {
				return page.Call(ctx, "home", 0, read, map[string]string{"expression": "document.title"}, nil)
			})
			query := p.next(t, read)
			p.send(t, `{"method":"Target.detachedFromTarget","sessionId":"home","params":{"sessionId":"popup"}}`)
			synctest.Wait()
			select {
			case err := <-click:
				if !errors.Is(err, ErrControlLost) {
					t.Fatalf("Detached click = %v", err)
				}
			default:
				t.Fatal("The detached popup still holds the opener's fence.")
			}
			p.ack(t, query)
			if err := <-title; err != nil {
				t.Fatalf("Opener title read = %v", err)
			}
			if err := page.FenceTakeover(ctx, 2); err != nil || page.DriverGeneration() != 1 {
				t.Fatalf("Opener takeover = %v, generation = %d", err, page.DriverGeneration())
			}
			p.ack(t, up)
			synctest.Wait()
		})
	})
	t.Run("Should retire a popup press without invalidating its opener", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			opener, other := c.NewSession("home"), c.NewSession("live")
			const key = "Input.dispatchKeyEvent"
			press := func(s *Session, sid string) {
				t.Helper()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := async(
					func() error { return s.Call(ctx, sid, 1, key, release{Type: "keyDown", Code: "Enter"}, nil) },
				)
				down := p.next(t, key)
				if sid == "popup" {
					cancel()
					if err := <-done; !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
					return
				}
				p.ack(t, down)
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			press(opener, "popup")
			press(other, "popup")
			press(other, "live")
			p.send(t, `{"method":"Page.javascriptDialogOpening","sessionId":"popup"}`)
			synctest.Wait()
			if err := opener.FenceTakeover(t.Context(), 2); err != nil {
				t.Fatal(err)
			}
			p.send(t, `{"method":"Target.detachedFromTarget","params":{"sessionId":"popup"}}`)
			synctest.Wait()
			if err := opener.FenceTakeover(t.Context(), 3); err != nil || opener.DriverGeneration() != 1 {
				t.Fatalf("Opener takeover = %v, generation = %d", err, opener.DriverGeneration())
			}
			fence := async(func() error { return other.FenceTakeover(t.Context(), 2) })
			up := p.next(t, key)
			if up.SessionID != "live" {
				t.Fatalf("Release sent to %q", up.SessionID)
			}
			p.ack(t, up)
			if err := <-fence; err != nil || other.DriverGeneration() != 1 {
				t.Fatalf("Other takeover = %v, generation = %d", err, other.DriverGeneration())
			}
		})
	})
	testDialogRelease(t)
	t.Run("Should release only dialog metrics and discard missing replies when the page ends", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			life, stop := context.WithCancel(t.Context())
			defer stop()
			late := make(chan bool, 3)
			open := InterruptDisplay(life, func(touch bool) { late <- touch })
			start := time.Now()
			var touch message
			for _, method := range []string{
				"Emulation.setDeviceMetricsOverride",
				"Emulation.clearDeviceMetricsOverride",
				"Emulation.setTouchEmulationEnabled",
			} {
				ctx, cancel := context.WithCancelCause(life)
				done := async(func() error { return c.Call(ctx, "page", 1, method, nil, nil) })
				cmd := p.next(t, method)
				if method == "Emulation.setTouchEmulationEnabled" {
					touch = cmd
				}
				cancel(open)
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("%s cancellation = %v", method, err)
				}
			}
			if err := c.FenceTakeover(life, 2); err != nil || time.Since(start) != 0 {
				t.Fatalf("Takeover after the dialog took %v with error %v", time.Since(start), err)
			}
			p.ack(t, touch)
			synctest.Wait()
			if len(late) != 1 || !<-late {
				t.Fatal("Expected one touch repair after takeover.")
			}
			stop()
			synctest.Wait()
			c.mu.Lock()
			pending := len(c.pending)
			c.mu.Unlock()
			if pending != 0 || len(late) != 0 {
				t.Fatalf("The closed page retained %d requests and %d notifications.", pending, len(late))
			}
		})
	})
	t.Run("Should discard late metrics on a target crash, detach or pipe disconnect", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			const method = "Emulation.setDeviceMetricsOverride"
			for _, sid := range []string{"crashed", "detached", "live"} {
				ctx, cancel := context.WithCancelCause(t.Context())
				done := async(func() error { return c.Call(ctx, sid, 1, method, nil, nil) })
				p.next(t, method)
				cancel(InterruptDisplay(t.Context(), func(bool) { t.Error("A retired page requested a repair.") }))
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
			p.send(t, `{"method":"Inspector.targetCrashed","sessionId":"crashed"}`)
			p.send(t, `{"method":"Target.detachedFromTarget","params":{"sessionId":"detached"}}`)
			synctest.Wait()
			c.mu.Lock()
			var sessions []string
			for _, req := range c.pending {
				sessions = append(sessions, req.session)
			}
			c.mu.Unlock()
			if len(sessions) != 1 || sessions[0] != "live" {
				t.Fatalf("Remaining sessions = %v", sessions)
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			if len(c.pending) != 0 {
				t.Fatal("The closed pipe retained metrics notifications.")
			}
		})
	})
	t.Run("Should fence other mutations and ordinary metrics timeouts through their replies", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			c, p := newPeer(t, MaxFrameSize)
			for _, method := range []string{
				"Emulation.setEmulatedMedia", "Input.insertText", "Page.navigate", "Runtime.evaluate",
				"Emulation.setDeviceMetricsOverride", "Input.dispatchMouseEvent", "Input.dispatchKeyEvent",
			} {
				page := c.NewSession("page")
				ctx, cancel := context.WithCancelCause(t.Context())
				done := async(func() error { return page.Call(ctx, "page", 1, method, nil, nil) })
				cmd := p.next(t, method)
				switch method {
				case "Emulation.setDeviceMetricsOverride", "Input.dispatchMouseEvent":
					cancel(context.DeadlineExceeded)
				case "Input.dispatchKeyEvent":
					cancel(context.Canceled)
				case "Page.navigate":
					cancel(InterruptInput(func(string, map[string]any) bool { return false }))
				default:
					cancel(InterruptDisplay(t.Context(), func(bool) { t.Error("Unexpected metrics repair.") }))
				}
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("%s cancellation = %v", method, err)
				}
				fence := async(func() error { return page.FenceTakeover(t.Context(), 2) })
				synctest.Wait()
				select {
				case err := <-fence:
					t.Fatalf("Takeover finished before the %s reply with error %v", method, err)
				default:
				}
				p.ack(t, cmd)
				if err := <-fence; err != nil || page.DriverGeneration() != 1 {
					t.Fatalf("Takeover after the %s reply = %v", method, err)
				}
			}
		})
	})
	t.Run("Should drain a canceled mutation until Chromium replies", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := async(func() error { return c.Call(ctx, "a", 1, "Runtime.callFunctionOn", nil, nil) })
		m := p.next(t, "Runtime.callFunctionOn")
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		fence := async(func() error { return c.FenceTakeover(t.Context(), 2) })
		p.ack(t, m)
		if err := <-fence; err != nil || c.DriverGeneration() != 1 {
			t.Fatal(err)
		}
	})
	t.Run("Should interrupt an unresponsive renderer and invalidate its generation", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		done := async(func() error { return c.Call(t.Context(), "child", 3, "Runtime.evaluate", nil, nil) })
		p.next(t, "Runtime.evaluate")
		fence := async(func() error { return c.FenceTakeover(t.Context(), 4) })
		m := p.next(t, "Runtime.terminateExecution")
		if m.SessionID != "child" {
			t.Fatal(m)
		}
		p.ack(t, m)
		if err := <-fence; !errors.Is(err, context.DeadlineExceeded) || c.DriverGeneration() != 2 {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, ErrControlLost) {
			t.Fatal(err)
		}
		if err := c.Call(t.Context(), "child", 4, "Page.navigate", nil, nil); !errors.Is(err, ErrControlLost) {
			t.Fatal(err)
		}
	})
}
