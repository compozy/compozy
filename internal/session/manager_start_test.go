package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/runtimemcp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	shellquote "github.com/kballard/go-shellquote"
)

func TestSessionStartDropsUnrestrictedAgentModeUnderRestrictedPermissions(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should start without a globally preferred unrestricted mode when session permissions narrow",
		func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
			workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			workspace.Config = h.cfg
			h.resolver.upsert(&workspace)

			created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
				AgentName:   "coder",
				Workspace:   h.workspaceID,
				Permissions: compozyconfig.PermissionModeApproveReads,
			}))
			if err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			t.Cleanup(func() {
				if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
					t.Errorf("Stop() error = %v", err)
				}
			})
			if got := h.driver.startCalls[0].ACPOptions; len(got) != 0 {
				t.Fatalf("driver ACP options = %#v, want no unrestricted mode", got)
			}
		},
	)
	t.Run("Should retain the negotiated model without forcing a default at launch", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			if opts.PreferredModel != "" {
				t.Fatalf("forced model %q", opts.PreferredModel)
			}
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-default")
			proc.handle.setCaps(
				acp.Caps{ConfigOptions: []acp.SessionConfigOption{{ID: "model", CurrentValueID: "negotiated"}}},
			)
			return proc, nil
		}
		launch := &BackgroundLaunch{
			Agent: compozyconfig.ResolvedAgent{
				Name:     "coder",
				Provider: "custom",
				Command:  "account-driver",
				Harness:  compozyconfig.ProviderHarnessACP,
			},
			SpawnRole:   SpawnRoleActionReview,
			ProfileID:   store.DefaultProfileID,
			WorkspaceID: h.workspaceID,
		}
		if _, _, err := h.manager.RunBackgroundModel(
			t.Context(),
			launch,
			"review",
		); err != nil ||
			launch.Agent.Model != "negotiated" {
			t.Fatalf("model=%q err=%v", launch.Agent.Model, err)
		}
	})

	t.Run("Should isolate background calls from tools, other turns and stored transcripts", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		for _, role := range []string{SpawnRoleActionReview, SpawnRoleBackground} {
			launch := &BackgroundLaunch{
				Agent: compozyconfig.ResolvedAgent{
					Name: "coder", Provider: "custom", Model: "model", Command: "account-driver",
					Harness: compozyconfig.ProviderHarnessACP, Prompt: "private instructions",
				},
				SpawnRole: role, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			}
			output, done, err := h.manager.RunBackgroundModel(t.Context(), launch, "only this prompt")
			if err != nil || string(output) != "reply" || done.Usage == nil || done.TurnID == "" {
				t.Fatalf("background result = %q, %+v, %v", output, done, err)
			}
		}
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		calls := h.driver.startCalls
		if len(calls) != 2 || h.driver.stopCalls != 2 || calls[0].CompozySessionID == calls[1].CompozySessionID {
			t.Fatalf("starts = %d, stops = %d", len(calls), h.driver.stopCalls)
		}
		for i := range calls {
			call := &calls[i]
			if call.Permissions != compozyconfig.PermissionModeDenyAll || !call.InputOnly ||
				len(call.MCPServers) != 0 ||
				call.SystemPrompt != "" ||
				call.ResumeSessionID != "" ||
				call.ProfileID != store.DefaultProfileID ||
				call.Command != "account-driver" ||
				call.PreferredModel != "model" ||
				h.driver.promptCalls[i].Message != "only this prompt" {
				t.Fatal("background launch lost isolation or account identity")
			}
			if _, err := call.ToolGateway.Intercept(
				t.Context(),
				acp.ToolExecutionRequest{},
			); !errors.Is(
				err,
				acp.ErrPermissionDenied,
			) {
				t.Fatalf("tool error = %v", err)
			}
			for _, dir := range []string{call.Cwd, filepath.Join(h.homePaths.SessionsDir, call.CompozySessionID)} {
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("background directory %q remains: %v", dir, err)
				}
			}
		}
	})
	t.Run("Should keep verdict-only sessions at deny-all under a full-access agent override", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		workspace.Config.Agents.Overrides = map[string]compozyconfig.AgentOverride{
			"coder": {Permissions: string(compozyconfig.PermissionModeApproveAll)},
		}
		h.resolver.upsert(&workspace)

		created, err := h.manager.Create(t.Context(), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, RuntimeMode: RuntimeModeVerdictOnly,
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
		h.driver.mu.Lock()
		defer h.driver.mu.Unlock()
		start := h.driver.startCalls[0]
		if start.Permissions != compozyconfig.PermissionModeDenyAll || len(start.ACPOptions) != 0 {
			t.Fatalf("verdict-only launch = %s/%#v, want deny-all without unrestricted ACP options",
				start.Permissions, start.ACPOptions)
		}
	})
	t.Run("Should start with restricted permissions and no inherited unrestricted mode", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range workspace.Agents {
			if workspace.Agents[index].Name == "coder" {
				workspace.Agents[index].SetACPOptions([]compozyconfig.ACPOptionSelection{
					{ID: "mode", ValueID: "bypassPermissions"},
				})
			}
		}
		h.resolver.upsert(&workspace)

		created, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:   "coder",
			Workspace:   h.workspaceID,
			Permissions: compozyconfig.PermissionModeApproveReads,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
				t.Errorf("Stop() error = %v", err)
			}
		})
		if got := created.Info().EffectivePermissions; got != string(compozyconfig.PermissionModeApproveReads) {
			t.Fatalf("effective permissions = %q, want approve-reads", got)
		}
		if len(h.driver.startCalls) != 1 {
			t.Fatalf("driver start calls = %d, want 1", len(h.driver.startCalls))
		}
		if got := h.driver.startCalls[0].ACPOptions; len(got) != 0 {
			t.Fatalf("driver ACP options = %#v, want no unrestricted mode", got)
		}
	})
}

func TestFirstPromptAfterRuntimeSelectionSaveFailure(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name         string
		change       func(*Manager, context.Context, string, RuntimeSelection, int64) (*Info, error)
		clear        bool
		agentDefault bool
	}{
		{
			name:         "Should use the agent default after a failed first selection",
			change:       (*Manager).SetRestrictedRuntimeSelection,
			agentDefault: true,
		},
		{
			name:   "Should preserve the saved runtime after a failed phone selection",
			change: (*Manager).SetRestrictedRuntimeSelection,
		},
		{
			name:   "Should preserve the saved runtime after a failed shared selection",
			change: (*Manager).SetRuntimeSelection,
		},
		{
			name: "Should preserve the saved runtime after a failed clear",
			change: func(m *Manager, ctx context.Context, id string, _ RuntimeSelection, revision int64) (*Info, error) {
				return m.ClearRuntimeSelection(ctx, id, revision)
			},
			clear: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newDeriveHarness(t).harness
			ctx := t.Context()
			active := createUnboundSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, active.ID) })

			initial := active.Info()
			requested := RuntimeSelection{
				Provider:        "codex",
				Model:           "gpt-6-astra",
				ReasoningEffort: "high",
				Speed:           "fast",
			}
			if !tc.agentDefault {
				if _, err := h.manager.SetRuntimeSelection(
					ctx,
					active.ID,
					requested,
					initial.RuntimeSelectionRevision,
				); err != nil {
					t.Fatal(err)
				}
				active.mu.Lock()
				active.RuntimeFailure = "provider refused the saved runtime"
				active.runtimeFailureFromLiveApply = true
				active.mu.Unlock()
				if err := h.manager.persistSessionLifecycleState(ctx, active, false); err != nil {
					t.Fatal(err)
				}
				requested = RuntimeSelection{Provider: initial.Provider, Model: initial.Model}
			}
			before := active.Info()
			revision := before.RuntimeSelectionRevision

			err := withUnwritableRuntimeMeta(active, func() error {
				_, err := tc.change(h.manager, ctx, active.ID, requested, revision)
				return err
			})
			pathErr, ok := errors.AsType[*os.PathError](err)
			if !ok || pathErr.Path != active.MetaPath() {
				t.Fatalf("selection error = %v, want a file error before metadata publication", err)
			}
			after := active.Info()
			active.mu.RLock()
			failureFromLiveApply := active.runtimeFailureFromLiveApply
			active.mu.RUnlock()
			if !reflect.DeepEqual(after.SelectedRuntime, before.SelectedRuntime) ||
				after.RuntimeSelectionRevision != revision || after.RuntimeFailure != before.RuntimeFailure ||
				failureFromLiveApply == tc.agentDefault ||
				!after.UpdatedAt.Equal(before.UpdatedAt) {
				t.Fatalf(
					"active state after failed write = %+v, want the previous runtime, revision and failure",
					after,
				)
			}
			meta := readMeta(t, active.MetaPath())
			selected, durableRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
			if !reflect.DeepEqual(runtimeSelectionFromSessionStore(selected), before.SelectedRuntime) ||
				durableRevision != revision || meta.RuntimeFailureValue() != before.RuntimeFailure {
				t.Fatalf("metadata after failed write = %+v, want the previous runtime, revision and failure", meta)
			}

			result, err := h.manager.SendPrompt(ctx, active.ID, SendPromptOpts{
				Message: "Review the report", MessageID: "first", IdempotencyKey: "first-send",
			})
			if err != nil {
				t.Fatal(err)
			}
			collectEvents(t, result.Events)
			h.driver.mu.Lock()
			starts := slices.Clone(h.driver.startCalls)
			h.driver.mu.Unlock()
			wantProvider, wantModel := before.Provider, before.Model
			if before.SelectedRuntime != nil {
				wantProvider, wantModel = before.SelectedRuntime.Provider, before.SelectedRuntime.Model
			}
			if len(starts) != 1 {
				t.Fatalf("driver start count = %d, want 1", len(starts))
			}
			start := starts[0]
			wantPreferredModel := wantModel
			if tc.agentDefault {
				// Claude uses an ACP alias for the configured default model.
				wantPreferredModel = "default"
			}
			model := envValue(start.Env, "COMPOZY_MODEL")
			if start.ProviderName != wantProvider || start.PreferredModel != wantPreferredModel || model != wantModel {
				t.Fatalf("driver start provider/model/ACP model = %q/%q/%q, want %q/%q/%q",
					start.ProviderName, model, start.PreferredModel, wantProvider, wantModel, wantPreferredModel)
			}

			retry, err := tc.change(h.manager, ctx, active.ID, requested, revision)
			if err != nil {
				t.Fatalf("retry at revision %d: %v", revision, err)
			}
			if retry.RuntimeSelectionRevision != revision+1 {
				t.Fatalf("retry revision = %d, want %d", retry.RuntimeSelectionRevision, revision+1)
			}
			if tc.clear {
				if retry.SelectedRuntime != nil {
					t.Fatalf("retry selection = %+v, want no selection", retry.SelectedRuntime)
				}
			} else if retry.SelectedRuntime == nil || retry.SelectedRuntime.Model != requested.Model {
				t.Fatalf("retry selection = %+v, want model %s", retry.SelectedRuntime, requested.Model)
			}
		})
	}
}

func withUnwritableRuntimeMeta(active *Session, update func() error) error {
	active.mu.Lock()
	metaPath := active.metaPath
	active.metaPath = filepath.Join(metaPath, "blocked-meta.json")
	active.mu.Unlock()
	defer func() {
		active.mu.Lock()
		active.metaPath = metaPath
		active.mu.Unlock()
	}()
	return update()
}

func createUnboundSession(t *testing.T, h *harness) *Session {
	t.Helper()
	created, err := h.manager.CreateAccepted(t.Context(), new(CreateAcceptedOpts{
		Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
	}))
	if err != nil {
		t.Fatal(err)
	}
	active, ok := h.manager.Get(created.ID)
	if !ok || created.State != StateActive || created.RuntimeStatus != RuntimeStatusUnbound {
		t.Fatalf("expected an active unbound session, got %+v", created)
	}
	return active
}

func restartAfterAcceptance(t *testing.T) (*deriveHarness, *Session) {
	t.Helper()
	h := newDeriveHarness(t)
	active := createUnboundSession(t, h.harness)
	// A crash releases the recorder without writing a stop.
	if err := h.manager.closeSessionRecorder(active); err != nil {
		t.Fatal(err)
	}
	h.manager.removeActive(active.ID)
	h.restartManager(t)
	return h, active
}

