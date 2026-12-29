package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	loggerpkg "github.com/compozy/compozy/internal/logger"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestRegistry(t *testing.T) {
	t.Parallel()

	t.Run("Should reject duplicate probe identifiers", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		probe := &ProbeFunc{ProbeID: "doctor.a", ProbeCategory: contract.CategoryDaemon}
		if err := registry.Register(probe); err != nil {
			t.Fatalf("Register(first) error = %v", err)
		}
		if err := registry.Register(probe); err == nil {
			t.Fatal("Register(duplicate) error = nil, want duplicate failure")
		}
	})

	t.Run("Should return probes sorted by identifier", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		for _, probe := range []*ProbeFunc{
			{ProbeID: "doctor.z", ProbeCategory: contract.CategoryDaemon},
			{ProbeID: "doctor.a", ProbeCategory: contract.CategoryDaemon},
		} {
			if err := registry.Register(probe); err != nil {
				t.Fatalf("Register(%s) error = %v", probe.ProbeID, err)
			}
		}
		probes := registry.Probes()
		if got, want := probes[0].ID(), "doctor.a"; got != want {
			t.Fatalf("first probe ID = %q, want %q", got, want)
		}
	})
}

func TestDeadEntityProbe(t *testing.T) {
	t.Parallel()

	t.Run("Should emit redacted read-only diagnostics for the selected runtime family", func(t *testing.T) {
		t.Parallel()

		workspace := workspacepkg.Workspace{ID: "ws-reliability", Name: "Reliability"}
		source := deadEntityProbeSource{entities: map[string][]store.DeadEntity{
			workspace.ID: {
				{
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: workspace.ID,
					Kind:        store.DeadEntityKindMCPSidecar,
					EntityID:    "github",
					Reason:      "invalid api_key=super-secret",
					MarkedAt:    time.Date(2026, 7, 15, 19, 0, 0, 0, time.UTC),
				},
				{
					ProfileID:   "01ARZ3NDEKTSV4RRFFQ69G5FAV",
					WorkspaceID: workspace.ID,
					Kind:        store.DeadEntityKindMCPSidecar,
					EntityID:    "github",
					Reason:      "profile-specific outage",
					MarkedAt:    time.Date(2026, 7, 15, 19, 0, 1, 0, time.UTC),
				},
				{
					WorkspaceID: workspace.ID,
					Kind:        store.DeadEntityKindExtension,
					EntityID:    "tool-provider",
					Reason:      "extension unavailable",
					MarkedAt:    time.Date(2026, 7, 15, 19, 1, 0, 0, time.UTC),
				},
			},
		}}
		registry := NewRegistry()
		if err := registry.Register(&DeadEntityProbe{
			Source:     source,
			Workspaces: deadEntityProbeWorkspaceSource{workspaces: []workspacepkg.Workspace{workspace}},
			Kind:       store.DeadEntityKindMCPSidecar,
		}); err != nil {
			t.Fatalf("Register(dead entity probe) error = %v", err)
		}
		runner := NewRunner(registry)
		items, err := runner.Run(t.Context(), RunOptions{Only: []string{contract.CategoryMCP}})
		if err != nil {
			t.Fatalf("Run(mcp) error = %v", err)
		}
		if len(items) != 2 {
			t.Fatalf("Run(mcp) items = %#v, want one diagnostic per profile owner", items)
		}
		item := items[0]
		if item.Code != contract.CodeMCPServerUnavailable || item.Category != contract.CategoryMCP {
			t.Fatalf("dead MCP diagnostic = %#v, want MCP unavailable", item)
		}
		if item.SuggestedCommand != "" {
			t.Fatalf("SuggestedCommand = %q, want read-only diagnosis without revive command", item.SuggestedCommand)
		}
		if item.ID == items[1].ID {
			t.Fatalf("profile-owned diagnostic IDs collide: %#v", items)
		}
		if got, ok := item.Evidence["profile_id"].(string); !ok || got == "" {
			t.Fatalf("diagnostic profile evidence = %#v, want non-empty owner", item.Evidence["profile_id"])
		}
		reason, ok := item.Evidence["reason"].(string)
		if !ok || strings.Contains(reason, "super-secret") || !strings.Contains(reason, "[REDACTED]") {
			t.Fatalf("diagnostic reason = %#v, want redacted evidence", item.Evidence["reason"])
		}
	})

	t.Run("Should return no diagnostic when no durable mark matches the kind", func(t *testing.T) {
		t.Parallel()

		probe := &DeadEntityProbe{
			Source:     deadEntityProbeSource{},
			Workspaces: deadEntityProbeWorkspaceSource{workspaces: []workspacepkg.Workspace{{ID: "ws-empty"}}},
			Kind:       store.DeadEntityKindExtension,
		}
		items, err := probe.Run(t.Context(), &ProbeEnv{})
		if err != nil {
			t.Fatalf("Run(empty) error = %v", err)
		}
		if len(items) != 0 {
			t.Fatalf("Run(empty) = %#v, want no noise", items)
		}
	})
}

