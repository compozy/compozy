package daemon

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/admission"
	compozycontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/httpapi"
	apitest "github.com/compozy/compozy/internal/api/testutil"
	"github.com/compozy/compozy/internal/api/udsapi"
	"github.com/compozy/compozy/internal/doctor"
	"github.com/gin-gonic/gin"
)

type stubHostLoadSnapshotSource struct {
	snapshot admission.LoadSnapshot
}

func (s stubHostLoadSnapshotSource) Snapshot() admission.LoadSnapshot {
	return s.snapshot
}

func TestDaemonHostLoadSnapshotSource(t *testing.T) {
	t.Parallel()

	t.Run("Should use the injected host load source and skip starting the OS load monitor", func(t *testing.T) {
		t.Parallel()
		sampledAt := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		want := admission.LoadSnapshot{
			Enabled:        true,
			Supported:      true,
			LogicalCPUs:    8,
			Load1:          2,
			NormalizedLoad: 0.25,
			Memory:         admission.MemorySnapshot{Total: 16 << 30, Available: 12 << 30},
			SampledAt:      sampledAt,
		}
		source := stubHostLoadSnapshotSource{snapshot: want}
		d, err := New(WithHomePaths(testHomePaths(t)), WithHostLoadSnapshotSource(source))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}

		state := &bootState{logger: discardLogger()}
		var cleanup bootCleanup
		if err := d.bootHostLoadMonitor(t.Context(), state, &cleanup); err != nil {
			t.Fatalf("bootHostLoadMonitor() error = %v", err)
		}
		if state.runtimeWorkers.hostLoad != nil {
			t.Fatal("bootHostLoadMonitor() started an OS load monitor despite an injected source")
		}
		if len(cleanup.fns) != 0 {
			t.Fatalf("cleanup callbacks = %d, want 0 when host load source is injected", len(cleanup.fns))
		}
		got := d.hostLoadSnapshotSource(state.runtimeWorkers.hostLoad)
		if got == nil || got.Snapshot() != want {
			t.Fatalf("hostLoadSnapshotSource() = %#v, want snapshot %+v", got, want)
		}
	})

	t.Run("Should fall back to nil or the runtime load monitor without an override", func(t *testing.T) {
		t.Parallel()
		d, err := New(WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		if got := d.hostLoadSnapshotSource(nil); got != nil {
			t.Fatalf("hostLoadSnapshotSource(nil) = %#v, want untyped nil interface", got)
		}
		monitor := admission.NewLoadMonitor(admission.LoadMonitorConfig{})
		if got := d.hostLoadSnapshotSource(monitor); got != doctor.HostLoadSnapshotSource(monitor) {
			t.Fatalf("hostLoadSnapshotSource(monitor) = %#v, want runtime monitor", got)
		}
	})
}

func TestServerOptionsForwardDaemonClockAndHostLoad(t *testing.T) {
	t.Parallel()

	t.Run("Should forward injected HostLoad and daemon Now to HTTP and UDS servers", func(t *testing.T) {
		t.Parallel()
		fixedNow := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		want := admission.LoadSnapshot{
			Enabled:        true,
			Supported:      true,
			LogicalCPUs:    8,
			Load1:          2,
			NormalizedLoad: 0.25,
			Memory:         admission.MemorySnapshot{Total: 16 << 30, Available: 12 << 30},
			SampledAt:      fixedNow,
		}
		home := testHomePaths(t)
		deps := RuntimeDeps{
			HomePaths: home,
			Config:    testConfig(t, home),
			Logger:    discardLogger(),
			HostLoad:  stubHostLoadSnapshotSource{snapshot: want},
			StartedAt: fixedNow,
			Now:       func() time.Time { return fixedNow },
		}

		engines := map[string]*gin.Engine{
			"HTTP": newHostLoadTestServerEngine(t, &deps, true),
			"UDS":  newHostLoadTestServerEngine(t, &deps, false),
		}
		for transport, engine := range engines {
			assertServerHostResourcesAndClock(t, transport, engine, fixedNow, want)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, apitest.NewRequest(t, http.MethodGet, compozycontract.HostLimitsPath, http.NoBody))
			var limits compozycontract.HostLimitsResponse
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &limits) != nil || limits.Calculated != 4 {
				t.Fatalf("%s host limits = %d, %s", transport, rec.Code, rec.Body)
			}
			rec = httptest.NewRecorder()
			engine.ServeHTTP(
				rec,
				apitest.NewRequest(t, http.MethodPost, compozycontract.HostReservationsPath, http.NoBody),
			)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s local reservation = %d, want 403", transport, rec.Code)
			}
		}
	})
}