// TestCreateAcceptedLogicalRuntimeLifecycle verifies deferred provider binding across creation, prompts, and resume.
func TestCreateAcceptedLogicalRuntimeLifecycle(t *testing.T) {
	t.Parallel()

	// Invariant: a failed logical create settles its catalog row and preserves a pre-existing directory.
	// Owner: accepted start cleanup. Suite: TestCreateAcceptedLogicalRuntimeLifecycle.
	t.Run("Should settle a failed create with a pre-existing directory", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		failure := errors.New("recorder unavailable")
		h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option {
			return WithStore(func(context.Context, store.SessionDBOwner, string) (EventRecorder, error) {
				return nil, failure
			})
		})
		const sessionID = "sess-existing-directory"
		dir := filepath.Join(h.manager.homePaths.SessionsDir, sessionID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		before, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{Session: CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, DesiredSessionID: sessionID,
		}}))
		if !errors.Is(err, failure) {
			t.Fatalf("CreateAccepted() = %v, want recorder failure", err)
		}
		after, err := os.Stat(dir)
		if err != nil || !os.SameFile(before, after) {
			t.Fatalf("session directory changed after failed create: %v", err)
		}
		rows, err := h.db.ListSessions(ctx, store.SessionListQuery{
			ID: sessionID, ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
		})
		if err != nil || len(rows) != 1 || rows[0].State != string(StateStopped) {
			t.Fatalf("catalog after failed create = %+v, %v, want stopped row", rows, err)
		}
		if _, active := h.manager.Get(sessionID); active {
			t.Fatal("failed create remained active")
		}
	})

	t.Run("Should register an instance main before exposing the accepted session", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		db := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, db, h)
		catalog := &statusReadCatalog{GlobalDB: db}
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog), WithEventLedger(db))
		cleanupTestManager(t, h.manager)
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID, AgentName: "coder",
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		created, err := h.manager.CreateAccepted(t.Context(), new(CreateAcceptedOpts{Session: CreateOpts{
			InstanceID: instance.ID, AgentName: "coder", Workspace: h.workspaceID,
		}}))
		if err != nil {
			t.Fatal(err)
		}
		caller, err := db.Instances().InstanceCaller(t.Context(), created.ID)
		if err != nil || caller.InstanceID != instance.ID {
			t.Fatalf("instance binding: %#v, %v", caller, err)
		}
		listsBefore := catalog.keyedLists(created.ID)
		status, statusErr := h.manager.Status(t.Context(), created.ID)
		if statusErr != nil || status.InstanceID != instance.ID || created.InstanceID != instance.ID {
			t.Fatalf("instance status: %#v, %v", status, statusErr)
		}
		// Status is on many per-session hot paths; its binding read must stay keyed.
		if lists := catalog.keyedLists(created.ID) - listsBefore; lists != 0 {
			t.Fatalf("Status read the session catalog list %d times, want a keyed binding read", lists)
		}
		rows, listErr := db.ListSessions(t.Context(), store.SessionListQuery{
			ID:        created.ID,
			ReadScope: store.ReadScope{AllProfiles: true},
		})
		if listErr != nil || len(rows) != 1 || rows[0].InstanceID != instance.ID {
			t.Fatalf("instance catalog: %#v, %v", rows, listErr)
		}
		if created.RuntimeStatus != RuntimeStatusUnbound || len(h.driver.startCalls) != 0 {
			t.Fatalf("accepted main launched a provider: %#v", created)
		}
	})

	t.Run("Should create an active unbound session without starting ACP", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		if created.State != StateActive {
			t.Fatalf("CreateAccepted() State = %q, want %q", created.State, StateActive)
		}
		if created.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("CreateAccepted() RuntimeStatus = %q, want %q", created.RuntimeStatus, RuntimeStatusUnbound)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("driver start calls = %d, want 0", got)
		}

		live, ok := h.manager.Get(created.ID)
		if !ok {
			t.Fatalf("Get(%q) did not find created session", created.ID)
		}
		meta := readMeta(t, live.MetaPath())
		if meta.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("meta runtime status = %q, want %q", meta.RuntimeStatus, RuntimeStatusUnbound)
		}
		page, err := h.manager.TranscriptPage(testutil.Context(t), created.ID, transcript.PageQuery{})
		if err != nil {
			t.Fatalf("TranscriptPage() error = %v", err)
		}
		if len(page.Entries) != 0 {
			t.Fatalf("TranscriptPage() entries = %#v, want empty", page.Entries)
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop() cleanup error = %v", err)
		}
	})

	t.Run("Should defer live model validation until the first runtime bind", func(t *testing.T) {
		t.Parallel()

		const cursorModel = "grok-4.5"
		var catalogCalls atomic.Int64
		h := newHarness(t, WithModelCatalog(modelCatalogStub{
			onList: func(modelcatalog.ListOptions) { catalogCalls.Add(1) },
			models: []modelcatalog.Model{{
				ProviderID:             cursorRuntimeProvider,
				ModelID:                cursorModel,
				AvailabilityState:      modelcatalog.AvailabilityStateAvailableLive,
				DefaultReasoningEffort: new(modelcatalog.ReasoningEffortHigh),
				TransportBindings: []modelcatalog.ModelTransportBinding{{
					TransportModelID: "cursor-grok-4.5-high",
					ReasoningEffort:  new(modelcatalog.ReasoningEffortHigh),
					Fast:             new(false),
				}},
				Sources: []modelcatalog.SourceRef{{
					SourceID:   modelcatalog.SourceKindProviderLiveID(cursorRuntimeProvider),
					SourceKind: modelcatalog.SourceKindProviderLive,
				}},
			}},
		}))
		resolved, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve(%q) error = %v", h.workspaceID, err)
		}
		for index := range resolved.Agents {
			if resolved.Agents[index].Name == "coder" {
				resolved.Agents[index].Provider = cursorRuntimeProvider
				resolved.Agents[index].Model = cursorModel
				resolved.Agents[index].ReasoningEffort = "high"
			}
		}
		h.resolver.upsert(&resolved)

		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		if got := catalogCalls.Load(); got != 0 {
			t.Fatalf("live catalog calls after logical acceptance = %d, want 0", got)
		}

		// Logical resume has the same admission boundary as initial acceptance.
		h.manager = newManagerWithHarness(t, h, WithModelCatalog(h.manager.modelCatalog))
		if _, err := h.manager.Resume(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		if got := catalogCalls.Load(); got != 0 {
			t.Fatalf("live catalog calls after logical resume = %d, want 0", got)
		}
		result, err := h.manager.SendPrompt(testutil.Context(t), created.ID, SendPromptOpts{
			Message: "Bind the catalog-validated runtime",
			Runtime: &RuntimeSelection{
				Provider:        created.Provider,
				Model:           created.Model,
				ReasoningEffort: created.ReasoningEffort,
				Speed:           created.Speed,
			},
		})
		if err != nil {
			t.Fatalf("SendPrompt() error = %v", err)
		}
		for range result.Events {
			continue
		}
		if got := catalogCalls.Load(); got == 0 {
			t.Fatal("live catalog calls after first bind = 0, want validation")
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop() cleanup error = %v", err)
		}
	})

	t.Run("Should bind the selected runtime before dispatching the first prompt", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)

		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{
				AgentName: "coder",
				Workspace: h.workspaceID,
			},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		result, err := h.manager.SendPrompt(testutil.Context(t), created.ID, SendPromptOpts{
			Message: "Inspect the repository",
			Runtime: &RuntimeSelection{
				Provider:        created.Provider,
				Model:           created.Model,
				ReasoningEffort: created.ReasoningEffort,
				Speed:           created.Speed,
			},
		})
		if err != nil {
			t.Fatalf("SendPrompt() error = %v", err)
		}
		for range result.Events {
			continue
		}
		if got := len(h.driver.startCalls); got != 1 {
			t.Fatalf("driver start calls = %d, want 1", got)
		}
		status, err := h.manager.Status(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if status.RuntimeStatus != RuntimeStatusReady || status.RuntimeTransition != RuntimeTransitionInitialBind {
			t.Fatalf("runtime status = %q/%q, want ready/initial_bind", status.RuntimeStatus, status.RuntimeTransition)
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop() cleanup error = %v", err)
		}
	})

	// A phone saves its selection on the session. The prompt cannot carry a runtime override.
	t.Run("Should bind the saved phone selection on the first prompt without a runtime", func(t *testing.T) {
		t.Parallel()
		h := newDeriveHarness(t).harness
		ctx := t.Context()
		created, err := h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, created.ID) })

		want := RuntimeSelection{Provider: "codex", Model: "gpt-6-astra", ReasoningEffort: "high", Speed: "fast"}
		saved, err := h.manager.SetRestrictedRuntimeSelection(ctx, created.ID, want, created.RuntimeSelectionRevision)
		if err != nil {
			t.Fatalf("SetRestrictedRuntimeSelection() error = %v", err)
		}
		if saved.RuntimeStatus != RuntimeStatusUnbound || saved.SelectedRuntime == nil ||
			saved.Provider == want.Provider || len(h.driver.startCalls) != 0 {
			t.Fatalf("session before the first message = %+v, want a saved change without a process", saved)
		}
		result, err := h.manager.SendPrompt(ctx, created.ID, SendPromptOpts{
			Message: "Review the report", MessageID: "first", IdempotencyKey: "first-send",
		})
		if err != nil {
			t.Fatalf("SendPrompt() error = %v", err)
		}
		collectEvents(t, result.Events)
		if len(h.driver.startCalls) != 1 {
			t.Fatalf("driver start calls = %d, want 1", len(h.driver.startCalls))
		}
		start := h.driver.startCalls[0]
		if start.ProviderName != want.Provider || start.PreferredModel != want.Model ||
			start.ReasoningEffort != want.ReasoningEffort || start.Speed != want.Speed {
			t.Fatalf("first bind = %s/%s/%s/%s, want %+v",
				start.ProviderName, start.PreferredModel, start.ReasoningEffort, start.Speed, want)
		}
	})

	for _, tc := range []struct {
		name     string
		state    State
		liveness *store.SessionLivenessMeta
		acpID    *string
	}{
		{name: "Should refuse a first prompt during startup", state: StateStarting},
		{name: "Should refuse a first prompt during stop", state: StateStopping},
		{name: "Should refuse a first prompt with an ACP identity", state: StateActive, acpID: new("existing-acp")},
		{
			name: "Should refuse a first prompt with a recorded process", state: StateActive,
			liveness: &store.SessionLivenessMeta{SubprocessPID: 4242},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, active := restartAfterAcceptance(t)
			meta := readMeta(t, active.MetaPath())
			meta.State, meta.Liveness, meta.ACPSessionID = string(tc.state), tc.liveness, tc.acpID
			if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
				t.Fatal(err)
			}
			_, err := h.manager.Prompt(t.Context(), active.ID, "Do not bind")
			if !errors.Is(err, ErrSessionNotActive) || len(h.driver.startCalls) != 0 {
				t.Fatalf("Prompt() error = %v, starts = %d", err, len(h.driver.startCalls))
			}
		})
	}

	for _, tc := range []struct {
		name string
		want error
	}{
		{name: "Should refuse a non-operator prompt for a recovered session in Later", want: ErrSessionInLater},
		{name: "Should refuse a non-operator prompt for an archived session after recovery", want: ErrSessionArchived},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			h := newDeriveHarness(t)
			active := createUnboundSession(t, h.harness)
			if errors.Is(tc.want, ErrSessionInLater) {
				req := LaterRequest{Reason: "Wait"}
				if _, err := h.manager.MoveToLater(ctx, h.workspaceID, active.ID, req); err != nil {
					t.Fatal(err)
				}
			} else if _, err := h.manager.ArchiveWithStop(ctx, h.workspaceID, active.ID); err != nil {
				t.Fatal(err)
			}
			if meta := readMeta(t, active.MetaPath()); meta.RuntimeStatus != RuntimeStatusUnbound {
				t.Fatalf("runtime status = %s, want unbound", meta.RuntimeStatus)
			}
			h.restartManager(t)
			_, err := h.manager.SendPrompt(ctx, active.ID, SendPromptOpts{Message: "Background request"})
			if !errors.Is(err, tc.want) || len(h.driver.startCalls) != 0 {
				t.Fatalf(
					"SendPrompt() error = %v, want %v without ACP, starts = %d",
					err,
					tc.want,
					len(h.driver.startCalls),
				)
			}
		})
	}

	t.Run("Should resume an unbound logical session without starting ACP", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}

		h.manager = newManagerWithHarness(t, h)
		resumed, err := h.manager.Resume(testutil.Context(t), created.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		if got := len(h.driver.startCalls); got != 0 {
			t.Fatalf("driver start calls after Resume() = %d, want 0", got)
		}
		if info := resumed.Info(); info.RuntimeStatus != RuntimeStatusUnbound || info.ACPSessionID != "" {
			t.Fatalf(
				"resumed runtime = %q with ACP session %q, want unbound with no ACP session",
				info.RuntimeStatus,
				info.ACPSessionID,
			)
		}
		meta := readMeta(t, resumed.MetaPath())
		if meta.RuntimeStatus != RuntimeStatusUnbound || derefString(meta.ACPSessionID) != "" {
			t.Fatalf(
				"resumed meta runtime = %q with ACP session %q, want unbound with no ACP session",
				meta.RuntimeStatus,
				derefString(meta.ACPSessionID),
			)
		}

		result, err := h.manager.SendPrompt(testutil.Context(t), resumed.ID, SendPromptOpts{
			Message: "Bind after daemon restart",
			Runtime: &RuntimeSelection{
				Provider:        resumed.Provider,
				Model:           resumed.Model,
				ReasoningEffort: resumed.ReasoningEffort,
				Speed:           resumed.Speed,
			},
		})
		if err != nil {
			t.Fatalf("SendPrompt() error = %v", err)
		}
		for range result.Events {
			continue
		}
		if got := len(h.driver.startCalls); got != 1 {
			t.Fatalf("driver start calls after SendPrompt() = %d, want 1", got)
		}
		status, err := h.manager.Status(testutil.Context(t), resumed.ID)
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if status.RuntimeStatus != RuntimeStatusReady || status.RuntimeTransition != RuntimeTransitionInitialBind {
			t.Fatalf("runtime status = %q/%q, want ready/initial_bind", status.RuntimeStatus, status.RuntimeTransition)
		}
		if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
			t.Fatalf("Stop() cleanup error = %v", err)
		}
	})

	t.Run("Should preserve an empty transcript when initial binding fails", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		startErr := errors.New("provider unavailable")
		h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
			return nil, startErr
		}
		created, err := h.manager.CreateAccepted(testutil.Context(t), new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatalf("CreateAccepted() error = %v", err)
		}
		_, err = h.manager.SendPrompt(testutil.Context(t), created.ID, SendPromptOpts{
			Message: "This must not be recorded",
			Runtime: &RuntimeSelection{Provider: created.Provider, Model: created.Model, Speed: created.Speed},
		})
		if !errors.Is(err, startErr) {
			t.Fatalf("SendPrompt() error = %v, want provider failure", err)
		}
		live, ok := h.manager.Get(created.ID)
		if !ok {
			t.Fatalf("Get(%q) did not find created session", created.ID)
		}
		info := live.Info()
		if info.RuntimeStatus != RuntimeStatusUnbound || strings.TrimSpace(info.RuntimeFailure) == "" {
			t.Fatalf("session runtime after failed initial bind = %#v, want unbound with failure", info)
		}
		meta := readMeta(t, live.MetaPath())
		if meta.RuntimeStatus != RuntimeStatusUnbound ||
			meta.RuntimeFailureValue() == "" {
			t.Fatalf("metadata runtime after failed initial bind = %#v, want unbound with failure", meta)
		}
		page, queryErr := h.manager.TranscriptPage(testutil.Context(t), created.ID, transcript.PageQuery{})
		if queryErr != nil {
			t.Fatalf("TranscriptPage() error = %v", queryErr)
		}
		if len(page.Entries) != 0 {
			t.Fatalf("TranscriptPage() entries = %#v, want empty", page.Entries)
		}
		if err := h.manager.Stop(testutil.Context(t), created.ID); err != nil {
			t.Fatalf("Stop() cleanup error = %v", err)
		}
	})
}