type deadEntityProbeSource struct {
	entities map[string][]store.DeadEntity
}

func (s deadEntityProbeSource) List(
	_ context.Context,
	workspaceID string,
) ([]store.DeadEntity, error) {
	return append([]store.DeadEntity(nil), s.entities[workspaceID]...), nil
}

type deadEntityProbeWorkspaceSource struct {
	workspaces []workspacepkg.Workspace
}

func (s deadEntityProbeWorkspaceSource) List(context.Context) ([]workspacepkg.Workspace, error) {
	return append([]workspacepkg.Workspace(nil), s.workspaces...), nil
}

func TestRunner(t *testing.T) {
	t.Parallel()

	t.Run("Should sanitize returned probe diagnostics", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		if err := registry.Register(&ProbeFunc{
			ProbeID:       "doctor.provider.auth",
			ProbeCategory: contract.CategoryProvider,
			RunFunc: func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
				return []contract.DiagnosticItem{
					diagnostics.NewItem(diagnostics.ItemSpec{
						ID:            "doctor.provider.auth",
						Code:          contract.CodeProviderNotAuthenticated,
						Category:      contract.CategoryProvider,
						Title:         "Provider auth",
						Message:       "stderr token=probe-secret",
						Severity:      contract.SeverityWarn,
						DataFreshness: contract.FreshnessLive,
					},
						diagnostics.WithEvidence(map[string]any{"access_token": "secret-value"}),
					),
				}, nil
			},
		}); err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		runner := NewRunner(registry)

		items, err := runner.Run(t.Context(), RunOptions{})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(items))
		}
		if strings.Contains(items[0].Message, "probe-secret") {
			t.Fatalf("Diagnostic message = %q leaked secret", items[0].Message)
		}
		if items[0].Evidence["access_token"] != "[REDACTED]" {
			t.Fatalf("Evidence[access_token] = %#v, want redacted marker", items[0].Evidence["access_token"])
		}
	})

	t.Run("Should return structured diagnostic when probe fails", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		if err := registry.Register(&ProbeFunc{
			ProbeID:       "doctor.provider.cli",
			ProbeCategory: contract.CategoryProvider,
			RunFunc: func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
				return nil, errors.New("provider stderr token=raw-secret")
			},
		}); err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		runner := NewRunner(registry)

		items, err := runner.Run(t.Context(), RunOptions{})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(items))
		}
		if items[0].Code != contract.CodeProbeFailed {
			t.Fatalf("failure Code = %q, want %q", items[0].Code, contract.CodeProbeFailed)
		}
		if items[0].Category != contract.CategoryDaemon {
			t.Fatalf("failure Category = %q, want %q", items[0].Category, contract.CategoryDaemon)
		}
		if items[0].Severity != contract.SeverityError {
			t.Fatalf("failure Severity = %q, want %q", items[0].Severity, contract.SeverityError)
		}
		if items[0].DataFreshness != contract.FreshnessLive {
			t.Fatalf("failure DataFreshness = %q, want %q", items[0].DataFreshness, contract.FreshnessLive)
		}
		if strings.Contains(items[0].Message, "raw-secret") {
			t.Fatalf("failure Message = %q leaked raw error", items[0].Message)
		}
	})

	t.Run("Should convert a probe panic into a sanitized diagnostic", func(t *testing.T) {
		t.Parallel()

		const secret = "doctor-panic-secret-value"
		registry := NewRegistry()
		if err := registry.Register(&ProbeFunc{
			ProbeID:       "doctor.provider.panic",
			ProbeCategory: contract.CategoryProvider,
			RunFunc: func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
				panic("provider panic token=" + secret)
			},
		}); err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		runner := NewRunner(registry)

		items, err := runner.Run(t.Context(), RunOptions{})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(items))
		}
		if items[0].Code != contract.CodeProbeFailed {
			t.Fatalf("panic Code = %q, want %q", items[0].Code, contract.CodeProbeFailed)
		}
		if items[0].Category != contract.CategoryDaemon {
			t.Fatalf("panic Category = %q, want %q", items[0].Category, contract.CategoryDaemon)
		}
		if items[0].Severity != contract.SeverityError {
			t.Fatalf("panic Severity = %q, want %q", items[0].Severity, contract.SeverityError)
		}
		if items[0].DataFreshness != contract.FreshnessLive {
			t.Fatalf("panic DataFreshness = %q, want %q", items[0].DataFreshness, contract.FreshnessLive)
		}
		serialized, err := json.Marshal(items[0])
		if err != nil {
			t.Fatalf("json.Marshal(panic diagnostic) error = %v", err)
		}
		if strings.Contains(string(serialized), secret) {
			t.Fatalf("panic diagnostic = %s leaked secret", serialized)
		}
	})

	t.Run("Should classify probe timeouts as timeout diagnostics", func(t *testing.T) {
		t.Parallel()

		registry := NewRegistry()
		if err := registry.Register(&ProbeFunc{
			ProbeID:       "doctor.daemon.timeout",
			ProbeCategory: contract.CategoryDaemon,
			RunFunc: func(ctx context.Context, _ *ProbeEnv) ([]contract.DiagnosticItem, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}); err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		runner := NewRunner(registry)

		items, err := runner.Run(t.Context(), RunOptions{ProbeTimeout: time.Millisecond})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(items))
		}
		if items[0].Code != contract.CodeProbeTimeout {
			t.Fatalf("timeout Code = %q, want %q", items[0].Code, contract.CodeProbeTimeout)
		}
	})

	t.Run("Should time out a probe that never observes cancellation", func(t *testing.T) {
		t.Parallel()

		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		registry := NewRegistry()
		if err := registry.Register(&ProbeFunc{
			ProbeID:       "doctor.daemon.uncooperative",
			ProbeCategory: contract.CategoryDaemon,
			RunFunc: func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
				<-release
				return nil, nil
			},
		}); err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		runner := NewRunner(registry)

		type runOutcome struct {
			items []contract.DiagnosticItem
			err   error
		}
		outcome := make(chan runOutcome, 1)
		ctx := t.Context()
		go func() {
			items, runErr := runner.Run(ctx, RunOptions{ProbeTimeout: 10 * time.Millisecond})
			outcome <- runOutcome{items: items, err: runErr}
		}()

		budget := time.NewTimer(5 * time.Second)
		defer budget.Stop()
		var observed runOutcome
		select {
		case observed = <-outcome:
		case <-budget.C:
			t.Fatal("Run() never returned, want the per-probe deadline enforced against an uncooperative probe")
		}
		if observed.err != nil {
			t.Fatalf("Run() error = %v", observed.err)
		}
		if len(observed.items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(observed.items))
		}
		if observed.items[0].Code != contract.CodeProbeTimeout {
			t.Fatalf("timeout Code = %q, want %q", observed.items[0].Code, contract.CodeProbeTimeout)
		}
	})
}

