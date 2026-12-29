package remotehost_test

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/hostmodel"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store/globaldb"
)

// not parallel: the Cloud URL comes from COMPOZY_CLOUD_URL set with t.Setenv.
func TestRemoteHostRename(t *testing.T) {
	t.Run("Should rename the linked computer at Cloud and keep the name across restarts", func(t *testing.T) {
		var mu sync.Mutex
		var renamed []string
		cloudHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/v1/computers/link":
				w.Header().Set("Content-Type", "application/json")
				writeRenameJSON(t, w, map[string]string{"computer_id": "cmp_fixture", "account_id": "acc_fixture"})
			case r.URL.Path == "/v1/computers/cmp_fixture" && r.Method == http.MethodPatch:
				var body map[string]any
				if err := json.UnmarshalRead(r.Body, &body); err != nil {
					t.Error(err)
				}
				name, ok := body["name"].(string)
				if !ok {
					w.WriteHeader(http.StatusOK)
					return
				}
				mu.Lock()
				renamed = append(renamed, name)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				writeRenameJSON(t, w, map[string]string{"id": "cmp_fixture", "name": name + " Cloud"})
			case r.URL.Path == "/v1/computers/cmp_fixture":
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		}))
		t.Cleanup(cloudHTTP.Close)
		t.Setenv("COMPOZY_CLOUD_URL", cloudHTTP.URL)
		home := t.TempDir()
		db, identity, cloud := openRenameFixture(t, home)
		cfg := config.DefaultRemoteConfig()
		cfg.Listener = "127.0.0.1:0"
		var reads atomic.Int32
		host, err := remotehost.NewHost(t.Context(), db, cloud, identity, cfg, remotehost.HostOptions{
			ReadModel: func(context.Context) hostmodel.Model {
				reads.Add(1)
				return hostmodel.Model{DeviceKind: "mac-studio", Name: "Mac Studio"}
			},
		})
		remoteOK(t, err)
		t.Cleanup(host.Close)
		hostname := host.Status().Name
		if hostname == "" {
			t.Fatal("status name is empty before a rename")
		}

		_, err = host.Patch(t.Context(), remotehost.Patch{Name: new("Studio")})
		remoteErrorIs(t, err, remotehost.ErrNotLinked)

		_, err = host.Link(t.Context(), "test-link-token")
		remoteOK(t, err)
		_, err = host.Patch(t.Context(), remotehost.Patch{Name: new("\x07")})
		if failure, ok := err.(*remotehost.Failure); !ok || failure.Code != "invalid_computer_name" {
			t.Fatalf("control-character rename error = %v", err)
		}
		before := host.Status()
		status, err := host.Patch(t.Context(), remotehost.Patch{Name: new("  Studio  ")})
		remoteOK(t, err)
		remoteEqual(t, "Studio Cloud", status.Name)
		remoteEqual(t, before.Enabled, status.Enabled)
		remoteEqual(t, before.CloudRoute, status.CloudRoute)
		mu.Lock()
		remoteEqual(t, []string{"Studio"}, renamed)
		mu.Unlock()
		descriptor, err := remoteproto.FetchDescriptor(
			t.Context(), &url.URL{Scheme: "http", Host: status.Listener}, &http.Client{},
		)
		remoteOK(t, err)
		remoteEqual(t, "Studio Cloud", descriptor.Name)
		remoteEqual(t, "mac-studio", descriptor.DeviceKind)
		remoteEqual(t, "Mac Studio", descriptor.Model)
		local := host.LocalDescriptor()
		remoteEqual(t, descriptor.ComputerID, local.ComputerID)
		remoteEqual(t, descriptor.Name, local.Name)
		remoteEqual(t, descriptor.DeviceKind, local.DeviceKind)
		remoteEqual(t, descriptor.Model, local.Model)
		remoteEqual(t, int32(1), reads.Load())
		stored, err := db.RemoteIdentity(t.Context())
		remoteOK(t, err)
		remoteEqual(t, "Studio Cloud", stored.Name)

		host.Close()
		reopened, err := remotehost.NewHost(t.Context(), db, cloud, identity, cfg, remotehost.HostOptions{})
		remoteOK(t, err)
		t.Cleanup(reopened.Close)
		remoteEqual(t, "Studio Cloud", reopened.Status().Name)
	})
}

func openRenameFixture(
	t *testing.T,
	home string,
	opts ...account.Option,
) (*globaldb.GlobalDB, *account.Service, *cloudclient.Client) {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, "compozy.db"))
	remoteOK(t, err)
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("close database: %v", err)
		}
	})
	cloud, err := cloudclient.New()
	remoteOK(t, err)
	identity, err := account.New(t.Context(), db, cloud, home, append(opts, account.WithKeyring(&remoteTestKeys{}))...)
	remoteOK(t, err)
	t.Cleanup(identity.Close)
	return db, identity, cloud
}

func writeRenameJSON(t *testing.T, w http.ResponseWriter, body any) {
	t.Helper()
	if err := json.MarshalWrite(w, body); err != nil {
		t.Error(err)
	}
}
