package browser

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
	"github.com/compozy/compozy/internal/browser/driver/headless"
)

func TestValidateActRequest(t *testing.T) {
	t.Parallel()
	t.Run("Should send complete key pairs and warn about unknown names", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, code string
			virtual    int
		}{
			{"Tab", "Tab", 9}, {"Escape", "Escape", 27}, {"ArrowDown", "ArrowDown", 40}, {"Backspace", "Backspace", 8}, {"Delete", "Delete", 46}, {"F5", "F5", 116}, {"F13", "F13", 124}, {"Shift", "ShiftLeft", 16}, {"a", "KeyA", 65}, {"Esc", "", 0},
		} {
			var events []string
			requireOK(t, pressKey(ActRequest{Key: tc.name}, 0, func(method string, raw any) error {
				p := raw.(map[string]any)
				if method != cdpDispatchKeyEvent || p[fieldKey] != tc.name {
					t.Fatal(p)
				}
				if tc.virtual > 0 && (p["windowsVirtualKeyCode"] != tc.virtual || p["code"] != tc.code) {
					t.Fatal(p)
				}
				events = append(events, p[fieldType].(string))
				return nil
			}))
			if len(events) != 2 || events[0] != cdpKeyDown || events[1] != cdpKeyUp ||
				(streamInput{Key: tc.name}).virtualKey() != tc.virtual {
				t.Fatal(tc.name, events)
			}
			if warning := keyWarning(tc.name); (tc.name == "Esc") != strings.Contains(warning, "Escape") {
				t.Fatal(tc.name, warning)
			}
		}
	})
	t.Run("Should accept only the fields for the selected action", func(t *testing.T) {
		t.Parallel()
		zero, one, minZoom, maxZoom, over := 0.0, 1.0, 0.25, 5.0, 5.01
		empty := ""
		cases := []ActRequest{
			{
				Action: "click",
				Ref:    "1:1",
			},
			{Action: "double_click", X: &zero, Y: &one},
			{Action: "hover", Selector: "button"},
			{
				Action:   "fill",
				Selector: "#email",
				Text:     &empty,
			},
			{Action: "fill", Ref: "1:2", SecretRef: "vault:browser/login"},
			{Action: "type", Ref: "1:3", Text: &empty},
			{Action: "select", Ref: "1:4", Values: []string{"a"}},
			{
				Action:    "drag",
				SourceRef: "1:5",
				TargetRef: "1:6",
			},
			{Action: "press", Key: "Enter", Modifiers: []string{"Control"}},
			{Action: "scroll", DeltaY: &one},
			{Action: "resize", Viewport: &Viewport{Width: 1024, Height: 768}},
			{
				Action:      "set_appearance",
				ColorScheme: "dark",
			},
			{Action: "set_appearance", Zoom: &minZoom},
			{Action: "set_appearance", ColorScheme: "system", Zoom: &maxZoom},
			{Action: "upload", ChooserID: "fc", Paths: []string{"file"}},
			{Action: "dialog", Dialog: &DialogResponse{}},
		}
		for _, req := range cases {
			if err := ValidateActRequest(req); err != nil {
				t.Fatalf("%s: %v", req.Action, err)
			}
			if req.Action == "dialog" {
				req.Ref = "1:1"
			} else {
				req.Dialog = &DialogResponse{}
			}
			requireCode(t, ValidateActRequest(req), ErrorCodeInvalidRequest)
		}
		for _, req := range []ActRequest{
			{Action: "scroll", DeltaY: &one, Modifiers: []string{}},
			{Action: "click", X: &zero},
			{Action: "set_appearance"},
			{Action: "set_appearance", Zoom: &zero},
			{Action: "set_appearance", Zoom: &over},
			{Action: "set_appearance", Zoom: &one, ColorScheme: "invalid"},
			{Action: "click", Selector: "a", Ref: "1:2"},
			{Action: "fill", Text: &empty, Ref: "1:1", SecretRef: "vault:browser/a"}, {Action: "unknown"},
		} {
			requireCode(t, ValidateActRequest(req), ErrorCodeInvalidRequest)
		}
	})
	t.Run("Should reject extraneous fields even at their zero values", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{
			`{"action":"click","ref":"1:1","key":""}`,
			`{"action":"press","key":"Enter","x":null}`,
			`{"action":"hover","ref":"1:1","unknown":false}`,
		} {
			var req ActRequest
			requireCode(t, json.Unmarshal([]byte(raw), &req), ErrorCodeInvalidRequest)
		}
	})
}

