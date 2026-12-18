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
}

func (s *browserHostStub) Execute(_ context.Context, a browser.Actor, op, id string, raw []byte) (any, error) {
	s.actor = a
	s.operation = op
	return browser.TabSnapshot{TabID: "brw_test"}, nil
}

func TestBrowserHostAPI(t *testing.T) {
	t.Run("Should derive separate consent and deny undeclared methods before dispatch", func(t *testing.T) { // IT-008
		t.Parallel()
		checker := &CapabilityChecker{}
		checker.Register(
			"fixture",
			SourceMarketplace,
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
}
