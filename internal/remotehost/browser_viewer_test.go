package remotehost

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remoteproto"
)

func TestRemoteBrowserScopes(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should intersect renewed grants with the device snapshot and explicit host ceiling [UT-047]",
		func(t *testing.T) {
			t.Parallel()
			full := remoteproto.DefaultScopesFor(remoteproto.DeviceKindDesktop, false)
			old := remoteproto.HostScopes(false, false)
			read, write := remoteproto.ScopeBrowserR, remoteproto.ScopeBrowserW
			for _, tc := range []struct{ grant, allow, ceiling, want []remoteproto.Scope }{
				{old, full, nil, nil}, {full, old, nil, nil},
				{full, full, []remoteproto.Scope{}, nil},
				{full, full, []remoteproto.Scope{read}, []remoteproto.Scope{read}},
				{full, []remoteproto.Scope{write}, nil, []remoteproto.Scope{write}},
				{full, full, nil, []remoteproto.Scope{write, read}},
			} {
				scopes := effectiveScopes(tc.grant, remoteproto.SnapshotDevice{Scopes: tc.allow}, tc.ceiling)
				scopes = slices.DeleteFunc(scopes, func(s remoteproto.Scope) bool { return s != read && s != write })
				if !slices.Equal(scopes, tc.want) {
					t.Fatalf("browser scopes = %v, want %v", scopes, tc.want)
				}
			}
		},
	)
	t.Run("Should require operator authority separately from browser administration", func(t *testing.T) {
		t.Parallel()
		p := Principal{Scopes: map[remoteproto.Scope]bool{remoteproto.ScopeBrowserW: true}}
		if err := CheckScope(p, remoteproto.ScopeBrowserW); err != nil {
			t.Fatal(err)
		}
		failure, ok := errors.AsType[*Failure](CheckScope(p, remoteproto.ScopeAdmin))
		if !ok || failure.Status != http.StatusForbidden || failure.Code != "remote_scope_denied" {
			t.Fatalf("admin error = %v", failure)
		}
	})
	t.Run("Should limit a remote reader independently and close it on revocation [IT-021]", func(t *testing.T) {
		t.Parallel()
		sessions, storage, now, snapshot := newValidateCommitFixture(t)
		defer sessions.Stop()
		device := snapshot.Devices[1]
		ctx, release := beginValidateRequest(
			t,
			sessions,
			storage,
			now,
			device.DeviceID,
			device.JKTs[0],
			remoteproto.ScopeBrowserR,
		)
		defer release()
		limits := config.DefaultBrowserConfig().Remote
		local := config.BrowserRemoteConfig{Enabled: true, MaxFPS: 30, MaxQuality: 50, MaxWidth: 2560}
		closed := 0
		onClose := func(code int, _ string) { closed = code }
		if got, err := BindBrowserViewer(t.Context(), "read", local, limits, nil); err != nil || got != local {
			t.Fatalf("local viewer = %+v, error = %v", got, err)
		}
		if _, err := BindBrowserViewer(ctx, "operate", local, limits, onClose); err == nil {
			t.Fatal("read grant admitted an operate ticket")
		}
		got, err := BindBrowserViewer(ctx, "read", local, limits, onClose)
		if err != nil || got.MaxFPS != 15 || got.MaxQuality != 50 || got.MaxWidth != 1440 {
			t.Fatalf("remote viewer = %+v, error = %v", got, err)
		}
		snapshot.SecurityEpoch++
		snapshot.Devices[1].Scopes = remoteproto.HostScopes(false, false)
		if _, err = sessions.ApplySnapshot(t.Context(), snapshot); err != nil || closed != 4503 {
			t.Fatalf("close code = %d, error = %v", closed, err)
		}
	})
}