func TestEvaluate(t *testing.T) {
	t.Parallel()
	t.Run("Should return the redacted script error and its position within one KiB", func(t *testing.T) {
		t.Parallel()
		values := new(RedactedValues)
		values.Register("private")
		driver := mockPage{call: func(_ context.Context, _ string, _ uint64, _ string, _, result any) error {
			raw := `{"exceptionDetails":{"lineNumber":0,"columnNumber":29,"exception":{"description":"TypeError: private ` + strings.Repeat(
				"x",
				5120,
			) + `"}}}`
			return json.Unmarshal([]byte(raw), result)
		}}
		_, err := Evaluate(
			t.Context(),
			driver,
			1,
			EvaluateRequest{Expression: "document.missing.click()"},
			false,
			values,
		)
		requireCode(t, err, ErrorCodeInvalidRequest)
		e := err.(*Error)
		if len(e.Message) > 1024 || !strings.HasPrefix(e.Message, "TypeError: [redacted]") ||
			!strings.HasSuffix(e.Message, "at line 1, column 30") {
			t.Fatal(e)
		}
	})
	t.Run("Should apply both byte limits and deny tainted evaluation before dispatch", func(t *testing.T) {
		t.Parallel()
		req := EvaluateRequest{Expression: strings.Repeat("a", 65536)}
		requireOK(t, ValidateEvaluateRequest(req, false))
		_, err := Evaluate(t.Context(), nil, 1, req, true, nil)
		requireCode(t, err, ErrorCodeTabTaintedEvaluateDenied)
		req.Expression += "a"
		requireCode(t, ValidateEvaluateRequest(req, false), ErrorCodeResultTooLarge)
		_, err = ScrubEvaluateResult(json.RawMessage(req.Expression), nil)
		requireCode(t, err, ErrorCodeResultTooLarge)
		driver := mockPage{call: func(context.Context, string, uint64, string, any, any) error {
			return cdp.ErrFrameTooLarge
		}}
		_, err = Evaluate(t.Context(), driver, 1, EvaluateRequest{Expression: "document.body.outerHTML"}, false, nil)
		requireCode(t, err, ErrorCodeResultTooLarge)
	})
	t.Run("Should retry top level await only after a syntax error and redact nested results", func(t *testing.T) {
		t.Parallel()
		calls := 0
		driver := mockPage{
			call: func(_ context.Context, _ string, epoch uint64, method string, params, result any) error {
				calls++
				p := params.(map[string]any)
				if method != "Runtime.evaluate" || epoch != 9 || p["returnByValue"] != true {
					t.Fatal(p)
				}
				if calls == 1 {
					return json.Unmarshal(
						[]byte(
							`{"exceptionDetails":{"exception":{"className":"SyntaxError",`+
								`"description":"await is only valid in async functions"}}}`,
						),
						result,
					)
				}
				if p["replMode"] != true || p["awaitPromise"] != true {
					t.Fatal(p)
				}
				return json.Unmarshal([]byte(`{"result":{"value":{"nested":["private"],"n":1234}}}`), result)
			},
		}
		values := &RedactedValues{}
		values.Register("private")
		raw, err := Evaluate(t.Context(), driver, 9, EvaluateRequest{Expression: "await f()"}, false, values)
		requireOK(t, err)
		if calls != 2 || string(raw) != `{"n":1234,"nested":["[redacted]"]}` {
			t.Fatal(calls, string(raw))
		}
	})
	t.Run("Should terminate a timed out evaluation without replaying the expression", func(t *testing.T) {
		t.Parallel()
		var methods []string
		driver := mockPage{call: func(ctx context.Context, _ string, _ uint64, method string, _, _ any) error {
			methods = append(methods, method)
			if method == "Runtime.evaluate" {
				return context.DeadlineExceeded
			}
			return ctx.Err()
		}}
		_, err := Evaluate(t.Context(), driver, 8, EvaluateRequest{Expression: "work()"}, false, nil)
		requireCode(t, err, ErrorCodeTimeout)
		if strings.Join(methods, ",") != "Runtime.evaluate,Runtime.terminateExecution" {
			t.Fatal(methods)
		}
	})
}