// Invariant: internal retries discard only selected unaccepted starts and retain terminal or cleanup diagnostics.
func TestCreateConditionalStartupFailureRetention(t *testing.T) {
	for _, tc := range []struct {
		name             string
		discard          bool
		accepted         bool
		cleanupFailure   bool
		directoryFailure bool
	}{
		{name: "Should remove intermediate retry session artifacts", discard: true},
		{name: "Should retain terminal startup failure diagnostics"},
		{name: "Should retain failures after provider acceptance", discard: true, accepted: true},
		{name: "Should prevent a retry when cleanup retains the failed session", discard: true, cleanupFailure: true},
		{name: "Should prevent a retry and release active ownership when directory commit fails", discard: true, directoryFailure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cleanupErr := errors.New("catalog deletion unavailable")
			var h *deriveHarness
			var failedSessionID, stagedPath string
			h = newDeriveHarness(t, func(db *globaldb.GlobalDB) Option {
				if tc.directoryFailure {
					return WithSessionCatalog(&triageDeleteCatalog{
						GlobalDB: db, beforeDelete: func(_ context.Context, id string) error {
							failedSessionID = id
							entries, err := os.ReadDir(h.homePaths.SessionsDir)
							if err != nil {
								return err
							}
							for _, entry := range entries {
								if !strings.HasPrefix(entry.Name(), sessionDeleteStagedPrefix) {
									continue
								}
								stagedPath = filepath.Join(h.homePaths.SessionsDir, entry.Name())
								committedName := strings.Replace(
									entry.Name(), sessionDeleteStagedPrefix, sessionDeleteCommittedPrefix, 1,
								)
								// A nonempty destination makes the real commit rename fail.
								committedPath := filepath.Join(h.homePaths.SessionsDir, committedName)
								if err := os.Mkdir(committedPath, 0o700); err != nil {
									return err
								}
								return os.WriteFile(filepath.Join(committedPath, "collision"), nil, 0o600)
							}
							return errors.New("staged session directory missing")
						},
					})
				}
				if tc.cleanupFailure {
					return WithSessionCatalog(&triageDeleteCatalog{
						GlobalDB: db, beforeDelete: func(context.Context, string) error { return cleanupErr },
					})
				}
				return WithSessionCatalog(db)
			})
			startErr := acp.WrapFailure(store.FailureHandshake, "ACP initialize failed", context.DeadlineExceeded)
			if tc.accepted {
				startErr = acp.WrapAcceptedStart("provider-session", startErr)
			}
			h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) { return nil, startErr }
			_, err := h.manager.Create(t.Context(), &CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Type: SessionTypeSystem,
				DiscardStartFailureWhen: func(err error) bool {
					if !errors.Is(err, startErr) {
						t.Fatalf("startup policy error = %v", err)
					}
					return tc.discard
				},
			})
			if !errors.Is(err, startErr) {
				t.Fatalf("Create error = %v, want startup failure", err)
			}
			if tc.cleanupFailure && (!errors.Is(err, ErrRecoveryPersistence) || !errors.Is(err, cleanupErr)) {
				t.Fatalf("cleanup ownership lost: %v", err)
			}
			startupErr := err
			rows, err := h.db.ListSessions(t.Context(), store.SessionListQuery{
				ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveInclude,
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.directoryFailure {
				if !errors.Is(startupErr, ErrRecoveryPersistence) {
					t.Fatalf("directory cleanup allowed retry: %v", startupErr)
				}
				if len(rows) != 0 {
					t.Fatalf("deleted catalog rows = %+v", rows)
				}
				if _, active := h.manager.Get(failedSessionID); active {
					t.Fatal("failed directory commit retained active start")
				}
				if h.manager.sessionStartRun(failedSessionID) != nil {
					t.Fatal("failed directory commit retained start owner")
				}
				if _, err := os.Stat(store.SessionDBFile(stagedPath)); err != nil {
					t.Fatalf("recovery tombstone lost its database: %v", err)
				}
				return
			}
			if tc.discard && !tc.accepted && !tc.cleanupFailure {
				if len(rows) != 0 {
					t.Fatalf("intermediate failed sessions = %+v", rows)
				}
				entries, err := os.ReadDir(h.homePaths.SessionsDir)
				if err != nil || len(entries) != 0 {
					t.Fatalf("intermediate session artifacts = %v, error = %v", entries, err)
				}
				return
			}
			if len(rows) != 1 || rows[0].Failure == nil || rows[0].Failure.Kind != store.FailureHandshake ||
				rows[0].Failure.Summary == "" || rows[0].State != string(StateStopped) {
				t.Fatalf("retained startup diagnostics = %+v", rows)
			}
		})
	}
}

// Invariant: provider launch filters secrets, preserves CLI profile names and exports stable process ownership.
// Owner: session launch environment; canonical session start environment suite.
func TestSessionStartEnvFiltersDaemonSecrets(t *testing.T) {
	t.Parallel()

	t.Run("Should remove credential shaped daemon variables and keep Compozy session context", func(t *testing.T) {
		t.Parallel()

		env := sessionStartEnv(
			[]string{
				"PATH=/usr/bin",
				"OPENAI_API_KEY=sk-secret",
				"GITHUB_TOKEN=ghp-secret",
				"PROVIDER_HOME=/tmp/provider",
				"COMPOZY_PROFILE=engineering",
			},
			&Session{
				ID: "sess-1", AgentName: "coder",
				ProfileID: "profile-engineering", WorkspaceID: "ws-code",
			},
		)

		if got := envValue(env, "OPENAI_API_KEY"); got != "" {
			t.Fatalf("OPENAI_API_KEY = %q, want filtered", got)
		}
		if got := envValue(env, "GITHUB_TOKEN"); got != "" {
			t.Fatalf("GITHUB_TOKEN = %q, want filtered", got)
		}
		if got := envValue(env, "PROVIDER_HOME"); got != "/tmp/provider" {
			t.Fatalf("PROVIDER_HOME = %q, want %q", got, "/tmp/provider")
		}
		if got := envValue(env, "COMPOZY_SESSION_ID"); got != "sess-1" {
			t.Fatalf("COMPOZY_SESSION_ID = %q, want %q", got, "sess-1")
		}
		if got := envValue(env, "COMPOZY_PROFILE"); got != "engineering" {
			t.Fatalf("CLI profile name = %q, want engineering", got)
		}
		if got := envValue(env, "COMPOZY_PROFILE_ID"); got != "profile-engineering" {
			t.Fatalf("process profile identity = %q, want profile-engineering", got)
		}
		if got := envValue(env, "COMPOZY_WORKSPACE_ID"); got != "ws-code" {
			t.Fatalf("process workspace identity = %q, want ws-code", got)
		}
		if got := envValue(env, "COMPOZY_AGENT"); got != "coder" {
			t.Fatalf("COMPOZY_AGENT = %q, want coder", got)
		}
		if got := envValue(env, "COMPOZY_AGENT_NAME"); got != "coder" {
			t.Fatalf("COMPOZY_AGENT_NAME = %q, want coder", got)
		}
	})

	t.Run("Should never pass internal daemon handoff variables to the agent", func(t *testing.T) {
		t.Parallel()

		for _, policy := range []compozyconfig.ProviderEnvPolicy{
			compozyconfig.ProviderEnvPolicyFiltered,
			compozyconfig.ProviderEnvPolicyIsolated,
		} {
			env := sessionStartEnvForProvider(
				[]string{
					"PATH=/usr/bin",
					"COMPOZY_HOME=/tmp/compozy",
					"COMPOZY_INTERNAL_RESTART_OPERATION_ID=restart-1",
					"COMPOZY_INTERNAL_LOG_MIRROR_STDERR=false",
				},
				&Session{ID: "sess-1", AgentName: "coder"},
				policy,
				"",
			)

			for _, key := range []string{
				"COMPOZY_INTERNAL_RESTART_OPERATION_ID",
				"COMPOZY_INTERNAL_LOG_MIRROR_STDERR",
			} {
				for _, entry := range env {
					if strings.HasPrefix(entry, key+"=") {
						t.Fatalf("%s policy: %s present as %q, want absent", policy, key, entry)
					}
				}
			}
			if got := envValue(env, "COMPOZY_HOME"); got != "/tmp/compozy" {
				t.Fatalf("%s policy: COMPOZY_HOME = %q, want /tmp/compozy", policy, got)
			}
		}
	})
}

func TestSessionStartEnvForProviderSupportsIsolatedPolicy(t *testing.T) {
	t.Parallel()

	t.Run("Should keep only operational env before adding session context", func(t *testing.T) {
		t.Parallel()

		env := sessionStartEnvForProvider(
			[]string{
				"PATH=/usr/bin",
				"HOME=/Users/operator",
				"OPENAI_API_KEY=sk-secret",
				"FEATURE_FLAG=enabled",
				"PROVIDER_HOME=/tmp/provider",
			},
			&Session{
				ID:        "sess-1",
				AgentName: "coder",
			},
			compozyconfig.ProviderEnvPolicyIsolated,
			"",
		)

		if got := envValue(env, "OPENAI_API_KEY"); got != "" {
			t.Fatalf("OPENAI_API_KEY = %q, want isolated env to drop secrets", got)
		}
		if got := envValue(env, "FEATURE_FLAG"); got != "" {
			t.Fatalf("FEATURE_FLAG = %q, want isolated env to drop non-allowlisted variables", got)
		}
		if got := envValue(env, "PATH"); got != "/usr/bin" {
			t.Fatalf("PATH = %q, want %q", got, "/usr/bin")
		}
		if got := envValue(env, "COMPOZY_SESSION_ID"); got != "sess-1" {
			t.Fatalf("COMPOZY_SESSION_ID = %q, want %q", got, "sess-1")
		}
	})

	t.Run("Should use the effective launch effort instead of session state", func(t *testing.T) {
		t.Parallel()

		env := sessionStartEnvForProvider(
			[]string{"PATH=/usr/bin"},
			&Session{
				ID:              "sess-1",
				AgentName:       "coder",
				ReasoningEffort: "low",
			},
			compozyconfig.ProviderEnvPolicyFiltered,
			"high",
		)

		if got := envValue(env, "COMPOZY_REASONING_EFFORT"); got != "high" {
			t.Fatalf("COMPOZY_REASONING_EFFORT = %q, want %q", got, "high")
		}
	})
}

