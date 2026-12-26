package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/subprocess"
)

type browserHostStub struct {
	actor     browser.Actor
	operation string
	tab       string
	body      json.RawMessage
}

func (s *browserHostStub) Execute(_ context.Context, a browser.Actor, op, tab string, body []byte) (any, error) {
	s.actor = a
	s.operation = op
	s.tab, s.body = tab, body
	return browser.TabSnapshot{TabID: "brw_test"}, nil
}

func TestBrowserHostAPI(t *testing.T) {
	t.Run("Should scope tab selectors to the extension and retain an explicit workspace home", func(t *testing.T) {
		t.Parallel()
		checker := &CapabilityChecker{}
		checker.Register("fixture", SourceUser, &Manifest{Permissions: PermissionsConfig{
			Requires: []string{"browser/list", "browser/close", "browser/reopen"},
		}})
		service := new(browserHostStub)
		h := NewHostAPIHandler(nil, nil, nil, WithHostAPICapabilityChecker(checker),
			WithHostAPIBrowser(func() HostAPIBrowser { return service }))
		for _, tc := range []struct{ op, tab, fields string }{
			{"list", "", `{"closed":true,"creator_session_id":"child","group":"agent:child","mine":true,"session_id":"","state":"asleep"}`},
			{"close", "", `{"mine":true}`},
			{"close", "brw_test", `{}`},
			{"reopen", "brw_test", `{}`},
		} {
			params := map[string]any{}
			if err := json.Unmarshal([]byte(tc.fields), &params); err != nil {
				t.Fatal(err)
			}
			params["workspace_id"] = "ws"
			if tc.tab != "" {
				params["tab_id"] = tc.tab
			}
			raw, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			_, err = h.Handle(t.Context(), "fixture", "browser/"+tc.op, raw)
			if err != nil || service.actor.Kind != browser.ActorExtension || service.actor.ID != "fixture" ||
				service.actor.WorkspaceID != "ws" || service.operation != tc.op || service.tab != tc.tab ||
				string(service.body) != tc.fields {
				t.Fatalf("browser/%s = %+v, %s, %v", tc.op, service, service.body, err)
			}
		}
		areas, err := DeriveConsentAreas([]string{"browser/reopen"})
		if err != nil || len(areas) != 1 || areas[0].Area != "browser" || areas[0].Access != "write" {
			t.Fatalf("Reopen permission = %+v, %v", areas, err)
		}
	})
	t.Run("Should list browser profiles only without a workspace selector", func(t *testing.T) {
		t.Parallel()
		checker := &CapabilityChecker{}
		checker.Register(
			"fixture",
			SourceUser,
			&Manifest{Permissions: PermissionsConfig{Requires: []string{"browser/profiles/list"}}},
		)
		for _, raw := range []string{"{}", `{"workspace_id":"ws"}`} {
			service := new(browserHostStub)
			h := NewHostAPIHandler(
				nil,
				nil,
				nil,
				WithHostAPICapabilityChecker(checker),
				WithHostAPIBrowser(func() HostAPIBrowser { return service }),
			)
			_, err := h.Handle(t.Context(), "fixture", "browser/profiles/list", json.RawMessage(raw))
			if raw != "{}" {
				if err == nil || service.operation != "" {
					t.Fatalf("unexpected profile request: %+v, %v", service, err)
				}
				continue
			}
			if err != nil || service.actor.WorkspaceID != "" || service.operation != "profiles" {
				t.Fatalf("profiles = %+v, %v", service, err)
			}
		}
	})
	t.Run("Should derive separate consent and deny undeclared methods before dispatch", func(t *testing.T) { // IT-008
		t.Parallel()
		checker := &CapabilityChecker{}
		checker.Register(
			"fixture",
			SourceUser,
			&Manifest{Permissions: PermissionsConfig{Requires: []string{"browser/open"}}},
		)
		service := new(browserHostStub)
		h := NewHostAPIHandler(
			nil,
			nil,
			nil,
			WithHostAPICapabilityChecker(checker),
			WithHostAPIBrowser(func() HostAPIBrowser { return service }),
		)
		raw := json.RawMessage(`{"workspace_id":"ws","ephemeral":true}`)
		_, err := h.Handle(t.Context(), "fixture", "browser/open", raw)
		if err != nil || service.actor.Kind != browser.ActorExtension || service.actor.ID != "fixture" ||
			service.actor.WorkspaceID != "ws" ||
			service.operation != "open" {
			t.Fatalf("open = %+v, %v", service, err)
		}
		_, err = h.Handle(
			t.Context(),
			"fixture",
			"browser/get",
			json.RawMessage(`{"workspace_id":"ws","tab_id":"brw_test"}`),
		)
		rpc, ok := errors.AsType[*subprocess.RPCError](err)
		if !ok || rpc.Code != browser.CapabilityDeniedRPC || service.operation != "open" {
			t.Fatalf("undeclared get = %v", err)
		}
		for method, access := range map[string]string{"browser/open": "write", "browser/snapshot": "read"} {
			areas, err := DeriveConsentAreas([]string{method})
			if err != nil || len(areas) != 1 || areas[0].Area != "browser" || areas[0].Access != access {
				t.Fatalf("consent = %+v, %v", areas, err)
			}
		}
	})
	t.Run("Should deny declared browser access to marketplace extensions before dispatch", func(t *testing.T) {
		t.Parallel()
		checker := &CapabilityChecker{}
		checker.Register("published", SourceMarketplace, &Manifest{
			Permissions: PermissionsConfig{Requires: []string{"browser/open", "browser/get"}},
		})
		service := new(browserHostStub)
		h := NewHostAPIHandler(
			nil, nil, nil,
			WithHostAPICapabilityChecker(checker),
			WithHostAPIBrowser(func() HostAPIBrowser { return service }),
		)
		for method, raw := range map[string]json.RawMessage{
			"browser/open": json.RawMessage(`{"workspace_id":"ws","ephemeral":true}`),
			"browser/get":  json.RawMessage(`{"workspace_id":"ws","tab_id":"brw_test"}`),
		} {
			_, err := h.Handle(t.Context(), "published", method, raw)
			rpc, ok := errors.AsType[*subprocess.RPCError](err)
			if !ok || rpc.Code != browser.CapabilityDeniedRPC || service.operation != "" {
				t.Fatalf("marketplace %s dispatched %q, error = %v", method, service.operation, err)
			}
		}
	})
}