// Invariant: a filter selects items, and a filter that selects nothing never looks healthy.
func TestRunnerFilters(t *testing.T) {
	t.Parallel()

	item := func(id, code, category, severity string) contract.DiagnosticItem {
		return diagnostics.NewItem(diagnostics.ItemSpec{
			ID: id, Code: code, Category: category, Title: id, Message: id,
			Severity: severity, DataFreshness: contract.FreshnessLive,
		})
	}
	registry := NewRegistry()
	for _, probe := range []*ProbeFunc{
		{
			ProbeID: "runtime.status", ProbeCategory: contract.CategoryDaemon,
			ProbeItemCategories: []string{contract.CategoryConfig, contract.CategoryMCP},
			RunFunc: func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
				return []contract.DiagnosticItem{
					item("daemon", contract.CodeDaemonStatusOK, contract.CategoryDaemon, contract.SeverityOK),
					item("config", contract.CodeConfigValidated, contract.CategoryConfig, contract.SeverityOK),
					item("mcp", contract.CodeMCPAuthRequired, contract.CategoryMCP, contract.SeverityWarn),
				}, nil
			},
		},
		{
			ProbeID: "runtime.providers", ProbeCategory: contract.CategoryProvider,
			RunFunc: func(context.Context, *ProbeEnv) ([]contract.DiagnosticItem, error) {
				return []contract.DiagnosticItem{item(
					"provider", contract.CodeProviderAuthenticated, contract.CategoryProvider, contract.SeverityOK,
				)}, nil
			},
		},
	} {
		if err := registry.Register(probe); err != nil {
			t.Fatal(err)
		}
	}
	runner := NewRunner(registry)

	for _, test := range []struct {
		name string
		opts RunOptions
		want []string
	}{
		{
			name: "Should report the MCP items of a probe with another category",
			opts: RunOptions{Only: []string{contract.CategoryProvider, contract.CategoryMCP}},
			want: []string{"provider", "mcp"},
		},
		{
			name: "Should report every item of a selected probe",
			opts: RunOptions{Only: []string{"runtime.status"}}, want: []string{"daemon", "config", "mcp"},
		},
		{
			name: "Should drop only the items of an excluded category",
			opts: RunOptions{Exclude: []string{contract.CategoryDaemon}}, want: []string{"provider", "config", "mcp"},
		},
		{
			name: "Should drop an excluded probe",
			opts: RunOptions{Exclude: []string{"runtime.status"}}, want: []string{"provider"},
		},
		{
			name: "Should accept an excluded category that no probe reports",
			opts: RunOptions{Exclude: []string{contract.CategoryVault, "runtime.status"}}, want: []string{"provider"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			items, err := runner.Run(t.Context(), test.opts)
			if err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			var got []string
			for _, reported := range items {
				got = append(got, reported.ID)
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("Run(%+v) items = %v, want %v", test.opts, got, test.want)
			}
		})
	}

	for _, opts := range []RunOptions{
		{Only: []string{"providers"}}, {Exclude: []string{"providers"}}, {Only: []string{contract.CategoryVault}},
	} {
		t.Run(fmt.Sprintf("Should refuse only=%v exclude=%v", opts.Only, opts.Exclude), func(t *testing.T) {
			t.Parallel()
			_, err := runner.Run(t.Context(), opts)
			unknown, ok := errors.AsType[*UnknownSelectorError](err)
			if !ok || !slices.Contains(unknown.Valid, contract.CategoryMCP) ||
				!slices.Contains(unknown.Valid, "runtime.providers") {
				t.Fatalf("Run(%+v) error = %v, want the unknown filter and the valid names", opts, err)
			}
		})
	}

	// Invariant: one slow probe does not use the time of the others.
	t.Run("Should run the probes at the same time", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			slow := NewRegistry()
			for index := range 4 {
				if err := slow.Register(&ProbeFunc{
					ProbeID: fmt.Sprintf("probe-%d", index), ProbeCategory: contract.CategoryDaemon,
					RunFunc: func(ctx context.Context, _ *ProbeEnv) ([]contract.DiagnosticItem, error) {
						<-ctx.Done()
						return nil, ctx.Err()
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
			started := time.Now()
			items, err := NewRunner(slow).Run(t.Context(), RunOptions{ProbeTimeout: time.Second})
			if err != nil || len(items) != 4 {
				t.Fatalf("Run() = %d items, %v; want one timeout for each probe", len(items), err)
			}
			if elapsed := time.Since(started); elapsed != time.Second {
				t.Fatalf("Run() took %s, want the limit of one probe", elapsed)
			}
		})
	})
}