type pointerTestPage struct {
	servicePage
	events chan PointerEvent
}

func (p *pointerTestPage) NotifyPointer(ctx context.Context, event PointerEvent) error {
	select {
	case p.events <- event:
		return context.DeadlineExceeded
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestBrowserPointer(t *testing.T) {
	t.Parallel()
	t.Run("Should dispatch input while pointer delivery blocks or fails", func(t *testing.T) {
		t.Parallel()
		m, agent, _, _ := loginService(t)
		page := &pointerTestPage{events: make(chan PointerEvent)}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		view, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		x, y := 0.0, 32.5
		for _, req := range []ActRequest{
			{Action: actionHover, X: &x, Y: &y},
			{Action: actionClick, X: &x, Y: &y},
			{Action: actionDoubleClick, X: &x, Y: &y},
			{Action: actionScroll, DeltaY: &y, X: &x, Y: &y},
		} {
			result, err := m.Act(ctx, agent, view.TabID, req)
			requireOK(t, err)
			want := PointerEvent{X: x, Y: y, Action: req.Action, Owner: agent.OwnerKey(), Epoch: result.Epoch}
			select {
			case got := <-page.events:
				got.document = 0
				if got != want || !result.OK {
					t.Fatalf("Pointer = %+v, want %+v, action = %+v", got, want, result)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	})
	t.Run("Should drop a queued position when the page opens another document", func(t *testing.T) {
		t.Parallel()
		m, agent, _, _ := loginService(t)
		page := &pointerTestPage{events: make(chan PointerEvent)}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		view, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, agent, view.TabID)
		requireOK(t, err)
		hover := func(x float64) {
			_, err := m.Act(ctx, agent, view.TabID, ActRequest{Action: actionHover, X: &x, Y: &x})
			requireOK(t, err)
		}
		// The first delivery can block before the navigation. The second position waits in the queue.
		hover(1)
		hover(2)
		tab.mu.Lock()
		tab.nav.document++
		tab.mu.Unlock()
		hover(3)
		for x := 0.0; x != 3; {
			select {
			case event := <-page.events:
				if x = event.X; x == 2 {
					t.Fatal("The viewer received a position from the previous document.")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	})
	t.Run("Should show both endpoints of a drag in the viewer", func(t *testing.T) {
		t.Parallel()
		agent := Actor{Kind: ActorAgent, ID: "review"}
		control := NewSessionControl(&servicePage{})
		t.Cleanup(control.Close)
		refs := control.Refs()
		requireOK(t, refs.Publish(refs.Begin(agent), map[int]NodeRef{1: {BackendNodeID: 1}, 2: {BackendNodeID: 2}}))
		page := mockPage{call: func(_ context.Context, _ string, _ uint64, method string, params, out any) error {
			switch method {
			case "DOM.getBoxModel":
				x := float64(params.(map[string]int64)[fieldBackendNodeID]) * 10
				out.(*struct{ Model nodeQuads }).Model.Content = []float64{x, 0, x + 4, 0, x + 4, 8, x, 8}
			case "DOM.getNodeForLocation":
				out.(*NodeRef).BackendNodeID = int64(params.(map[string]int)["x"] / 10)
			}
			return nil
		}}
		tab := &liveTab{control: control, driver: page, pointers: make(chan PointerEvent, 3)}
		requireOK(t, tab.act(t.Context(), agent, 1, ActRequest{Action: actionDrag, SourceRef: "1:1", TargetRef: "1:2"}))
		if len(tab.pointers) != 2 {
			t.Fatalf("Got %d positions", len(tab.pointers))
		}
		for _, x := range []float64{12, 22} {
			if got := <-tab.pointers; got.Action != actionDrag || got.X != x || got.Y != 4 {
				t.Fatalf("Drag position = %+v", got)
			}
		}
	})
	t.Run("Should omit operator input and a scroll without a position", func(t *testing.T) {
		t.Parallel()
		tab := &liveTab{pointers: make(chan PointerEvent, 1), driver: &servicePage{}}
		x, y := 1.0, 2.0
		requireOK(t, tab.act(t.Context(), Actor{Kind: ActorHuman}, 1, ActRequest{Action: actionHover, X: &x, Y: &y}))
		requireOK(t, tab.act(t.Context(), Actor{Kind: ActorAgent}, 1, ActRequest{Action: actionScroll, DeltaY: &y}))
		if len(tab.pointers) != 0 {
			t.Fatal("Unexpected pointer")
		}
	})
}

type findTestPage struct {
	servicePage
	replies []FindResult
}

func (p *findTestPage) Call(ctx context.Context, sid string, epoch uint64, method string, input, result any) error {
	if method == cdpCreateWorld {
		return json.Unmarshal([]byte(`{"executionContextId":5}`), result)
	}
	if method != cdpCallFunctionOn {
		return p.servicePage.Call(ctx, sid, epoch, method, input, result)
	}
	reply := result.(*evaluateReply)
	value, err := json.Marshal(p.replies[0])
	reply.Result.Value = value
	p.replies = p.replies[1:]
	return err
}

func TestBrowserFind(t *testing.T) {
	t.Parallel()
	t.Run("Should bound the query and preserve the control owner and journal", func(t *testing.T) {
		t.Parallel()
		m, agent, a, _ := loginService(t)
		page := &findTestPage{replies: []FindResult{{Count: 2, ActiveIndex: 1}, {Count: 2, ActiveIndex: 2}, {}, {}}}
		m.cfg.OpenPage = func(context.Context, headless.Profile) (PageDriver, error) { return page, nil }
		ctx := t.Context()
		view, err := m.Open(ctx, agent, OpenRequest{})
		requireOK(t, err)
		tab, err := m.lookup(ctx, a, view.TabID)
		requireOK(t, err)
		requireOK(t, tab.control.Take(ctx, agent))
		before := tab.control.Observe()
		journal := &serviceJournal{}
		m.cfg.Journal = journal
		page.resetMethods()
		for _, tc := range []struct {
			req  FindRequest
			want FindResult
		}{
			{FindRequest{Query: "test", Direction: "forward"}, FindResult{Count: 2, ActiveIndex: 1}},
			{FindRequest{Query: "test", Direction: "reverse"}, FindResult{Count: 2, ActiveIndex: 2}},
			{FindRequest{Query: "absent"}, FindResult{}},
			{FindRequest{Direction: "close"}, FindResult{}},
		} {
			got, err := m.Find(ctx, a, tab.id, tc.req)
			requireOK(t, err)
			if got != tc.want {
				t.Fatalf("Find = %+v, want %+v", got, tc.want)
			}
		}
		_, err = m.Find(ctx, a, tab.id, FindRequest{Query: strings.Repeat("x", 257)})
		requireCode(t, err, ErrorCodeInvalidRequest)
		tab.mu.Lock()
		tab.info.VaultTainted = true
		tab.mu.Unlock()
		_, err = m.Find(ctx, a, tab.id, FindRequest{Query: "protected"})
		requireCode(t, err, ErrorCodePermissionDenied)
		if after := tab.control.Observe(); after.Owner != before.Owner || after.Epoch != before.Epoch ||
			len(journal.operations) != 0 {
			t.Fatalf("Find changed ownership or wrote to the journal: %+v, %v", after, journal.operations)
		}
		for _, method := range page.recordedMethods() {
			if method == cdpEvaluate {
				t.Fatal("Find used page evaluation.")
			}
		}
	})
}
