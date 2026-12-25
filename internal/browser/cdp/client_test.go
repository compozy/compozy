package cdp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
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
	t.Run("Should answer the commands of a target that went away and keep the others", func(t *testing.T) {
		t.Parallel()
		for _, end := range []string{
			`{"method":"Target.detachedFromTarget","sessionId":"root","params":{"sessionId":"child"}}`,
			`{"id":%d,"error":{"code":-32001,"message":"Session with given id not found."}}`,
		} {
			c, p := newPeer(t, MaxFrameSize)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			t.Cleanup(cancel)
			child := async(func() error { return c.Call(ctx, "child", 0, "Fetch.enable", nil, nil) })
			m := p.next(t, "Fetch.enable")
			live := async(func() error { return c.Call(ctx, "live", 0, "Page.enable", nil, nil) })
			other := p.next(t, "Page.enable")
			if m.SessionID != "child" || other.SessionID != "live" {
				t.Fatal("The commands reached the wrong sessions.")
			}
			if strings.Contains(end, "%d") {
				end = fmt.Sprintf(end, m.ID)
			}
			p.send(t, end)
			if err := <-child; !errors.Is(err, ErrTargetDetached) || !errors.Is(err, os.ErrClosed) {
				t.Fatalf("Detached command = %v", err)
			}
			p.ack(t, other)
			if err := <-live; err != nil {
				t.Fatalf("Command of the live target = %v", err)
			}
		}
	})
	t.Run(
		"Should refuse renderer commands after a crash until a navigation starts another renderer",
		func(t *testing.T) {
			t.Parallel()
			c, p := newPeer(t, MaxFrameSize)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			events, err := c.SubscribeEvents(ctx)
			if err != nil {
				t.Fatal(err)
			}
			const script = "Runtime.evaluate"
			run := func(method string) <-chan error {
				return async(func() error { return c.Call(ctx, "page", 0, method, nil, nil) })
			}
			pending := run(script)
			p.next(t, script)
			p.send(t, `{"sessionId":"page","method":"Inspector.targetCrashed"}`)
			if err := <-pending; !errors.Is(err, ErrTargetCrashed) {
				t.Fatalf("Pending command of the stopped renderer = %v", err)
			}
			for _, method := range []string{script, "Page.getFrameTree"} {
				if err := <-run(method); !errors.Is(err, ErrTargetCrashed) {
					t.Fatalf("%s after the crash = %v", method, err)
				}
			}
			if err := c.FenceTakeover(ctx, 1); err != nil {
				t.Fatalf("The stopped renderer still holds the page: %v", err)
			}
			pass := func(method string) {
				t.Helper()
				done := run(method)
				p.ack(t, p.next(t, method))
				if err := <-done; err != nil {
					t.Fatalf("%s = %v", method, err)
				}
			}
			pass("Page.getNavigationHistory")
			pass("Page.navigate")
			pass(script)
			p.send(t, `{"sessionId":"page","method":"Inspector.targetCrashed"}`)
			p.send(t, `{"sessionId":"page","method":"Inspector.targetReloadedAfterCrash"}`)
			for e := range events {
				if e.Method == "Inspector.targetReloadedAfterCrash" {
					break
				}
			}
			pass(script)
		},
	)
	t.Run("Should fail only the command whose reply is above the limit", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, 4096)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		const evaluate = "Runtime.evaluate"
		run := func(result any) error {
			done := async(func() error { return c.Call(ctx, "page", 1, evaluate, nil, result) })
			value, err := json.Marshal(
				map[string]any{"list": []int{1, 2}, "text": strings.Repeat(`}],"result":`, 1000)},
			)
			if err != nil {
				t.Fatal(err)
			}
			p.send(t, fmt.Sprintf(`{"id":%d,"result":{"value":%s},"sessionId":"page"}`, p.next(t, evaluate).ID, value))
			return <-done
		}
		var result struct{ Value any }
		if err := run(&result); !errors.Is(err, ErrFrameTooLarge) {
			t.Fatalf("Large reply = %v", err)
		}
		if err := run(nil); err != nil {
			t.Fatalf("Command without a result = %v", err)
		}
		done := async(func() error { return c.Call(ctx, "other", 0, "Page.enable", nil, nil) })
		p.ack(t, p.next(t, "Page.enable"))
		if err := <-done; err != nil {
			t.Fatalf("Command of another tab = %v", err)
		}
	})
	t.Run("Should deliver an event above the limit without the end of its long texts", func(t *testing.T) {
		t.Parallel()
		c, p := newPeer(t, 4096)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		events, err := c.SubscribeEvents(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for encoded, text := range map[string]string{
			"x": "x", `\"`: `"`, `\\`: `\`, `\u00e9`: "é", "€": "€", `{\"result\":[`: `{"result":[`,
		} {
			p.send(t, fmt.Sprintf(
				`{"method":"Fetch.requestPaused","params":{"request":{"postData":"%s","url":"https://example.test/"},`+
					`"requestId":"held"},"sessionId":"page"}`, strings.Repeat(encoded, 5000)))
			select {
			case e := <-events:
				var paused struct {
					RequestID string
					Request   struct{ PostData, URL string }
				}
				if err := json.Unmarshal(e.Params, &paused); err != nil {
					t.Fatal(err)
				}
				body := paused.Request.PostData
				if e.SessionID != "page" || paused.RequestID != "held" ||
					paused.Request.URL != "https://example.test/" {
					t.Fatalf("The event lost its request: %s %+v", e.SessionID, paused)
				}
				if len(body) >= 4096 || body == "" || !strings.HasPrefix(strings.Repeat(text, 5000), body) {
					t.Fatalf("%s: the text is not a short prefix: %q", encoded, body)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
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
