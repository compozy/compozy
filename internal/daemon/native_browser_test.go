package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/browser"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/builtin"
)

func TestNativeBrowser(t *testing.T) {
	t.Parallel()

	t.Run("Should distinguish refused input from interrupted input in tool errors", func(t *testing.T) {
		t.Parallel()
		for _, effect := range []bool{false, true} {
			id := toolspkg.ToolIDBrowserAct
			failure := &browser.Error{
				Code:                   browser.ErrorCodeOperatorTyping,
				Retryable:              new(!effect),
				EffectMayHaveCommitted: &effect,
			}
			err := core.NativeToolError(id, browserNativeError(id, "execute", failure))
			result := core.ToolErrorResponseForError(err, core.StatusForToolError(err), true).Error
			if result.PartialResult == nil || result.Code != "browser_operator_typing" {
				t.Fatal(result)
			}
			var got browser.Error
			if err := json.Unmarshal(result.PartialResult.Structured, &got); err != nil {
				t.Fatal(err)
			}
			if got.Retryable == nil || *got.Retryable == effect || got.EffectMayHaveCommitted == nil ||
				*got.EffectMayHaveCommitted != effect {
				t.Fatal(got)
			}
		}
	})
	t.Run("Should preserve the cover and both action flags in the partial result", func(t *testing.T) {
		t.Parallel()
		id := toolspkg.ToolIDBrowserAct
		cover := &browser.TargetCover{Ref: "7:112", Role: "dialog", Name: "Preferences"}
		err := core.NativeToolError(
			id,
			browserNativeError(
				id,
				"execute",
				&browser.Error{Code: browser.ErrorCodeStaleRef, Cause: "target_covered", Cover: cover},
			),
		)
		result := core.ToolErrorResponseForError(err, core.StatusForToolError(err), true).Error
		if result.PartialResult == nil || result.Code != "browser_stale_ref" {
			t.Fatal(result)
		}
		var details browser.Error
		if err := json.Unmarshal(result.PartialResult.Structured, &details); err != nil {
			t.Fatal(err)
		}
		if details.Cover == nil || *details.Cover != *cover || details.Cause != "target_covered" ||
			details.Phase != "execute" ||
			details.Retryable == nil ||
			!*details.Retryable ||
			details.EffectMayHaveCommitted == nil ||
			*details.EffectMayHaveCommitted {
			t.Fatal(details)
		}
	})
	t.Run("Should bind browser tools to the scoped service and preserve result fields", func(t *testing.T) {
		t.Parallel()
		m := browser.NewService(&browser.ServiceConfig{})
		defer func() {
			if err := m.Shutdown(t.Context()); err != nil {
				t.Error(err)
			}
		}()
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{Browser: func() core.BrowserService { return m }}}
		scope := toolspkg.Scope{Operator: true, ProfileID: "profile", WorkspaceID: "workspace"}
		req := toolspkg.CallRequest{ToolID: toolspkg.ToolIDBrowserList, Input: json.RawMessage(`{}`)}
		got, err := n.browserCall(t.Context(), scope, req)
		if err != nil {
			t.Fatal(err)
		}
		expected, err := m.Execute(
			t.Context(),
			browser.Actor{
				Kind:        browser.ActorHuman,
				ID:          "operator",
				WorkspaceID: scope.WorkspaceID,
				ProfileID:   scope.ProfileID,
				IsOperator:  true,
			},
			"list",
			"",
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(expected)
		if err != nil || string(got.Structured) != string(raw) || got.Trust != toolspkg.ResultTrustUntrustedModel {
			t.Fatalf("list = %s, %v", got.Structured, err)
		}
		scope.Operator = false
		_, err = n.browserCall(t.Context(), scope, req)
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
			t.Fatalf("anonymous list = %v", err)
		}
	})
	t.Run("Should require exactly one selector for a native close", func(t *testing.T) {
		t.Parallel()
		m := browser.NewService(&browser.ServiceConfig{})
		t.Cleanup(func() {
			if err := m.Shutdown(t.Context()); err != nil {
				t.Error(err)
			}
		})
		n := &daemonNativeTools{deps: &daemonNativeToolsDeps{Browser: func() core.BrowserService { return m }}}
		scope := toolspkg.Scope{Operator: true, ProfileID: "profile", WorkspaceID: "workspace"}
		for _, input := range []string{`{}`, `{"mine":false}`, `{"tab_id":"brw_a","mine":true}`} {
			req := toolspkg.CallRequest{ToolID: toolspkg.ToolIDBrowserClose, Input: json.RawMessage(input)}
			_, err := n.browserCall(t.Context(), scope, req)
			failure, ok := errors.AsType[*browser.Error](err)
			if !ok || failure.Code != browser.ErrorCodeInvalidRequest ||
				failure.Message != "Provide exactly one of tab_id or mine." {
				t.Fatalf("Close with %s = %v", input, err)
			}
		}
		req := toolspkg.CallRequest{ToolID: toolspkg.ToolIDBrowserClose, Input: json.RawMessage(`{"mine":true}`)}
		got, err := n.browserCall(t.Context(), scope, req)
		if err != nil || string(got.Structured) != `{"closed":[],"failed":[]}` {
			t.Fatalf("Close with mine = %s, %v", got.Structured, err)
		}
		req.Input = json.RawMessage(`{"tab_id":"brw_a","mine":false}`)
		_, err = n.browserCall(t.Context(), scope, req)
		if !errors.Is(err, &browser.Error{Code: browser.ErrorCodeTabNotFound}) {
			t.Fatalf("Close with an unknown tab = %v", err)
		}
	})
	t.Run("Should keep check-in observations read-only", func(t *testing.T) {
		t.Parallel()
		want := map[toolspkg.ToolID]toolspkg.RiskClass{
			toolspkg.ToolIDBrowserStatus:         toolspkg.RiskRead,
			toolspkg.ToolIDBrowserOpen:           toolspkg.RiskMutating,
			toolspkg.ToolIDBrowserList:           toolspkg.RiskRead,
			toolspkg.ToolIDBrowserGet:            toolspkg.RiskRead,
			toolspkg.ToolIDBrowserClose:          toolspkg.RiskMutating,
			toolspkg.ToolIDBrowserReopen:         toolspkg.RiskMutating,
			toolspkg.ToolIDBrowserNavigate:       toolspkg.RiskOpenWorld,
			toolspkg.ToolIDBrowserControl:        toolspkg.RiskMutating,
			toolspkg.ToolIDBrowserSnapshot:       toolspkg.RiskRead,
			toolspkg.ToolIDBrowserSaveScreenshot: toolspkg.RiskMutating,
			toolspkg.ToolIDBrowserAct:            toolspkg.RiskOpenWorld,
			toolspkg.ToolIDBrowserWait:           toolspkg.RiskRead,
			toolspkg.ToolIDBrowserLogs:           toolspkg.RiskRead,
			toolspkg.ToolIDBrowserEvaluate:       toolspkg.RiskOpenWorld,
		}
		for _, d := range builtin.NativeDescriptors() {
			risk, ok := want[d.ID]
			if !ok {
				continue
			}
			if d.Risk != risk || d.CheckInWritable() ||
				(toolspkg.AccessOf(d) == toolspkg.AccessRead) != (risk == toolspkg.RiskRead) {
				t.Fatalf("unexpected policy for %s", d.ID)
			}
			delete(want, d.ID)
		}
		if len(want) > 0 {
			t.Fatalf("missing descriptors: %v", want)
		}
	})
}