// Invariant: explicit session IDs preserve valid local filenames and reject path traversal.
func TestCreatePreallocatedSessionIdentity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		id    string
		valid bool
	}{
		{name: "Should preserve a caller supplied identifier", id: "sess~manual", valid: true},
		{name: "Should preserve a long local identifier", id: strings.Repeat("s", 128), valid: true},
		{name: "Should reject traversal", id: "../escape"},
		{name: "Should reject a nested path", id: "parent/child"},
		{name: "Should reject the current directory", id: "."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			created, err := h.manager.Create(
				t.Context(),
				new(CreateOpts{AgentName: "coder", DesiredSessionID: tc.id, Workspace: h.workspaceID}),
			)
			if !tc.valid {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("Create(%q) error = %v, want validation rejection", tc.id, err)
				}
				if len(h.driver.startCalls) != 0 {
					t.Fatal("invalid identity started the driver")
				}
				return
			}
			if err != nil {
				t.Fatalf("Create(%q) error = %v", tc.id, err)
			}
			reportSessionStop(t, h, created.ID)
			if created.ID != tc.id {
				t.Fatalf("session ID = %q, want %q", created.ID, tc.id)
			}
		})
	}
}

// statusReadCatalog counts catalog list reads filtered to one session.
type statusReadCatalog struct {
	*globaldb.GlobalDB
	mu    sync.Mutex
	lists map[string]int
}

func (c *statusReadCatalog) ListSessions(
	ctx context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	c.mu.Lock()
	if c.lists == nil {
		c.lists = make(map[string]int)
	}
	c.lists[query.ID]++
	c.mu.Unlock()
	return c.GlobalDB.ListSessions(ctx, query)
}

func (c *statusReadCatalog) keyedLists(sessionID string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lists[sessionID]
}

func persistedSessionMetas(t *testing.T, h *harness) []store.SessionMeta {
	t.Helper()
	entries, err := os.ReadDir(h.homePaths.SessionsDir)
	if err != nil {
		t.Fatalf("ReadDir(sessions) error = %v", err)
	}
	metas := make([]store.SessionMeta, 0, len(entries))
	for _, entry := range entries {
		path := store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, entry.Name()))
		if _, statErr := os.Stat(path); statErr != nil {
			continue
		}
		metas = append(metas, readMeta(t, path))
	}
	return metas
}

// Invariant: a session-owned create runs the agent chain inside one acceptance
// lifetime — the ledger row exists before each fallback Start, refused attempts leave
// attempt-attributed markers and no failed start, and exhaustion persists exactly one
// failed start (IT-008, UT-030).
func TestCreateFallbackChain(t *testing.T) {
	t.Parallel()

	newLedgerHarness := func(t *testing.T, extraOpts ...Option) (*harness, *globaldb.GlobalDB) {
		t.Helper()
		h := newHarness(t)
		installFallbackAgent(t, h, claudeSeatOneRoute(h), codexRoute(h))
		db := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, db, h)
		opts := append([]Option{WithSessionCatalog(db), WithEventLedger(db)}, extraOpts...)
		h.manager = newManagerWithHarness(t, h, opts...)
		cleanupTestManager(t, h.manager)
		return h, db
	}
	ledgerRows := func(t *testing.T, db *globaldb.GlobalDB) int {
		t.Helper()
		rows, err := db.ListEventSummaries(testutil.Context(t), store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.SessionFallbackUsed, Limit: 50,
		})
		if err != nil {
			t.Errorf("ListEventSummaries() error = %v", err)
		}
		return len(rows)
	}

	t.Run("Should commit each ledger row before its attempt and bind on the accepting route", func(t *testing.T) {
		t.Parallel()
		h, db := newLedgerHarness(t)
		var observed []int
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			observed = append(observed, ledgerRows(t, db))
			switch opts.Command {
			case fallbackSeatZero:
				return nil, rateLimitRefusal()
			case fallbackSeatOne:
				return nil, rateLimitRefusal()
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, fmt.Sprintf("acp-%d", sequence)), nil
		}
		created, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatalf("Create(reviewer) error = %v", err)
		}
		cleanupSessionStop(t, h, created.ID)
		if !slices.Equal(observed, []int{0, 1, 2}) {
			t.Fatalf("ledger rows observed inside each Start = %v, want [0 1 2]", observed)
		}
		codexCommand := h.cfg.Providers["codex"].Command
		info := created.Info()
		if info.Provider != "codex" || info.ACPSessionID != "acp-3" || info.State != StateActive {
			t.Fatalf(
				"created = %s on %s acp=%q, want active on codex with acp-3",
				info.State,
				info.Provider,
				info.ACPSessionID,
			)
		}
		metas := persistedSessionMetas(t, h)
		if len(metas) != 1 || metas[0].Failure != nil || metas[0].ID != created.ID {
			t.Fatalf("persisted sessions = %#v, want the one accepted session without a failed start", metas)
		}
		markers := transcriptMarkersOfKind(t, h.manager, created.ID, transcript.MarkerProviderFailure)
		if len(markers) != 2 {
			t.Fatalf("provider_failure markers = %d, want 2", len(markers))
		}
		for index, command := range []string{fallbackSeatZero, fallbackSeatOne} {
			if markers[index].Evidence["attempt"] != float64(index) ||
				markers[index].Evidence["provider_command_fingerprint"] != providerCommandFingerprint(command) ||
				markers[index].Evidence["next_action"] != string(acp.ProviderFailureActionUseFallback) {
				t.Fatalf(
					"marker %d evidence = %#v, want attempt %d attributed to %q",
					index,
					markers[index].Evidence,
					index,
					command,
				)
			}
		}
		if got := providerCommandFingerprint(
			created.providerRoutingSnapshot().Command,
		); got != providerCommandFingerprint(
			codexCommand,
		) {
			t.Fatalf("routing snapshot fingerprint = %s, want the accepted codex route", got)
		}
		rows, err := db.ListEventSummaries(testutil.Context(t), store.EventSummaryQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, Type: eventspkg.SessionFallbackUsed,
			SessionID: created.ID, Limit: 10,
		})
		if err != nil || len(rows) != 2 {
			t.Fatalf("session-scoped ledger rows = %d, error = %v, want 2", len(rows), err)
		}
		for _, row := range rows {
			payload := decodeFallbackPayload(t, row)
			if payload.Attempt == 2 && payload.ProviderCommandFingerprint != providerCommandFingerprint(codexCommand) {
				t.Fatalf("attempt 2 payload = %#v, want the codex route fingerprint", payload)
			}
			if payload.Phase != fallbackPhaseCreate {
				t.Fatalf("payload phase = %q, want create", payload.Phase)
			}
		}
	})

	t.Run("Should persist exactly one failed start when every route refuses", func(t *testing.T) {
		t.Parallel()
		h, db := newLedgerHarness(t)
		codexCommand := h.cfg.Providers["codex"].Command
		refuseStartCommands(h, map[string]error{
			fallbackSeatZero: rateLimitRefusal(),
			fallbackSeatOne:  rateLimitRefusal(),
			codexCommand:     rateLimitRefusal(),
		})
		_, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err == nil || !strings.Contains(err.Error(), "fallback chain exhausted after 3 attempt(s)") {
			t.Fatalf("Create() error = %v, want deterministic exhaustion", err)
		}
		if got := ledgerRows(t, db); got != 2 {
			t.Fatalf("ledger rows = %d, want one per fallback attempt", got)
		}
		metas := persistedSessionMetas(t, h)
		if len(metas) != 1 || metas[0].Failure == nil {
			t.Fatalf("persisted sessions = %#v, want exactly one failed start", metas)
		}
		live, ok := h.manager.Get(metas[0].ID)
		if ok {
			t.Fatalf("failed start stayed registered: %#v", live.Info())
		}
		markers := transcriptMarkersOfKind(t, h.manager, metas[0].ID, transcript.MarkerProviderFailure)
		if len(markers) != 3 {
			t.Fatalf("provider_failure markers = %d, want two advancing refusals plus the failed start", len(markers))
		}
		if got := markers[2].Evidence["provider_command_fingerprint"]; got != providerCommandFingerprint(codexCommand) {
			t.Fatalf("failed-start marker fingerprint = %v, want the last refused route", got)
		}
	})

	t.Run("Should skip a disabled fallback route and log the skip", func(t *testing.T) {
		t.Parallel()
		logs := newCaptureLogHandler()
		h, db := newLedgerHarness(t, WithLogger(slog.New(logs)))
		setHarnessProviderEnabled(t, h, "codex", false)
		codexCommand := h.cfg.Providers["codex"].Command
		refuseStartCommands(h, map[string]error{
			fallbackSeatZero: rateLimitRefusal(),
			fallbackSeatOne:  rateLimitRefusal(),
		})
		_, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err == nil || !strings.Contains(err.Error(), "fallback chain exhausted after 2 attempt(s)") {
			t.Fatalf("Create() error = %v, want exhaustion over the two enabled routes", err)
		}
		if slices.Contains(startCommands(h), codexCommand) {
			t.Fatalf("start commands = %v, want the disabled codex route never launched", startCommands(h))
		}
		if got := ledgerRows(t, db); got != 1 {
			t.Fatalf("ledger rows = %d, want only the enabled fallback attempt", got)
		}
		var skipped []capturedLogRecord
		for _, record := range logs.Records() {
			if record.Message == "fallback.route_skipped" {
				skipped = append(skipped, record)
			}
		}
		if len(skipped) != 1 || skipped[0].Attrs["provider"] != "codex" ||
			skipped[0].Attrs["reason"] != "provider_disabled" || skipped[0].Attrs["route_index"] != "2" ||
			skipped[0].Attrs["owner"] != "agent_chain" {
			t.Fatalf("fallback.route_skipped records = %#v, want one codex agent_chain skip at route 2", skipped)
		}
	})

	t.Run("Should run the operator override chain instead of the authored chain", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		installFallbackAgent(t, h, claudeSeatOneRoute(h))
		h.cfg.Agents.Overrides = map[string]compozyconfig.AgentOverride{
			"reviewer": {FallbackChain: []compozyconfig.RoleFallback{codexRoute(h)}},
		}
		h.resolver.mu.Lock()
		resolved := h.resolver.byRef[h.workspaceID]
		resolved.Config = h.cfg
		h.resolver.upsert(&resolved)
		h.resolver.mu.Unlock()
		refuseStartCommands(h, map[string]error{fallbackSeatZero: rateLimitRefusal()})
		created, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatalf("Create(reviewer) error = %v", err)
		}
		cleanupSessionStop(t, h, created.ID)
		if info := created.Info(); info.Provider != "codex" {
			t.Fatalf("created provider = %q, want the override codex route", info.Provider)
		}
		if slices.Contains(startCommands(h), fallbackSeatOne) {
			t.Fatalf("start commands = %v, want the replaced authored route never launched", startCommands(h))
		}
	})

	// refuseWithProcess makes the fake driver return a live process together with a
	// pre-acceptance refusal for the given commands; stopping such a process fails.
	refuseWithProcess := func(h *harness, commands map[string]bool, stopErr error) {
		h.driver.startHook = func(opts acp.StartOpts, sequence int) (*fakeProcess, error) {
			sessionID := fmt.Sprintf("acp-%d", sequence)
			if commands[opts.Command] {
				return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "refused-"+sessionID),
					rateLimitRefusal()
			}
			return newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, sessionID), nil
		}
		h.driver.stopHook = func(proc *fakeProcess) error {
			if strings.HasPrefix(proc.handle.SessionID, "refused-") {
				return stopErr
			}
			proc.exit()
			return nil
		}
	}
	cleanupFailures := func(logs *captureLogHandler) []capturedLogRecord {
		var failures []capturedLogRecord
		for _, record := range logs.Records() {
			if record.Message == "session.fallback.cleanup_failed" {
				failures = append(failures, record)
			}
		}
		return failures
	}

	t.Run("Should log a failed refused-process cleanup and continue to the next route", func(t *testing.T) {
		t.Parallel()
		logs := newCaptureLogHandler()
		h, db := newLedgerHarness(t, WithLogger(slog.New(logs)))
		stopErr := errors.New("refused seat process would not stop")
		refuseWithProcess(h, map[string]bool{fallbackSeatZero: true, fallbackSeatOne: true}, stopErr)
		created, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err != nil {
			t.Fatalf("Create(reviewer) error = %v, want the chain to continue past the cleanup failure", err)
		}
		cleanupSessionStop(t, h, created.ID)
		if info := created.Info(); info.Provider != "codex" || info.State != StateActive {
			t.Fatalf("created = %s on %s, want active on the codex route", info.State, info.Provider)
		}
		failures := cleanupFailures(logs)
		if len(failures) != 2 {
			t.Fatalf("cleanup_failed records = %#v, want one per refused attempt", failures)
		}
		for index, record := range failures {
			if record.Level != slog.LevelWarn || record.Attrs["attempt"] != fmt.Sprint(index) ||
				record.Attrs["phase"] != fallbackPhaseCreate ||
				!strings.Contains(record.Attrs["error"], stopErr.Error()) {
				t.Fatalf(
					"cleanup_failed record %d = %#v, want warn attempt %d with the stop error",
					index,
					record,
					index,
				)
			}
		}
		if got := ledgerRows(t, db); got != 2 {
			t.Fatalf("ledger rows = %d, want one per fallback attempt", got)
		}
	})

	t.Run("Should join the refused-process cleanup failure into the exhausted error", func(t *testing.T) {
		t.Parallel()
		logs := newCaptureLogHandler()
		h, _ := newLedgerHarness(t, WithLogger(slog.New(logs)))
		stopErr := errors.New("refused seat process would not stop")
		codexCommand := h.cfg.Providers["codex"].Command
		refuseWithProcess(
			h,
			map[string]bool{fallbackSeatZero: true, fallbackSeatOne: true, codexCommand: true},
			stopErr,
		)
		_, err := h.manager.Create(
			testutil.Context(t),
			new(CreateOpts{AgentName: "reviewer", Workspace: h.workspaceID}),
		)
		if err == nil || !strings.Contains(err.Error(), "fallback chain exhausted after 3 attempt(s)") {
			t.Fatalf("Create() error = %v, want deterministic exhaustion", err)
		}
		if !errors.Is(err, stopErr) {
			t.Fatalf("Create() error = %v, want the last attempt's cleanup failure joined", err)
		}
		if got := strings.Count(err.Error(), stopErr.Error()); got != 3 {
			t.Fatalf("Create() error names the cleanup failure %d time(s), want once per attempt: %v", got, err)
		}
		if got := len(cleanupFailures(logs)); got != 3 {
			t.Fatalf("cleanup_failed records = %d, want one per refused attempt", got)
		}
		metas := persistedSessionMetas(t, h)
		if len(metas) != 1 || metas[0].Failure == nil {
			t.Fatalf("persisted sessions = %#v, want exactly one failed start", metas)
		}
	})

	t.Run("Should never run the agent chain for a caller-owned launch", func(t *testing.T) {
		t.Parallel()
		h, db := newLedgerHarness(t)
		refuseStartCommands(h, map[string]error{fallbackSeatZero: rateLimitRefusal()})
		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "reviewer", Workspace: h.workspaceID, ChainOwner: ChainOwnerCaller,
		}))
		if err == nil || StartAccepted(err) {
			t.Fatalf("Create(ChainOwnerCaller) error = %v, want the refused primary", err)
		}
		if got := startCommands(h); len(got) != 1 || ledgerRows(t, db) != 0 {
			t.Fatalf("caller-owned starts = %v rows = %d, want exactly the requested route and no event",
				got, ledgerRows(t, db))
		}
	})
}