func TestStatus(t *testing.T) {
	t.Parallel()

	t.Run("Should keep informational diagnostics from changing the status of a report", func(t *testing.T) {
		t.Parallel()

		if got := Status([]contract.DiagnosticItem{{
			ID:       "doctor.provider.status",
			Code:     "provider.info",
			Category: contract.CategoryProvider,
			Severity: contract.SeverityInfo,
		}}); got != contract.SeverityOK {
			t.Fatalf("Status(info) = %q, want %q", got, contract.SeverityOK)
		}
	})
}

func TestRuntimeMemoryProbe(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		resident  uint64
		available bool
		outside   int64
	}{
		{"Should subtract only the memory that Go still holds", 1000, true, 400},
		{"Should report zero when Go holds more than the footprint", 500, true, 0},
		{"Should omit the estimate when the footprint is unavailable", 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			snapshot := RuntimeMemorySnapshot{
				Enabled: true, CapturedAt: time.Unix(200, 0), ResidentMemoryAvailable: tc.available,
				ResidentMemoryBytes: tc.resident, RuntimeSysBytes: 700, HeapReleasedBytes: 100,
				SQLiteCacheBytes: 77, ToolCatalogs: 3, ToolCatalogBytes: 45,
				SessionRows: 6, SessionRowsBytes: 78, HistoryCacheBytes: 91,
				HostedSessionsHTTP: 5, HostedSessionsStdio: 2,
			}
			probe := RuntimeMemoryProbe{Source: runtimeMemorySnapshotSourceStub{snapshot: snapshot}}
			items, err := probe.Run(t.Context(), &ProbeEnv{})
			if err != nil || len(items) != 1 {
				t.Fatalf("Run() = %v, %v", items, err)
			}
			evidence := items[0].Evidence
			outside, present := evidence["non_go_memory_bytes"]
			if present != tc.available || (present && outside != tc.outside) {
				t.Fatalf("non-Go memory = %v, present = %v", outside, present)
			}
			for name, want := range map[string]int64{
				"sqlite_cache_bytes": 77, "tool_catalogs": 3, "tool_catalog_bytes": 45,
				"session_rows": 6, "session_rows_bytes": 78, "history_cache_bytes": 91,
				"hosted_sessions_http": 5, "hosted_sessions_stdio": 2,
			} {
				if got := evidence[name]; got != want {
					t.Fatalf("%s = %v, want %d", name, got, want)
				}
			}
		})
	}

	t.Run("Should return a populated periodic snapshot", func(t *testing.T) {
		t.Parallel()

		capturedAt := time.Date(2026, 7, 15, 12, 30, 0, 0, time.UTC)
		probe := &RuntimeMemoryProbe{Source: runtimeMemorySnapshotSourceStub{
			snapshot: RuntimeMemorySnapshot{
				Enabled:                 true,
				Active:                  true,
				CapturedAt:              capturedAt,
				Phase:                   "periodic",
				ResidentMemoryBytes:     4096,
				ResidentMemoryPeakBytes: 8192,
				ResidentMemoryKind:      "current",
				ResidentMemoryAvailable: true,
				HeapAllocBytes:          2048,
				HeapInUseBytes:          3072,
				HeapIdleBytes:           1024,
				HeapReleasedBytes:       512,
				RuntimeSysBytes:         5120,
				Goroutines:              9,
				UptimeSeconds:           60,
			},
		}}
		items, err := probe.Run(t.Context(), &ProbeEnv{})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(items))
		}
		item := items[0]
		if item.ID != RuntimeMemoryProbeID || item.Code != contract.CodeDaemonStatusOK ||
			item.Severity != contract.SeverityOK {
			t.Fatalf("Run() item = %#v, want healthy runtime memory diagnostic", item)
		}
		if item.Evidence["phase"] != "periodic" ||
			item.Evidence["captured_at"] != capturedAt.Format(time.RFC3339Nano) ||
			item.Evidence["resident_memory_bytes"] != uint64(4096) ||
			item.Evidence["resident_memory_peak_bytes"] != uint64(8192) ||
			item.Evidence["heap_alloc_bytes"] != uint64(2048) ||
			item.Evidence["heap_idle_bytes"] != uint64(1024) ||
			item.Evidence["heap_released_bytes"] != uint64(512) ||
			item.Evidence["runtime_sys_bytes"] != uint64(5120) ||
			item.Evidence["goroutines"] != 9 {
			t.Fatalf("Run() evidence = %#v, want populated periodic snapshot", item.Evidence)
		}
	})

	t.Run("Should report interval zero as disabled deterministically", func(t *testing.T) {
		t.Parallel()

		probe := &RuntimeMemoryProbe{Source: runtimeMemorySnapshotSourceStub{
			snapshot: RuntimeMemorySnapshot{Phase: "disabled"},
		}}
		items, err := probe.Run(t.Context(), &ProbeEnv{})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("Run() item count = %d, want 1", len(items))
		}
		item := items[0]
		if item.Code != contract.CodeDaemonStatusOK || item.Severity != contract.SeverityOK ||
			item.Evidence["enabled"] != false || item.Evidence["active"] != false ||
			item.Evidence["phase"] != "disabled" || item.Evidence["captured_at"] != "" {
			t.Fatalf("Run() disabled item = %#v, want deterministic disabled diagnostic", item)
		}
	})
}

