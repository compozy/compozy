package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

type peer struct {
	net.Conn
	reader *bufio.Reader
}

func newPeer(t *testing.T, limit int) (*Client, *peer) {
	t.Helper()
	a, b := net.Pipe()
	c := newClient(a, limit)
	t.Cleanup(func() {
		if err := errors.Join(c.Close(), b.Close()); err != nil {
			t.Errorf("close pipe: %v", err)
		}
	})
	if err := b.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	return c, &peer{b, bufio.NewReader(b)}
}

func (p *peer) next(t *testing.T, method string) message {
	t.Helper()
	frame, err := p.reader.ReadBytes(0)
	if err != nil {
		t.Fatal(err)
	}
	var m message
	if err := json.Unmarshal(frame[:len(frame)-1], &m); err != nil || m.Method != method {
		t.Fatalf("method = %s, want %s, err = %v", m.Method, method, err)
	}
	return m
}

func (p *peer) send(t *testing.T, frame string) {
	t.Helper()
	if _, err := io.WriteString(p, frame+"\x00"); err != nil {
		t.Fatal(err)
	}
}

func (p *peer) ack(t *testing.T, m message) {
	t.Helper()
	p.send(t, fmt.Sprintf(`{"id":%d,"sessionId":%q,"result":{}}`, m.ID, m.SessionID))
}

func async(f func() error) <-chan error {
	result := make(chan error, 1)
	go func() { result <- f() }()
	return result
}