func TestSessionWorkspaceGrant(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		origin workspaceaccess.Origin
		want   string
	}{
		{"Should retain the operator grant across definition edits and resume", workspaceaccess.Origin{Kind: workspaceaccess.ActorHuman}, "unrestricted"},
		{"Should cap an agent creation independently of lineage", workspaceaccess.Origin{Kind: workspaceaccess.ActorAgentSession}, ""},
		{"Should honor a persisted deferred ceiling", workspaceaccess.Origin{Kind: workspaceaccess.ActorAutomation, Ceiling: "unrestricted"}, "unrestricted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
			if err != nil {
				t.Fatal(err)
			}
			for i := range workspace.Agents {
				if workspace.Agents[i].Name == "coder" {
					workspace.Agents[i].WorkspaceAccess = "unrestricted"
				}
			}
			h.resolver.upsert(&workspace)
			tc.origin.ID = "origin-1"
			created, err := h.manager.CreateAccepted(
				t.Context(),
				new(CreateAcceptedOpts{
					Session: CreateOpts{Origin: tc.origin, AgentName: "coder", Workspace: h.workspaceID},
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			if created.InitiatorKind != string(tc.origin.Kind) || created.InitiatorID != "origin-1" {
				t.Fatalf("initiator = %q/%q", created.InitiatorKind, created.InitiatorID)
			}
			if created.EffectiveWorkspaceAccess != tc.want {
				t.Fatalf("grant=%q want %q", created.EffectiveWorkspaceAccess, tc.want)
			}
			if err := h.manager.Stop(t.Context(), created.ID); err != nil {
				t.Fatal(err)
			}
			for i := range workspace.Agents {
				workspace.Agents[i].WorkspaceAccess = ""
			}
			h.resolver.upsert(&workspace)
			resumed, err := h.manager.Resume(t.Context(), created.ID)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
			if resumed.Info().InitiatorKind != string(tc.origin.Kind) || resumed.Info().InitiatorID != "origin-1" {
				t.Fatal("resume changed initiator")
			}
			if resumed.Info().EffectiveWorkspaceAccess != tc.want {
				t.Fatalf("resumed grant=%q want %q", resumed.Info().EffectiveWorkspaceAccess, tc.want)
			}
		})
	}
}

func TestSessionInitiatorInheritance(t *testing.T) {
	t.Parallel()
	t.Run("Should inherit the root initiator across child generations", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		parent, err := h.manager.Create(
			t.Context(),
			new(CreateOpts{
				AgentName: "coder",
				Workspace: h.workspaceID,
				Origin:    workspaceaccess.Origin{Kind: workspaceaccess.ActorAutomation, ID: "automation-1"},
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		rootID := parent.ID
		t.Cleanup(func() { reportSessionStop(t, h, rootID) })
		for range 2 {
			child, err := h.manager.Create(
				t.Context(),
				new(CreateOpts{
					AgentName:                 "coder",
					Workspace:                 h.workspaceID,
					Type:                      SessionTypeSystem,
					ProvenanceParentSessionID: parent.ID,
					Origin:                    workspaceaccess.Origin{Kind: workspaceaccess.ActorDaemon, ID: "daemon"},
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { reportSessionStop(t, h, child.ID) })
			if child.Info().InitiatorKind != "automation" || child.Info().InitiatorID != "automation-1" {
				t.Fatalf("child initiator = %#v", child.Info())
			}
			parent = child
		}
	})
}

func TestInstanceRotationAdmissionGuard(t *testing.T) {
	t.Run("Should keep admission open after failed publication and close it after success", func(t *testing.T) {
		t.Parallel()
		target := &Session{State: StateActive}
		refused := errors.New("CAS failed")
		if err := target.publishInstanceRotation(func() error { return refused }); !errors.Is(err, refused) {
			t.Fatal(err)
		}
		if target.rotationSuperseded {
			t.Fatal("failed publication closed admission")
		}
		if err := target.publishInstanceRotation(func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		target.mu.Lock()
		_, err := target.beginExclusivePromptSetupLocked()
		target.mu.Unlock()
		if !errors.Is(err, store.ErrSessionSuperseded) {
			t.Fatalf("prompt setup = %v", err)
		}
	})
	t.Run("Should refuse publication while a turn is active", func(t *testing.T) {
		t.Parallel()
		target := &Session{State: StateActive, currentTurnID: "turn"}
		called := false
		err := target.publishInstanceRotation(func() error { called = true; return nil })
		if !errors.Is(err, ErrPromptInProgress) || called {
			t.Fatalf("publication = %v, called %v", err, called)
		}
	})
}

func TestCheckInHostedLaunch(t *testing.T) {
	for _, tc := range []struct {
		provider, command string
		triage            bool
	}{
		{"codex", "", false},
		{"agy", "", false},
		{"claude", "", true},
		{"codex-work", "codex-acp", false},
		{"agy-work", "agy acp", false},
	} {
		t.Run("Should launch the catalog for "+tc.provider+" [UT-048 UT-085]", func(t *testing.T) {
			t.Parallel()
			manager := newHarness(t).manager
			manager.hostedMCP = &recordingHostedMCPLauncher{}
			var promptCatalog bool
			manager.startupOverlay = startupPromptOverlayFunc(
				func(_ context.Context, startup StartupPromptContext, prompt string) (string, error) {
					promptCatalog = startup.HostedCatalog
					return prompt, nil
				},
			)
			runtime := sessionStartRuntime{agent: compozyconfig.ResolvedAgent{
				Provider: tc.provider, Command: tc.command, Harness: compozyconfig.ProviderHarnessACP, SessionMCP: true,
			}}
			spec := sessionStartSpec{sessionID: "catalog", sessionType: SessionTypeUser, instanceID: "instance"}
			opts := acp.StartOpts{
				ProviderName: tc.provider, Command: tc.command,
				MCPServers: []compozyconfig.MCPServer{
					{Name: "compozy-hosted-tools", Args: []string{"--bind-nonce", "fixture"}},
				},
			}
			if tc.triage {
				spec.sessionType = SessionTypeTriage
				opts.SetExecutionPolicy(acp.ExecutionPolicyTriage)
			}
			if err := manager.assembleAcceptedStartupDefinition(t.Context(), &spec, &runtime, time.Now()); err != nil {
				t.Fatal(err)
			}
			servers := manager.hostedMCPBudgetedServers(compozyconfig.ProviderHarnessACP, opts)
			if !promptCatalog || len(servers) != 1 || !slices.Contains(servers[0].Args, "--catalog") {
				t.Fatal("missing catalog guidance or launch flag")
			}
		})
	}

	for _, tc := range []struct {
		name                                   string
		disabled, providerOff, launcherMissing bool
		status                                 string
		servers                                int
	}{
		{name: "Should launch only hosted MCP", status: "enabled", servers: 1},
		{name: "Should honor kill switch", disabled: true, status: "disabled"},
		{name: "Should report provider MCP unavailable", providerOff: true, status: "unavailable"},
		{name: "Should report missing launcher", launcherMissing: true, status: "unavailable"},
	} {
		t.Run(tc.name+" [UT-022]", func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.manager.checkInToolsDisabled = tc.disabled
			launcher := &recordingHostedMCPLauncher{
				server: compozyconfig.MCPServer{
					Name:    "compozy-hosted-tools",
					Command: "compozy",
					Args:    []string{"--bind-nonce", "fixture"},
				},
			}
			if !tc.launcherMissing {
				h.manager.hostedMCP = launcher
			}
			spec := &sessionStartSpec{sessionType: SessionTypeTriage, sessionID: "fixture-triage"}
			servers, err := h.manager.sessionMCPServers(
				t.Context(),
				spec,
				compozyconfig.ResolvedAgent{
					Name:       "coder",
					Provider:   "codex",
					SessionMCP: !tc.providerOff,
					MCPServers: []compozyconfig.MCPServer{{Name: "raw", Command: "raw"}},
				},
				compozyconfig.AgentDef{},
			)
			if err != nil || len(servers) != tc.servers || spec.checkInToolsStatus != tc.status {
				t.Fatalf("servers=%+v status=%s err=%v", servers, spec.checkInToolsStatus, err)
			}
			if tc.servers == 1 && servers[0].Name != "compozy-hosted-tools" {
				t.Fatal("raw MCP server escaped")
			}
		})
	}
}

func TestSessionLeanEnvironment(t *testing.T) {
	t.Parallel()
	for _, kind := range []Type{SessionTypeSystem, SessionTypeTriage, SessionTypeUser, SessionTypeSpawned} {
		t.Run("Should choose a lean default for role "+string(kind), func(t *testing.T) {
			t.Parallel()
			automatic := kind == SessionTypeSystem || kind == SessionTypeTriage
			if sessionLeanEnvironment(kind, nil) != automatic || !sessionLeanEnvironment(kind, new(true)) ||
				sessionLeanEnvironment(kind, new(false)) != automatic {
				t.Fatal("incorrect role or explicit setting")
			}
		})
	}
	t.Run("Should isolate provider MCP for always-on agents unless lean is authored", func(t *testing.T) {
		t.Parallel()
		if !sessionIsolatesProviderMCP(compozyconfig.AgentKindAlwaysOn, nil) ||
			sessionIsolatesProviderMCP(compozyconfig.AgentKindAlwaysOn, new(false)) ||
			sessionIsolatesProviderMCP(compozyconfig.AgentKindAlwaysOn, new(true)) ||
			sessionIsolatesProviderMCP(compozyconfig.AgentKindOnDemand, nil) {
			t.Fatal("incorrect provider MCP isolation default")
		}
	})
}

func TestAutomaticSessionProviderAndTriageProviderResolution(t *testing.T) {
	t.Parallel()

	t.Run("Should compare live models on the explicitly selected background provider", func(t *testing.T) {
		t.Parallel()
		var listed string
		h := newHarness(t, WithModelCatalog(modelCatalogStub{
			onList: func(opts modelcatalog.ListOptions) { listed = opts.ProviderID },
			models: []modelcatalog.Model{
				{ProviderID: "codex", ModelID: "gpt-5.6-sol", CostInputPerMillion: new(5.0)},
				{
					ProviderID:          "codex",
					ModelID:             "gpt-5.6-luna",
					CostInputPerMillion: new(1.0),
					Available:           new(true),
					AvailabilityState:   modelcatalog.AvailabilityStateAvailableLive,
				},
			},
		}))
		cfg := runtimeMCPTestConfig(t)
		cfg.Roles.Background = compozyconfig.RoleConfig{Enabled: true, Provider: "codex"}
		cfg.Agents.Heartbeat.TriageModels = map[string]string{"claude": "claude-only"}
		def := compozyconfig.AgentDef{Name: "coder", Provider: "claude", Model: "main", Prompt: "test"}
		base, err := cfg.ResolveSessionAgent(def, "")
		if err != nil {
			t.Fatal(err)
		}
		spec := &sessionStartSpec{
			sessionType: SessionTypeTriage,
			startAction: sessionStartActionCreate,
			profileID:   store.DefaultProfileID,
			workspace:   workspacepkg.ResolvedWorkspace{ID: h.workspaceID},
		}
		got, err := h.manager.resolveTriageModel(t.Context(), &cfg, spec, def, base)
		if err != nil || listed != "codex" || got.Provider != "codex" || got.Model != "gpt-5.6-luna" {
			t.Fatalf("catalog=%q route=%q/%q err=%v", listed, got.Provider, got.Model, err)
		}
	})

	t.Run("Should pick an automatic provider when defaults.provider and agent.provider are empty", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.manager.automaticProviderResolver = func(_ context.Context, cfg *compozyconfig.Config) string {
			candidates := automaticProviderCandidates(cfg)
			if slices.Contains(candidates, "codex") {
				t.Fatalf("disabled codex appeared in automatic candidates: %v", candidates)
			}
			return "claude"
		}
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		cfg.Providers = map[string]compozyconfig.ProviderConfig{
			"codex": {Enabled: new(false)},
		}
		spec := &sessionStartSpec{
			sessionID:   "sess-auto",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
		}
		if runtime.agent.Provider != "claude" {
			t.Fatalf("resolved provider = %q, want claude", runtime.agent.Provider)
		}
	})

	t.Run("Should pick a vault-backed provider through the real production probe loop", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.manager.providerSecrets = fakeProviderSecretResolver{
			values: map[string]string{"vault:providers/custom-vault/api_key": "vault-token"},
		}
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
		for name := range compozyconfig.BuiltinProviders() {
			cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
		}
		cfg.Providers["custom-vault"] = compozyconfig.ProviderConfig{
			Command:  shellquote.Join(os.Args[0]),
			Harness:  compozyconfig.ProviderHarnessACP,
			AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name:      "api_key",
				TargetEnv: "CUSTOM_AUTO_API_KEY",
				SecretRef: "vault:providers/custom-vault/api_key",
				Required:  true,
			}},
		}
		spec := &sessionStartSpec{
			sessionID:   "sess-auto-vault",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition(vault automatic) error = %v", err)
		}
		if runtime.agent.Provider != "custom-vault" {
			t.Fatalf("resolved provider = %q, want custom-vault", runtime.agent.Provider)
		}
	})

	t.Run("Should return ErrAgentProviderRequired when automatic mode finds no usable provider", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.manager.automaticProviderResolver = func(context.Context, *compozyconfig.Config) string {
			return ""
		}
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		spec := &sessionStartSpec{
			sessionID:   "sess-auto-none",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		_, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if !errors.Is(err, compozyconfig.ErrAgentProviderRequired) {
			t.Fatalf("error = %v, want ErrAgentProviderRequired", err)
		}
	})

	t.Run("Should route heartbeat triage to agents.heartbeat.triage_provider and its triage model", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = "agy"
		cfg.Agents.Heartbeat.TriageProvider = "claude"
		cfg.Agents.Heartbeat.TriageModels = map[string]string{"claude": "claude-haiku-4-5"}
		spec := &sessionStartSpec{
			sessionID:   "sess-triage-override",
			startAction: sessionStartActionCreate,
			agentName:   "watcher",
			sessionType: SessionTypeTriage,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "watcher", Provider: "agy", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition(triage) error = %v", err)
		}
		if runtime.agent.Provider != "claude" || runtime.agent.Model != "claude-haiku-4-5" {
			t.Fatalf(
				"resolved triage = %s/%s, want claude/claude-haiku-4-5",
				runtime.agent.Provider,
				runtime.agent.Model,
			)
		}
	})
}