func TestSubprocessHealthProbe(t *testing.T) {
	t.Parallel()

	t.Run("Should report an unhealthy verdict as degraded with a redacted reason", func(t *testing.T) {
		t.Parallel()

		checkedAt := time.Date(2026, 7, 16, 9, 30, 0, 0, time.UTC)
		probe := &SubprocessHealthProbe{Source: subprocessHealthSnapshotSourceStub{
			snapshots: []session.SubprocessHealthSnapshot{{
				SessionID:   "sess-health",
				WorkspaceID: "ws-health",
				AgentName:   "coder",
				Health: subprocess.HealthState{
					Healthy:             false,
					Message:             "api_key=super-secret probe failed",
					LastCheckedAt:       checkedAt,
					ConsecutiveFailures: 3,
					LastError:           "context deadline exceeded",
				},
			}},
		}}

		items, err := probe.Run(t.Context(), &ProbeEnv{})
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
		if got, want := len(items), 1; got != want {
			t.Fatalf("Run() item count = %d, want %d", got, want)
		}
		item := diagnostics.RedactItem(items[0])
		if item.ID != SubprocessHealthProbeID || item.Severity != contract.SeverityWarn ||
			item.Code != contract.CodeDaemonHealthUnavailable {
			t.Fatalf("Run() item = %#v, want degraded subprocess diagnostic", item)
		}
		if !strings.Contains(item.Message, "probe failed") || strings.Contains(item.Message, "super-secret") {
			t.Fatalf("Run() message = %q, want redacted verdict reason", item.Message)
		}
		if item.Evidence["session_id"] != "sess-health" ||
			item.Evidence["workspace_id"] != "ws-health" ||
			item.Evidence["consecutive_failures"] != 3 {
			t.Fatalf("Run() evidence = %#v, want session/workspace/failure correlation", item.Evidence)
		}
	})
}

