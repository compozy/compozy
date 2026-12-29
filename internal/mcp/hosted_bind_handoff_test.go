package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/tools"
)

const hostedHandoffTool = "compozy__hosted_echo"

// Invariant: each sibling proxy serves and releases its own bind during a runtime refresh.
// Owner: hosted service bind lifecycle; adjacent suite: TestHostedServiceBindNonceLifecycle.
func TestHostedServiceBindHandoff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name               string
		listBeforeSecond   bool
		shutdownBeforeList bool
	}{
		{"Should overlap before the first tools list", false, false},
		{"Should overlap after the first tools list", true, false},
		{"Should preserve a replacement still preparing during proxy shutdown", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			service, request, first, second := newHostedHandoffFixture(t)
			old := bindHostedHandoff(t, service, request, first)
			if tc.listBeforeSecond {
				serveHostedHandoff(t, service, old, first, "old-catalog")
			}
			fresh := bindHostedHandoff(t, service, request, second)
			if old.BindID == fresh.BindID {
				t.Fatal("both proxies received the same bind ID")
			}
			if !tc.listBeforeSecond {
				serveHostedHandoff(t, service, old, first, "old-catalog")
			}
			if got := service.ServedCatalogDigest(request.SessionID); got != "old-catalog" {
				t.Fatalf("served digest before replacement lists = %q", got)
			}
			if err := service.BindRun(t.Context(), request.SessionID, "run-handoff", 3); err != nil {
				t.Fatal(err)
			}
			callHostedHandoffTool(t, service, old, first)
			if !tc.shutdownBeforeList {
				serveHostedHandoff(t, service, fresh, second, "new-catalog")
				callHostedHandoffTool(t, service, old, first)
			}
			if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
				t.Fatal(err)
			}
			if tc.shutdownBeforeList {
				serveHostedHandoff(t, service, fresh, second, "new-catalog")
			}
			if got := service.ServedCatalogDigest(request.SessionID); got != "new-catalog" {
				t.Fatalf("served digest after original proxy shuts down = %q", got)
			}
			if err := service.WaitForBind(t.Context(), request.SessionID); err != nil {
				t.Fatal(err)
			}
			callHostedHandoffTool(t, service, fresh, second)
			if _, err := service.Projection(t.Context(), old.BindID, first); !errors.Is(err, ErrHostedBindNotFound) {
				t.Fatalf("projection of released proxy = %v, want no bind", err)
			}
		})
	}
}

func TestHostedServiceBindRefusalLog(t *testing.T) {
	t.Parallel()
	t.Run("Should log distinct refusals and keep the external nonce error", func(t *testing.T) {
		t.Parallel()
		service, request, first, second := newHostedHandoffFixture(t)
		var logs bytes.Buffer
		service.logger = slog.New(slog.NewJSONHandler(&logs, nil))
		refuse := func(req HostedBindRequest, peer PeerInfo, reason string) {
			t.Helper()
			logs.Reset()
			if _, err := service.Bind(t.Context(), req, peer); !errors.Is(err, ErrHostedNonceInvalid) {
				t.Fatalf("Bind() = %v, want invalid nonce for %s", err, reason)
			}
			var event struct {
				Reason string `json:"reason"`
			}
			if err := json.Unmarshal(logs.Bytes(), &event); err != nil || event.Reason != reason {
				t.Fatalf("bind log reason = %q, %v, want %q", event.Reason, err, reason)
			}
			if bytes.Contains(logs.Bytes(), []byte(req.Nonce)) {
				t.Fatal("bind log exposed the nonce")
			}
		}
		missing := request
		missing.SessionID = "missing"
		refuse(missing, first, "launch_missing")
		wrong := request
		wrong.Nonce = "wrong-nonce"
		refuse(wrong, second, "nonce_invalid")
		old := bindHostedHandoff(t, service, request, first)
		serveHostedHandoff(t, service, old, first, "old-catalog")
		foreign := second
		foreign.PID++
		// The foreign process has the same parent PID but a different parent start time.
		refuse(request, foreign, "takeover_refused")
		if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
			t.Fatal(err)
		}
		refuse(request, foreign, "takeover_refused")
		replacement, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: request.SessionID})
		if err != nil {
			t.Fatal(err)
		}
		refuse(request, second, "nonce_invalid")
		request.Nonce = hostedLaunchNonce(t, replacement.Args)
		refuse(request, second, "launch_not_armed")
	})
}