func TestPipe(t *testing.T) {
	t.Run("Should resume a guarded popup before its renderer replies to the identity command", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		done := async(func() error {
			return c.ResumeWithUserAgent(ctx, "child", map[string]any{"userAgent": "Chromium"})
		})
		override := p.next(t, "Emulation.setUserAgentOverride")
		resume := p.next(t, "Runtime.runIfWaitingForDebugger")
		if override.SessionID != "child" || resume.SessionID != "child" {
			t.Fatal(override, resume)
		}
		p.ack(t, resume)
		p.ack(t, override)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should replace only the matching picture and preserve ordered guard events", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		ordered, err := c.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		latest, err := c.SubscribeLatest(ctx, "root", ScreencastFrameEvent)
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 3; i++ {
			p.send(t, fmt.Sprintf(`{"sessionId":"root","method":"Page.screencastFrame","params":{"n":%d}}`, i))
		}
		p.send(t, `{"sessionId":"child","method":"Page.screencastFrame"}`)
		p.send(t, `{"sessionId":"root","method":"Fetch.requestPaused"}`)
		select {
		case got := <-ordered:
			if got.Method != "Fetch.requestPaused" || got.Order != 5 || c.EventOrder() != 5 || len(latest) != 1 {
				t.Fatalf("Ordered event = %v, pictures = %d", got, len(latest))
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if e := <-latest; e.SessionID != "root" || e.Order != 3 || string(e.Params) != `{"n":3}` {
			t.Fatalf("Picture = %v", e)
		}
		cancel()
		if _, ok := <-latest; ok {
			t.Fatal("Subscription survived cancellation.")
		}
	})
	t.Run(
		"Should cancel the guarded child's first request before close in either debugger reply order",
		func(t *testing.T) {
			t.Parallel()
			for _, first := range []string{"pause", "reply", "detach"} {
				c, p := newPeer(t, MaxFrameSize)
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				t.Cleanup(cancel)
				events, err := c.SubscribeEvents(ctx)
				if err != nil {
					t.Fatal(err)
				}
				done := async(func() error { return c.ReleaseForClose(ctx, "child") })
				release := p.next(t, "Runtime.runIfWaitingForDebugger")
				if first == "reply" {
					p.ack(t, release)
				}
				p.send(t, `{"method":"Fetch.requestPaused","sessionId":"other","params":{"requestId":"unrelated"}}`)
				select {
				case <-events:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				select {
				case <-done:
					t.Fatal("An unrelated target released the child.")
				default:
				}
				if first == "detach" {
					p.send(
						t,
						`{"method":"Target.detachedFromTarget","sessionId":"root","params":{"sessionId":"child"}}`,
					)
				} else {
					p.send(t, `{"method":"Fetch.requestPaused","sessionId":"child","params":{"requestId":"held"}}`)
					block := p.next(t, "Fetch.failRequest")
					var params struct{ RequestID, ErrorReason string }
					if err := json.Unmarshal(block.Params, &params); err != nil {
						t.Fatal(err)
					}
					if block.SessionID != "child" || params.RequestID != "held" ||
						params.ErrorReason != "BlockedByClient" {
						t.Fatalf("Wrong cancellation after %s: %s %+v", first, block.SessionID, params)
					}
					p.ack(t, block)
				}
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				if first != "reply" {
					p.ack(t, release)
				}
				closePage := async(func() error { return c.Call(ctx, "", 0, "Target.closeTarget", nil, nil) })
				p.ack(t, p.next(t, "Target.closeTarget"))
				if err := <-closePage; err != nil {
					t.Fatal(err)
				}
			}
		},
	)
	t.Run("Should match replies by ID and session and fan events to both subscribers", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		a, err := c.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		b, err := c.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		done := async(func() error { return c.SetAutoAttach(ctx, "child") })
		m := p.next(t, "Target.setAutoAttach")
		var flags map[string]bool
		if err := json.Unmarshal(
			m.Params,
			&flags,
		); err != nil || !flags["autoAttach"] || !flags["flatten"] || !flags["waitForDebuggerOnStart"] ||
			m.SessionID != "child" {
			t.Fatalf("auto attach = %+v, err = %v", m, err)
		}
		p.send(t, fmt.Sprintf(`{"sessionId":"other","id":%d,"error":{"code":-1}}`, m.ID))
		p.send(t, `{"sessionId":"child","method":"Page.loadEventFired","params":{}}`)
		p.ack(t, m)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		for _, ch := range []<-chan Event{a, b} {
			select {
			case e := <-ch:
				if e.SessionID != "child" || e.Method != "Page.loadEventFired" {
					t.Fatal(e)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	})
	t.Run("Should keep the failed command and code without Chromium page data", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		done := async(func() error { return c.Call(ctx, "child", 0, "Page.enable", nil, nil) })
		m := p.next(t, "Page.enable")
		p.send(t, fmt.Sprintf(
			`{"id":%d,"sessionId":"child","error":{"code":-1,"message":"https://example.org/private"}}`, m.ID))
		err, ok := errors.AsType[*CommandError](<-done)
		if !ok || err.Error() != "CDP Page.enable failed with code -1" {
			t.Fatal("The command error lost the method or code, or exposed page data.")
		}
	})
	t.Run("Should retry only the inactive page refusal through the same fence", func(t *testing.T) {
		t.Parallel()
		const inactive = "Not attached to an active page"
		const method = "Page.stopLoading"
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		call := func(work context.Context) error { return c.Call(work, "page", 1, method, nil, nil) }
		refuse := func(code int, message string) {
			t.Helper()
			m := p.next(t, method)
			p.send(t, fmt.Sprintf(
				`{"id":%d,"sessionId":"page","error":{"code":%d,"message":%q}}`, m.ID, code, message))
		}
		done := async(func() error { return CallOnActivePage(ctx, call, nil) })
		refuse(-32000, inactive)
		p.ack(t, p.next(t, method))
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			code    int
			message string
		}{{-32000, inactive + "."}, {-32602, inactive}} {
			done = async(func() error { return CallOnActivePage(ctx, call, nil) })
			refuse(tc.code, tc.message)
			want := fmt.Sprintf("CDP %s failed with code %d", method, tc.code)
			if err := <-done; err == nil || err.Error() != want {
				t.Fatalf("Unexpected command error: %v", err)
			}
		}
		done = async(func() error {
			return CallOnActivePage(ctx, call, func() error { return c.FenceTakeover(ctx, 2) })
		})
		refuse(-32000, inactive)
		if err := <-done; !errors.Is(err, ErrControlLost) {
			t.Fatalf("The retry bypassed the fence: %v", err)
		}
	})
	t.Run("Should bound inactive page retries by both deadlines", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			call := func(context.Context) error { return ErrInactivePage }
			start := time.Now()
			err := CallOnActivePage(t.Context(), call, nil)
			if !errors.Is(err, ErrInactivePage) || time.Since(start) != 2*time.Second {
				t.Fatalf("Inactive page limit: %v after %v", err, time.Since(start))
			}
			refusal := &CommandError{method: "Page.stopLoading", code: -32000, inactivePage: true}
			first := true
			err = CallOnActivePage(t.Context(), func(work context.Context) error {
				if first {
					first = false
					return refusal
				}
				<-work.Done()
				return work.Err()
			}, nil)
			if err != refusal {
				t.Fatalf("The retry deadline replaced the command error: %v", err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			defer cancel()
			if err := CallOnActivePage(ctx, call, nil); !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		})
	})
	t.Run("Should distinguish a canceled Fetch request from other command errors", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, MaxFrameSize)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		const gone = "Invalid InterceptionId."
		for _, tc := range []struct {
			method, message string
			code            int
			canceled        bool
		}{
			{"Fetch.continueRequest", gone, -32602, true},
			{"Fetch.failRequest", gone, -32602, true},
			{"Fetch.continueRequest", "authChallengeResponse required.", -32602, false},
			{"Fetch.continueRequest", "Invalid InterceptionId", -32602, false},
			{"Fetch.continueRequest", gone, -32000, false},
			{"Fetch.enable", gone, -32602, false},
		} {
			done := async(func() error { return c.Call(ctx, "", 0, tc.method, nil, nil) })
			m := p.next(t, tc.method)
			p.send(t, fmt.Sprintf(`{"id":%d,"error":{"code":%d,"message":%q}}`, m.ID, tc.code, tc.message))
			err := <-done
			if err == nil || IsCanceledFetchReply(err) != tc.canceled {
				t.Fatalf("Unexpected classification for %s, %d, %q: %v", tc.method, tc.code, tc.message, err)
			}
		}
	})
	t.Run("Should reject large requests and disconnect on oversized events", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, 16)
		if err := c.Call(t.Context(), "", 0, "Page.enable", nil, nil); !errors.Is(err, ErrFrameTooLarge) {
			t.Fatal(err)
		}
		p.send(t, `{"method":"Page.loadEventFired"}`)
		select {
		case <-c.Done():
			if !errors.Is(c.err, ErrFrameTooLarge) {
				t.Fatal(c.err)
			}
		case <-time.After(time.Second):
			t.Fatal("pipe did not close")
		}
	})
}

func TestFenceTakeover(t *testing.T) {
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
		other := async(func() error { return c.NewSession().Call(ctx, "other", 1, "Page.navigate", nil, nil) })
		p.ack(t, p.next(t, "Page.navigate"))
		if err := <-other; err != nil {
			t.Fatal(err)
		}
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
			page := c.NewSession()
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
			opener, other := c.NewSession(), c.NewSession()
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
			p.next(t, method)
			fence := async(func() error { return c.FenceTakeover(t.Context(), 2) })
			synctest.Wait()
			read := c.Call(t.Context(), "page", 0, "Runtime.evaluate", nil, nil)
			p.ack(t, p.next(t, method))
			p.ack(t, p.next(t, "Runtime.terminateExecution"))
			if err := <-fence; !errors.Is(err, context.DeadlineExceeded) || c.DriverGeneration() != 2 {
				t.Fatalf("Takeover = %v, generation = %d", err, c.DriverGeneration())
			}
			if _, ok := WaitForTakeover(t.Context(), read); ok || !errors.Is(read, ErrControlLost) {
				t.Fatalf("The invalid session allowed a background read to retry: %v", read)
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
				page := c.NewSession()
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
