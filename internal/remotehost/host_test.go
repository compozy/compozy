package remotehost_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/store/globaldb"
)

func TestRemoteHostListeners(t *testing.T) {
	t.Run("Should require a linked identity and close the listener when disabled", func(t *testing.T) {
		// UT-020. Safety Invariants 1 and 15.
		cloudHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/computers/link":
				w.Header().Set("Content-Type", "application/json")
				if _, err := fmt.Fprint(w, `{"computer_id":"cmp_fixture","account_id":"acc_fixture"}`); err != nil {
					t.Error(err)
				}
			case "/v1/computers/cmp_fixture":
				w.WriteHeader(http.StatusOK)
			default:
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		}))
		t.Cleanup(cloudHTTP.Close)
		t.Setenv("COMPOZY_CLOUD_URL", cloudHTTP.URL)
		home := t.TempDir()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(home, "compozy.db"))
		remoteOK(t, err)
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Errorf("close database: %v", err)
			}
		})
		cloud, err := cloudclient.New()
		remoteOK(t, err)
		identity, err := account.New(t.Context(), db, cloud, home, account.WithKeyring(&remoteTestKeys{}))
		remoteOK(t, err)
		t.Cleanup(identity.Close)
		cfg := config.DefaultRemoteConfig()
		cfg.Listener = "127.0.0.1:0"
		host, err := remotehost.NewHost(t.Context(), db, cloud, identity, cfg, remotehost.HostOptions{})
		remoteOK(t, err)
		t.Cleanup(host.Close)
		_, err = host.Patch(t.Context(), remotehost.Patch{Enabled: new(true)})
		remoteErrorIs(t, err, remotehost.ErrNotLinked)
		link, err := host.Link(t.Context(), "test-link-token")
		remoteOK(t, err)
		remoteEqual(t, true, link.Enabled)
		status := host.Status()
		dialer := &net.Dialer{Timeout: time.Second}
		socket, err := dialer.DialContext(t.Context(), "tcp", status.Listener)
		remoteOK(t, err)
		remoteOK(t, socket.Close())
		disabled, err := host.Patch(t.Context(), remotehost.Patch{Enabled: new(false)})
		remoteOK(t, err)
		remoteEqual(t, false, disabled.Enabled)
		remoteEqual(t, link.ComputerID, disabled.ComputerID)
		if socket, err := dialer.DialContext(t.Context(), "tcp", status.Listener); err == nil {
			remoteOK(t, socket.Close())
			t.Fatal("the disabled tunnel listener accepted a connection")
		}
	})
}

func TestRemoteHostEnableRevalidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		confirmed bool
	}{
		{"Should clear a confirmed unlink before remote access can restart", true},
		{"Should retain the computer identity when revalidation is unavailable", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var unlinked atomic.Bool
			cloudHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == "/v1/computers/link":
					writeRenameJSON(t, w, map[string]string{"computer_id": "cmp_fixture", "account_id": "acc_fixture"})
				case r.Method == http.MethodPatch && r.URL.Path == "/v1/computers/cmp_fixture":
					if unlinked.Load() {
						w.WriteHeader(http.StatusForbidden)
						writeRenameJSON(t, w, map[string]string{"code": "computer_not_owned"})
						return
					}
					w.WriteHeader(http.StatusOK)
				case r.Method == http.MethodPost && r.URL.Path == "/v1/computers/cmp_fixture/revalidate" && tc.confirmed:
					w.WriteHeader(http.StatusUnauthorized)
					writeRenameJSON(t, w, map[string]string{"code": "reauth_required", "reason": "computer_unlinked"})
				default:
					w.WriteHeader(http.StatusServiceUnavailable)
				}
			}))
			t.Cleanup(cloudHTTP.Close)
			t.Setenv("COMPOZY_CLOUD_URL", cloudHTTP.URL)
			db, identity, cloud := openRenameFixture(t, t.TempDir())
			cfg := config.DefaultRemoteConfig()
			cfg.Listener = "127.0.0.1:0"
			ctx := t.Context()
			host, err := remotehost.NewHost(ctx, db, cloud, identity, cfg, remotehost.HostOptions{})
			remoteOK(t, err)
			t.Cleanup(host.Close)

			linked, err := host.Link(ctx, "test-link-token")
			remoteOK(t, err)
			_, err = host.Patch(ctx, remotehost.Patch{Enabled: new(false)})
			remoteOK(t, err)
			unlinked.Store(true)
			_, err = host.Patch(ctx, remotehost.Patch{Enabled: new(true)})
			status := host.Status()
			remoteEqual(t, false, status.Enabled)
			if tc.confirmed {
				remoteErrorIs(t, err, remotehost.ErrNotLinked)
				remoteEqual(t, "", string(status.ComputerID))
				_, err = db.RemoteIdentity(ctx)
				remoteErrorIs(t, err, remotehost.ErrMissing)
				return
			}
			remoteEqual(t, "account_cloud_unreachable", cloudclient.FailureCode(err))
			remoteEqual(t, linked.ComputerID, status.ComputerID)
			stored, err := db.RemoteIdentity(ctx)
			remoteOK(t, err)
			remoteEqual(t, linked.ComputerID, stored.ComputerID)
		})
	}
}

type remoteTestKeys struct {
	mu    sync.Mutex
	store map[string]string
}

func (r *remoteTestKeys) Get(service, name string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	value, ok := r.store[service+":"+name]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return value, nil
}

func (r *remoteTestKeys) Set(service, name, value string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.store == nil {
		r.store = make(map[string]string)
	}
	r.store[service+":"+name] = value
	return nil
}

func (r *remoteTestKeys) Delete(service, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.store, service+":"+name)
	return nil
}