type runtimeMemorySnapshotSourceStub struct {
	snapshot RuntimeMemorySnapshot
}

type subprocessHealthSnapshotSourceStub struct {
	snapshots []session.SubprocessHealthSnapshot
}

func (s runtimeMemorySnapshotSourceStub) RuntimeMemorySnapshot() RuntimeMemorySnapshot {
	return s.snapshot
}

func (s subprocessHealthSnapshotSourceStub) SubprocessHealthSnapshots() []session.SubprocessHealthSnapshot {
	return append([]session.SubprocessHealthSnapshot(nil), s.snapshots...)
}

func TestSessionMetadataProbe(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		count        int
		wantSeverity string
	}{
		{name: "Should report readable persisted metadata", wantSeverity: contract.SeverityOK},
		{name: "Should report unreadable counts with a bounded evidence sample", count: 8, wantSeverity: contract.SeverityWarn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var failures loggerpkg.FailureSummary
			for i := range tc.count {
				failures.Add(fmt.Sprintf("session-%d", i), errors.New("invalid creation witness"))
			}
			registry := NewRegistry()
			if err := registry.Register(
				&SessionMetadataProbe{Source: metadataHealthSourceStub{failures: failures}},
			); err != nil {
				t.Fatal(err)
			}
			items, err := NewRunner(registry).Run(t.Context(), RunOptions{Only: []string{SessionMetadataProbeID}})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 || items[0].Severity != tc.wantSeverity ||
				items[0].Evidence["unreadable_count"] != tc.count {
				t.Fatalf("items = %#v", items)
			}
			encoded, err := json.Marshal(items[0].Evidence)
			if err != nil {
				t.Fatal(err)
			}
			var evidence struct {
				Samples []loggerpkg.FailureSample `json:"samples"`
				Omitted int                       `json:"omitted_count"`
			}
			if err := json.Unmarshal(encoded, &evidence); err != nil {
				t.Fatal(err)
			}
			if len(evidence.Samples) != min(tc.count, 5) || evidence.Omitted != max(tc.count-5, 0) {
				t.Fatalf("evidence = %#v", evidence)
			}
		})
	}
}

