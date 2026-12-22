package cli

import (
	"net/http"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
)

func TestBrowserDeviceScopeSummary(t *testing.T) {
	t.Parallel()
	t.Run("Should reserve all for the full set including both browser scopes", func(t *testing.T) {
		t.Parallel()
		d := contract.RemoteDeviceResponse{Scopes: remoteproto.HostScopes(false, false)}
		if scopeSummary(d) == "all" {
			t.Fatal("legacy scopes reported full access")
		}
		d.Scopes = remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, false)
		if scopeSummary(d) != "all" {
			t.Fatal("full device was marked as restricted")
		}
		d.Scopes[0] = d.Scopes[1]
		if scopeSummary(d) == "all" {
			t.Fatal("duplicate scope substituted for missing authority")
		}
	})
}

func TestRemoteDeviceScopeRefusal(t *testing.T) {
	t.Parallel()
	t.Run("Should name the refusal code and exit 1 when a phone cannot hold a scope", func(t *testing.T) {
		t.Parallel()
		err := readAPIErrorBody(http.StatusForbidden, "403 Forbidden",
			[]byte(`{"error":"A phone can hold only the sessions scope.","code":"scope_not_allowed_for_device_kind"}`))
		if err == nil || !strings.Contains(err.Error(), "A phone can hold only the sessions scope.") ||
			!strings.Contains(err.Error(), "scope_not_allowed_for_device_kind") {
			t.Fatalf("scope refusal = %v, want the message and its code", err)
		}
		if code := cliExitCodeForError(err); code != 1 {
			t.Fatalf("scope refusal exit code = %d, want 1", code)
		}
	})
}
