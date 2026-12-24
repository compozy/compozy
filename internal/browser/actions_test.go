package browser

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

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