// Invariant: launch switches preserve isolation and use the session inventory.
// Owner: session startup; canonical suite: manager start (UT-070, UT-071, UT-073, UT-075).
func TestRuntimeMCPStartup(t *testing.T) {
	t.Parallel()
	// Invariant: session inventory identities come from the injected installation key, never a fallback.
	// Owner: session runtime inventory boundary; canonical suite: manager start.
	t.Run("Should require an inventory dependency for a native runtime", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{}
		_, err := manager.readRuntimeMCP(t.Context(), runtimemcp.Request{Runtime: "claude"})
		if err == nil || !strings.Contains(err.Error(), "inventory is not configured") {
			t.Fatalf("missing inventory dependency = %v", err)
		}
	})
	t.Run("Should preserve injected inventory digests across manager recreation", func(t *testing.T) {
		t.Parallel()
		root, systemRoot := t.TempDir(), t.TempDir()
		writeRuntimeMCPFixture(t, filepath.Join(root, ".claude.json"),
			`{"mcpServers":{"native":{"command":"echo"}}}`)
		key := []byte("installation-runtime-mcp-test-key")
		request := runtimemcp.Request{
			Runtime: "claude",
			Context: runtimemcp.ReadContext{Home: root, CWD: root, SystemRoot: systemRoot},
		}
		reader, err := runtimemcp.NewReader(key)
		if err != nil {
			t.Fatal(err)
		}
		expected, _, err := reader.List(t.Context(), request)
		if err != nil || len(expected.Runtimes) != 1 || len(expected.Runtimes[0].Servers) != 1 {
			t.Fatalf("keyed inventory = %+v, %v", expected, err)
		}
		want := expected.Runtimes[0]
		if want.ActivationDigest == "" || want.Servers[0].DefinitionDigest == "" {
			t.Fatalf("keyed inventory lacks identity: %+v", want)
		}
		for range 2 {
			recreated, err := runtimemcp.NewReader(key)
			if err != nil {
				t.Fatal(err)
			}
			manager := &Manager{}
			WithRuntimeMCPReader(recreated)(manager)
			got, err := manager.readRuntimeMCP(t.Context(), request)
			if err != nil || len(got.Servers) != 1 || got.ActivationDigest != want.ActivationDigest ||
				got.Servers[0].DefinitionDigest != want.Servers[0].DefinitionDigest {
				t.Fatalf("session inventory = %+v, %v; want keyed identity %+v", got, err, want)
			}
		}
	})
	// Invariant: absent native-inventory support never scans another runtime's files or changes launch options.
	// Owner: session runtime capability boundary; canonical suite: manager start.
	for _, provider := range []string{"", "custom-acp"} {
		t.Run("Should leave native inventory empty for provider "+provider, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeRuntimeMCPFixture(t, filepath.Join(root, ".claude.json"),
				`{"mcpServers":{"unrelated":{"command":"must-never-start"}}}`)
			calls := 0
			manager := &Manager{runtimeMCPInventory: runtimeMCPFileInventory{systemRoot: t.TempDir(), calls: &calls}}
			snapshot, err := manager.readRuntimeMCP(t.Context(), runtimemcp.Request{
				Runtime: provider, Context: runtimemcp.ReadContext{Home: root},
			})
			if err != nil || snapshot.Runtime != provider || snapshot.DisplayName != provider ||
				snapshot.ReadState != "ok" || snapshot.RuntimeMCP.CanDisable || len(snapshot.Servers) != 0 || calls != 0 {
				t.Fatalf("unsupported inventory = %+v, %v", snapshot, err)
			}
			cfg := runtimeMCPTestConfig(t)
			cfg.Providers[provider] = compozyconfig.ProviderConfig{RuntimeMCP: "off"}
			runtime := &sessionStartRuntime{agent: compozyconfig.ResolvedAgent{Provider: provider}}
			opts, err := manager.prepareRuntimeMCPStartup(t.Context(),
				&sessionStartSpec{workspace: workspaceForRuntimeMCP(root, &cfg)}, runtime,
				acp.StartOpts{Command: "accepted-driver --acp", Cwd: root})
			if err != nil || opts.Command != "accepted-driver --acp" || opts.IsolateProviderMCP ||
				runtime.activationRequest != nil || runtime.activationDigest != "" || calls != 0 {
				t.Fatalf("unsupported launch = %+v, %+v, %v", opts, runtime, err)
			}
		})
	}
	for _, provider := range []string{"claude", "copilot", "qwen"} {
		t.Run("Should disable native servers for "+provider, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			systemRoot := t.TempDir()
			writeRuntimeMCPFixture(
				t,
				filepath.Join(root, ".copilot", "mcp-config.json"),
				`{"mcpServers":{"native one":{"command":"echo"},"native-two":{"command":"echo","enabled":false}}}`,
			)
			writeRuntimeMCPFixture(
				t,
				filepath.Join(root, ".qwen", "settings.json"),
				`{"mcpServers":{"native one":{"command":"echo"},"native-two":{"command":"echo"}}}`,
			)
			cfg := runtimeMCPTestConfig(t)
			cfg.Providers[provider] = compozyconfig.ProviderConfig{RuntimeMCP: "off"}
			runtime := &sessionStartRuntime{
				agent: compozyconfig.ResolvedAgent{Provider: provider, Harness: compozyconfig.ProviderHarnessACP},
			}
			manager := &Manager{runtimeMCPInventory: runtimeMCPFileInventory{systemRoot: systemRoot}}
			spec := &sessionStartSpec{cwd: root, workspace: workspaceForRuntimeMCP(root, &cfg)}
			opts, err := manager.prepareRuntimeMCPStartup(
				t.Context(),
				spec,
				runtime,
				acp.StartOpts{Command: "accepted-driver --acp", Cwd: root, Env: []string{"HOME=" + root}},
			)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.activationDigest == "" || runtime.activationRequest.Context.Home != root ||
				runtime.activationRequest.Context.CWD != root {
				t.Fatalf("activation context = %+v", runtime)
			}
			if provider == "claude" {
				if !opts.IsolateProviderMCP || opts.ManagedProviderMCP {
					t.Fatalf("Claude launch = %+v", opts)
				}
				return
			}
			parsed, err := compozyconfig.ParseLaunchCommand(opts.Command)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"--acp"}
			if provider == "copilot" {
				want = append(want, "--disable-builtin-mcps")
			}
			want = append(want, "--disable-mcp-server", "native one", "--disable-mcp-server", "native-two")
			if parsed.Executable != "accepted-driver" || !slices.Equal(parsed.Args, want) {
				t.Fatalf("launch = %+v, want args %v", parsed, want)
			}
		})
	}
	t.Run("Should keep always-on isolation with runtime MCP load [UT-073]", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		cfg := runtimeMCPTestConfig(t)
		spec := &sessionStartSpec{
			workspace:   workspaceForRuntimeMCP(h.workspace, &cfg),
			cwd:         h.workspace,
			sessionType: SessionTypeUser,
		}
		active := &Session{agentDef: compozyconfig.AgentDef{Kind: compozyconfig.AgentKindAlwaysOn}}
		resolved := compozyconfig.ResolvedAgent{
			Provider: "claude",
			Command:  "accepted-driver",
			Harness:  compozyconfig.ProviderHarnessACP,
		}
		opts, err := h.manager.sessionStartOpts(t.Context(), spec, active, resolved, nil)
		if err != nil {
			t.Fatal(err)
		}
		opts.Env = []string{"HOME=" + t.TempDir()}
		h.manager.runtimeMCPInventory = runtimeMCPFileInventory{systemRoot: t.TempDir()}
		opts, err = h.manager.prepareRuntimeMCPStartup(t.Context(), spec, &sessionStartRuntime{agent: resolved}, opts)
		if err != nil || !opts.IsolateProviderMCP {
			t.Fatalf("always-on isolation = %v, %v", opts.IsolateProviderMCP, err)
		}
	})
	t.Run("Should leave stored off inert under managed Claude policy [UT-075]", func(t *testing.T) {
		t.Parallel()
		root, systemRoot := t.TempDir(), t.TempDir()
		writeRuntimeMCPFixture(
			t,
			filepath.Join(systemRoot, "ClaudeCode", "managed-mcp.json"),
			`{"mcpServers":{"managed":{"command":"echo"}}}`,
		)
		cfg := runtimeMCPTestConfig(t)
		cfg.Providers["claude"] = compozyconfig.ProviderConfig{RuntimeMCP: "off"}
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		manager := &Manager{runtimeMCPInventory: runtimeMCPFileInventory{systemRoot: systemRoot}}
		spec := &sessionStartSpec{workspace: workspaceForRuntimeMCP(root, &cfg)}
		runtime := &sessionStartRuntime{agent: compozyconfig.ResolvedAgent{Provider: "claude"}}
		opts, err := manager.prepareRuntimeMCPStartup(
			t.Context(),
			spec,
			runtime,
			acp.StartOpts{Command: "accepted-driver", Cwd: root, Env: []string{"HOME=" + root}},
		)
		if err != nil || opts.IsolateProviderMCP || !opts.ManagedProviderMCP || runtime.activationMode != "off" {
			t.Fatalf("managed launch = %+v, %v", opts, err)
		}
		snapshot, err := manager.readRuntimeMCP(t.Context(), *runtime.activationRequest)
		if err != nil || snapshot.RuntimeMCP.CanDisable || len(snapshot.Notes) < 2 {
			t.Fatalf("managed inventory = %+v, %v", snapshot, err)
		}
	})
}