type browserWaitNativeService struct {
	core.BrowserService
	request browser.WaitRequest
}

func (s *browserWaitNativeService) Execute(_ context.Context, a browser.Actor, op, id string, raw []byte) (any, error) {
	if op != "wait" || id != "brw_test" || a.WorkspaceID != "workspace" {
		return nil, errors.New("incorrect browser wait target")
	}
	if err := json.Unmarshal(raw, &s.request); err != nil {
		return nil, err
	}
	return browser.WaitResult{TabID: id, Matched: false, Condition: "control_available"}, nil
}

func TestBrowserWaitNative(t *testing.T) {
	t.Parallel()
	s := new(browserWaitNativeService)
	n := &daemonNativeTools{deps: &daemonNativeToolsDeps{Browser: func() core.BrowserService { return s }}}
	scope := toolspkg.Scope{Operator: true, ProfileID: "profile", WorkspaceID: "workspace"}
	req := toolspkg.CallRequest{ToolID: toolspkg.ToolIDBrowserWait,
		Input: json.RawMessage(`{"tab_id":"brw_test","control_available":true,"timeout_ms":25}`)}
	got, err := n.browserCall(t.Context(), scope, req)
	if err != nil || !s.request.ControlAvailable || s.request.TimeoutMS != 25 {
		t.Fatalf("Wait call = %+v, error = %v", s.request, err)
	}
	var result map[string]any
	if err := json.Unmarshal(
		got.Structured,
		&result,
	); err != nil || result["matched"] != false ||
		result["condition"] != "control_available" {
		t.Fatalf("Wait result = %s, error = %v", got.Structured, err)
	}
}