type browserWaitHost struct {
	request browser.WaitRequest
}

func (s *browserWaitHost) Execute(_ context.Context, a browser.Actor, op, id string, raw []byte) (any, error) {
	if a.Kind != browser.ActorExtension || a.WorkspaceID != "ws" || op != "wait" || id != "brw_test" {
		return nil, errors.New("incorrect browser wait scope")
	}
	if err := json.Unmarshal(raw, &s.request); err != nil {
		return nil, err
	}
	return browser.WaitResult{TabID: id, Matched: false, Condition: "control_available"}, nil
}

func TestBrowserWaitHost(t *testing.T) {
	t.Parallel()
	checker := &CapabilityChecker{}
	checker.Register(
		"fixture",
		SourceUser,
		&Manifest{Permissions: PermissionsConfig{Requires: []string{"browser/wait"}}},
	)
	service := new(browserWaitHost)
	h := NewHostAPIHandler(
		nil,
		nil,
		nil,
		WithHostAPICapabilityChecker(checker),
		WithHostAPIBrowser(func() HostAPIBrowser { return service }),
	)
	input := json.RawMessage(`{"workspace_id":"ws","tab_id":"brw_test","control_available":true,"timeout_ms":23}`)
	result, err := h.Handle(t.Context(), "fixture", "browser/wait", input)
	if err != nil || !service.request.ControlAvailable || service.request.TimeoutMS != 23 {
		t.Fatalf("Wait input = %+v, error = %v", service.request, err)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(
		raw,
		&fields,
	); err != nil || fields["condition"] != "control_available" ||
		fields["matched"] != false {
		t.Fatalf("Wait response = %s, error = %v", raw, err)
	}
}