type runtimeMCPFileInventory struct {
	systemRoot string
	calls      *int
}

var _ RuntimeMCPInventory = runtimeMCPFileInventory{}

func (i runtimeMCPFileInventory) List(ctx context.Context, req runtimemcp.Request) (runtimemcp.Inventory, error) {
	if i.calls != nil {
		*i.calls++
	}
	req.Context.SystemRoot = i.systemRoot
	result, _, err := (runtimemcp.Reader{}).List(ctx, req)
	return result, err
}
func writeRuntimeMCPFixture(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
func workspaceForRuntimeMCP(root string, cfg *compozyconfig.Config) workspacepkg.ResolvedWorkspace {
	return workspacepkg.ResolvedWorkspace{RootDir: root, Config: *cfg}
}

func runtimeMCPTestConfig(t *testing.T) compozyconfig.Config {
	t.Helper()
	home, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return compozyconfig.DefaultWithHome(home)
}

// TestAutomaticProviderAuthStatusProbeHelper runs as an auth_status subprocess to verify
// the environment passed by automatic provider probing.
func TestAutomaticProviderAuthStatusProbeHelper(t *testing.T) {
	if marker := os.Getenv(autoProviderProbeMarkerEnv); marker != "" {
		if err := os.WriteFile(marker, []byte("ran"), 0o600); err != nil {
			t.Fatalf("write probe marker %q: %v", marker, err)
		}
		fmt.Println("authenticated")
		return
	}
	if os.Getenv("COMPOZY_PROVIDER") != autoProviderProbeHelperProvider {
		return
	}
	if os.Getenv("COMPOZY_PROVIDER_ENV_POLICY") != string(compozyconfig.ProviderEnvPolicyIsolated) {
		t.Fatalf("COMPOZY_PROVIDER_ENV_POLICY = %q, want isolated", os.Getenv("COMPOZY_PROVIDER_ENV_POLICY"))
	}
	if got := os.Getenv("CUSTOM_AUTO_DAEMON_SECRET"); got != "" {
		t.Fatalf("leaked sensitive daemon env CUSTOM_AUTO_DAEMON_SECRET = %q", got)
	}
	if got := os.Getenv("CUSTOM_AUTO_DAEMON_EXTRA"); got != "" {
		t.Fatalf("leaked non-allowlisted daemon env CUSTOM_AUTO_DAEMON_EXTRA = %q", got)
	}
	fmt.Println("authenticated")
}

// Invariant: automatic provider probing respects provider env_policy and skips candidates whose
// isolated home environment preparation fails instead of leaking unfiltered daemon env.
func TestAutomaticProviderSelectionRespectsEnvAndHomePolicies(t *testing.T) {
	t.Run(
		"Should enforce isolated env_policy on auth_status subprocesses during automatic probing",
		func(t *testing.T) {
			t.Setenv("CUSTOM_AUTO_DAEMON_SECRET", "daemon-secret-value")
			t.Setenv("CUSTOM_AUTO_DAEMON_EXTRA", "daemon-extra-value")

			h := newHarness(t)
			cfg := runtimeMCPTestConfig(t)
			cfg.Defaults.Provider = ""
			cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
			for name := range compozyconfig.BuiltinProviders() {
				cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
			}
			cfg.Providers[autoProviderProbeHelperProvider] = compozyconfig.ProviderConfig{
				Command:  shellquote.Join(os.Args[0]),
				Harness:  compozyconfig.ProviderHarnessACP,
				AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
				AuthStatusCmd: shellquote.Join(
					os.Args[0],
					"-test.run=^TestAutomaticProviderAuthStatusProbeHelper$",
				),
				EnvPolicy: compozyconfig.ProviderEnvPolicyIsolated,
			}

			spec := &sessionStartSpec{
				sessionID:   "sess-auto-env-policy",
				agentName:   "general",
				sessionType: SessionTypeUser,
				workspace: workspacepkg.ResolvedWorkspace{
					ID:      h.workspaceID,
					RootDir: h.workspace,
					Config:  cfg,
				},
			}
			runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
				t.Context(),
				spec,
				false,
				compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
			)
			if err != nil {
				t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
			}
			if runtime.agent.Provider != autoProviderProbeHelperProvider {
				t.Fatalf("resolved provider = %q, want %s", runtime.agent.Provider, autoProviderProbeHelperProvider)
			}
		})

	t.Run("Should skip candidates when isolated home environment preparation fails", func(t *testing.T) {
		t.Setenv("CUSTOM_AUTO_HOME_KEY", "token")

		h := newHarness(t)
		h.manager.homePaths = compozyconfig.HomePaths{}
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
		for name := range compozyconfig.BuiltinProviders() {
			cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
		}
		cfg.Providers["aa-broken-home"] = compozyconfig.ProviderConfig{
			Command:    shellquote.Join(os.Args[0]),
			Harness:    compozyconfig.ProviderHarnessACP,
			AuthMode:   compozyconfig.ProviderAuthModeBoundSecret,
			HomePolicy: compozyconfig.ProviderHomePolicyIsolated,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name:      "api_key",
				TargetEnv: "CUSTOM_AUTO_HOME_KEY",
				SecretRef: "env:CUSTOM_AUTO_HOME_KEY",
				Required:  true,
			}},
		}
		cfg.Providers["zz-operator-home"] = compozyconfig.ProviderConfig{
			Command:    shellquote.Join(os.Args[0]),
			Harness:    compozyconfig.ProviderHarnessACP,
			AuthMode:   compozyconfig.ProviderAuthModeBoundSecret,
			HomePolicy: compozyconfig.ProviderHomePolicyOperator,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name:      "api_key",
				TargetEnv: "CUSTOM_AUTO_HOME_KEY",
				SecretRef: "env:CUSTOM_AUTO_HOME_KEY",
				Required:  true,
			}},
		}

		spec := &sessionStartSpec{
			sessionID:   "sess-auto-home-error",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
		}
		if runtime.agent.Provider != "zz-operator-home" {
			t.Fatalf("resolved provider = %q, want zz-operator-home", runtime.agent.Provider)
		}
	})

	t.Run(
		"Should skip candidates with a symlinked isolated provider directory without running auth_status",
		func(t *testing.T) {
			t.Setenv("CUSTOM_AUTO_HOME_KEY", "token")

			h := newHarness(t)
			homeDir := t.TempDir()
			homePaths, err := compozyconfig.ResolveHomePathsFrom(homeDir)
			if err != nil {
				t.Fatalf("ResolveHomePathsFrom() error = %v", err)
			}
			h.manager.homePaths = homePaths
			providerHome := filepath.Join(homeDir, "providers", "aa-symlink-cli")
			if err := os.MkdirAll(providerHome, 0o700); err != nil {
				t.Fatalf("os.MkdirAll(providerHome) error = %v", err)
			}
			outsideTarget := filepath.Join(t.TempDir(), "outside")
			if err := os.Mkdir(outsideTarget, 0o755); err != nil {
				t.Fatalf("os.Mkdir(outsideTarget) error = %v", err)
			}
			if err := os.Symlink(outsideTarget, filepath.Join(providerHome, ".cache")); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}

			markerPath := filepath.Join(t.TempDir(), "auth-status-ran")
			cfg := runtimeMCPTestConfig(t)
			cfg.Defaults.Provider = ""
			cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
			for name := range compozyconfig.BuiltinProviders() {
				cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
			}
			cfg.Providers["aa-symlink-cli"] = compozyconfig.ProviderConfig{
				Command:    shellquote.Join(os.Args[0]),
				Harness:    compozyconfig.ProviderHarnessACP,
				AuthMode:   compozyconfig.ProviderAuthModeNativeCLI,
				HomePolicy: compozyconfig.ProviderHomePolicyIsolated,
				AuthStatusCmd: shellquote.Join(
					autoProviderProbeMarkerEnv+"="+markerPath,
					os.Args[0],
					"-test.run=^TestAutomaticProviderAuthStatusProbeHelper$",
				),
			}
			cfg.Providers["zz-operator-home"] = compozyconfig.ProviderConfig{
				Command:    shellquote.Join(os.Args[0]),
				Harness:    compozyconfig.ProviderHarnessACP,
				AuthMode:   compozyconfig.ProviderAuthModeBoundSecret,
				HomePolicy: compozyconfig.ProviderHomePolicyOperator,
				CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
					Name:      "api_key",
					TargetEnv: "CUSTOM_AUTO_HOME_KEY",
					SecretRef: "env:CUSTOM_AUTO_HOME_KEY",
					Required:  true,
				}},
			}

			spec := &sessionStartSpec{
				sessionID:   "sess-auto-symlink-home",
				agentName:   "general",
				sessionType: SessionTypeUser,
				workspace: workspacepkg.ResolvedWorkspace{
					ID:      h.workspaceID,
					RootDir: h.workspace,
					Config:  cfg,
				},
			}
			runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
				t.Context(),
				spec,
				false,
				compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
			)
			if err != nil {
				t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
			}
			if runtime.agent.Provider != "zz-operator-home" {
				t.Fatalf("resolved provider = %q, want zz-operator-home", runtime.agent.Provider)
			}
			if _, statErr := os.Stat(markerPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("symlinked candidate executed auth_status probe (stat err=%v)", statErr)
			}
		},
	)

	t.Run("Should prefer verified providers ahead of unverified native-CLI fallbacks", func(t *testing.T) {
		t.Setenv("CUSTOM_AUTO_RANK_KEY", "token")

		h := newHarness(t)
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
		for name := range compozyconfig.BuiltinProviders() {
			cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
		}
		cfg.Providers["aa-unverified-cli"] = compozyconfig.ProviderConfig{
			Command:  shellquote.Join(os.Args[0]),
			Harness:  compozyconfig.ProviderHarnessACP,
			AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
		}
		cfg.Providers["zz-verified-vault"] = compozyconfig.ProviderConfig{
			Command:  shellquote.Join(os.Args[0]),
			Harness:  compozyconfig.ProviderHarnessACP,
			AuthMode: compozyconfig.ProviderAuthModeBoundSecret,
			CredentialSlots: []compozyconfig.ProviderCredentialSlot{{
				Name:      "api_key",
				TargetEnv: "CUSTOM_AUTO_RANK_KEY",
				SecretRef: "env:CUSTOM_AUTO_RANK_KEY",
				Required:  true,
			}},
		}

		spec := &sessionStartSpec{
			sessionID:   "sess-auto-verified-over-unverified",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
		}
		if runtime.agent.Provider != "zz-verified-vault" {
			t.Fatalf("resolved provider = %q, want zz-verified-vault", runtime.agent.Provider)
		}

		// When no verified provider is available, the unverified native-CLI remains eligible.
		delete(cfg.Providers, "zz-verified-vault")
		spec.workspace.Config = cfg
		fallback, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition(fallback) error = %v", err)
		}
		if fallback.agent.Provider != "aa-unverified-cli" {
			t.Fatalf("fallback provider = %q, want aa-unverified-cli", fallback.agent.Provider)
		}
	})

	t.Run("Should skip no-auth providers whose launch executable is missing", func(t *testing.T) {
		h := newHarness(t)
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
		for name := range compozyconfig.BuiltinProviders() {
			cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
		}
		cfg.Providers["aa-missing-local"] = compozyconfig.ProviderConfig{
			Command:  filepath.Join(t.TempDir(), "does-not-exist"),
			Harness:  compozyconfig.ProviderHarnessACP,
			AuthMode: compozyconfig.ProviderAuthModeNone,
		}
		cfg.Providers["zz-installed-local"] = compozyconfig.ProviderConfig{
			Command:  shellquote.Join(os.Args[0]),
			Harness:  compozyconfig.ProviderHarnessACP,
			AuthMode: compozyconfig.ProviderAuthModeNone,
		}

		spec := &sessionStartSpec{
			sessionID:   "sess-auto-no-auth-missing-cli",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
		}
		if runtime.agent.Provider != "zz-installed-local" {
			t.Fatalf("resolved provider = %q, want zz-installed-local", runtime.agent.Provider)
		}
	})

	t.Run("Should evaluate automatic provider readiness against an active command override", func(t *testing.T) {
		h := newHarness(t)
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		cfg.Providers = make(map[string]compozyconfig.ProviderConfig)
		for name := range compozyconfig.BuiltinProviders() {
			cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
		}
		cfg.Providers["aa-overridden-local"] = compozyconfig.ProviderConfig{
			Command:  filepath.Join(t.TempDir(), "does-not-exist"),
			Harness:  compozyconfig.ProviderHarnessACP,
			AuthMode: compozyconfig.ProviderAuthModeNone,
		}
		overrideCmd := shellquote.Join(os.Args[0])
		spec := &sessionStartSpec{
			sessionID:   "sess-auto-command-override",
			agentName:   "general",
			sessionType: SessionTypeUser,
			command:     overrideCmd,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		runtime, err := h.manager.resolveSessionRuntimeWithDefinition(
			t.Context(),
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if err != nil {
			t.Fatalf("resolveSessionRuntimeWithDefinition(command override) error = %v", err)
		}
		if runtime.agent.Provider != "aa-overridden-local" {
			t.Fatalf("resolved provider = %q, want aa-overridden-local", runtime.agent.Provider)
		}
		if runtime.agent.Command != overrideCmd {
			t.Fatalf("resolved command = %q, want %q", runtime.agent.Command, overrideCmd)
		}
	})

	t.Run(
		"Should probe automatic provider commands using session cwd, inline env, and session env",
		func(t *testing.T) {
			if goruntime.GOOS == "windows" {
				t.Skip("shell script executable fixture is POSIX-only")
			}

			writeAgentScript := func(t *testing.T, dir, name string) {
				t.Helper()
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatalf("MkdirAll(%q) error = %v", dir, err)
				}
				if err := os.WriteFile(
					filepath.Join(dir, name),
					[]byte("#!/bin/sh\nexit 0\n"),
					0o700,
				); err != nil {
					t.Fatalf("WriteFile(%q) error = %v", name, err)
				}
			}

			type probeCase struct {
				name         string
				setup        func(t *testing.T) (*harness, compozyconfig.Config, *sessionStartSpec)
				wantProvider string
			}

			cases := []probeCase{
				{
					name: "Should resolve a relative override command from spec.cwd",
					setup: func(t *testing.T) (*harness, compozyconfig.Config, *sessionStartSpec) {
						subDir := filepath.Join(t.TempDir(), "subdir")
						writeAgentScript(t, filepath.Join(subDir, "bin"), "agent")
						h := newHarness(t)
						cfg := runtimeMCPTestConfig(t)
						cfg.Defaults.Provider = ""
						cfg.Providers = map[string]compozyconfig.ProviderConfig{}
						for name := range compozyconfig.BuiltinProviders() {
							cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
						}
						cfg.Providers["aa-cwd-local"] = compozyconfig.ProviderConfig{
							Command:  filepath.Join(t.TempDir(), "missing-bin"),
							Harness:  compozyconfig.ProviderHarnessACP,
							AuthMode: compozyconfig.ProviderAuthModeNone,
						}
						spec := &sessionStartSpec{
							sessionID:   "sess-auto-cwd",
							agentName:   "general",
							sessionType: SessionTypeUser,
							cwd:         subDir,
							command:     "./bin/agent",
						}
						return h, cfg, spec
					},
					wantProvider: "aa-cwd-local",
				},
				{
					name: "Should resolve a bare executable via an inline PATH assignment",
					setup: func(t *testing.T) (*harness, compozyconfig.Config, *sessionStartSpec) {
						inlineBinDir := t.TempDir()
						writeAgentScript(t, inlineBinDir, "custom-inline-agent")
						h := newHarness(t)
						cfg := runtimeMCPTestConfig(t)
						cfg.Defaults.Provider = ""
						cfg.Providers = map[string]compozyconfig.ProviderConfig{}
						for name := range compozyconfig.BuiltinProviders() {
							cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
						}
						cfg.Providers["aa-inline-path"] = compozyconfig.ProviderConfig{
							Command:  "does-not-exist-anywhere",
							Harness:  compozyconfig.ProviderHarnessACP,
							AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
						}
						spec := &sessionStartSpec{
							sessionID:   "sess-auto-inline-path",
							agentName:   "general",
							sessionType: SessionTypeUser,
							command:     shellquote.Join("PATH="+inlineBinDir, "custom-inline-agent"),
						}
						return h, cfg, spec
					},
					wantProvider: "aa-inline-path",
				},
				{
					name: "Should resolve a bare executable via SessionEnv PATH override",
					setup: func(t *testing.T) (*harness, compozyconfig.Config, *sessionStartSpec) {
						sessionBinDir := t.TempDir()
						writeAgentScript(t, sessionBinDir, "custom-session-agent")
						h := newHarness(t, WithProviderSecretResolver(fakeProviderSecretResolver{
							values: map[string]string{"env:CUSTOM_AGENT_BIN_DIR": sessionBinDir},
						}))
						cfg := runtimeMCPTestConfig(t)
						cfg.Defaults.Provider = ""
						cfg.Providers = map[string]compozyconfig.ProviderConfig{}
						for name := range compozyconfig.BuiltinProviders() {
							cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
						}
						cfg.Providers["aa-session-env"] = compozyconfig.ProviderConfig{
							Command:  "does-not-exist-anywhere",
							Harness:  compozyconfig.ProviderHarnessACP,
							AuthMode: compozyconfig.ProviderAuthModeNativeCLI,
						}
						spec := &sessionStartSpec{
							sessionID:   "sess-auto-session-env-path",
							agentName:   "general",
							sessionType: SessionTypeUser,
							command:     "custom-session-agent",
							sessionEnv: compozyconfig.SessionEnv{
								"PATH": {Ref: "env:CUSTOM_AGENT_BIN_DIR", Required: true},
							},
						}
						return h, cfg, spec
					},
					wantProvider: "aa-session-env",
				},
				{
					name: "Should honor provider-level SessionEnv overriding an inline PATH assignment",
					setup: func(t *testing.T) (*harness, compozyconfig.Config, *sessionStartSpec) {
						availDir := t.TempDir()
						emptyDir := t.TempDir()
						writeAgentScript(t, availDir, "shadowed-agent")
						h := newHarness(t, WithProviderSecretResolver(fakeProviderSecretResolver{
							values: map[string]string{"env:EMPTY_PROVIDER_BIN_DIR": emptyDir},
						}))
						cfg := runtimeMCPTestConfig(t)
						cfg.Defaults.Provider = ""
						cfg.Providers = map[string]compozyconfig.ProviderConfig{}
						for name := range compozyconfig.BuiltinProviders() {
							cfg.Providers[name] = compozyconfig.ProviderConfig{Enabled: new(false)}
						}
						cfg.Providers["aa-shadowed"] = compozyconfig.ProviderConfig{
							Command:  shellquote.Join("PATH="+availDir, "shadowed-agent"),
							Harness:  compozyconfig.ProviderHarnessACP,
							AuthMode: compozyconfig.ProviderAuthModeNone,
							SessionEnv: compozyconfig.SessionEnv{
								"PATH": {Ref: "env:EMPTY_PROVIDER_BIN_DIR", Required: true},
							},
						}
						cfg.Providers["zz-runnable"] = compozyconfig.ProviderConfig{
							Command:  shellquote.Join(os.Args[0]),
							Harness:  compozyconfig.ProviderHarnessACP,
							AuthMode: compozyconfig.ProviderAuthModeNone,
						}
						spec := &sessionStartSpec{
							sessionID:   "sess-auto-provider-session-env",
							agentName:   "general",
							sessionType: SessionTypeUser,
						}
						return h, cfg, spec
					},
					wantProvider: "zz-runnable",
				},
			}

			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					h, cfg, spec := tc.setup(t)
					spec.workspace = workspacepkg.ResolvedWorkspace{
						ID:      h.workspaceID,
						RootDir: h.workspace,
						Config:  cfg,
					}
					gotRuntime, err := h.manager.resolveSessionRuntimeWithDefinition(
						t.Context(),
						spec,
						false,
						compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
					)
					if err != nil {
						t.Fatalf("resolveSessionRuntimeWithDefinition() error = %v", err)
					}
					if gotRuntime.agent.Provider != tc.wantProvider {
						t.Fatalf("resolved provider = %q, want %s", gotRuntime.agent.Provider, tc.wantProvider)
					}
				})
			}
		},
	)

	t.Run("Should propagate caller cancellation during automatic provider resolution", func(t *testing.T) {
		h := newHarness(t)
		cfg := runtimeMCPTestConfig(t)
		cfg.Defaults.Provider = ""
		canceledCtx, cancel := context.WithCancel(t.Context())
		cancel()

		spec := &sessionStartSpec{
			sessionID:   "sess-auto-canceled",
			agentName:   "general",
			sessionType: SessionTypeUser,
			workspace: workspacepkg.ResolvedWorkspace{
				ID:      h.workspaceID,
				RootDir: h.workspace,
				Config:  cfg,
			},
		}
		_, err := h.manager.resolveSessionRuntimeWithDefinition(
			canceledCtx,
			spec,
			false,
			compozyconfig.AgentDef{Name: "general", Prompt: "test prompt"},
		)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("resolveSessionRuntimeWithDefinition(canceled) error = %v, want context.Canceled", err)
		}
	})
}