// Invariant: doctor names each session that the last start held back, with its cause and its next step,
// and a long list stays bounded and says how many sessions it omits.
func TestSessionRecoveryProbe(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, failures []session.RecoveryFailure) []contract.DiagnosticItem {
		t.Helper()
		registry := NewRegistry()
		if err := registry.Register(&SessionRecoveryProbe{Source: recoveryFailureSourceStub(failures)}); err != nil {
			t.Fatal(err)
		}
		items, err := NewRunner(registry).Run(t.Context(), RunOptions{Only: []string{SessionRecoveryProbeID}})
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	held := func(id string) session.RecoveryFailure {
		return session.NewRecoveryFailure(id, "ws-1", fmt.Errorf("open retained history: %w", store.ErrSchemaAhead))
	}

	t.Run("Should report a start that held no session back", func(t *testing.T) {
		t.Parallel()
		items := run(t, nil)
		if len(items) != 1 || items[0].Severity != contract.SeverityOK {
			t.Fatalf("items = %#v, want one passing item", items)
		}
	})

	t.Run("Should name the held session with its cause and next step", func(t *testing.T) {
		t.Parallel()
		items := run(t, []session.RecoveryFailure{held("sess-0123456789abcdef")})
		if len(items) != 1 {
			t.Fatalf("items = %#v, want one item for the held session", items)
		}
		item := items[0]
		if item.Severity != contract.SeverityWarn || !strings.Contains(item.Title, "sess-0123456789abcdef") ||
			!strings.Contains(item.Message, session.RecoveryCauseSchemaAhead.NextStep()) ||
			!strings.Contains(item.SuggestedCommand, "sess-0123456789abcdef") {
			t.Fatalf("item = %#v, want the session, its next step and a command", item)
		}
		reason, ok := item.Evidence["error"].(string)
		if item.Evidence["session_id"] != "sess-0123456789abcdef" || item.Evidence["workspace_id"] != "ws-1" ||
			item.Evidence["cause"] != string(session.RecoveryCauseSchemaAhead) ||
			!ok || !strings.Contains(reason, store.ErrSchemaAhead.Error()) {
			t.Fatalf("evidence = %#v, want the session and the typed cause", item.Evidence)
		}
	})

	t.Run("Should bound a long list and count the omitted sessions", func(t *testing.T) {
		t.Parallel()
		failures := make([]session.RecoveryFailure, 0, maxSessionRecoveryItems+3)
		for index := range maxSessionRecoveryItems + 3 {
			failures = append(failures, held(fmt.Sprintf("sess-%02d", index)))
		}
		items := run(t, failures)
		if len(items) != maxSessionRecoveryItems+1 {
			t.Fatalf("items = %d, want %d sessions and one summary", len(items), maxSessionRecoveryItems)
		}
		summary := items[slices.IndexFunc(items, func(item contract.DiagnosticItem) bool {
			return item.ID == SessionRecoveryProbeID
		})]
		if summary.Evidence["omitted_count"] != 3 || summary.Evidence["held_count"] != len(failures) {
			t.Fatalf("summary evidence = %#v, want 3 omitted sessions", summary.Evidence)
		}
	})
}

type recoveryFailureSourceStub []session.RecoveryFailure

func (s recoveryFailureSourceStub) RecoveryFailures() []session.RecoveryFailure { return s }

type metadataHealthSourceStub struct{ failures loggerpkg.FailureSummary }

func (s metadataHealthSourceStub) SessionMetadataHealth(context.Context) (int, loggerpkg.FailureSummary, error) {
	return 10, s.failures, nil
}
