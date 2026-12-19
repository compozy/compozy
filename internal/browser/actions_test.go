package browser

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateActRequest(t *testing.T) {
	t.Parallel()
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
