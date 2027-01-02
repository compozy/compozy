package remotehost_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/zalando/go-keyring"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/cloudclient"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

func TestAgentMoveCloudRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"Should refuse a Cloud without move routes", http.StatusNotFound, instancemove.Unsupported},
		{"Should recognize an unknown move on a supported Cloud", http.StatusUnauthorized, instancemove.ErrMissing.Error()},
		{"Should preserve an outage as an unavailable decision", http.StatusServiceUnavailable, instancemove.Unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/agent-instance-moves/read" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
			}))
			t.Cleanup(server.Close)
			client, err := cloudclient.New(cloudclient.WithBaseURL(server.URL))
			remoteOK(t, err)
			cloud := remotehost.AgentMoveCloud{Client: client}
			_, err = cloud.ReadAgentMove(t.Context(), remoteproto.AgentMoveRef{MoveID: "im_probe"})
			remoteEqual(t, tc.want, instancemove.Code(err))
		})
	}
}

// IT-017. The installation can prove continuity after unlink retires its signing key.
// The host fixture sets COMPOZY_CLOUD_URL for the process.
func TestAgentMoveCloudNewLink(t *testing.T) {
	lab := newStartFaultLab(t)
	host := lab.open(t)
	ctx := t.Context()
	requests := make(chan remoteproto.AgentMoveRequest, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req remoteproto.AgentMoveRequest
		if err := json.UnmarshalRead(r.Body, &req); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.MoveID == "old-cloud" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		requests <- req
		writeRenameJSON(t, w, remoteproto.AgentMoveDecision{State: remoteproto.AgentMoveEligible, OwnerGeneration: 1})
	}))
	t.Cleanup(server.Close)
	client, err := cloudclient.New(cloudclient.WithBaseURL(server.URL))
	remoteOK(t, err)
	cloud := remotehost.AgentMoveCloud{Client: client, Host: host}
	req := remoteproto.AgentMoveRequest{
		AgentMoveRef:     remoteproto.AgentMoveRef{AccountID: "acc_fixture", OriginID: "agent", MoveID: "old-cloud"},
		SourceComputerID: "cmp_1", TargetComputerID: "target", OwnerGeneration: 1,
	}
	_, err = cloud.Change(ctx, remoteproto.AgentMovePreflight, req)
	remoteEqual(t, instancemove.Unsupported, instancemove.Code(err))
	send := func(op string) string {
		t.Helper()
		_, err := cloud.Change(ctx, op, req)
		remoteOK(t, err)
		got := testutil.Receive(t, "move request", 5*time.Second, requests)
		remoteEqual(t, req.SourceComputerID, got.SourceComputerID)
		return got.SourceToken
	}
	req.MoveID, req.BindSource = "first", true
	token := send(remoteproto.AgentMovePreflight)
	req.BindSource = false
	if token == "" || send(remoteproto.AgentMoveRelease) != token {
		t.Fatal("the release did not carry the original installation proof")
	}
	remoteOK(t, host.Unlink(ctx))
	linked, err := host.Link(ctx, "second-link")
	remoteOK(t, err)
	remoteEqual(t, remoteproto.ComputerID("cmp_2"), linked.ComputerID)
	host.Close()
	cloud.Host = lab.open(t)
	req.MoveID, req.SourceComputerID = "second", linked.ComputerID
	if send(remoteproto.AgentMovePreflight) != token {
		t.Fatal("the installation lost its proof after unlink and restart")
	}
	req.OriginID = "other"
	if send(remoteproto.AgentMovePreflight) == token {
		t.Fatal("two agents shared the same installation proof")
	}
}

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

