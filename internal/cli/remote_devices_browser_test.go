package cli

import (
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
		d.Scopes = remoteproto.DefaultScopes(false)
		if scopeSummary(d) != "all" {
			t.Fatal("full device was marked as restricted")
		}
		d.Scopes[0] = d.Scopes[1]
		if scopeSummary(d) == "all" {
			t.Fatal("duplicate scope substituted for missing authority")
		}
	})
}