func TestHostedToolsLoss(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"release", "exit", "replacement", "stop"} {
		t.Run("Should report a sustained loss after "+outcome, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, request, first, second := newHostedHandoffFixture(t)
				notices := make(chan string, 2)
				service.toolsLost = func(_ context.Context, id string) { notices <- id }
				var exited atomic.Bool
				service.peerAlive = func(pid int) bool { return pid != first.PID || !exited.Load() }
				old := bindHostedHandoff(t, service, request, first)
				serveHostedHandoff(t, service, old, first, "old-catalog")
				switch outcome {
				case "exit":
					exited.Store(true)
				case "stop":
					service.ReleaseSession(request.SessionID)
				default:
					if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
						t.Fatal(err)
					}
					if outcome == "replacement" {
						fresh := bindHostedHandoff(t, service, request, second)
						serveHostedHandoff(t, service, fresh, second, "new-catalog")
					}
				}
				time.Sleep(3 * hostedToolsLossGrace)
				synctest.Wait()
				want := 0
				if outcome == "release" || outcome == "exit" {
					want = 1
				}
				if got := len(notices); got != want {
					t.Fatalf("loss notices after %s = %d, want %d", outcome, got, want)
				}
				if want == 1 && <-notices != request.SessionID {
					t.Fatal("notice did not name the session that lost its proxy")
				}
			})
		})
	}
}

func newHostedHandoffFixture(t *testing.T) (*HostedService, HostedBindRequest, PeerInfo, PeerInfo) {
	t.Helper()
	executable := hostedTestExecutable(t, "compozy")
	first := hostedTestPeer(executable)
	second := first
	second.PID++
	registry := &hostedRegistryStub{views: []tools.ToolView{hostedToolView(hostedHandoffTool)}}
	service := newHostedTestService(t, executable, registry, time.Now)
	service.proxyParent = func(pid int) hostedProxyParent {
		startedAt := time.Unix(1, 0)
		if pid != first.PID && pid != second.PID {
			startedAt = startedAt.Add(time.Second)
		}
		return hostedProxyParent{pid: 7, startedAt: startedAt}
	}
	const sessionID = "sess-handoff"
	launch, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: sessionID, EagerTools: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.ReleaseSession(sessionID) })
	if err := service.ArmLaunch(t.Context(), sessionID); err != nil {
		t.Fatal(err)
	}
	return service, HostedBindRequest{sessionID, hostedLaunchNonce(t, launch.Args)}, first, second
}

func bindHostedHandoff(t *testing.T, s *HostedService, request HostedBindRequest, peer PeerInfo) HostedBindResponse {
	t.Helper()
	response, err := s.Bind(t.Context(), request, peer)
	if err != nil || len(response.Tools) != 1 {
		t.Fatalf("bind received %d tools, error %v", len(response.Tools), err)
	}
	return response
}

func serveHostedHandoff(t *testing.T, s *HostedService, bind HostedBindResponse, peer PeerInfo, digest string) {
	t.Helper()
	if _, err := s.StreamProjection(t.Context(), bind.BindID, peer, bind.Digest); err != nil {
		t.Fatal(err)
	}
	if err := s.ReportServedCatalog(
		t.Context(),
		HostedServedRequest{BindID: bind.BindID, Digest: digest},
		peer,
	); err != nil {
		t.Fatal(err)
	}
}

func callHostedHandoffTool(t *testing.T, s *HostedService, bind HostedBindResponse, peer PeerInfo) {
	t.Helper()
	res, err := s.Call(t.Context(), HostedCallRequest{BindID: bind.BindID, ToolName: hostedHandoffTool}, peer)
	if err != nil || len(res.Result.Content) != 1 || res.Result.Content[0].Text != "ok" {
		t.Fatalf("tool call output = %v, error %v", res.Result.Content, err)
	}
}
