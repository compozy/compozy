package mcp

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/store"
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
	t.Run("Should keep a live pending proxy when the replacement exits", func(t *testing.T) {
		t.Parallel()
		service, request, first, second := newHostedHandoffFixture(t)
		old := bindHostedHandoff(t, service, request, first)
		bindHostedHandoff(t, service, request, second)
		service.peerAlive = func(pid int) bool { return pid != second.PID }
		if _, err := service.ToolDigest(t.Context(), request.SessionID); !errors.Is(err, errHostedBindPending) {
			t.Fatalf("digest after replacement exits = %v, want pending", err)
		}
		if _, _, err := service.ActivationCatalog(t.Context(), request.SessionID); err != nil {
			t.Fatalf("catalog of the pending original bind = %v", err)
		}
		serveHostedHandoff(t, service, old, first, "old-catalog")
	})
	t.Run("Should wait for the last projection and report its failure", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, second := newHostedHandoffFixture(t)
			registry := holdHostedHandoffLists(service)
			notices := make(chan string, 2)
			service.projectionFailed = func(_ context.Context, id string) { notices <- id }
			firstResult := bindHostedHandoffAsync(t, service, request, first)
			firstList := <-registry.lists
			secondResult := bindHostedHandoffAsync(t, service, request, second)
			secondList := <-registry.lists
			failure := errors.New("test projection failed")
			secondList <- failure
			if err := (<-secondResult).err; !errors.Is(err, failure) {
				t.Fatalf("replacement bind = %v", err)
			}
			if len(notices) != 0 {
				t.Fatal("loss reported before the first projection finished")
			}
			firstList <- failure
			if err := (<-firstResult).err; !errors.Is(err, failure) {
				t.Fatalf("original bind = %v", err)
			}
			if err := service.WaitForBind(t.Context(), request.SessionID); !errors.Is(err, ErrHostedProjectionFailed) {
				t.Fatalf("readiness = %v, want projection failure", err)
			}
			if got := len(notices); got != 1 || <-notices != request.SessionID {
				t.Fatalf("projection failure produced %d notices, want one for the session", got)
			}
		})
	})
	t.Run("Should replace an expired bind before its build observes cancellation", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			service, request, first, second := newHostedHandoffFixture(t)
			registry := holdHostedHandoffLists(service)
			var exited atomic.Bool
			var logs bytes.Buffer
			service.logger = slog.New(slog.NewJSONHandler(&logs, nil))
			service.peerAlive = func(pid int) bool { return pid != first.PID || !exited.Load() }
			firstResult := bindHostedHandoffAsync(t, service, request, first)
			firstList := <-registry.lists
			time.Sleep(service.bindNonceTTL)
			synctest.Wait()
			exited.Store(true)
			secondResult := bindHostedHandoffAsync(t, service, request, second)
			select {
			case list := <-registry.lists:
				list <- nil
			case early := <-secondResult:
				firstList <- nil
				t.Fatalf("replacement never started a fresh build: %v", early.err)
			}
			fresh := <-secondResult
			if fresh.err != nil || len(fresh.bind.Tools) != 1 {
				firstList <- nil
				t.Fatalf("fresh bind returned %d tools and %v", len(fresh.bind.Tools), fresh.err)
			}
			firstList <- tools.ErrToolCanceled
			if err := (<-firstResult).err; !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expired original bind = %v", err)
			}
			if !bytes.Contains(logs.Bytes(), []byte(`"cause_class":"deadline_exceeded"`)) {
				t.Fatal("the bind log did not classify the daemon timeout")
			}
			serveHostedHandoff(t, service, fresh.bind, second, "new-catalog")
			callHostedHandoffTool(t, service, fresh.bind, second)
		})
	})
}

type hostedHandoffListBarrier struct {
	*hostedRegistryStub
	lists chan chan error
}

func holdHostedHandoffLists(service *HostedService) *hostedHandoffListBarrier {
	registry := &hostedHandoffListBarrier{
		hostedRegistryStub: service.currentRegistry().(*hostedRegistryStub),
		lists:              make(chan chan error),
	}
	service.registry = func() tools.Registry { return registry }
	return registry
}