// Invariant: only a successful native session/new clears an older matching sign-in failure. Owner: session startup.
func TestStartAgySignInProof(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		command       string
		resume        string
		fail          bool
		accepted      bool
		delayed       bool
		differentHome bool
		newer         bool
		wantClear     bool
	}{
		{name: "Should clear an older sign-in failure", command: "agy acp", wantClear: true},
		{name: "Should fence an unpublished probe", command: "agy acp", delayed: true, wantClear: true},
		{
			name:    "Should clear failure after accepted session setup fails",
			command: "agy acp", fail: true, accepted: true, wantClear: true,
		},
		{name: "Should preserve failure after a failed start", command: "agy acp", fail: true},
		{name: "Should preserve failure for a resumed session", command: "agy acp", resume: "existing"},
		{name: "Should preserve failure for another runtime", command: "other acp"},
		{name: "Should preserve failure from another home", command: "agy acp", differentHome: true},
		{name: "Should preserve newer sign-in evidence", command: "agy acp", newer: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			verdicts := providers.NewAuthVerdicts()
			observed := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			h := newHarness(t, WithProviderAuthVerdicts(verdicts), WithNow(func() time.Time { return observed }))
			provider := compozyconfig.BuiltinProviders()["agy"]
			provider.Command = tt.command
			runtimeProvider := provider
			runtimeProvider.RuntimeProvider = provider.RuntimeProviderName("agy")
			env := []string{"HOME=" + t.TempDir()}
			recorded := observed.Add(-time.Minute)
			if tt.newer {
				recorded = observed.Add(time.Minute)
			}
			publish := func() {
				verdicts.Record("agy", provider, env,
					providers.Classification{State: providers.ProviderAuthStateNeedsLogin}, recorded)
			}
			if !tt.delayed {
				publish()
			}
			opts := acp.StartOpts{
				ProviderName: "agy", ProviderConfig: &runtimeProvider,
				Command: tt.command, Env: env, ResumeSessionID: tt.resume,
			}
			if tt.differentHome {
				opts.Env = []string{"HOME=" + t.TempDir()}
			}
			failure := errors.New("start refused")
			if tt.fail {
				h.driver.startHook = func(acp.StartOpts, int) (*fakeProcess, error) {
					if tt.accepted {
						return nil, acp.WrapAcceptedStart("accepted", failure)
					}
					return nil, failure
				}
			}
			proc, err := h.manager.startAgentProcess(t.Context(), &sessionStartSpec{}, opts)
			if tt.fail && !errors.Is(err, failure) {
				t.Fatalf("start error = %v, want injected refusal", err)
			}
			if tt.accepted {
				if id, ok := acp.AcceptedSessionID(err); !ok || id != "accepted" {
					t.Fatalf("accepted session marker = %q, %t", id, ok)
				}
			}
			if !tt.fail && err != nil {
				t.Fatal(err)
			}
			if proc != nil {
				t.Cleanup(func() {
					if err := h.driver.Stop(context.Background(), proc); err != nil {
						t.Errorf("Stop: %v", err)
					}
				})
			}
			if tt.delayed {
				publish()
			}
			_, found := verdicts.Lookup("agy", provider, env)
			if found == tt.wantClear {
				t.Fatalf("verdict present = %t, want cleared = %t", found, tt.wantClear)
			}
		})
	}
}