// Invariant: remote access that cannot start explains itself and never stops the daemon.
// Not parallel: the Cloud URL comes from COMPOZY_CLOUD_URL set with t.Setenv.
func TestRemoteHostStartFault(t *testing.T) {
	t.Run("Should explain a used port and start when the port is free", func(t *testing.T) {
		lab := newStartFaultLab(t)
		socket := lab.occupy(t)
		lab.cfg.Listener = socket.Addr().String()
		host := lab.open(t)
		status := host.Status()
		remoteEqual(t, true, status.Enabled)
		remoteEqual(t, remoteproto.ComputerID("cmp_1"), status.ComputerID)
		requireStartFault(t, "remote_port_in_use", status)

		remoteOK(t, socket.Close())
		testutil.Eventually(t, "remote access on the free port", 10*time.Second, func() bool {
			lab.clock.Advance(time.Minute)
			return host.Status().Diagnosis == nil
		})
		requireTunnelListener(t, host)
	})

	t.Run("Should turn off remote access that did not start", func(t *testing.T) {
		lab := newStartFaultLab(t)
		lab.cfg.Listener = lab.occupy(t).Addr().String()
		host := lab.open(t)
		requireStartFault(t, "remote_port_in_use", host.Status())
		status, err := host.Patch(t.Context(), remotehost.Patch{Enabled: new(false)})
		remoteOK(t, err)
		remoteEqual(t, false, status.Enabled)
		if status.Diagnosis != nil {
			t.Fatalf("diagnosis after the change = %+v, want none", status.Diagnosis)
		}
		if enabled := lab.access.Load(); enabled == nil || *enabled {
			t.Fatal("the cloud still shows remote access as on")
		}
		_, err = host.Patch(t.Context(), remotehost.Patch{Enabled: new(true)})
		remoteEqual(t, "remote_port_in_use", remotehost.DescribeError(err).Code)
	})

	t.Run("Should explain missing keys and accept a new link", func(t *testing.T) {
		lab := newStartFaultLab(t)
		stored, err := lab.db.RemoteIdentity(t.Context())
		remoteOK(t, err)
		remoteOK(t, lab.account.DeleteHostSecret(stored.ComputerKeyRef))
		host := lab.open(t)
		requireStartFault(t, "remote_keys_missing", host.Status())

		// Neither a sign-in that cannot start nor a link that the cloud refuses removes the stored link.
		lab.refuseLinks.Store(true)
		for _, token := range []string{"", "refused-link-token"} {
			if _, err := host.Link(t.Context(), token); err == nil {
				t.Fatalf("link with the token %q succeeded", token)
			}
			remoteEqual(t, stored.ComputerID, host.Status().ComputerID)
			requireStartFault(t, "remote_keys_missing", host.Status())
		}

		lab.refuseLinks.Store(false)
		linked, err := host.Link(t.Context(), "next-link-token")
		remoteOK(t, err)
		remoteEqual(t, remoteproto.ComputerID("cmp_2"), linked.ComputerID)
		remoteEqual(t, true, linked.Enabled)
		if diagnosis := host.Status().Diagnosis; diagnosis != nil {
			t.Fatalf("diagnosis after the new link = %+v, want none", diagnosis)
		}
		stored, err = lab.db.RemoteIdentity(t.Context())
		remoteOK(t, err)
		remoteEqual(t, linked.ComputerID, stored.ComputerID)
	})

	t.Run("Should start without a direct address that this computer does not have", func(t *testing.T) {
		lab := newStartFaultLab(t)
		lab.cfg.Direct = config.RemoteDirectConfig{Enabled: true, Addresses: []string{"10.254.254.253:47823"}}
		host := lab.open(t)
		status := host.Status()
		if status.Diagnosis != nil || len(status.Direct.Addresses) != 0 {
			t.Fatalf("status = %+v, want remote access without a direct address", status)
		}
		requireTunnelListener(t, host)
	})

	t.Run("Should report a hosted listener that cannot open and keep the other routes", func(t *testing.T) {
		lab := newStartFaultLab(t)
		lab.cfg.CloudRoute.Enabled = true
		lab.cfg.HostedListener = lab.occupy(t).Addr().String()
		host := lab.open(t)
		status := host.Status()
		if status.Diagnosis != nil {
			t.Fatalf("diagnosis = %+v, want none for the tunnel listener", status.Diagnosis)
		}
		remoteEqual(t, "retrying", status.CloudRoute.State)
		remoteEqual(t, "remote_port_in_use", status.CloudRoute.DiagnosisCode)
		requireTunnelListener(t, host)
	})
}

type startFaultLab struct {
	db          *globaldb.GlobalDB
	account     *account.Service
	cloud       *cloudclient.Client
	clock       *clockwork.FakeClock
	cfg         config.RemoteConfig
	links       atomic.Int64
	refuseLinks atomic.Bool
	access      atomic.Pointer[bool]
}

// newStartFaultLab links a computer, turns on its remote access and stops its host.
func newStartFaultLab(t *testing.T) *startFaultLab {
	t.Helper()
	lab := &startFaultLab{clock: clockwork.NewFakeClock(), cfg: config.DefaultRemoteConfig()}
	cloudHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/computers/link" && lab.refuseLinks.Load():
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusPaymentRequired)
			writeRenameJSON(t, w, map[string]string{"code": "plan_limit_reached"})
		case r.URL.Path == "/v1/computers/link":
			w.Header().Set("Content-Type", "application/json")
			writeRenameJSON(t, w, map[string]string{
				"computer_id": fmt.Sprintf("cmp_%d", lab.links.Add(1)), "account_id": "acc_fixture",
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/computers/cmp_1":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch:
			var body struct {
				Enabled *bool `json:"remote_enabled"`
			}
			if err := json.UnmarshalRead(r.Body, &body); err != nil {
				t.Error(err)
			}
			if body.Enabled != nil {
				lab.access.Store(body.Enabled)
			}
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	t.Cleanup(cloudHTTP.Close)
	t.Setenv("COMPOZY_CLOUD_URL", cloudHTTP.URL)
	lab.db, lab.account, lab.cloud = openRenameFixture(t, t.TempDir(), account.WithClock(lab.clock))
	lab.cfg.Listener = "127.0.0.1:0"
	host := lab.open(t)
	_, err := host.Link(t.Context(), "test-link-token")
	remoteOK(t, err)
	host.Close()
	lab.cfg.Enabled = true
	return lab
}

func (l *startFaultLab) open(t *testing.T) *remotehost.Host {
	t.Helper()
	host, err := remotehost.NewHost(t.Context(), l.db, l.cloud, l.account, l.cfg, remotehost.HostOptions{
		Clock: l.clock, Now: l.clock.Now,
	})
	remoteOK(t, err)
	t.Cleanup(host.Close)
	return host
}

func (l *startFaultLab) occupy(t *testing.T) net.Listener {
	t.Helper()
	socket, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	remoteOK(t, err)
	t.Cleanup(func() { _ = socket.Close() })
	return socket
}

func requireStartFault(t *testing.T, want string, status remotehost.Status) {
	t.Helper()
	if status.Diagnosis == nil || status.Diagnosis.Code != want {
		t.Fatalf("remote access diagnosis = %+v, want %s", status.Diagnosis, want)
	}
}

func requireTunnelListener(t *testing.T, host *remotehost.Host) {
	t.Helper()
	dialer := &net.Dialer{Timeout: time.Second}
	socket, err := dialer.DialContext(t.Context(), "tcp", host.Status().Listener)
	remoteOK(t, err)
	remoteOK(t, socket.Close())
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