func (r *hostedHandoffListBarrier) List(ctx context.Context, scope tools.Scope) ([]tools.ToolView, error) {
	result := make(chan error, 1)
	r.lists <- result
	if err := <-result; err != nil {
		return nil, err
	}
	return r.hostedRegistryStub.List(ctx, scope)
}

type hostedHandoffBindResult struct {
	bind HostedBindResponse
	err  error
}

func bindHostedHandoffAsync(
	t *testing.T, service *HostedService, request HostedBindRequest, peer PeerInfo,
) <-chan hostedHandoffBindResult {
	t.Helper()
	result := make(chan hostedHandoffBindResult, 1)
	go func() {
		bind, err := service.Bind(t.Context(), request, peer)
		result <- hostedHandoffBindResult{bind: bind, err: err}
	}()
	return result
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

// The optional startup watcher gives the first proxy its bind window.
func TestHostedToolsStartup(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		connects bool
		want     int
	}{
		{"Should keep a delayed first bind silent", true, 0},
		{"Should report an absent first bind after the window", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, request, peer, _ := newHostedHandoffFixture(t)
				service.toolsLossGrace = service.bindNonceTTL / 4
				notices := make(chan string, 2)
				service.toolsLost = func(_ context.Context, id string) (func(context.Context) error, error) {
					return func(context.Context) error {
						notices <- id
						return nil
					}, nil
				}
				service.WatchHostedToolsStartup(request.SessionID)
				time.Sleep(3 * service.toolsLossGrace)
				synctest.Wait()
				if len(notices) != 0 {
					t.Fatal("the notice appeared before the first bind deadline")
				}
				if tc.connects {
					bind := bindHostedHandoff(t, service, request, peer)
					serveHostedHandoff(t, service, bind, peer, "initial-catalog")
				}
				time.Sleep(service.bindNonceTTL + 3*service.toolsLossGrace)
				synctest.Wait()
				if got := len(notices); got != tc.want {
					t.Fatalf("startup notices = %d, want %d", got, tc.want)
				}
				if tc.want == 1 && <-notices != request.SessionID {
					t.Fatal("the notice did not name the session")
				}
			})
		})
	}
}

func TestHostedToolsLoss(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"release", "exit", "replacement", "replacement timeout", "stop"} {
		t.Run("Should report a sustained loss after "+outcome, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, request, first, second := newHostedHandoffFixture(t)
				service.bindNonceTTL = 5 * service.toolsLossGrace
				notices := make(chan string, 2)
				service.toolsLost = func(_ context.Context, id string) (func(context.Context) error, error) {
					return func(context.Context) error {
						notices <- id
						return nil
					}, nil
				}
				var exited atomic.Bool
				service.peerAlive = func(pid int) bool { return pid != first.PID || !exited.Load() }
				old := bindHostedHandoff(t, service, request, first)
				serveHostedHandoff(t, service, old, first, "old-catalog")
				switch outcome {
				case "exit":
					exited.Store(true)
				case "stop":
					service.ReleaseSession(t.Context(), request.SessionID)
				default:
					if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
						t.Fatal(err)
					}
					if outcome == "replacement" || outcome == "replacement timeout" {
						fresh := bindHostedHandoff(t, service, request, second)
						time.Sleep(3 * service.toolsLossGrace)
						synctest.Wait()
						if len(notices) != 0 {
							t.Fatal("a live replacement was still preparing its tools")
						}
						if outcome == "replacement" {
							serveHostedHandoff(t, service, fresh, second, "new-catalog")
						} else {
							time.Sleep(service.bindNonceTTL - 3*service.toolsLossGrace - time.Nanosecond)
							synctest.Wait()
							if len(notices) != 0 {
								t.Fatal("the replacement notice arrived before its bind deadline")
							}
						}
					}
				}
				time.Sleep(3 * service.toolsLossGrace)
				synctest.Wait()
				want := 0
				if outcome == "release" || outcome == "exit" || outcome == "replacement timeout" {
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
	for _, replaceLaunch := range []bool{false, true} {
		name := "Should cancel a loss report when the proxy recovers"
		if replaceLaunch {
			name = "Should cancel a loss report when the launch is replaced"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				service, request, first, second := newHostedHandoffFixture(t)
				service.bindNonceTTL = 5 * service.toolsLossGrace
				started := make(chan context.Context, 1)
				service.toolsLost = func(context.Context, string) (func(context.Context) error, error) {
					return func(ctx context.Context) error {
						started <- ctx
						<-ctx.Done()
						return ctx.Err()
					}, nil
				}
				old := bindHostedHandoff(t, service, request, first)
				serveHostedHandoff(t, service, old, first, "old-catalog")
				if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
					t.Fatal(err)
				}
				report := <-started
				if replaceLaunch {
					if _, err := service.Launch(
						t.Context(),
						HostedLaunchRequest{SessionID: request.SessionID},
					); err != nil {
						t.Fatal(err)
					}
				} else {
					fresh := bindHostedHandoff(t, service, request, second)
					serveHostedHandoff(t, service, fresh, second, "new-catalog")
				}
				if !errors.Is(report.Err(), context.Canceled) {
					t.Fatalf("stale loss report context = %v, want canceled", report.Err())
				}
			})
		})
	}
}