func newHostLoadTestServerEngine(t *testing.T, deps *RuntimeDeps, httpTransport bool) *gin.Engine {
	t.Helper()
	engine := gin.New()
	if httpTransport {
		options := append(
			httpServerOptions(deps),
			httpapi.WithEngine(engine),
			// RuntimeDeps.Terminals is a nil *terminal.Service here. Pass an untyped
			// nil so the server skips the terminal catalog.
			httpapi.WithTerminalProvider(nil),
			httpapi.WithSessionManager(&fakeSessionManager{}),
			httpapi.WithObserver(apitest.StubObserver{}),
			httpapi.WithWorkspaceResolver(apitest.StubWorkspaceService{}),
		)
		if _, err := httpapi.New(options...); err != nil {
			t.Fatalf("httpapi.New() error = %v", err)
		}
		return engine
	}
	options := append(
		udsServerOptions(deps),
		udsapi.WithEngine(engine),
		udsapi.WithTerminalProvider(nil),
		udsapi.WithSocketPath(shortSocketPath(t)),
		udsapi.WithSessionManager(&fakeSessionManager{}),
		udsapi.WithObserver(apitest.StubObserver{}),
		udsapi.WithWorkspaceResolver(apitest.StubWorkspaceService{}),
	)
	if _, err := udsapi.New(options...); err != nil {
		t.Fatalf("udsapi.New() error = %v", err)
	}
	return engine
}

func assertServerHostResourcesAndClock(
	t *testing.T,
	transport string,
	engine *gin.Engine,
	fixedNow time.Time,
	want admission.LoadSnapshot,
) {
	t.Helper()
	assertServerHostResources(t, transport, engine, fixedNow, want)
	assertServerDoctorClock(t, transport, engine, fixedNow)
}

func assertServerHostResources(
	t *testing.T,
	transport string,
	engine *gin.Engine,
	fixedNow time.Time,
	want admission.LoadSnapshot,
) {
	t.Helper()
	recorder := httptest.NewRecorder()
	req := apitest.NewRequest(t, http.MethodGet, compozycontract.HostResourcesPath, http.NoBody)
	engine.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf(
			"%s GET %s = %d, body=%s",
			transport,
			compozycontract.HostResourcesPath,
			recorder.Code,
			recorder.Body.String(),
		)
	}
	var resources compozycontract.HostResourcesResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &resources); err != nil {
		t.Fatalf("%s decode host resources: %v", transport, err)
	}
	if resources.CPUUtil == nil || resources.MemTotal == nil || resources.MemAvailable == nil {
		t.Fatalf("%s host resources missing fields: %+v", transport, resources)
	}
	if resources.CPUCount != want.LogicalCPUs || *resources.CPUUtil != want.NormalizedLoad ||
		*resources.MemTotal != want.Memory.Total || *resources.MemAvailable != want.Memory.Available ||
		!resources.SampledAt.Equal(fixedNow) {
		t.Fatalf("%s host resources = %+v, want %+v", transport, resources, want)
	}
}

func assertServerDoctorClock(
	t *testing.T,
	transport string,
	engine *gin.Engine,
	fixedNow time.Time,
) {
	t.Helper()
	recorder := httptest.NewRecorder()
	path := "/api/doctor?only=" + doctor.HostLoadProbeID
	req := apitest.NewRequest(t, http.MethodGet, path, http.NoBody)
	engine.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s GET %s = %d, body=%s", transport, path, recorder.Code, recorder.Body.String())
	}
	var report compozycontract.DoctorPayload
	if err := json.Unmarshal(recorder.Body.Bytes(), &report); err != nil {
		t.Fatalf("%s decode doctor payload: %v", transport, err)
	}
	if !report.GeneratedAt.Equal(fixedNow) {
		t.Fatalf("%s doctor generated_at = %s, want %s", transport, report.GeneratedAt, fixedNow)
	}
	if len(report.Items) != 1 || report.Items[0].ID != doctor.HostLoadProbeID {
		t.Fatalf("%s doctor items = %+v, want single %s item", transport, report.Items, doctor.HostLoadProbeID)
	}
}