// Invariant: a loss marker cannot commit after recovery or launch replacement.
// Owner: hosted tool loss reporting; store.ExecuteWrite exercises the transcript commit guard.
func TestHostedToolsLossCommit(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"no change", "recovery", "replacement"} {
		t.Run("Should fence a loss report during "+change, func(t *testing.T) {
			t.Parallel()
			service, request, first, second := newHostedHandoffFixture(t)
			service.bindNonceTTL = time.Minute
			old := bindHostedHandoff(t, service, request, first)
			serveHostedHandoff(t, service, old, first, "old-catalog")
			if err := service.ReleaseBindForPeer(t.Context(), old.BindID, first); err != nil {
				t.Fatal(err)
			}

			db := openHostedLossTestDB(t)
			service.mu.Lock()
			report, cancel := service.beginToolsReportLocked(service.launches[request.SessionID])
			service.mu.Unlock()
			t.Cleanup(cancel)
			atCommit, proceed := make(chan struct{}), make(chan struct{})
			// Ignore cancellation here to exercise the guard that serializes the actual commit.
			commitCtx := store.ContextWithMutationCommitFence(
				context.WithoutCancel(report),
				func(context.Context) error {
					close(atCommit)
					<-proceed
					return nil
				},
			)
			result := make(chan error, 1)
			go func() {
				result <- store.ExecuteWrite(commitCtx, db, func(ctx context.Context, tx *store.WriteTx) error {
					_, err := tx.ExecContext(ctx, `INSERT INTO notices VALUES ('tools unavailable')`)
					return err
				})
			}()
			select {
			case <-atCommit:
			case err := <-result:
				t.Fatalf("write ended before the commit boundary: %v", err)
			}
			applyHostedLossTestChange(t, service, request, second, change, proceed)
			err := <-result
			want := 1
			if change == "no change" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				want = 0
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("obsolete write = %v, want canceled", err)
				}
			}
			var count int
			if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM notices`).
				Scan(&count); err != nil ||
				count != want {
				t.Fatalf("durable notices = %d, error %v, want %d", count, err, want)
			}
		})
	}
}

func openHostedLossTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(t.Context(), `CREATE TABLE notices (summary TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return db
}

func applyHostedLossTestChange(
	t *testing.T,
	service *HostedService,
	request HostedBindRequest,
	peer PeerInfo,
	change string,
	proceed chan<- struct{},
) {
	t.Helper()
	defer close(proceed)
	switch change {
	case "recovery":
		fresh := bindHostedHandoff(t, service, request, peer)
		serveHostedHandoff(t, service, fresh, peer, "new-catalog")
	case "replacement":
		if _, err := service.Launch(t.Context(), HostedLaunchRequest{SessionID: request.SessionID}); err != nil {
			t.Fatal(err)
		}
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
	service.proxyParent = func(_ context.Context, pid int) hostedProxyParent {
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
	t.Cleanup(func() { service.ReleaseSession(context.WithoutCancel(t.Context()), sessionID) })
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
