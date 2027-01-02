package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/modelcatalog"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

var errRecordingCatalogMissingSession = errors.New("recording catalog missing session")

func TestPromptRuntimeReappliesProviderDrift(t *testing.T) {
	t.Parallel()
	for _, stopFails := range []bool{false, true} {
		t.Run(
			fmt.Sprintf(
				"Should unbind failed rollback and recover the requested model with stop failure %t",
				stopFails,
			),
			func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
				h.manager.driver = driver
				active := createSession(t, h)
				t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
				initial := active.runtimeBindingSnapshot()
				selection := initial.selection
				selection.Model, selection.ReasoningEffort = "old-model", ""
				active.completeRuntimeTransition(initial.process, selection, RuntimeTransitionInitialBind, time.Now())
				initial.process.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{
					{ID: "model", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "old-model"},
				}})
				refusal := &acp.NegotiationError{
					Code:      acp.NegotiationCodeReasoningEffortUnsupported,
					Requested: "ultra",
				}
				rollbackErr := &acp.NegotiationError{Code: acp.NegotiationCodeModelUnavailable, Requested: "old-model"}
				driver.configHook = func(process *AgentProcess, config acp.RuntimeConfig) error {
					if config.Model == "new-model" {
						caps := process.CapsSnapshot()
						caps.ConfigOptions[0].CurrentValueID = "new-model"
						process.setCaps(caps)
						return refusal
					}
					return rollbackErr
				}
				stopErr := errors.New("provider process has not exited")
				if stopFails {
					h.driver.stopHook = func(*fakeProcess) error { return stopErr }
					t.Cleanup(func() {
						h.driver.mu.Lock()
						defer h.driver.mu.Unlock()
						h.driver.stopHook = nil
					})
				}
				changed := selection
				changed.Model, changed.ReasoningEffort = "new-model", "ultra"
				plan, err := h.manager.preparePromptRuntimePlan(t.Context(), active, changed)
				if err != nil {
					t.Fatal(err)
				}
				snapshot := active.runtimeBindingSnapshot()
				_, err = h.manager.configureOrReplacePromptRuntime(t.Context(), active, driver, &snapshot, plan)
				if !errors.Is(err, refusal) || !errors.Is(err, rollbackErr) {
					t.Fatalf("failed rollback = %v, want both provider errors", err)
				}
				if active.processHandle() != nil || active.Info().RuntimeStatus != RuntimeStatusUnbound ||
					active.Info().Model != "old-model" || active.Info().RuntimeFailure == "" {
					t.Fatal("failed rollback retained an unsafe binding or lost requested intent/diagnostic")
				}
				if stopFails {
					if !errors.Is(err, stopErr) || isProcessDone(initial.process) {
						t.Fatal("failed process stop was not retained")
					}
					if _, err := h.manager.Prompt(
						t.Context(),
						active.ID,
						"must stay blocked",
					); !errors.Is(
						err,
						stopErr,
					) {
						t.Fatalf("prompt before verified exit = %v, want stop failure", err)
					}
					h.driver.mu.Lock()
					h.driver.stopHook = nil
					h.driver.mu.Unlock()
				}
				events, err := h.manager.Prompt(t.Context(), active.ID, "use the original requested model")
				if err != nil {
					t.Fatal(err)
				}
				collectEvents(t, events)
				if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
					t.Fatal(err)
				}
				h.driver.mu.Lock()
				starts := slices.Clone(h.driver.startCalls)
				h.driver.mu.Unlock()
				if !isProcessDone(initial.process) || active.processHandle() == initial.process ||
					len(starts) != 2 || starts[1].PreferredModel != "old-model" || active.Info().Model != "old-model" {
					t.Fatalf("recovery did not replace the unsafe process with the requested model: starts=%#v", starts)
				}
			},
		)
	}
	t.Run(
		"Should preserve Fast intent and accept the next prompt after a failed change rolls back to normal",
		func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
			h.manager.driver = driver
			active := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
			snapshot := active.runtimeBindingSnapshot()
			selection := snapshot.selection
			selection.ReasoningEffort = "max"
			selection.Speed = speedpkg.SpeedFast
			active.completeRuntimeTransition(snapshot.process, selection, RuntimeTransitionInitialBind, time.Now())
			caps := acp.Caps{
				ConfigOptions: []acp.SessionConfigOption{
					{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "max"},
					{
						ID:          "fast",
						Category:    "model_config",
						Kind:        acp.SessionConfigOptionKindBoolean,
						CurrentBool: new(false),
					},
				},
				SpeedResolution: &speedpkg.Resolution{
					Requested: speedpkg.SpeedFast,
					Status:    speedpkg.ResolutionRejected,
					Reason:    speedpkg.ReasonProviderRejected,
				},
			}
			snapshot.process.setCaps(caps)
			refusal := &acp.NegotiationError{Code: acp.NegotiationCodeReasoningEffortUnsupported, Requested: "ultra"}
			driver.configHook = func(process *AgentProcess, config acp.RuntimeConfig) error {
				if config.ReasoningEffort == "ultra" {
					return refusal
				}
				observed := acp.CloneCaps(caps)
				observed.ConfigOptions[1].CurrentBool = new(config.Speed == speedpkg.SpeedFast)
				observed.SpeedResolution = &speedpkg.Resolution{
					Requested: config.Speed,
					Status:    speedpkg.ResolutionApplied,
				}
				process.setCaps(observed)
				return nil
			}
			changed := selection
			changed.ReasoningEffort = "ultra"
			_, err := h.manager.ensurePromptRuntime(t.Context(), active, &changed, snapshot.process)
			if !errors.Is(err, refusal) {
				t.Fatalf("failed change = %v, want provider refusal", err)
			}
			configs := driver.configSnapshots()
			if len(configs) != 2 || configs[1].Speed != speedpkg.SpeedNormal {
				t.Fatalf("rollback = %#v, want observed normal", configs)
			}
			info, meta := active.Info(), active.Meta()
			if info.Speed != speedpkg.SpeedFast || info.SpeedResolution.Requested != speedpkg.SpeedFast ||
				info.SpeedResolution.Status != speedpkg.ResolutionRejected || info.EffectiveRuntime().Speed != speedpkg.SpeedNormal ||
				meta.SpeedResolution.Requested != meta.Speed {
				t.Fatalf("rollback intent mismatch: info=%#v meta=%#v", info.SpeedResolution, meta.SpeedResolution)
			}
			events, err := h.manager.Prompt(t.Context(), active.ID, "retry the preserved request")
			if err != nil {
				t.Fatalf("next prompt after rollback = %v", err)
			}
			collectEvents(t, events)
			if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
				t.Fatal(err)
			}
			if active.runtimeBindingSnapshot().process != snapshot.process || len(driver.configSnapshots()) != 3 {
				t.Fatal("retry did not reconfigure the preserved process exactly once")
			}
		},
	)
	t.Run("Should replace a process after a transport failure wrapped by negotiation", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
		h.manager.driver = driver
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		snapshot := active.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.Speed = speedpkg.SpeedFast
		driver.configErr = &acp.NegotiationError{
			Code: acp.NegotiationCodeSpeedRejected, Stage: "speed", Requested: "fast", Cause: io.EOF,
		}
		h.driver.mu.Lock()
		startsBefore := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		process, err := h.manager.ensurePromptRuntime(t.Context(), active, &selection, snapshot.process)
		h.driver.mu.Lock()
		startsAfter := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if err != nil || process == snapshot.process || startsAfter != startsBefore+1 {
			t.Fatalf("transport recovery = %p, %v, starts %d -> %d", process, err, startsBefore, startsAfter)
		}
	})
	t.Run("Should reapply advertised speed with no confirmed current value", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
		h.manager.driver = driver
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		snapshot := active.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.ReasoningEffort = "high"
		selection.Speed = speedpkg.SpeedFast
		active.completeRuntimeTransition(snapshot.process, selection, RuntimeTransitionInitialBind, time.Now())
		snapshot.process.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{
			{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high"},
			{
				ID: "fast", Category: "model_config", Kind: acp.SessionConfigOptionKindSelect,
				Values: []acp.SessionConfigOptionValue{{Value: "on"}, {Value: "off"}},
			},
		}})
		process, err := h.manager.ensurePromptRuntime(t.Context(), active, &selection, snapshot.process)
		if err != nil || process != snapshot.process || len(driver.configSnapshots()) != 1 {
			t.Fatalf("unconfirmed speed = %p, %v, configs = %#v", process, err, driver.configSnapshots())
		}
		snapshot.process.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{
			{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high"},
		}})
		process, err = h.manager.ensurePromptRuntime(t.Context(), active, &selection, snapshot.process)
		if err != nil || process != snapshot.process || len(driver.configSnapshots()) != 1 {
			t.Fatalf("unsupported speed retried: %p, %v, configs = %#v", process, err, driver.configSnapshots())
		}
	})
	t.Run("Should reapply provider drift while preserving launch-bound controls", func(t *testing.T) {
		h := newHarness(t)
		driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
		h.manager.driver = driver
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		snapshot := active.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.Speed = speedpkg.SpeedFast
		selection.ReasoningEffort = "max"
		active.completeRuntimeTransition(snapshot.process, selection, RuntimeTransitionInitialBind, time.Now())
		snapshot.process.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{
			{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high"},
			{
				ID:             "fast",
				Category:       "model_config",
				Kind:           acp.SessionConfigOptionKindSelect,
				CurrentValueID: "off",
				Values:         []acp.SessionConfigOptionValue{{Value: "on"}, {Value: "off"}},
			},
		}})
		process, err := h.manager.ensurePromptRuntime(testutil.Context(t), active, &selection, snapshot.process)
		if err != nil {
			t.Fatal(err)
		}
		configs := driver.configSnapshots()
		if process != snapshot.process || len(configs) != 1 || configs[0].Speed != speedpkg.SpeedFast ||
			configs[0].ReasoningEffort != "max" {
			t.Fatalf("runtime configuration = %#v, want same-process reapplication of max and Fast", configs)
		}
		snapshot.process.setCaps(acp.Caps{})
		process, err = h.manager.ensurePromptRuntime(testutil.Context(t), active, &selection, snapshot.process)
		if err != nil || process != snapshot.process || len(driver.configSnapshots()) != 2 {
			t.Fatalf("missing selector runtime = %p, %v, want renegotiation of requested effort", process, err)
		}
		// Invariant: a permanent refusal gets one attempt per prompt, with no process replacement.
		snapshot.process.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{
			{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "max"},
			{ID: "fast", Category: "model_config", Kind: acp.SessionConfigOptionKindBoolean, CurrentBool: new(false)},
		}})
		refusal := &acp.NegotiationError{Code: acp.NegotiationCodeSpeedRejected, Stage: "speed", Requested: "fast"}
		driver.configErr = refusal
		h.driver.mu.Lock()
		startsBefore := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		for attempt := range 2 {
			_, err = h.manager.ensurePromptRuntime(testutil.Context(t), active, &selection, snapshot.process)
			if !errors.Is(err, refusal) || len(driver.configSnapshots()) != 3+attempt {
				t.Fatalf("refused attempt %d = %v, configs = %#v", attempt, err, driver.configSnapshots())
			}
		}
		h.driver.mu.Lock()
		startsAfter := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if startsAfter != startsBefore || active.runtimeBindingSnapshot().process != snapshot.process ||
			active.Info().Speed != speedpkg.SpeedFast || active.Info().RuntimeFailure == "" {
			t.Fatalf(
				"refusal replaced process, lost intent, or lost diagnostic: starts %d -> %d",
				startsBefore,
				startsAfter,
			)
		}
		// Cursor aliases apply these controls in the launch model, not ACP selectors.
		active.setProviderRouting(
			compozyconfig.ResolvedAgent{Provider: selection.Provider, RuntimeProvider: cursorRuntimeProvider},
		)
		process, err = h.manager.ensurePromptRuntime(testutil.Context(t), active, &selection, snapshot.process)
		if err != nil || process != snapshot.process || len(driver.configSnapshots()) != 4 {
			t.Fatalf("launch-bound runtime = %p, %v, want unchanged process without ACP reconfiguration", process, err)
		}
		got := active.Info().EffectiveRuntime()
		if got.Speed != selection.Speed || got.ReasoningEffort != selection.ReasoningEffort {
			t.Fatalf("launch-bound effective runtime = %#v, want selected launch configuration", got)
		}
	})
}

func TestPromptRuntimeKeepsRestrictedSessionAfterRuntimeChange(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the launch-time full-access preference filtered during a runtime change", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		workspace.Config = h.cfg
		h.resolver.upsert(&workspace)
		active, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID,
			Permissions: compozyconfig.PermissionModeApproveReads,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })

		driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
		h.manager.driver = driver
		snapshot := active.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "thinking", BoolValue: new(true)}}
		if _, err := h.manager.ensurePromptRuntime(
			testutil.Context(t), active, &selection, snapshot.process,
		); err != nil {
			t.Fatalf("ensurePromptRuntime() error = %v", err)
		}
		configs := driver.configSnapshots()
		if len(configs) != 1 || len(configs[0].ACPOptions) != 1 ||
			configs[0].ACPOptions[0].ID != "thinking" || configs[0].ACPOptions[0].BoolValue == nil ||
			!*configs[0].ACPOptions[0].BoolValue {
			t.Fatalf("ConfigureRuntime() configs = %#v, want thinking=true without unrestricted mode", configs)
		}
	})
}

// Invariant: a runtime change from a caller that never sees ACP options keeps the options that the
// next runtime takes, and never drops one that limits the permissions of the session. The change of
// any other caller stays a plain replacement.
// Owning layer: session manager runtime selection.
func TestRestrictedRuntimeSelectionKeepsPermissions(t *testing.T) {
	t.Parallel()

	thinking := acp.SessionConfigOptionSelection{ID: "thinking", BoolValue: new(true)}
	longContext := acp.SessionConfigOptionSelection{ID: "context", ValueID: "long"}
	planMode := acp.SessionConfigOptionSelection{ID: "mode", ValueID: "plan"}
	fullAccess := acp.SessionConfigOptionSelection{ID: "mode", ValueID: "bypassPermissions"}
	contextOption := func(values ...string) modelcatalog.ModelOptionDescriptor {
		descriptor := modelcatalog.ModelOptionDescriptor{ID: "context", Kind: modelcatalog.ModelOptionKindSelect}
		for _, value := range values {
			descriptor.Values = append(descriptor.Values, modelcatalog.ModelOptionValue{ValueID: value})
		}
		return descriptor
	}
	// newSession starts an approve-all session that runs Claude without approvals, and saves the
	// options on top of it at revision 1.
	newSession := func(t *testing.T, saved ...acp.SessionConfigOptionSelection) (*harness, *Session) {
		t.Helper()
		h := newHarness(t)
		h.cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
		claude, err := h.cfg.ResolveProvider(runtimeProviderClaude)
		if err != nil {
			t.Fatalf("ResolveProvider() error = %v", err)
		}
		workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		workspace.Config = h.cfg
		h.resolver.upsert(&workspace)
		h.manager = newManagerWithHarness(t, h, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{
			{
				ProviderID: runtimeProviderClaude, ModelID: claude.Models.Default,
				AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
				TransportBindings: []modelcatalog.ModelTransportBinding{{TransportModelID: "default"}},
				Sources: []modelcatalog.SourceRef{{
					SourceID:   modelcatalog.SourceKindProviderLiveID(runtimeProviderClaude),
					SourceKind: modelcatalog.SourceKindProviderLive,
				}},
			},
			{
				ProviderID: runtimeProviderClaude, ModelID: "claude-wide",
				ConfigOptions: []modelcatalog.ModelOptionDescriptor{
					{ID: "thinking", Kind: modelcatalog.ModelOptionKindBoolean}, contextOption("short", "long"),
				},
			},
			{
				ProviderID: runtimeProviderClaude, ModelID: "claude-narrow",
				ConfigOptions: []modelcatalog.ModelOptionDescriptor{contextOption("short")},
			},
		}}))
		active := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})
		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), active.ID, RuntimeSelection{
			Provider: runtimeProviderClaude, Model: "claude-wide", ACPOptions: saved,
		}, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		return h, active
	}
	savedOptions := func(t *testing.T, active *Session) map[string]acp.SessionConfigOptionSelection {
		t.Helper()
		meta := readMeta(t, active.MetaPath())
		selected, _ := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
		if selected == nil {
			t.Fatal("the session has no saved runtime")
		}
		options := make(map[string]acp.SessionConfigOptionSelection)
		for _, option := range runtimeSelectionFromSessionStore(selected).ACPOptions {
			options[option.ID] = option
		}
		return options
	}

	for _, test := range []struct {
		name  string
		saved []acp.SessionConfigOptionSelection
		next  RuntimeSelection
		want  []string
	}{
		{
			name:  "Should keep every option for a change of effort",
			saved: []acp.SessionConfigOptionSelection{thinking, longContext, planMode},
			next:  RuntimeSelection{Provider: "claude", Model: "claude-wide", ReasoningEffort: "high"},
			want:  []string{"context", "mode", "thinking"},
		},
		{
			name:  "Should drop only the options that the new model does not take",
			saved: []acp.SessionConfigOptionSelection{thinking, longContext, planMode},
			next:  RuntimeSelection{Provider: "claude", Model: "claude-narrow"},
			want:  []string{"mode"},
		},
		{
			name:  "Should not carry the options of the old provider",
			saved: []acp.SessionConfigOptionSelection{thinking, fullAccess},
			next:  RuntimeSelection{Provider: "codex", Model: "gpt-5.4"},
			want:  []string{},
		},
		{
			name:  "Should ignore options that the caller sends",
			saved: []acp.SessionConfigOptionSelection{planMode},
			next: RuntimeSelection{
				Provider: "claude", Model: "claude-wide",
				ACPOptions: []acp.SessionConfigOptionSelection{fullAccess},
			},
			want: []string{"mode"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			h, active := newSession(t, test.saved...)
			updated, err := h.manager.SetRestrictedRuntimeSelection(testutil.Context(t), active.ID, test.next, 1)
			if err != nil {
				t.Fatalf("SetRestrictedRuntimeSelection() error = %v", err)
			}
			if updated.RuntimeSelectionRevision != 2 || updated.SelectedRuntime == nil ||
				updated.SelectedRuntime.Provider != test.next.Provider ||
				updated.SelectedRuntime.Model != test.next.Model ||
				updated.SelectedRuntime.ReasoningEffort != test.next.ReasoningEffort {
				t.Fatalf("selected runtime = %#v, want %#v at revision 2", updated.SelectedRuntime, test.next)
			}
			options := savedOptions(t, active)
			if got := slices.Sorted(maps.Keys(options)); !slices.Equal(got, test.want) {
				t.Fatalf("saved options = %v, want %v", got, test.want)
			}
			if mode, ok := options["mode"]; ok && mode.ValueID != planMode.ValueID {
				t.Fatalf("saved mode = %q, want %q", mode.ValueID, planMode.ValueID)
			}
		})
	}

	for _, test := range []struct {
		name   string
		change func(context.Context, *Manager, string) error
	}{
		{
			name: "Should refuse a provider change that drops the plan mode",
			change: func(ctx context.Context, manager *Manager, id string) error {
				next := RuntimeSelection{Provider: "codex", Model: "gpt-5.4"}
				_, err := manager.SetRestrictedRuntimeSelection(ctx, id, next, 1)
				return err
			},
		},
		{
			name: "Should refuse a clear that returns to a runtime without the plan mode",
			change: func(ctx context.Context, manager *Manager, id string) error {
				_, err := manager.ClearRestrictedRuntimeSelection(ctx, id, 1)
				return err
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			h, active := newSession(t, planMode)
			err := test.change(testutil.Context(t), h.manager, active.ID)
			if !errors.Is(err, ErrRuntimeSelectionWidensPermissions) {
				t.Fatalf("restricted change error = %v, want ErrRuntimeSelectionWidensPermissions", err)
			}
			if mode := savedOptions(t, active)["mode"]; mode.ValueID != planMode.ValueID {
				t.Fatalf("saved mode after the refusal = %q, want %q", mode.ValueID, planMode.ValueID)
			}
		})
	}

	t.Run("Should clear a selection that does not limit the session", func(t *testing.T) {
		t.Parallel()
		h, active := newSession(t, thinking)
		cleared, err := h.manager.ClearRestrictedRuntimeSelection(testutil.Context(t), active.ID, 1)
		if err != nil {
			t.Fatalf("ClearRestrictedRuntimeSelection() error = %v", err)
		}
		if cleared.SelectedRuntime != nil || cleared.RuntimeSelectionRevision != 2 {
			t.Fatalf("cleared info = %#v, want no selection at revision 2", cleared)
		}
	})

	t.Run("Should apply the same rule to a stopped session", func(t *testing.T) {
		t.Parallel()
		h, active := newSession(t, planMode)
		if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		_, err := h.manager.SetRestrictedRuntimeSelection(testutil.Context(t), active.ID, RuntimeSelection{
			Provider: "codex", Model: "gpt-5.4",
		}, 1)
		if !errors.Is(err, ErrRuntimeSelectionWidensPermissions) {
			t.Fatalf("stopped provider change error = %v, want ErrRuntimeSelectionWidensPermissions", err)
		}
	})

	t.Run("Should keep a plain replacement for every other caller", func(t *testing.T) {
		t.Parallel()
		h, active := newSession(t, thinking, planMode)
		if _, err := h.manager.SetRuntimeSelection(testutil.Context(t), active.ID, RuntimeSelection{
			Provider: runtimeProviderClaude, Model: "claude-wide",
		}, 1); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		if options := savedOptions(t, active); len(options) != 0 {
			t.Fatalf("saved options = %v, want none", options)
		}
	})
}

func TestPromptRuntimeRejectsUnrestrictedModeForPersistedRestrictedSession(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	// The global level starts below approve-all, so no unrestricted mode is inherited at start.
	h.cfg.Permissions.Mode = compozyconfig.PermissionModeApproveEdits
	workspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	workspace.Config = h.cfg
	h.resolver.upsert(&workspace)
	active, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "coder", Workspace: h.workspaceID,
		Permissions: compozyconfig.PermissionModeApproveReads,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
	if got := active.Info().EffectivePermissions; got != string(compozyconfig.PermissionModeApproveReads) {
		t.Fatalf("effective permissions = %q, want approve-reads", got)
	}

	h.cfg.Permissions.Mode = compozyconfig.PermissionModeApproveAll
	workspace.Config = h.cfg
	h.resolver.upsert(&workspace)
	driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
	h.manager.driver = driver
	snapshot := active.runtimeBindingSnapshot()
	selection := snapshot.selection
	selection.Model = "claude-fable-5"
	if _, err := h.manager.ensurePromptRuntime(
		testutil.Context(t), active, &selection, snapshot.process,
	); err == nil || !strings.Contains(err.Error(), "requires approve-all") {
		t.Fatalf("ensurePromptRuntime() error = %v, want restricted-session refusal", err)
	}
	if got := len(driver.configSnapshots()); got != 0 {
		t.Fatalf("ConfigureRuntime() calls = %d, want none", got)
	}
	if got := active.runtimeBindingSnapshot().process; got != snapshot.process {
		t.Fatal("restricted-session refusal changed the bound process")
	}
}

func TestPermissionInteractionPayloadShouldKeepPublicReachDetails(t *testing.T) {
	t.Parallel()
	payload, _ := permissionInteractionPayload(acp.AgentEvent{Raw: []byte(`{
 "tool_id":"compozy__terminal_exec","options":[{"decision":"allow-session"}],
 "tool_input":{"agent":"coder","place":"computer lab","target_computer_id":"cmp_1","all_profiles":true,
 "action":{"risk":"unclassifiable","env":{"SECRET":"private"}}}}`)})
	item := store.SanitizePendingInteraction(store.PendingInteraction{Payload: payload})
	reach, input := item.Payload.Reach, item.Payload.Input
	if reach == nil || reach.Agent != "coder" || reach.Place["computer_id"] != "cmp_1" ||
		reach.Place["all_profiles"] != "true" {
		t.Fatalf("public reach place = %+v", reach)
	}
	if input == nil || input.Fields["risk"] != "unclassifiable" || input.Fields["env"] != nil ||
		input.Complete || !slices.Equal(input.Hidden, []string{"env"}) {
		t.Fatalf("public reach action = %+v, want an incomplete action that names env", input)
	}
}

// A client offers to allow a request only from a complete copy of its action.
func TestPermissionInteractionPayloadShouldTellIfTheActionIsComplete(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", store.PendingInteractionPayloadMaxBytes)
	reach := func(action string) string {
		return `{"tool_id":"compozy__terminal_exec","options":[{"decision":"allow-session"}],
			"tool_input":{"agent":"coder","place":"computer lab","action":` + action + `}}`
	}
	for _, test := range []struct {
		name     string
		resource string
		raw      string
		complete bool
		fields   map[string]any
		hidden   []string
	}{
		{
			name: "Should keep the short command of an ordinary request", raw: `{"tool_input":{"command":"make build"}}`,
			complete: true, fields: map[string]any{"command": "make build"},
		},
		{
			name: "Should keep the short command of a reach question", raw: reach(`{"command":"ls","risk":"read"}`),
			complete: true, fields: map[string]any{"command": "ls", "risk": "read"},
		},
		{
			name: "Should accept a request that has only a resource", resource: "protected.txt",
			raw: `{"tool_call":{"title":"Modify protected file","kind":"edit"}}`, complete: true,
		},
		{
			name: "Should keep an input that is not an object", raw: `{"tool_input":"rm -rf build"}`,
			complete: true, fields: map[string]any{"input": "rm -rf build"},
		},
		{
			name: "Should keep only the risk of an action that is too long",
			raw:  reach(`{"command":"` + long + `","risk":"irreversible"}`), fields: map[string]any{"risk": "irreversible"},
		},
		{
			name: "Should name a masked field", raw: `{"tool_input":{"command":"ls","api_key":"private-value"}}`,
			fields: map[string]any{"command": "ls", "api_key": "[REDACTED]"}, hidden: []string{"api_key"},
		},
		{
			name:   "Should name the credentials that it removes",
			raw:    `{"tool_input":{"command":"ls","credentials":[{"ref":"a"}]}}`,
			fields: map[string]any{"command": "ls"}, hidden: []string{"credentials"},
		},
		{name: "Should refuse a resource that it cuts", resource: long, raw: `{"tool_input":{}}`},
		{
			name: "Should refuse a request that changes more files than the resource names", resource: "a.txt",
			raw: `{"tool_call":{"locations":[{"path":"a.txt"},{"path":"b.txt"}]}}`,
		},
		{name: "Should refuse a request that it cannot read", raw: `{"tool_input":`},
		{name: "Should refuse a request without its event data"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			payload, _ := permissionInteractionPayload(acp.AgentEvent{Resource: test.resource, Raw: []byte(test.raw)})
			item := store.PendingInteraction{Payload: payload}
			// The daemon cleans the row when it writes it and again on each read.
			for range 2 {
				item = store.SanitizePendingInteraction(item)
				got := item.Payload.Input
				if got == nil {
					got = &store.PendingActionInput{}
				}
				if got.Complete != test.complete || !maps.Equal(got.Fields, test.fields) ||
					!slices.Equal(got.Hidden, test.hidden) {
					t.Fatalf("public action = %+v, want complete %t, fields %v, hidden %v",
						got, test.complete, test.fields, test.hidden)
				}
			}
		})
	}
}

func TestPermissionInteractionPayloadShouldPreserveCanonicalToolID(t *testing.T) {
	t.Parallel()

	payload, title := permissionInteractionPayload(acp.AgentEvent{
		Title: "Terminal Exec",
		Raw: []byte(`{
			"tool_id":"compozy__terminal_exec",
			"options":[{"decision":"allow-once"}],
			"tool_call":{"title":"Terminal Exec","kind":"execute"}
		}`),
	})
	if got, want := title, "Terminal Exec"; got != want {
		t.Fatalf("title = %q, want %q", got, want)
	}
	if got, want := payload.ToolID, "compozy__terminal_exec"; got != want {
		t.Fatalf("tool id = %q, want %q", got, want)
	}
	if got, want := payload.Decisions, []string{"allow-once"}; !slices.Equal(got, want) {
		t.Fatalf("decisions = %#v, want %#v", got, want)
	}
	if got, want := payload.ToolKind, "execute"; got != want {
		t.Fatalf("tool kind = %q, want %q", got, want)
	}
}

type permissionTransitionFailOnce struct {
	store.SessionAttentionStore
	failed atomic.Bool
}

func (s *permissionTransitionFailOnce) TransitionPendingInteraction(
	ctx context.Context, req store.PendingInteractionTransition,
) (store.SessionAttentionCommit, error) {
	if req.Status == store.PendingInteractionStatusTimedOut && !s.failed.Swap(true) {
		return store.SessionAttentionCommit{}, errors.New("injected transient terminal write failure")
	}
	return s.SessionAttentionStore.TransitionPendingInteraction(ctx, req)
}

type extensionStatusCatalog struct {
	*globaldb.GlobalDB
	bindingReads int
}

func (c *extensionStatusCatalog) SessionInstanceID(context.Context, string) (string, error) {
	c.bindingReads++
	return "", store.ErrClosed
}

// TestManagerLifecycleCatalogTransitions keeps memory, persisted metadata, and catalog transitions consistent.
func TestManagerLifecycleCatalogTransitions(t *testing.T) {
	t.Parallel()
	t.Run("Should read extension facts without resolving the instance binding", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		manager := newWorkspaceSessionReadFixture(t, 1, 1)
		db, ok := manager.sessionCatalog.(*globaldb.GlobalDB)
		if !ok {
			t.Fatal("expected SQLite catalog fixture")
		}
		catalog := &extensionStatusCatalog{GlobalDB: db}
		manager.sessionCatalog = catalog
		const workspaceID, id = "ws-read-00", "sess-read-000"
		annotation := store.SessionAnnotation{Namespace: "ext-swarm", Key: "group", Kind: "member", Name: "worker"}
		if err := db.CompareAndSetSessionAnnotation(ctx, store.SessionAnnotationUpdate{
			SessionID: id, WorkspaceID: workspaceID, ProfileID: store.DefaultProfileID,
			Namespace: annotation.Namespace, Annotation: &annotation,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SetSessionArchived(ctx, workspaceID, id, true); err != nil {
			t.Fatal(err)
		}

		stopped, err := manager.ExtensionSessionInfo(ctx, id)
		if err != nil || stopped == nil || stopped.State != StateStopped || stopped.ArchivedAt == nil ||
			stopped.Annotation == nil || *stopped.Annotation != annotation || stopped.InstanceID != "" {
			t.Fatalf("extension facts = %+v, %v, want the archived session with its annotation", stopped, err)
		}

		// The live owner differs from the owner of the stored annotation.
		manager.sessions[id] = &Session{
			ID: id, WorkspaceID: workspaceID, ProfileID: "marketing", State: StateActive, InstanceID: "stale",
		}
		live, err := manager.ExtensionSessionInfo(ctx, id)
		if err != nil || live == nil || live.State != StateActive || live.Annotation != nil || live.InstanceID != "" {
			t.Fatalf("extension facts = %+v, %v, want no stale binding or foreign annotation", live, err)
		}
		if catalog.bindingReads != 0 {
			t.Fatalf("extension binding reads = %d, want 0", catalog.bindingReads)
		}
		if _, err := manager.StoredStatus(ctx, id); !errors.Is(err, store.ErrClosed) {
			t.Fatalf("StoredStatus() error = %v, want the binding read error", err)
		}

		unavailable := &flakyAnnotationCatalog{GlobalDB: db}
		unavailable.unavailable.Store(true)
		manager.sessionCatalog = unavailable
		if _, err := manager.ExtensionSessionInfo(
			ctx,
			id,
		); err == nil ||
			!strings.Contains(err.Error(), "temporary annotation read failure") {
			t.Fatalf("ExtensionSessionInfo() error = %v, want the annotation read error", err)
		}
	})
	t.Run("Should expose the managed Loop only during its own prompt", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog), WithSessionPromptAdmissionStore(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		for _, want := range []string{"loop-run", ""} {
			source := make(chan acp.AgentEvent, 1)
			h.driver.mu.Lock()
			h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
				return source, nil
			}
			h.driver.mu.Unlock()
			promptCtx := ctx
			if want != "" {
				promptCtx = WithManagedRun(ctx, want)
			}
			output, err := h.manager.Prompt(promptCtx, target.ID, "Read the page")
			if err != nil {
				t.Fatalf("Prompt() error = %v", err)
			}
			run, err := h.manager.ActivePromptRun(ctx, target.ID)
			source <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: run.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn}
			close(source)
			drainPromptEvents(t, output)
			if err != nil || run.LoopRunID != want {
				t.Fatalf("ActivePromptRun() Loop = %q, %v, want %q", run.LoopRunID, err, want)
			}
		}
	})
	// Owner: lifecycle catalog boundary; absence stays distinguishable from transient storage failure.
	t.Run("Should preserve typed lifecycle snapshot lookup errors", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		manager := &Manager{sessionCatalog: catalog}
		_, err := manager.durableSessionInfoForLifecycleTransition(t.Context(), "missing")
		if !errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("missing lifecycle row = %v, want ErrSessionNotFound", err)
		}
		failure := errors.New("catalog read unavailable")
		catalog.listErr = failure
		_, err = manager.durableSessionInfoForLifecycleTransition(t.Context(), "missing")
		if !errors.Is(err, failure) || errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("failed lifecycle read = %v, want storage error without not-found classification", err)
		}
	})

	t.Run("Should classify retained clarification deadlines during stop cleanup", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		for _, id := range []string{"finite", "unbounded"} {
			request := toolspkg.ClarifyPending{RequestID: id, Question: "Continue?"}
			if id == "finite" {
				request.Deadline = h.manager.now().Add(-time.Minute)
			}
			if _, _, err := h.manager.applyClarifyAttentionEvent(t.Context(), target, toolspkg.ClarifyEvent{
				Status: toolspkg.ClarifyStatusPending, Request: request, At: h.manager.now().Add(-time.Hour),
			}, toolspkg.Scope{}, nil); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.manager.cancelSessionInteractions(t.Context(), target.ID, "stopped"); err != nil {
			t.Fatal(err)
		}
		for _, status := range []string{store.PendingInteractionStatusTimedOut, store.PendingInteractionStatusCanceled} {
			rows, err := catalog.ListPendingInteractions(t.Context(), target.ID, []string{status})
			if err != nil || len(rows) != 1 || (rows[0].ProviderRequestID == "finite") != (status == "timed_out") {
				t.Fatalf("clarification %s = %#v, %v", status, rows, err)
			}
		}
	})
	t.Run("Should queue a clarification answer while its original prompt is settling", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		retiring, finishRelease := make(chan struct{}), make(chan struct{})
		unblock := sync.OnceFunc(func() { close(finishRelease) })
		hosted := &recordingHostedMCPLauncher{
			server: compozyconfig.MCPServer{
				Name: "compozy-hosted-tools", Transport: compozyconfig.MCPServerTransportStdio, Command: "/bin/compozy",
			},
			releaseRunHook: sync.OnceFunc(func() {
				close(retiring)
				select {
				case <-finishRelease:
				case <-ctx.Done():
				}
			}),
		}
		h.manager = newManagerWithHarness(
			t, h, WithSessionCatalog(catalog), WithSessionInputQueueStore(catalog), WithHostedMCPLauncher(hosted),
		)
		cleanupTestManager(t, h.manager)
		defer unblock()
		target := createSession(t, h)
		source := make(chan acp.AgentEvent, 1)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return source, nil
		}
		output, err := h.manager.Prompt(ctx, target.ID, "Ask a question")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		run, err := h.manager.ActivePromptRun(ctx, target.ID)
		if err != nil {
			t.Fatalf("ActivePromptRun() error = %v", err)
		}
		request := toolspkg.ClarifyPending{
			RequestID: "clarification", SessionID: target.ID, WorkspaceID: h.workspaceID,
			AgentName: target.Info().AgentName, Question: "Continue?", AskedAt: h.manager.now(),
		}
		if err := h.manager.PublishClarifyEvent(ctx, toolspkg.ClarifyEvent{
			Status: toolspkg.ClarifyStatusPending, Request: request, At: request.AskedAt,
		}); err != nil {
			t.Fatalf("PublishClarifyEvent() error = %v", err)
		}
		h.driver.mu.Lock()
		h.driver.promptHook = nil
		h.driver.mu.Unlock()
		source <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: run.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn}
		close(source)
		select {
		case <-retiring:
		case <-ctx.Done():
			t.Fatalf("wait for hosted run release: %v", ctx.Err())
		}
		answer := toolspkg.ClarifyAnswer{Text: "Yes"}
		delivered := false
		wake, err := h.manager.PublishClarifyAnswer(ctx, toolspkg.ClarifyEvent{
			Status: toolspkg.ClarifyStatusResolved, Request: request, Answer: &answer, At: h.manager.now(),
		}, toolspkg.Scope{RunID: run.RunID, Generation: run.Generation}, func() { delivered = true })
		if err != nil || wake == nil || !delivered {
			t.Fatalf("PublishClarifyAnswer() wake = %t, delivered = %t, error = %v", wake != nil, delivered, err)
		}
		queued, err := catalog.ListPendingSessionInputs(ctx, target.ID)
		if err != nil || len(queued) != 1 || queued[0].Text != "Continue?\nResponse: Yes" {
			t.Fatalf("queued clarification continuation = %#v, error = %v", queued, err)
		}
		wake()
		unblock()
		drainPromptEvents(t, output)
	})
	t.Run("Should keep a late permission independent of the replacement prompt", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		catalog := openManagerInputQueueStore(t)
		h := newHarness(t, WithSessionCatalog(catalog))
		registerManagerInputQueueWorkspace(t, catalog, h)
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		source := make(chan acp.AgentEvent, 1)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			return source, nil
		}
		output, err := h.manager.Prompt(ctx, target.ID, "new prompt")
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			emitDonePromptEvents(source, target.ID, target.CurrentTurnID())
			close(source)
			drainPromptEvents(t, output)
		}()
		target.setCurrentPromptMeta(acp.PromptMeta{Synthetic: &acp.PromptSyntheticMeta{
			TaskID: "new-task", Goal: &acp.GoalPromptMeta{
				Kind: acp.GoalPromptKindCompaction, RunID: "new-run", NodeID: "node", Generation: 1, PromptID: "prompt",
			},
		}})
		decision := acp.AgentEvent{
			Type: acp.EventTypePermission, TurnID: "ended-turn", Decision: "allow-once",
		}.WithRequestID("late-call").WithEventID("late-decision")
		h.manager.permissionEventHandler(target)(decision, false)
		rows, err := target.recorderHandle().Query(ctx, store.EventQuery{Type: acp.EventTypePermission})
		if err != nil || len(rows) != 1 || rows[0].TurnID != decision.TurnID {
			t.Fatalf("late permission rows = %+v, %v", rows, err)
		}
		got, err := transcript.UnmarshalAgentEvent(rows[0].Content)
		if err != nil || got.Decision != decision.Decision || got.RunID != "" || got.Generation != 0 ||
			got.TaskID != "" || got.GoalPromptMeta() != nil {
			t.Fatalf("late decision = %+v, %v", got, err)
		}
	})
	t.Run("Should retry a failed terminal permission write and record each callback event once", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		h.manager.attentionStore = &permissionTransitionFailOnce{SessionAttentionStore: h.manager.attentionStore}
		callback := h.manager.permissionEventHandler(target)
		pending := acp.AgentEvent{Type: acp.EventTypePermission, TurnID: "turn", Timestamp: h.manager.now()}.
			WithRequestID("request").WithEventID("pending-event")
		callback(pending, false)
		if err := h.manager.recordEvent(t.Context(), target, pending); err != nil {
			t.Fatal(err)
		}
		terminal := pending.WithEventID("terminal-event").WithResolvedBy("timeout")
		terminal.Decision = string(acp.PermissionDecisionCanceled)
		callback(terminal, false)
		if err := h.manager.recordEvent(t.Context(), target, terminal); err != nil {
			t.Fatal(err)
		}
		rows, err := catalog.ListPendingInteractions(
			t.Context(),
			target.ID,
			[]string{store.PendingInteractionStatusTimedOut},
		)
		if err != nil || len(rows) != 1 || target.Info().PendingPermissionCount != 0 {
			t.Fatalf("settled after retry = %#v, %v", rows, err)
		}
		events, err := target.recorderHandle().
			Query(t.Context(), store.EventQuery{Types: []string{acp.EventTypePermission}})
		if err != nil || len(events) != 2 {
			t.Fatalf("permission events = %#v, %v", events, err)
		}
	})

	t.Run("Should retain the creation witness across initial binding and provider replacement", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx := t.Context()
		workspace, err := h.resolver.Resolve(ctx, h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		for index := range workspace.Agents {
			workspace.Agents[index].Provider = "codex"
			workspace.Agents[index].Model = "gpt-6.1-sol"
		}
		h.resolver.upsert(&workspace)
		created, err := h.manager.CreateAccepted(ctx, new(CreateAcceptedOpts{
			Session: CreateOpts{AgentName: "coder", Workspace: h.workspaceID},
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, created.ID) })
		active, ok := h.manager.Get(created.ID)
		if !ok {
			t.Fatal("logical session is unavailable")
		}
		meta := active.Meta()
		before := creationIdentityFromMeta(&meta)
		if before == nil || meta.CreationProfile == nil || meta.CreationProfile.Provider != "codex" ||
			active.Info().RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("logical creation = %#v, want unbound Codex creation witness", meta)
		}
		for _, test := range []struct {
			runtime  RuntimeSelection
			strategy RuntimeTransitionStrategy
		}{
			{RuntimeSelection{Provider: "claude", Model: "claude-opus-5-5", ReasoningEffort: "xhigh"}, RuntimeTransitionInitialBind},
			{RuntimeSelection{Provider: "codex", Model: "gpt-6.1-sol", ReasoningEffort: "medium"}, RuntimeTransitionProcessReplacement},
		} {
			previous := active.runtimeBindingSnapshot()
			process, err := h.manager.ensurePromptRuntime(ctx, active, &test.runtime, previous.process)
			if err != nil {
				t.Fatal(err)
			}
			current := active.runtimeBindingSnapshot()
			persisted := readMeta(t, active.MetaPath())
			after := creationIdentityFromMeta(&persisted)
			if current.transition != test.strategy || process == previous.process ||
				persisted.Provider != test.runtime.Provider || after == nil || *after != *before {
				t.Fatalf("runtime transition = %#v, creation identity = %#v; want %s and %#v",
					current, after, test.strategy, before)
			}
		}
		previous := active.runtimeBindingSnapshot()
		invalid := RuntimeSelection{Provider: "missing-provider", Model: "missing-model"}
		_, err = h.manager.ensurePromptRuntime(ctx, active, &invalid, previous.process)
		if !errors.Is(err, compozyconfig.ErrProviderUnavailable) {
			t.Fatalf("invalid provider error = %v, want ErrProviderUnavailable", err)
		}
		if current := active.runtimeBindingSnapshot(); current.process != previous.process ||
			current.selection.Provider != previous.selection.Provider {
			t.Fatal("rejected provider replaced the accepted runtime")
		}
	})

	t.Run("Should pass prompt ACP options through live runtime configuration", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
		h.manager.driver = driver
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })

		snapshot := active.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "thinking", BoolValue: new(true)}}
		process, err := h.manager.ensurePromptRuntime(
			testutil.Context(t),
			active,
			&selection,
			snapshot.process,
		)
		if err != nil {
			t.Fatalf("ensurePromptRuntime() error = %v", err)
		}
		if process != snapshot.process {
			t.Fatal("ensurePromptRuntime() replaced a session-config process, want live reconfiguration")
		}
		thinkingOn := func(option acp.SessionConfigOptionSelection) bool {
			return option.ID == "thinking" && option.BoolValue != nil && *option.BoolValue
		}
		configs := driver.configSnapshots()
		if len(configs) != 1 || !slices.ContainsFunc(configs[0].ACPOptions, thinkingOn) {
			t.Fatalf("ConfigureRuntime() configs = %#v, want thinking=true", configs)
		}
		if got := active.Info().ACPOptions; !slices.ContainsFunc(got, thinkingOn) {
			t.Fatalf("active ACP options = %#v, want thinking=true", got)
		}
	})

	t.Run("Should replace Cursor process when a launch-bound ACP option changes", func(t *testing.T) {
		t.Parallel()

		const logicalModel = "opus-5"
		const regularTransport = "claude-opus-5-low"
		const thinkingTransport = "claude-opus-5-thinking-high"
		thinkingOff := false
		thinkingOn := true
		h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
			ProviderID:        cursorRuntimeProvider,
			ModelID:           logicalModel,
			AvailabilityState: modelcatalog.AvailabilityStateAvailableLive,
			ConfigOptions: []modelcatalog.ModelOptionDescriptor{{
				ID: "thinking", Kind: modelcatalog.ModelOptionKindBoolean, CurrentBool: &thinkingOff,
			}},
			TransportBindings: []modelcatalog.ModelTransportBinding{
				{
					TransportModelID: regularTransport,
					Thinking:         &thinkingOff,
					OptionSelections: []modelcatalog.ModelOptionSelection{{ID: "thinking", BoolValue: &thinkingOff}},
				},
				{
					TransportModelID: thinkingTransport,
					Thinking:         &thinkingOn,
					OptionSelections: []modelcatalog.ModelOptionSelection{{ID: "thinking", BoolValue: &thinkingOn}},
				},
			},
			Sources: []modelcatalog.SourceRef{
				{
					SourceID: modelcatalog.SourceKindProviderLiveID(
						cursorRuntimeProvider,
					),
					SourceKind: modelcatalog.SourceKindProviderLive,
				},
			},
		}}}))
		resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		for index := range resolvedWorkspace.Agents {
			if resolvedWorkspace.Agents[index].Name == "coder" {
				resolvedWorkspace.Agents[index].Provider = cursorRuntimeProvider
				resolvedWorkspace.Agents[index].Model = logicalModel
			}
		}
		h.resolver.upsert(&resolvedWorkspace)

		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		snapshot := active.runtimeBindingSnapshot()
		selection := snapshot.selection
		selection.ACPOptions = []acp.SessionConfigOptionSelection{{ID: "thinking", BoolValue: &thinkingOn}}
		replacement, err := h.manager.ensurePromptRuntime(
			testutil.Context(t),
			active,
			&selection,
			snapshot.process,
		)
		if err != nil {
			t.Fatalf("ensurePromptRuntime() error = %v", err)
		}
		if replacement == snapshot.process {
			t.Fatal("ensurePromptRuntime() reused process, want launch-bound replacement")
		}

		h.driver.mu.Lock()
		startCalls := append([]acp.StartOpts(nil), h.driver.startCalls...)
		stopCalls := h.driver.stopCalls
		h.driver.mu.Unlock()
		if len(startCalls) != 2 || startCalls[0].LaunchModelID != regularTransport ||
			startCalls[1].LaunchModelID != thinkingTransport {
			t.Fatalf("Cursor starts = %#v, want regular then thinking transport", startCalls)
		}
		if stopCalls != 1 {
			t.Fatalf("Cursor replacement stop calls = %d, want 1", stopCalls)
		}
		info := active.Info()
		if info.Model != logicalModel || len(info.ACPOptions) != 1 ||
			info.ACPOptions[0].BoolValue == nil || !*info.ACPOptions[0].BoolValue {
			t.Fatalf(
				"active runtime = model %q options %#v, want logical model with thinking=true",
				info.Model,
				info.ACPOptions,
			)
		}
	})

	t.Run("Should cancel pending and legacy orphan permissions and reject late approval (UT-032)", func(t *testing.T) {
		t.Parallel()
		_, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindPermission,
			store.PendingInteractionPayload{},
		)
		if _, err := catalog.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			InteractionID:     "interaction-pending",
			SessionID:         sessionID,
			Kind:              store.PendingInteractionKindPermission,
			ProviderRequestID: "request-pending",
			TurnID:            "turn-lost",
			Title:             "Pending decision",
			CreatedAt:         restarted.now(),
		}); err != nil {
			t.Fatal(err)
		}
		count, err := restarted.ExpireRestartInteractions(t.Context(), sessionID)
		if err != nil || count != 2 {
			t.Fatalf("expire = %d, %v", count, err)
		}
		rows, err := restarted.PendingInteractions(
			t.Context(),
			sessionID,
			[]string{store.PendingInteractionStatusCanceled},
		)
		if err != nil || len(rows) != 2 {
			t.Fatalf("expired decisions: %#v, %v", rows, err)
		}
		if rows[0].Resolution != store.RestartPermissionCanceled || rows[0].ResolvedBy != "system" ||
			rows[0].ResolvedAt == nil {
			t.Fatalf("restart attribution: %#v", rows[0])
		}
		late, err := restarted.transitionPendingInteraction(
			t.Context(),
			rows[0].SessionID,
			store.PendingInteractionTransition{
				InteractionID: rows[0].InteractionID, Status: store.PendingInteractionStatusResolved,
				Resolution: "allow", ResolvedBy: "operator", At: restarted.now(),
			},
		)
		if err != nil || late.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			late.Interaction.Status != store.PendingInteractionStatusCanceled {
			t.Fatalf("late answer changed restart expiry: %#v, %v", late, err)
		}
		attention, err := catalog.GetSessionAttention(t.Context(), sessionID)
		if err != nil || attention.PendingPermissionCount != 0 || attention.PendingClarifyCount != 0 {
			t.Fatalf("expired attention: %#v, %v", attention, err)
		}
		if count, err := restarted.ExpireRestartInteractions(t.Context(), sessionID); err != nil || count != 0 {
			t.Fatalf("repeated expiry: %d, %v", count, err)
		}
	})
	t.Run("Should expire a question orphaned after an empty boot scan (UT-030)", func(t *testing.T) {
		h := newHarness(t)
		cleanupTestManager(t, h.manager)
		db := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, db, h)
		target := createSession(t, h)
		id := target.ID
		if err := h.manager.Stop(t.Context(), id); err != nil {
			t.Fatal(err)
		}
		registerManagerInputQueueSession(t, db, h, target)
		scan := &observedQuestionScan{GlobalDB: db, empty: make(chan struct{}, 1)}
		manager := newManagerWithHarness(t, h, WithSessionCatalog(scan), WithSessionInputQueueStore(db))
		cleanupTestManager(t, manager)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			manager.watchRestartQuestions(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			<-done
		})
		select {
		case <-scan.empty:
		case <-time.After(5 * time.Second):
			t.Fatal("no initial question scan")
		}

		const questionID = "late-stop-question"
		expiry := manager.now().Add(-time.Second)
		if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: questionID, SessionID: id, Kind: store.PendingInteractionKindClarify,
			ProviderRequestID: questionID, TurnID: "late-turn", CreatedAt: expiry.Add(-time.Hour), ExpiresAt: &expiry,
			Title: "Which release?", Payload: store.PendingInteractionPayload{Mode: toolspkg.ClarifyModeBlocking},
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.ProjectInterruption(ctx, store.InterruptionUpdate{
			ID: interruptionID(id, "late-turn"), SessionID: id, TurnID: "late-turn", QuestionID: questionID,
			State: store.InterruptionAsking, InterruptedAt: store.FormatTimestamp(expiry.Add(-time.Minute)),
			Reason: restartPendingInteractionReason,
		}); err != nil {
			t.Fatal(err)
		}
		if err := manager.cancelRecoveredSessionInteractions(ctx, id, CauseProcessExited); err != nil {
			t.Fatal(err)
		}
		testutil.Eventually(t, "the late question expires without an answer", 5*time.Second, func() bool {
			row, err := db.SessionInterruption(ctx, id, "")
			return err == nil && row != nil && row.State == store.InterruptionNeedsYou &&
				row.Reason == store.RestartQuestionExpired && row.QuestionID == questionID
		})
		question, err := manager.interactionForResolution(ctx, id, store.PendingInteractionKindClarify, questionID)
		if err != nil || question.Status != store.PendingInteractionStatusTimedOut {
			t.Fatalf("late question = %+v, %v", question, err)
		}
	})
	t.Run("Should expire a late orphaned questionnaire without storing or queuing its answer", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t, store.PendingInteractionKindClarify, store.PendingInteractionPayload{},
		)
		expires := restarted.now().Add(-time.Minute)
		const id = "late-questionnaire"
		if _, err := catalog.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID: id, SessionID: sessionID, Kind: store.PendingInteractionKindClarify,
			ProviderRequestID: id, CreatedAt: expires.Add(-time.Hour), ExpiresAt: &expires,
			Payload: store.PendingInteractionPayload{
				Mode:      toolspkg.ClarifyModeNonblocking,
				Questions: []store.PendingClarifyItem{{Question: "Which release?"}},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
			InteractionID: id, Status: store.PendingInteractionStatusOrphaned, At: restarted.now(),
		}); err != nil {
			t.Fatal(err)
		}
		_, err := restarted.ResolveOrphanedClarification(
			ctx,
			toolspkg.Scope{WorkspaceID: h.workspaceID, SessionID: sessionID, Operator: true},
			id, toolspkg.ClarifyAnswerRequest{Answers: []toolspkg.ClarifyItemAnswerRequest{{Text: "Preview"}}})
		if !errors.Is(err, toolspkg.ErrClarifyCanceled) {
			t.Fatalf("late answer = %v, want a terminal conflict", err)
		}
		rows, err := catalog.ListPendingInteractions(ctx, sessionID, []string{store.PendingInteractionStatusTimedOut})
		if err != nil || len(rows) != 1 || rows[0].InteractionID != id || rows[0].Payload.Answer != nil ||
			rows[0].Resolution != "" {
			t.Fatalf("expired questionnaire = %#v, %v", rows, err)
		}
		if queued, err := catalog.ListPendingSessionInputs(ctx, sessionID); err != nil || len(queued) != 0 {
			t.Fatalf("unexpected continuation = %#v, %v", queued, err)
		}
	})
	t.Run("Should settle an expired orphan when refusing a late approval", func(t *testing.T) {
		t.Parallel()
		_, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindPermission,
			store.PendingInteractionPayload{},
		)
		expires := restarted.now().Add(-time.Minute)
		if _, err := catalog.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			InteractionID: "expired-answer", SessionID: sessionID, Kind: store.PendingInteractionKindPermission,
			ProviderRequestID: "expired-answer", CreatedAt: expires.Add(-time.Hour), ExpiresAt: &expires,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.TransitionPendingInteraction(
			t.Context(),
			store.PendingInteractionTransition{
				InteractionID: "expired-answer",
				Status:        store.PendingInteractionStatusOrphaned,
				At:            restarted.now(),
			},
		); err != nil {
			t.Fatal(err)
		}
		_, err := restarted.ApprovePermission(
			t.Context(),
			sessionID,
			acp.ApproveRequest{RequestID: "expired-answer", Decision: "allow-once"},
		)
		if !errors.Is(err, ErrPendingPermissionExpired) {
			t.Fatalf("late orphan approval = %v", err)
		}
		rows, err := catalog.ListPendingInteractions(
			t.Context(),
			sessionID,
			[]string{store.PendingInteractionStatusTimedOut},
		)
		if err != nil || len(rows) != 1 || rows[0].ResolvedAt == nil {
			t.Fatalf("expired answer = %#v, %v", rows, err)
		}
		attention, err := catalog.GetSessionAttention(t.Context(), sessionID)
		if err != nil || attention.PendingPermissionCount != 1 {
			t.Fatalf("unrelated orphan attention = %#v, %v", attention, err)
		}
	})
	t.Run("Should expire a retained orphan before resuming without requiring daemon restart", func(t *testing.T) {
		t.Parallel()
		_, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindPermission,
			store.PendingInteractionPayload{},
		)
		expires := restarted.now().Add(-time.Minute)
		if _, err := catalog.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			InteractionID: "expired-resume", SessionID: sessionID, Kind: store.PendingInteractionKindPermission,
			ProviderRequestID: "expired-resume", CreatedAt: expires.Add(-time.Hour), ExpiresAt: &expires,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.TransitionPendingInteraction(
			t.Context(),
			store.PendingInteractionTransition{
				InteractionID: "expired-resume",
				Status:        store.PendingInteractionStatusOrphaned,
				At:            restarted.now(),
			},
		); err != nil {
			t.Fatal(err)
		}
		if count, err := restarted.RecoverPendingInteractions(t.Context(), sessionID); err != nil || count != 2 {
			t.Fatalf("resume expiry = %d, %v", count, err)
		}
		rows, err := catalog.ListPendingInteractions(
			t.Context(),
			sessionID,
			[]string{store.PendingInteractionStatusTimedOut},
		)
		if err != nil || len(rows) != 1 || rows[0].ResolvedAt == nil {
			t.Fatalf("expired resume = %#v, %v", rows, err)
		}
		if count, err := restarted.RecoverPendingInteractions(t.Context(), sessionID); err != nil || count != 0 {
			t.Fatalf("repeated resume = %d, %v", count, err)
		}
	})
	t.Run("Should expire retained deadlines on restart and preserve terminal history", func(t *testing.T) {
		t.Parallel()
		_, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindPermission,
			store.PendingInteractionPayload{},
		)
		expires := restarted.now().Add(-time.Minute)
		if _, err := catalog.CreatePendingInteraction(t.Context(), store.PendingInteractionCreate{
			InteractionID:     "past-deadline",
			SessionID:         sessionID,
			Kind:              store.PendingInteractionKindPermission,
			ProviderRequestID: "past-deadline",
			TurnID:            "old-turn",
			CreatedAt:         expires.Add(-time.Hour),
			ExpiresAt:         &expires,
		}); err != nil {
			t.Fatal(err)
		}
		if count, err := restarted.ExpireRestartInteractions(t.Context(), sessionID); err != nil || count != 2 {
			t.Fatalf("recovery = %d, %v", count, err)
		}
		rows, err := catalog.ListPendingInteractions(
			t.Context(),
			sessionID,
			[]string{store.PendingInteractionStatusTimedOut},
		)
		if err != nil || len(rows) != 1 || rows[0].Resolution != "expired" || rows[0].ResolvedAt == nil {
			t.Fatalf("expired = %#v, %v", rows, err)
		}
		if count, err := restarted.ExpireRestartInteractions(t.Context(), sessionID); err != nil || count != 0 {
			t.Fatalf("repeated recovery = %d, %v", count, err)
		}
	})
	for _, nextTurn := range []string{"first", "second"} {
		t.Run("Should preserve a reused request occurrence in turn "+nextTurn, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			catalog := openManagerInputQueueStore(t)
			registerManagerInputQueueWorkspace(t, catalog, h)
			h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
			cleanupTestManager(t, h.manager)
			target := createSession(t, h)
			event := acp.AgentEvent{
				Type:      acp.EventTypePermission,
				TurnID:    "first",
				Timestamp: h.manager.now(),
			}.WithRequestID(
				"reused",
			)
			if err := h.manager.recordEvent(t.Context(), target, event); err != nil {
				t.Fatal(err)
			}
			event.Decision = "reject_once"
			if err := h.manager.recordEvent(t.Context(), target, event); err != nil {
				t.Fatal(err)
			}
			pending := event
			pending.TurnID, pending.Decision = nextTurn, ""
			pending.Timestamp = event.Timestamp.Add(time.Second)
			if err := h.manager.recordEvent(t.Context(), target, pending); err != nil {
				t.Fatal(err)
			}
			if err := h.manager.recordEvent(t.Context(), target, event); err != nil {
				t.Fatal(err)
			}
			rows, err := catalog.ListPendingInteractions(t.Context(), target.ID, nil)
			if err != nil || len(rows) != 1 || rows[0].TurnID != nextTurn || target.Info().PendingPermissionCount != 1 {
				t.Fatalf("pending = %#v, %v", rows, err)
			}
		})
	}
	t.Run("Should settle retained permissions on stop without a provider resolution event", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		at := h.manager.now()
		other := createSession(t, h)
		if err := h.manager.recordEvent(
			ctx,
			other,
			acp.AgentEvent{
				Type:      acp.EventTypePermission,
				TurnID:    "other-turn",
				Timestamp: at,
			}.WithRequestID("other-permission").
				WithExpiresAt(at.Add(time.Hour)),
		); err != nil {
			t.Fatal(err)
		}
		for _, request := range []struct {
			id      string
			kind    string
			expires time.Time
		}{
			{"expired", store.PendingInteractionKindPermission, at.Add(-time.Minute)},
			{"pending", store.PendingInteractionKindPermission, at.Add(time.Hour)},
			{"clarify", store.PendingInteractionKindClarify, at.Add(time.Hour)},
		} {
			if request.kind == store.PendingInteractionKindClarify {
				if _, err := h.manager.createPendingInteraction(
					ctx,
					store.PendingInteractionCreate{
						SessionID:         target.ID,
						Kind:              request.kind,
						ProviderRequestID: request.id,
						TurnID:            "clarify:" + request.id,
						CreatedAt:         at,
						ExpiresAt:         &request.expires,
					},
				); err != nil {
					t.Fatal(err)
				}
				continue
			}
			event := acp.AgentEvent{Type: acp.EventTypePermission, TurnID: "turn-stale", Timestamp: at}.
				WithRequestID(request.id).WithExpiresAt(request.expires)
			if err := h.manager.recordEvent(ctx, target, event); err != nil {
				t.Fatal(err)
			}
		}
		if err := h.manager.Stop(ctx, target.ID); err != nil {
			t.Fatal(err)
		}
		rows, err := catalog.ListPendingInteractions(ctx, target.ID, []string{
			store.PendingInteractionStatusTimedOut, store.PendingInteractionStatusCanceled,
		})
		if err != nil || len(rows) != 3 {
			t.Fatalf("settled interactions = %#v, %v", rows, err)
		}
		for _, row := range rows {
			want := store.PendingInteractionStatusCanceled
			if row.ProviderRequestID == "expired" {
				want = store.PendingInteractionStatusTimedOut
			}
			if row.Status != want || row.ResolvedAt == nil {
				t.Fatalf("settled row = %#v, want %s", row, want)
			}
		}
		info, err := h.manager.Status(ctx, target.ID)
		if err != nil || info.PendingPermissionCount != 0 || info.PendingClarifyCount != 0 ||
			BadgeForInfo(info) == BadgeWaitingForAuth {
			t.Fatalf("stopped attention = %#v, %v", info, err)
		}
		otherInfo, err := h.manager.Status(ctx, other.ID)
		if err != nil || otherInfo.PendingPermissionCount != 1 || BadgeForInfo(otherInfo) != BadgeWaitingForAuth {
			t.Fatalf("other session attention changed = %#v, %v", otherInfo, err)
		}
		_, err = h.manager.ApprovePermission(
			ctx,
			target.ID,
			acp.ApproveRequest{RequestID: "expired", Decision: "allow-once"},
		)
		if err == nil || !strings.Contains(err.Error(), "expired") {
			t.Fatalf("late approval = %v", err)
		}
	})
	for _, tc := range []struct{ name, actor, status, resolution string }{
		{"Should persist native deadline cancellation as expiry", "timeout", store.PendingInteractionStatusTimedOut, "canceled"},
		{"Should persist system cancellation without restart", "system", store.PendingInteractionStatusCanceled, "canceled"},
		{"Should persist early provider expiry without restart", "provider", store.PendingInteractionStatusTimedOut, "expired-by-provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			h := newHarness(t)
			if err := h.manager.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			catalog := openManagerInputQueueStore(t)
			registerManagerInputQueueWorkspace(t, catalog, h)
			h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
			cleanupTestManager(t, h.manager)
			target := createSession(t, h)
			t.Cleanup(func() { reportSessionStop(t, h, target.ID) })
			at := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)
			event := acp.AgentEvent{
				Type: acp.EventTypePermission, TurnID: "turn-canceled", Title: "Stop the review queue", Timestamp: at,
			}.WithRequestID("request-canceled")
			if err := h.manager.recordEvent(ctx, target, event); err != nil {
				t.Fatal(err)
			}
			if got := BadgeForInfo(target.Info()); got != BadgeWaitingForAuth {
				t.Fatalf("pending badge = %q, want waiting-for-auth", got)
			}
			event.Decision = "canceled"
			event.Timestamp = at.Add(time.Second)
			event = event.WithResolvedBy(tc.actor)
			if err := h.manager.recordEvent(ctx, target, event); err != nil {
				t.Fatal(err)
			}
			rows, err := catalog.ListPendingInteractions(ctx, target.ID, []string{tc.status})
			if err != nil || len(rows) != 1 {
				t.Fatalf("canceled permissions = %#v, %v, want one durable record", rows, err)
			}
			if rows[0].ProviderRequestID != "request-canceled" || rows[0].Resolution != tc.resolution ||
				rows[0].ResolvedBy != tc.actor || rows[0].ResolvedAt == nil {
				t.Fatalf("cancellation attribution = %#v", rows[0])
			}
			attention, err := catalog.GetSessionAttention(ctx, target.ID)
			if err != nil || attention.PendingPermissionCount != 0 {
				t.Fatalf("durable attention = %#v, %v, want no pending permission", attention, err)
			}
			if got := BadgeForInfo(target.Info()); got == BadgeWaitingForAuth {
				t.Fatal("canceled permission retained the live approval badge")
			}
		})
	}

	t.Run("Should record the public identity of a remote agent that decides", func(t *testing.T) {
		t.Parallel()

		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{Choices: []string{"allow-once", "reject-once"}},
		)
		caller := remoteMessageCaller("cmp_studio")
		caller.Ceiling.Approvals = "once"
		ctx := WithToolActor(testutil.Context(t), toolspkg.Scope{RemoteCaller: &caller})
		if _, err := restarted.ResolveOrphanedClarification(ctx,
			toolspkg.Scope{SessionID: sessionID, WorkspaceID: h.workspaceID, Operator: true},
			"request-orphan", toolspkg.ClarifyAnswerRequest{ChoiceIndex: new(0)}); err != nil {
			t.Fatalf("ResolveOrphanedClarification(remote) error = %v", err)
		}
		resolved, err := catalog.ListPendingInteractions(
			ctx, sessionID, []string{store.PendingInteractionStatusResolved},
		)
		if err != nil || len(resolved) != 1 {
			t.Fatalf("ListPendingInteractions() = %#v, %v, want one resolved record", resolved, err)
		}
		want := store.InteractionResolver{
			Kind: "computer", AgentName: "worker", ComputerID: "cmp_studio", ComputerName: "Studio",
			SessionID: "same-session", SessionTitle: "Build",
		}
		if got := resolved[0].Payload.Resolver; got == nil || *got != want {
			t.Fatalf("resolver = %#v, want %#v", got, want)
		}
	})

	t.Run("Should preserve the acting session and the first answer to an orphaned question", func(t *testing.T) {
		t.Parallel()

		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{Choices: []string{"allow-once", "reject-once"}},
		)
		creator := createSession(t, h)
		registerManagerInputQueueSession(t, catalog, h, creator)
		ctx := WithActingSession(testutil.Context(t), creator.ID)
		result, err := restarted.ResolveOrphanedClarification(ctx,
			toolspkg.Scope{SessionID: sessionID, WorkspaceID: h.workspaceID, Operator: true},
			"request-orphan", toolspkg.ClarifyAnswerRequest{ChoiceIndex: new(0)})
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(orphan) error = %v", err)
		}
		if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
			result.ResolvedAnswer != "allow-once" {
			t.Fatalf("ResolveOrphanedClarification(orphan) = %#v", result)
		}
		assertOrphanResolutionQueue(t, catalog, sessionID, "Response: allow-once")
		assertOrphanContinuationOrigin(t, catalog, sessionID, creator.ID)
		resolved, err := catalog.ListPendingInteractions(
			ctx,
			sessionID,
			[]string{store.PendingInteractionStatusResolved},
		)
		if err != nil {
			t.Fatalf("ListPendingInteractions() error = %v", err)
		}
		if len(resolved) != 1 || resolved[0].ResolvedBy != "agent_session:"+creator.ID {
			t.Fatalf("resolved interaction = %#v, want acting session", resolved)
		}
		wantResolver := store.InteractionResolver{
			Kind: "session", AgentName: "coder", SessionID: creator.ID, SessionTitle: "session",
		}
		if got := resolved[0].Payload.Resolver; got == nil || *got != wantResolver {
			t.Fatalf("resolver = %#v, want %#v", got, wantResolver)
		}

		duplicate, err := restarted.ResolveOrphanedClarification(ctx,
			toolspkg.Scope{SessionID: sessionID, WorkspaceID: h.workspaceID, Operator: true},
			"request-orphan", toolspkg.ClarifyAnswerRequest{ChoiceIndex: new(1)})
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(duplicate) error = %v", err)
		}
		if duplicate.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			duplicate.ResolvedAnswer != "allow-once" {
			t.Fatalf("ResolveOrphanedClarification(duplicate) = %#v", duplicate)
		}
		assertOrphanResolutionQueue(t, catalog, sessionID, "Response: allow-once")
	})

	t.Run("Should report the durable winner when live permission resolution races", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		h := newHarness(t)
		if err := h.manager.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(initial manager) error = %v", err)
		}
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, target.ID) })

		createdAt := time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC)
		if _, err := catalog.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
			InteractionID:     "interaction-race",
			SessionID:         target.ID,
			Kind:              store.PendingInteractionKindPermission,
			ProviderRequestID: "request-race",
			TurnID:            "turn-race",
			Title:             "Allow the command?",
			Payload:           store.PendingInteractionPayload{Decisions: []string{"allow-once", "reject-once"}},
			CreatedAt:         createdAt,
		}); err != nil {
			t.Fatalf("CreatePendingInteraction() error = %v", err)
		}
		h.driver.approveHook = func(*fakeProcess, acp.ApproveRequest) error {
			if _, err := catalog.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
				InteractionID: "interaction-race",
				Status:        store.PendingInteractionStatusResolved,
				Resolution:    "reject-once",
				ResolvedBy:    "operator:competing-client",
				At:            createdAt.Add(time.Second),
			}); err != nil {
				return err
			}
			return acp.ErrPendingPermissionConflict
		}

		result, err := h.manager.ApprovePermission(ctx, target.ID, acp.ApproveRequest{
			RequestID: "request-race",
			Decision:  "allow-once",
		})
		if err != nil {
			t.Fatalf("ApprovePermission(race) error = %v", err)
		}
		if result.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			result.ResolvedDecision != "reject-once" {
			t.Fatalf("ApprovePermission(race) = %#v, want durable winner", result)
		}
	})

	t.Run("Should resolve a User-scope orphaned clarification only through the User scope", func(t *testing.T) {
		t.Parallel()

		h, restarted, _, sessionID := newScopedOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{Choices: []string{"Fast", "Safe"}},
			true,
		)
		ctx := testutil.Context(t)
		choice := 1
		answer := toolspkg.ClarifyAnswerRequest{ChoiceIndex: &choice}
		project := toolspkg.Scope{WorkspaceID: h.workspaceID, SessionID: sessionID, AgentName: "coder", Operator: true}
		if _, err := restarted.ResolveOrphanedClarification(ctx, project, "request-orphan", answer); !errors.Is(
			err,
			toolspkg.ErrClarifyNotFound,
		) {
			t.Fatalf(
				"ResolveOrphanedClarification(project scope) error = %v, want %v",
				err,
				toolspkg.ErrClarifyNotFound,
			)
		}
		user := project
		user.WorkspaceID = ""
		result, err := restarted.ResolveOrphanedClarification(ctx, user, "request-orphan", answer)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(User scope) error = %v", err)
		}
		if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart || result.ResolvedAnswer != "Safe" {
			t.Fatalf("ResolveOrphanedClarification(User scope) = %#v, want Safe resolved after restart", result)
		}
	})

	t.Run("Should refuse a User-scope caller for a project orphaned clarification", func(t *testing.T) {
		t.Parallel()

		_, restarted, _, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{Choices: []string{"Fast", "Safe"}},
		)
		choice := 1
		if _, err := restarted.ResolveOrphanedClarification(
			testutil.Context(t),
			toolspkg.Scope{SessionID: sessionID, AgentName: "coder", Operator: true},
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndex: &choice},
		); !errors.Is(err, toolspkg.ErrClarifyNotFound) {
			t.Fatalf("ResolveOrphanedClarification(User scope) error = %v, want %v", err, toolspkg.ErrClarifyNotFound)
		}
	})

	t.Run("Should atomically resolve an orphaned clarification with its validated choice", func(t *testing.T) {
		t.Parallel()

		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{Choices: []string{"Fast", "Safe"}},
		)
		creator := createSession(t, h)
		registerManagerInputQueueSession(t, catalog, h, creator)
		ctx := WithActingSession(testutil.Context(t), creator.ID)
		choice := 1
		result, err := restarted.ResolveOrphanedClarification(
			ctx,
			toolspkg.Scope{
				WorkspaceID: h.workspaceID,
				SessionID:   sessionID,
				AgentName:   "coder",
				Operator:    true,
			},
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndex: &choice},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification() error = %v", err)
		}
		if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
			result.Choice == nil || *result.Choice != choice || result.ResolvedAnswer != "Safe" {
			t.Fatalf("ResolveOrphanedClarification() = %#v", result)
		}
		assertOrphanResolutionQueue(t, catalog, sessionID, "Response: Safe")
		resolved, err := catalog.ListPendingInteractions(
			ctx,
			sessionID,
			[]string{store.PendingInteractionStatusResolved},
		)
		if err != nil {
			t.Fatalf("ListPendingInteractions() error = %v", err)
		}
		assertOrphanContinuationOrigin(t, catalog, sessionID, creator.ID)
		if len(resolved) != 1 || resolved[0].ResolvedBy != "agent_session:"+creator.ID {
			t.Fatalf("resolved interaction = %#v, want acting session", resolved)
		}

		other := 0
		duplicate, err := restarted.ResolveOrphanedClarification(
			ctx,
			toolspkg.Scope{
				WorkspaceID: h.workspaceID,
				SessionID:   sessionID,
				AgentName:   "coder",
				Operator:    true,
			},
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndex: &other},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(duplicate) error = %v", err)
		}
		if duplicate.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			duplicate.Choice == nil || *duplicate.Choice != choice || duplicate.ResolvedAnswer != "Safe" {
			t.Fatalf("ResolveOrphanedClarification(duplicate) = %#v", duplicate)
		}
	})

	t.Run("Should resolve a rebuilt orphaned multi-select clarification with its choice set", func(t *testing.T) {
		t.Parallel()

		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{
				Choices:     []string{"Lint", "Unit", "E2E"},
				ChoicesOnly: true,
				Multiple:    true,
			},
		)
		creator := createSession(t, h)
		registerManagerInputQueueSession(t, catalog, h, creator)
		ctx := WithActingSession(testutil.Context(t), creator.ID)
		scope := toolspkg.Scope{
			WorkspaceID: h.workspaceID,
			SessionID:   sessionID,
			AgentName:   "coder",
			Operator:    true,
		}
		if _, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{Text: "manual"},
		); !errors.Is(err, toolspkg.ErrClarifyInvalid) {
			t.Fatalf("ResolveOrphanedClarification(text) error = %v, want choices-only refusal", err)
		}
		choice := 1
		if _, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndex: &choice},
		); !errors.Is(err, toolspkg.ErrClarifyInvalid) {
			t.Fatalf("ResolveOrphanedClarification(choice_index) error = %v, want multiple refusal", err)
		}

		result, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{2, 0}},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(choice set) error = %v", err)
		}
		if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
			!slices.Equal(result.ChoiceIndices, []int{2, 0}) || result.ResolvedAnswer != "Lint, E2E" {
			t.Fatalf("ResolveOrphanedClarification(choice set) = %#v", result)
		}
		competing, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{1}},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(competing set) error = %v", err)
		}
		if competing.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			competing.Choice != nil || !slices.Equal(competing.ChoiceIndices, []int{2, 0}) ||
			competing.ResolvedAnswer != "Lint, E2E" {
			t.Fatalf("ResolveOrphanedClarification(competing set) = %#v, want the winning set", competing)
		}
		assertOrphanResolutionQueue(t, catalog, sessionID, "Response: Lint, E2E")
		resolved, err := catalog.ListPendingInteractions(
			ctx,
			sessionID,
			[]string{store.PendingInteractionStatusResolved},
		)
		if err != nil {
			t.Fatalf("ListPendingInteractions() error = %v", err)
		}
		if len(resolved) != 1 || !resolved[0].Payload.Multiple || !resolved[0].Payload.ChoicesOnly {
			t.Fatalf("resolved interaction payload = %#v, want durable multiple/choices-only flags", resolved)
		}
		if !slices.Equal(resolved[0].Payload.AnswerIndices, []int{2, 0}) {
			t.Fatalf(
				"resolved interaction answer indices = %#v, want the winning set",
				resolved[0].Payload.AnswerIndices,
			)
		}
	})

	t.Run("Should keep the winning set and free text of a competing orphaned multi-select answer", func(t *testing.T) {
		t.Parallel()

		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{
				Choices:  []string{"Lint", "Unit", "E2E"},
				Multiple: true,
			},
		)
		creator := createSession(t, h)
		registerManagerInputQueueSession(t, catalog, h, creator)
		ctx := WithActingSession(testutil.Context(t), creator.ID)
		scope := toolspkg.Scope{
			WorkspaceID: h.workspaceID,
			SessionID:   sessionID,
			AgentName:   "coder",
			Operator:    true,
		}
		result, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{2}, Text: "after the backup finishes"},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(choice set with text) error = %v", err)
		}
		wantResolution := "E2E\nafter the backup finishes"
		if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
			!slices.Equal(result.ChoiceIndices, []int{2}) ||
			result.Text != "after the backup finishes" || result.ResolvedAnswer != wantResolution {
			t.Fatalf("ResolveOrphanedClarification(choice set with text) = %#v", result)
		}
		assertOrphanResolutionQueue(t, catalog, sessionID, "Response: "+wantResolution)

		competing, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{0, 1}},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(competing set) error = %v", err)
		}
		if competing.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			competing.Choice != nil || !slices.Equal(competing.ChoiceIndices, []int{2}) ||
			competing.Text != "after the backup finishes" || competing.ResolvedAnswer != wantResolution {
			t.Fatalf("ResolveOrphanedClarification(competing set) = %#v, want the winner and its text", competing)
		}
	})

	t.Run(
		"Should keep the winning set of a competing orphaned multi-select answer whose labels contain a comma",
		func(t *testing.T) {
			t.Parallel()

			h, restarted, catalog, sessionID := newOrphanResolutionHarness(
				t,
				store.PendingInteractionKindClarify,
				store.PendingInteractionPayload{
					Choices:  []string{"Lint, Unit", "E2E"},
					Multiple: true,
				},
			)
			creator := createSession(t, h)
			registerManagerInputQueueSession(t, catalog, h, creator)
			ctx := WithActingSession(testutil.Context(t), creator.ID)
			scope := toolspkg.Scope{
				WorkspaceID: h.workspaceID,
				SessionID:   sessionID,
				AgentName:   "coder",
				Operator:    true,
			}
			result, err := restarted.ResolveOrphanedClarification(
				ctx,
				scope,
				"request-orphan",
				toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{1, 0}},
			)
			if err != nil {
				t.Fatalf("ResolveOrphanedClarification(choice set) error = %v", err)
			}
			if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
				!slices.Equal(result.ChoiceIndices, []int{1, 0}) ||
				result.ResolvedAnswer != "Lint, Unit, E2E" {
				t.Fatalf("ResolveOrphanedClarification(choice set) = %#v", result)
			}

			competing, err := restarted.ResolveOrphanedClarification(
				ctx,
				scope,
				"request-orphan",
				toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{1}},
			)
			if err != nil {
				t.Fatalf("ResolveOrphanedClarification(competing set) error = %v", err)
			}
			if competing.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
				competing.Choice != nil || !slices.Equal(competing.ChoiceIndices, []int{1, 0}) ||
				competing.ResolvedAnswer != "Lint, Unit, E2E" {
				t.Fatalf("ResolveOrphanedClarification(competing set) = %#v, want the winning set", competing)
			}
		},
	)

	t.Run("Should keep a single-mark winning set for a competing orphaned multi-select answer", func(t *testing.T) {
		t.Parallel()

		h, restarted, catalog, sessionID := newOrphanResolutionHarness(
			t,
			store.PendingInteractionKindClarify,
			store.PendingInteractionPayload{
				Choices:  []string{"Lint", "Unit", "E2E"},
				Multiple: true,
			},
		)
		creator := createSession(t, h)
		registerManagerInputQueueSession(t, catalog, h, creator)
		ctx := WithActingSession(testutil.Context(t), creator.ID)
		scope := toolspkg.Scope{
			WorkspaceID: h.workspaceID,
			SessionID:   sessionID,
			AgentName:   "coder",
			Operator:    true,
		}
		result, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{2}},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(choice set) error = %v", err)
		}
		if result.Outcome != store.PendingInteractionOutcomeResolvedAfterRestart ||
			result.Choice != nil || !slices.Equal(result.ChoiceIndices, []int{2}) ||
			result.ResolvedAnswer != "E2E" {
			t.Fatalf("ResolveOrphanedClarification(choice set) = %#v", result)
		}

		competing, err := restarted.ResolveOrphanedClarification(
			ctx,
			scope,
			"request-orphan",
			toolspkg.ClarifyAnswerRequest{ChoiceIndices: []int{0, 1}},
		)
		if err != nil {
			t.Fatalf("ResolveOrphanedClarification(competing set) error = %v", err)
		}
		// A one-mark winner is still a set: the competing caller observes the
		// marked index, not a single choice or a plain text answer.
		if competing.Outcome != store.PendingInteractionOutcomeAlreadyResolved ||
			competing.Choice != nil || !slices.Equal(competing.ChoiceIndices, []int{2}) ||
			competing.Text != "" || competing.ResolvedAnswer != "E2E" {
			t.Fatalf("ResolveOrphanedClarification(competing set) = %#v, want the winning set", competing)
		}
	})

	for _, tc := range []struct {
		name, status string
	}{
		{"Should refuse a repeated answer to an expired clarification", store.PendingInteractionStatusTimedOut},
		{"Should refuse a repeated answer to a canceled clarification", store.PendingInteractionStatusCanceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h, restarted, catalog, sessionID := newOrphanResolutionHarness(
				t,
				store.PendingInteractionKindClarify,
				store.PendingInteractionPayload{Choices: []string{"Fast", "Safe"}},
			)
			ctx := t.Context()
			if _, err := catalog.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
				InteractionID: "interaction-orphan", Status: tc.status, At: restarted.now(),
			}); err != nil {
				t.Fatal(err)
			}
			scope := toolspkg.Scope{
				WorkspaceID: h.workspaceID,
				SessionID:   sessionID,
				AgentName:   "coder",
				Operator:    true,
			}
			for range 2 {
				result, err := restarted.ResolveOrphanedClarification(
					ctx, scope, "request-orphan", toolspkg.ClarifyAnswerRequest{ChoiceIndex: new(1)},
				)
				if !errors.Is(err, toolspkg.ErrClarifyCanceled) || result.Outcome != "" {
					t.Fatalf("answer to %s clarification = %#v, %v, want terminal refusal", tc.status, result, err)
				}
			}
		})
	}

	t.Run("Should hydrate durable attention badges in a fresh manager", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		h := newHarness(t)
		cleanupTestManager(t, h.manager)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		baseAt := time.Date(2026, 8, 15, 19, 0, 0, 0, time.UTC)
		register := func(id string) {
			t.Helper()
			if err := catalog.RegisterSession(ctx, new(store.SessionInfo{
				ID: id, Name: id, AgentName: "coder", ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
				SessionType: string(SessionTypeUser), State: string(StateActive),
				RuntimeStatus: store.SessionRuntimeReady, CreatedAt: baseAt, UpdatedAt: baseAt,
			})); err != nil {
				t.Fatalf("RegisterSession(%q) error = %v", id, err)
			}
		}
		for index, testCase := range []struct {
			id    string
			kind  string
			badge Badge
		}{
			{id: "sess-restart-permission", kind: store.PendingInteractionKindPermission, badge: BadgeWaitingForAuth},
			{id: "sess-restart-clarify", kind: store.PendingInteractionKindClarify, badge: BadgeWaitingForInput},
		} {
			register(testCase.id)
			if _, err := catalog.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
				InteractionID: "interaction-" + testCase.id, SessionID: testCase.id,
				Kind: testCase.kind, ProviderRequestID: "request-" + testCase.id,
				Title: "Restart interaction", CreatedAt: baseAt.Add(time.Duration(index+1) * time.Second),
			}); err != nil {
				t.Fatalf("CreatePendingInteraction(%q) error = %v", testCase.id, err)
			}
		}
		register("sess-restart-done")
		if _, err := catalog.MarkSessionSettled(
			ctx,
			"sess-restart-done",
			false,
			baseAt.Add(3*time.Second),
		); err != nil {
			t.Fatalf("MarkSessionSettled(done) error = %v", err)
		}

		restarted := newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, restarted)
		for _, testCase := range []struct {
			id    string
			badge Badge
		}{
			{id: "sess-restart-permission", badge: BadgeWaitingForAuth},
			{id: "sess-restart-clarify", badge: BadgeWaitingForInput},
			{id: "sess-restart-done", badge: BadgeDone},
		} {
			target := &Session{ID: testCase.id, State: StateActive}
			if err := restarted.hydrateSessionAttention(ctx, target); err != nil {
				t.Fatalf("hydrateSessionAttention(%q) error = %v", testCase.id, err)
			}
			if got := BadgeForInfo(target.Info()); got != testCase.badge {
				t.Fatalf("BadgeForInfo(%q) = %q, want %q", testCase.id, got, testCase.badge)
			}
		}
		for _, transition := range []store.PendingInteractionTransition{
			{
				InteractionID: "interaction-sess-restart-permission",
				Status:        store.PendingInteractionStatusResolved,
				Resolution:    "allow-once",
				ResolvedBy:    "operator:test",
				At:            baseAt.Add(4 * time.Second),
			},
			{
				InteractionID: "interaction-sess-restart-clarify",
				Status:        store.PendingInteractionStatusTimedOut,
				At:            baseAt.Add(4 * time.Second),
			},
		} {
			if _, err := catalog.TransitionPendingInteraction(ctx, transition); err != nil {
				t.Fatalf("TransitionPendingInteraction(%q) error = %v", transition.InteractionID, err)
			}
			targetID := strings.TrimPrefix(transition.InteractionID, "interaction-")
			target := &Session{ID: targetID, State: StateActive}
			if err := restarted.hydrateSessionAttention(ctx, target); err != nil {
				t.Fatalf("hydrateSessionAttention(%q after clear) error = %v", targetID, err)
			}
			if got := BadgeForInfo(target.Info()); got != BadgeIdle {
				t.Fatalf("BadgeForInfo(%q after clear) = %q, want %q", targetID, got, BadgeIdle)
			}
		}

		if _, err := catalog.MarkSessionSeen(ctx, "sess-restart-done", baseAt.Add(5*time.Second)); err != nil {
			t.Fatalf("MarkSessionSeen() error = %v", err)
		}
		seen := &Session{ID: "sess-restart-done", State: StateActive}
		if err := restarted.hydrateSessionAttention(ctx, seen); err != nil {
			t.Fatalf("hydrateSessionAttention(seen) error = %v", err)
		}
		if got := BadgeForInfo(seen.Info()); got != BadgeIdle {
			t.Fatalf("BadgeForInfo(seen restart) = %q, want %q", got, BadgeIdle)
		}
	})

	t.Run("Should keep memory meta and catalog consistent on stopping transition", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		session := createSession(t, h)
		// Observe the stopping snapshot before asynchronous cancellation advances runtime metadata.
		release := make(chan struct{})
		cancelStarted := make(chan struct{})
		signalStarted := sync.OnceFunc(func() { close(cancelStarted) })
		unblock := sync.OnceFunc(func() { close(release) })
		h.driver.cancelHook = func(*fakeProcess) error { signalStarted(); <-release; return nil }
		t.Cleanup(func() {
			unblock()
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})
		ctx := testutil.Context(t)
		if err := h.manager.RequestStopWithCause(ctx, session.ID, CauseUserRequested, ""); err != nil {
			t.Fatalf("RequestStopWithCause() error = %v", err)
		}
		select {
		case <-cancelStarted:
		case <-ctx.Done():
			t.Fatal("cancellation hook did not start:", ctx.Err())
		}

		if got, want := session.Info().State, StateStopping; got != want {
			t.Fatalf("memory state after request stop = %q, want %q", got, want)
		}
		stoppingMeta := readMeta(t, session.MetaPath())
		if stoppingMeta.State != string(StateStopping) {
			t.Fatalf("meta state after request stop = %q, want %q", stoppingMeta.State, StateStopping)
		}
		stoppingCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing session %q after request stop", session.ID)
		}
		if stoppingCatalog.State != string(StateStopping) {
			t.Fatalf("catalog state after request stop = %q, want %q", stoppingCatalog.State, StateStopping)
		}
		stoppingAttention := stoppingCatalog.AttentionSnapshot()
		if stoppingAttention.AttentionRevision != 1 || stoppingAttention.AttentionChangedAt == nil ||
			!stoppingAttention.AttentionChangedAt.Equal(stoppingCatalog.UpdatedAt) {
			t.Fatalf("catalog attention after request stop = %#v, want revision 1 at updated_at", stoppingCatalog)
		}
		if stoppingCatalog.Provider != stoppingMeta.Provider || stoppingCatalog.Model != stoppingMeta.Model ||
			stoppingCatalog.ReasoningEffort != stoppingMeta.ReasoningEffort || stoppingCatalog.Speed != stoppingMeta.Speed ||
			stoppingCatalog.RuntimeStatus != stoppingMeta.RuntimeStatus ||
			stoppingCatalog.RuntimeTransition != stoppingMeta.RuntimeTransition ||
			stoppingCatalog.RuntimeFailure != stoppingMeta.RuntimeFailureValue() {
			t.Fatalf(
				"catalog runtime after request stop = %#v, want metadata runtime %#v",
				stoppingCatalog,
				stoppingMeta,
			)
		}
	})

	t.Run("Should leave metadata as recovery source when stopping catalog update fails", func(t *testing.T) {
		t.Parallel()

		updateErr := errors.New("catalog update failed")
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		session := createSession(t, h)
		catalog.setUpdateErr(updateErr)

		err := h.manager.RequestStopWithCause(testutil.Context(t), session.ID, CauseUserRequested, "")
		if !errors.Is(err, updateErr) {
			t.Fatalf("RequestStopWithCause() error = %v, want wrapped catalog error", err)
		}
		t.Cleanup(func() {
			catalog.setUpdateErr(nil)
			if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})

		stoppingMeta := readMeta(t, session.MetaPath())
		if stoppingMeta.State != string(StateStopping) {
			t.Fatalf("meta state after catalog failure = %q, want %q", stoppingMeta.State, StateStopping)
		}
		activeCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing session %q after failed update", session.ID)
		}
		if activeCatalog.State != string(StateActive) {
			t.Fatalf("catalog state after failed update = %q, want %q", activeCatalog.State, StateActive)
		}

		catalog.setUpdateErr(nil)
		_, reconcileErr := catalog.ReconcileSessions(testutil.Context(t), []store.SessionInfo{{
			ID:          session.ID,
			WorkspaceID: stoppingMeta.WorkspaceID,
			State:       stoppingMeta.State,
			UpdatedAt:   stoppingMeta.UpdatedAt,
		}})
		if reconcileErr != nil {
			t.Fatalf("ReconcileSessions() error = %v", reconcileErr)
		}
		reconciledCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing session %q after reconcile", session.ID)
		}
		if reconciledCatalog.State != string(StateStopping) {
			t.Fatalf("catalog state after reconcile = %q, want %q", reconciledCatalog.State, StateStopping)
		}
	})

	t.Run("Should keep memory meta and catalog consistent on active and stopped transitions", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		session := createSession(t, h)

		activeInfo := session.Info()
		if activeInfo.State != StateActive {
			t.Fatalf("memory state after create = %q, want %q", activeInfo.State, StateActive)
		}
		activeMeta := readMeta(t, session.MetaPath())
		if activeMeta.State != string(StateActive) {
			t.Fatalf("meta state after create = %q, want %q", activeMeta.State, StateActive)
		}
		activeCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing session %q after create", session.ID)
		}
		if activeCatalog.State != string(StateActive) {
			t.Fatalf("catalog state after create = %q, want %q", activeCatalog.State, StateActive)
		}

		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		stoppedMeta := readMeta(t, session.MetaPath())
		if stoppedMeta.State != string(StateStopped) {
			t.Fatalf("meta state after stop = %q, want %q", stoppedMeta.State, StateStopped)
		}
		stoppedCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing session %q after stop", session.ID)
		}
		if stoppedCatalog.State != string(StateStopped) {
			t.Fatalf("catalog state after stop = %q, want %q", stoppedCatalog.State, StateStopped)
		}
		stoppedAttention := stoppedCatalog.AttentionSnapshot()
		if stoppedAttention.AttentionRevision == 0 || stoppedAttention.AttentionChangedAt == nil {
			t.Fatalf("catalog attention after stop = %#v, want durable lifecycle edge", stoppedCatalog)
		}
	})

	t.Run("Should register stopped startup failure when create fails before active registration", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		catalog.requireExistingUpdates()
		h := newHarness(t, WithSessionCatalog(catalog))
		startErr := errors.New("driver start failed")
		h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
			return nil, startErr
		}

		_, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Name:      "failed",
			Workspace: h.workspaceID,
		}))
		if err == nil {
			t.Fatal("Create() error = nil, want startup failure")
		}
		if errors.Is(err, errRecordingCatalogMissingSession) {
			t.Fatalf("Create() error = %v, want failed start to register catalog row", err)
		}

		failedMeta := readMeta(t, store.SessionMetaFile(filepath.Join(h.homePaths.SessionsDir, "sess-1")))
		assertStartupFailureMeta(t, &failedMeta)
		failedCatalog, ok := catalog.get("sess-1")
		if !ok {
			t.Fatal("catalog missing failed create session sess-1")
		}
		assertStartupFailureCatalog(t, &failedCatalog)
	})

	t.Run("Should restore catalog projection from metadata after resume start failure", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		session := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		beforeMeta := readMeta(t, session.MetaPath())
		beforeCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing stopped session %q before resume", session.ID)
		}
		resumeErr := errors.New("resume failed")
		h.driver.startHook = func(_ acp.StartOpts, _ int) (*fakeProcess, error) {
			return nil, resumeErr
		}

		_, err := h.manager.Resume(testutil.Context(t), session.ID)
		if !errors.Is(err, resumeErr) {
			t.Fatalf("Resume() error = %v, want wrapped resume failure", err)
		}
		afterMeta := readMeta(t, session.MetaPath())
		afterCatalog, ok := catalog.get(session.ID)
		if !ok {
			t.Fatalf("catalog missing session %q after failed resume", session.ID)
		}
		assertRestoredResumeMeta(t, &afterMeta, &beforeMeta)
		assertRestoredResumeCatalog(t, &afterCatalog, &beforeCatalog)
	})

	t.Run("Should reject archive after a resume transition begins", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		stopped := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), stopped.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}

		archiveReadStarted := make(chan struct{})
		releaseArchiveRead := make(chan struct{})
		var archiveReadOnce sync.Once
		catalog.archiveReadHook = func() {
			archiveReadOnce.Do(func() { close(archiveReadStarted) })
			<-releaseArchiveRead
		}
		resumeResult := make(chan error, 1)
		go func() {
			_, resumeErr := h.manager.Resume(testutil.Context(t), stopped.ID)
			resumeResult <- resumeErr
		}()
		<-archiveReadStarted

		_, archiveErr := h.manager.Archive(testutil.Context(t), h.workspaceID, stopped.ID)
		if !errors.Is(archiveErr, ErrSessionArchiveRequiresStopped) {
			t.Fatalf("Archive() error = %v, want ErrSessionArchiveRequiresStopped", archiveErr)
		}
		close(releaseArchiveRead)
		if resumeErr := <-resumeResult; resumeErr != nil {
			t.Fatalf("Resume() error = %v", resumeErr)
		}
		if err := h.manager.Stop(testutil.Context(t), stopped.ID); err != nil {
			t.Fatalf("Stop(resumed) error = %v", err)
		}
	})

	t.Run("Should explain attachment refusal for a stopped session", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		_, err := h.manager.AttachSession(
			t.Context(),
			store.SessionAttachRequest{
				SessionID:  active.ID,
				AttachedTo: "uds:operator",
				Now:        time.Now(),
				TTL:        time.Minute,
			},
		)
		if !errors.Is(err, store.ErrSessionNotAttachable) || !strings.Contains(err.Error(), "stopped") {
			t.Fatalf("AttachSession() error = %v, want refusal with stopped state", err)
		}
	})

	t.Run("Should identify a removed agent when attachment is refused", func(t *testing.T) {
		t.Parallel()
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		if err := h.manager.Stop(t.Context(), active.ID); err != nil {
			t.Fatal(err)
		}
		h.resolver.mu.Lock()
		for key, resolved := range h.resolver.byRef {
			resolved.Agents = nil
			h.resolver.byRef[key] = resolved
		}
		h.resolver.mu.Unlock()
		_, err := h.manager.AttachSession(
			t.Context(),
			store.SessionAttachRequest{
				SessionID:  active.ID,
				AttachedTo: "uds:operator",
				Now:        time.Now(),
				TTL:        time.Minute,
			},
		)
		if !errors.Is(err, store.ErrSessionNotAttachable) ||
			!strings.Contains(err.Error(), fmt.Sprintf("agent %q is no longer available", active.Info().AgentName)) {
			t.Fatalf("AttachSession() error = %v, want refusal naming the removed agent", err)
		}
	})

	t.Run("Should synchronize a successful attach CAS into the active session", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})
		attachedAt := active.Info().UpdatedAt.Add(time.Minute)
		attach, err := h.manager.AttachSession(testutil.Context(t), store.SessionAttachRequest{
			SessionID:  active.ID,
			AttachedTo: "uds:operator",
			Now:        attachedAt,
			TTL:        time.Minute,
		})
		if err != nil {
			t.Fatalf("AttachSession() error = %v", err)
		}
		info := active.Info()
		if info.AttachedTo != attach.AttachedTo || info.AttachExpiresAt == nil ||
			!info.AttachExpiresAt.Equal(attach.AttachExpiresAt) || !info.UpdatedAt.Equal(attachedAt) {
			t.Fatalf("active info after attach = %#v, want synchronized lock %#v", info, attach)
		}
		if AttachableForInfo(info, attachedAt) {
			t.Fatal("AttachableForInfo(attached) = true, want locked")
		}
		healthByID, err := h.manager.SessionHealthForPage(testutil.Context(t), []*Info{info})
		if err != nil {
			t.Fatalf("SessionHealthForPage() error = %v", err)
		}
		if healthByID[active.ID].Attachable {
			t.Fatalf("session health after attach = %#v, want not attachable", healthByID[active.ID])
		}
	})

	t.Run("Should leave active memory unchanged when attach CAS fails", func(t *testing.T) {
		t.Parallel()

		attachErr := errors.New("attach CAS failed")
		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})
		before := active.Info()
		catalog.setAttachErr(attachErr)
		_, err := h.manager.AttachSession(testutil.Context(t), store.SessionAttachRequest{
			SessionID:  active.ID,
			AttachedTo: "uds:operator",
			Now:        before.UpdatedAt.Add(time.Minute),
			TTL:        time.Minute,
		})
		if !errors.Is(err, attachErr) {
			t.Fatalf("AttachSession() error = %v, want wrapped CAS failure", err)
		}
		after := active.Info()
		if after.AttachedTo != before.AttachedTo || after.AttachExpiresAt != nil ||
			!after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("active info after failed CAS = %#v, want unchanged %#v", after, before)
		}
	})

	t.Run("Should retain the published runtime selection when metadata sync fails", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		before := active.Info()
		selection := RuntimeSelection{
			Provider:        "claude",
			Model:           "claude-fable-5",
			ReasoningEffort: "max",
			Speed:           "normal",
		}
		write := func(path string, meta *store.SessionMeta) error {
			if err := writeSessionMetaSnapshot(path, meta); err != nil {
				return err
			}
			return fileutil.ErrPublishedNotDurable
		}
		active.persistMu.Lock()
		err := h.manager.persistActiveRuntimeSelection(active, &selection, before.RuntimeSelectionRevision, write)
		active.persistMu.Unlock()
		if !errors.Is(err, fileutil.ErrPublishedNotDurable) {
			t.Fatalf("runtime write error = %v, want the error after publication", err)
		}

		assertPublishedRuntimeSelection(t, active, selection, before.RuntimeSelectionRevision+1)
	})

	t.Run("Should retain the committed runtime selection when the catalog update fails", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		before := active.Info()
		updateErr := errors.New("catalog update failed")
		catalog.setUpdateErr(updateErr)
		selection := RuntimeSelection{
			Provider:        "claude",
			Model:           "claude-fable-5",
			ReasoningEffort: "max",
			Speed:           "normal",
		}
		_, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, selection, before.RuntimeSelectionRevision)
		catalog.setUpdateErr(nil)
		if !errors.Is(err, updateErr) {
			t.Fatalf("SetRuntimeSelection() error = %v, want the catalog error", err)
		}

		assertPublishedRuntimeSelection(t, active, selection, before.RuntimeSelectionRevision+1)
	})

	t.Run("Should persist selected runtime without changing the active effective runtime", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() {
			if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil &&
				!errors.Is(err, ErrSessionNotFound) {
				t.Errorf("Stop() cleanup error = %v", err)
			}
		})
		before := active.Info()
		updated, err := h.manager.SetRuntimeSelection(
			testutil.Context(t),
			active.ID,
			RuntimeSelection{Provider: "claude", Model: "claude-fable-5", ReasoningEffort: "max"},
			0,
		)
		if err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		if updated.SelectedRuntime == nil || updated.SelectedRuntime.Provider != "claude" ||
			updated.SelectedRuntime.Model != "claude-fable-5" ||
			updated.SelectedRuntime.ReasoningEffort != "max" || updated.RuntimeSelectionRevision != 1 {
			t.Fatalf("SetRuntimeSelection() info = %#v, want Claude selection at revision 1", updated)
		}
		if updated.Provider != before.Provider || updated.Model != before.Model ||
			updated.ReasoningEffort != before.ReasoningEffort || updated.RuntimeStatus != before.RuntimeStatus {
			t.Fatalf("effective runtime after selection = %#v, want unchanged %#v", updated, before)
		}
		meta := readMeta(t, active.MetaPath())
		selectedRuntime, selectionRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
		catalogInfo, ok := catalog.get(active.ID)
		if !ok || selectedRuntime == nil || catalogInfo.SelectedRuntime == nil ||
			selectionRevision != 1 || catalogInfo.RuntimeSelectionRevision != 1 {
			t.Fatalf(
				"durable selection meta = %#v catalog = %#v, want revision 1",
				selectedRuntime,
				catalogInfo.SelectedRuntime,
			)
		}
		_, err = h.manager.ClearRuntimeSelection(testutil.Context(t), active.ID, 0)
		if !errors.Is(err, ErrRuntimeSelectionConflict) {
			t.Fatalf("ClearRuntimeSelection(stale revision) error = %v, want revision conflict", err)
		}
		cleared, err := h.manager.ClearRuntimeSelection(testutil.Context(t), active.ID, 1)
		if err != nil {
			t.Fatalf("ClearRuntimeSelection(active) error = %v", err)
		}
		if cleared.State != StateActive || cleared.SelectedRuntime != nil ||
			cleared.RuntimeSelectionRevision != 2 {
			t.Fatalf("ClearRuntimeSelection(active) info = %#v, want active clear at revision 2", cleared)
		}
		clearedMeta := readMeta(t, active.MetaPath())
		clearedSelection, clearedRevision := store.SessionRuntimeSelectionStateValues(
			clearedMeta.RuntimeSelectionValue(),
		)
		clearedCatalog, ok := catalog.get(active.ID)
		if !ok || clearedSelection != nil || clearedCatalog.SelectedRuntime != nil ||
			clearedRevision != 2 || clearedCatalog.RuntimeSelectionRevision != 2 {
			t.Fatalf(
				"cleared active selection meta = %#v catalog = %#v, want revision 2",
				clearedSelection,
				clearedCatalog.SelectedRuntime,
			)
		}
	})

	for _, providerID := range []string{"cursor", "cursor-secondary"} {
		t.Run("Should persist only an advertised Cursor runtime selection for "+providerID, func(t *testing.T) {
			t.Parallel()

			const advertisedModel = "grok-4.5"
			const transportModel = "cursor-grok-4.5-high"
			h := newHarness(t, WithModelCatalog(modelCatalogStub{models: []modelcatalog.Model{{
				ProviderID:             providerID,
				ModelID:                advertisedModel,
				AvailabilityState:      modelcatalog.AvailabilityStateAvailableLive,
				DefaultReasoningEffort: new(modelcatalog.ReasoningEffortHigh),
				TransportBindings: []modelcatalog.ModelTransportBinding{{
					TransportModelID: transportModel,
					ReasoningEffort:  new(modelcatalog.ReasoningEffortHigh),
					Fast:             new(false),
				}},
				Sources: []modelcatalog.SourceRef{{
					SourceID:   modelcatalog.SourceKindProviderLiveID(providerID),
					SourceKind: modelcatalog.SourceKindProviderLive,
				}},
			}}}))
			resolvedWorkspace, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
			if err != nil {
				t.Fatalf("Resolve() error = %v", err)
			}
			provider := compozyconfig.BuiltinProviders()["cursor"]
			provider.RuntimeProvider = "cursor"
			resolvedWorkspace.Config.Providers[providerID] = provider
			for index := range resolvedWorkspace.Agents {
				if resolvedWorkspace.Agents[index].Name == "coder" {
					resolvedWorkspace.Agents[index].Provider = providerID
					resolvedWorkspace.Agents[index].Model = ""
				}
			}
			h.resolver.upsert(&resolvedWorkspace)
			h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
				proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "acp-cursor-runtime-selection")
				proc.handle.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{{
					ID:             "model",
					Category:       "model",
					Kind:           acp.SessionConfigOptionKindSelect,
					CurrentValueID: transportModel,
					Values:         []acp.SessionConfigOptionValue{{Value: transportModel}},
				}}})
				return proc, nil
			}
			active := createSession(t, h)
			t.Cleanup(func() {
				if err := h.manager.Stop(
					testutil.Context(t),
					active.ID,
				); err != nil &&
					!errors.Is(err, ErrSessionNotFound) {
					t.Errorf("Stop() cleanup error = %v", err)
				}
			})

			_, err = h.manager.SetRuntimeSelection(
				testutil.Context(t),
				active.ID,
				RuntimeSelection{Provider: providerID, Model: "cursor-grok-4.5-high"},
				0,
			)
			negotiationErr, ok := errors.AsType[*acp.NegotiationError](err)
			if !ok || negotiationErr.Code != acp.NegotiationCodeModelUnavailable {
				t.Fatalf("SetRuntimeSelection(alias) error = %v, want model_unavailable NegotiationError", err)
			}
			rejectedMeta := readMeta(t, active.MetaPath())
			rejectedSelection, rejectedRevision := store.SessionRuntimeSelectionStateValues(
				rejectedMeta.RuntimeSelectionValue(),
			)
			if rejectedSelection != nil || rejectedRevision != 0 {
				t.Fatalf(
					"rejected Cursor selection = %#v at revision %d, want no persisted selection",
					rejectedSelection,
					rejectedRevision,
				)
			}

			updated, err := h.manager.SetRuntimeSelection(
				testutil.Context(t),
				active.ID,
				RuntimeSelection{Provider: providerID, Model: advertisedModel},
				0,
			)
			if err != nil {
				t.Fatalf("SetRuntimeSelection(advertised model) error = %v", err)
			}
			if updated.SelectedRuntime == nil || updated.SelectedRuntime.Model != advertisedModel ||
				updated.RuntimeSelectionRevision != 1 {
				t.Fatalf(
					"SetRuntimeSelection(advertised model) info = %#v, want exact persisted model at revision 1",
					updated,
				)
			}
			if err := h.manager.Stop(t.Context(), active.ID); err != nil {
				t.Fatal(err)
			}
			_, err = h.manager.SetRuntimeSelection(
				t.Context(),
				active.ID,
				RuntimeSelection{Provider: providerID, Model: transportModel},
				1,
			)
			negotiationErr, ok = errors.AsType[*acp.NegotiationError](err)
			if !ok || negotiationErr.Code != acp.NegotiationCodeModelUnavailable {
				t.Fatalf("stopped selection error = %v", err)
			}
		})
	}

	t.Run("Should update selected runtime while stopped without starting ACP", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		h.driver.mu.Lock()
		startsBefore := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		updated, err := h.manager.SetRuntimeSelection(
			testutil.Context(t),
			active.ID,
			RuntimeSelection{Provider: "claude", Model: "claude-fable-5", ReasoningEffort: "max"},
			0,
		)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(stopped) error = %v", err)
		}
		if updated.State != StateStopped || updated.SelectedRuntime == nil ||
			updated.SelectedRuntime.Model != "claude-fable-5" || updated.RuntimeSelectionRevision != 1 {
			t.Fatalf("SetRuntimeSelection(stopped) info = %#v, want stopped Claude selection at revision 1", updated)
		}
		cleared, err := h.manager.ClearRuntimeSelection(testutil.Context(t), active.ID, 1)
		if err != nil {
			t.Fatalf("ClearRuntimeSelection(stopped) error = %v", err)
		}
		if cleared.State != StateStopped || cleared.SelectedRuntime != nil ||
			cleared.RuntimeSelectionRevision != 2 {
			t.Fatalf("ClearRuntimeSelection(stopped) info = %#v, want stopped clear at revision 2", cleared)
		}
		clearedMeta := readMeta(t, active.MetaPath())
		clearedSelection, clearedRevision := store.SessionRuntimeSelectionStateValues(
			clearedMeta.RuntimeSelectionValue(),
		)
		clearedCatalog, ok := catalog.get(active.ID)
		if !ok || clearedSelection != nil || clearedCatalog.SelectedRuntime != nil ||
			clearedRevision != 2 || clearedCatalog.RuntimeSelectionRevision != 2 {
			t.Fatalf(
				"cleared stopped selection meta = %#v catalog = %#v, want revision 2",
				clearedSelection,
				clearedCatalog.SelectedRuntime,
			)
		}
		h.driver.mu.Lock()
		startsAfter := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if got := startsAfter; got != startsBefore {
			t.Fatalf("driver starts after stopped selection = %d, want %d", got, startsBefore)
		}
	})

	t.Run("Should rename an active user session across memory metadata catalog and events", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		events, cancel, err := h.manager.SubscribeSessionCatalogEvents(
			testutil.Context(t),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true},
		)
		if err != nil {
			t.Fatalf("SubscribeSessionCatalogEvents() error = %v", err)
		}
		defer cancel()

		updated, err := h.manager.Rename(
			testutil.Context(t),
			h.workspaceID,
			active.ID,
			"  Checkout\n  webhook   retries  ",
		)
		if err != nil {
			t.Fatalf("Rename() error = %v", err)
		}
		const want = "Checkout webhook retries"
		catalogInfo, ok := catalog.get(active.ID)
		if updated.Name != want || active.Info().Name != want ||
			readMeta(t, active.MetaPath()).Name != want || !ok || catalogInfo.Name != want {
			t.Fatalf("renamed identity = info %q memory %q catalog %#v", updated.Name, active.Info().Name, catalogInfo)
		}
		select {
		case event := <-events:
			if event.Kind != CatalogEventUpserted || !event.NameChanged ||
				event.WorkspaceID != h.workspaceID ||
				event.SessionID != active.ID {
				t.Fatalf("rename catalog event = %#v, want name change for %s/%s", event, h.workspaceID, active.ID)
			}
		case <-time.After(time.Second):
			t.Fatal("rename catalog event was not published")
		}
	})

	t.Run("Should rename a stopped archived session without starting ACP or losing archive state", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		if err := h.manager.Stop(testutil.Context(t), active.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		if _, err := h.manager.Archive(testutil.Context(t), h.workspaceID, active.ID); err != nil {
			t.Fatalf("Archive() error = %v", err)
		}
		h.driver.mu.Lock()
		startsBefore := len(h.driver.startCalls)
		h.driver.mu.Unlock()

		updated, err := h.manager.Rename(testutil.Context(t), h.workspaceID, active.ID, "Archived checkout")
		if err != nil {
			t.Fatalf("Rename(stopped) error = %v", err)
		}
		if updated.Name != "Archived checkout" || updated.ArchivedAt == nil {
			t.Fatalf("Rename(stopped) = %#v, want renamed archived session", updated)
		}
		catalogInfo, ok := catalog.get(active.ID)
		if !ok || catalogInfo.Name != updated.Name || catalogInfo.ArchivedAt == nil {
			t.Fatalf("archived catalog after rename = %#v", catalogInfo)
		}
		h.driver.mu.Lock()
		startsAfter := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if startsAfter != startsBefore {
			t.Fatalf("driver starts after stopped rename = %d, want %d", startsAfter, startsBefore)
		}
	})

	t.Run("Should reject invalid manual names managed sessions and foreign workspaces", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t)
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		for _, test := range []struct {
			name        string
			workspaceID string
			value       string
			want        error
		}{
			{name: "empty", workspaceID: h.workspaceID, value: " \n\t ", want: ErrValidation},
			{name: "too long", workspaceID: h.workspaceID, value: strings.Repeat("界", SessionNameMaxRunes+1), want: ErrValidation},
			{name: "foreign workspace", workspaceID: "ws-foreign", value: "Private", want: ErrSessionNotFound},
		} {
			t.Run("Should reject "+test.name, func(t *testing.T) {
				t.Parallel()
				_, err := h.manager.Rename(testutil.Context(t), test.workspaceID, active.ID, test.value)
				if !errors.Is(err, test.want) {
					t.Fatalf("Rename() error = %v, want %v", err, test.want)
				}
			})
		}

		managed, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName: "coder",
			Workspace: h.workspaceID,
			Type:      SessionTypeSystem,
		}))
		if err != nil {
			t.Fatalf("Create(system) error = %v", err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, managed.ID) })
		_, err = h.manager.Rename(
			testutil.Context(t),
			h.workspaceID,
			managed.ID,
			"Operator name",
		)
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("Rename(system) error = %v, want ErrValidation", err)
		}
	})

	t.Run("Should roll back an active rename when catalog persistence fails", func(t *testing.T) {
		t.Parallel()

		catalog := newRecordingSessionCatalog()
		h := newHarness(t, WithSessionCatalog(catalog))
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		before := active.Info()
		persistErr := errors.New("catalog rename unavailable")
		catalog.registerHook = func(_ context.Context, infoInput *store.SessionInfo) error {
			info := *infoInput

			if info.Name == "New name" {
				return persistErr
			}
			return nil
		}

		_, err := h.manager.Rename(testutil.Context(t), h.workspaceID, active.ID, "New name")
		if !errors.Is(err, persistErr) {
			t.Fatalf("Rename() error = %v, want catalog failure", err)
		}
		memoryName := active.Info().Name
		metaName := readMeta(t, active.MetaPath()).Name
		if memoryName != before.Name || metaName != before.Name {
			t.Fatalf("failed rename changed identity: memory=%q meta=%q", memoryName, metaName)
		}
	})
}

func assertPublishedRuntimeSelection(t *testing.T, active *Session, want RuntimeSelection, wantRevision int64) {
	t.Helper()
	meta := readMeta(t, active.MetaPath())
	selected, revision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelectionValue())
	durable := runtimeSelectionFromSessionStore(selected)
	if durable == nil || !runtimeSelectionsEqual(*durable, want) || revision != wantRevision {
		t.Fatalf(
			"metadata selection = %+v at revision %d, want %+v at revision %d",
			durable,
			revision,
			want,
			wantRevision,
		)
	}
	info := active.Info()
	if info.SelectedRuntime == nil || !runtimeSelectionsEqual(*info.SelectedRuntime, want) ||
		info.RuntimeSelectionRevision != wantRevision {
		t.Fatalf("active selection = %+v at revision %d, want %+v at revision %d",
			info.SelectedRuntime, info.RuntimeSelectionRevision, want, wantRevision)
	}
}

func TestRuntimeSelectionAppliesLive(t *testing.T) {
	t.Parallel()

	t.Run("Should apply a same-provider effort change to the idle process immediately", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, nil)
		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		configs := driver.configSnapshots()
		if len(configs) != 1 || configs[0].ReasoningEffort != "medium" {
			t.Fatalf("ConfigureRuntime() configs = %#v, want one live medium apply", configs)
		}
		if updated.ReasoningEffort != "medium" || updated.RuntimeStatus != RuntimeStatusReady ||
			updated.RuntimeTransition != RuntimeTransitionLiveConfiguration || updated.RuntimeFailure != "" {
			t.Fatalf("SetRuntimeSelection() info = %#v, want effective medium via live configuration", updated)
		}
		if meta := readMeta(t, active.MetaPath()); meta.ReasoningEffort != "medium" {
			t.Fatalf("durable effective effort = %q, want medium", meta.ReasoningEffort)
		}
		markers := transcriptMarkersOfKind(t, h.manager, active.ID, transcript.MarkerRuntimeChanged)
		if len(markers) != 1 || markers[0].Evidence["reasoning_effort"] != "medium" ||
			markers[0].Evidence["previous_reasoning_effort"] != "xhigh" ||
			markers[0].Evidence["during_turn"] != false ||
			markers[0].Evidence["live_apply"] != string(acp.RuntimeLiveApplyNextStep) {
			t.Fatalf("runtime changed markers = %#v, want one idle xhigh->medium marker", markers)
		}

		events, err := h.manager.Prompt(t.Context(), active.ID, "next prompt keeps the live runtime")
		if err != nil {
			t.Fatal(err)
		}
		collectEvents(t, events)
		h.driver.mu.Lock()
		starts := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if got := len(driver.configSnapshots()); got != 1 || starts != 1 {
			t.Fatalf("prompt after live apply configs=%d starts=%d, want no reapply or replacement", got, starts)
		}
	})

	t.Run("Should apply mid-turn without a status flip, replacement, or turn cancellation", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, nil)
		process := active.processHandle()
		events, turnID, release := startBlockedLivePrompt(t, h, active)

		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(mid-turn) error = %v", err)
		}
		if got := driver.configSnapshots(); len(got) != 1 || got[0].ReasoningEffort != "medium" {
			t.Fatalf("mid-turn configs = %#v, want immediate medium apply", got)
		}
		if updated.ReasoningEffort != "medium" || updated.RuntimeStatus != RuntimeStatusReady ||
			active.processHandle() != process || !active.IsPrompting() {
			t.Fatalf("mid-turn info = %#v, want ready effective medium on the same running process", updated)
		}
		markers := transcriptMarkersOfKind(t, h.manager, active.ID, transcript.MarkerRuntimeChanged)
		if len(markers) != 1 || markers[0].Evidence["during_turn"] != true {
			t.Fatalf("mid-turn markers = %#v, want one during-turn marker", markers)
		}
		if marker := liveRuntimeMarkerEvent(t, h, active); marker.TurnID != turnID {
			t.Fatalf("mid-turn marker turn = %q, want running turn %q", marker.TurnID, turnID)
		}

		release()
		if last := collectEvents(t, events); len(last) == 0 || last[len(last)-1].Type != acp.EventTypeDone {
			t.Fatalf("turn events = %#v, want the running turn to finish", last)
		}
		if effort := liveAgentMessageEffort(t, h, active, turnID); effort != "medium" {
			t.Fatalf("next-step provider message effort = %q, want the applied medium", effort)
		}
	})

	t.Run("Should keep the running turn's runtime for a provider that honors changes next turn", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, liveRuntimeNextTurnProvider, nil)
		events, turnID, release := startBlockedLivePrompt(t, h, active)
		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(mid-turn codex) error = %v", err)
		}
		if got := driver.configSnapshots(); len(got) != 1 || updated.ReasoningEffort != "medium" {
			t.Fatalf("codex configs = %#v info = %#v, want the change sent and configured", got, updated)
		}
		markers := transcriptMarkersOfKind(t, h.manager, active.ID, transcript.MarkerRuntimeChanged)
		if len(markers) != 1 || markers[0].Evidence["live_apply"] != string(acp.RuntimeLiveApplyNextTurn) {
			t.Fatalf("codex markers = %#v, want next_turn semantics", markers)
		}
		release()
		collectEvents(t, events)
		if effort := liveAgentMessageEffort(t, h, active, turnID); effort != "xhigh" {
			t.Fatalf("next-turn provider message effort = %q, want the running turn's xhigh", effort)
		}
	})

	t.Run("Should attribute a prompt waiting on a live apply to the applied runtime", func(t *testing.T) {
		t.Parallel()
		entered, unblock := make(chan struct{}), make(chan struct{})
		var once sync.Once
		blockMedium := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "medium" {
				once.Do(func() { close(entered) })
				<-unblock
			}
			return nil
		}
		h, _, active := newLiveRuntimeHarness(t, liveRuntimeNextTurnProvider, blockMedium)
		applied := make(chan error, 1)
		go func() {
			_, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
			applied <- err
		}()
		waitLiveApplyEntered(t, entered)
		h.driver.mu.Lock()
		h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
			events := make(chan acp.AgentEvent, 2)
			sessionID := active.Info().ACPSessionID
			events <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sessionID, TurnID: req.TurnID, Text: "after the change",
			}
			events <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: sessionID, TurnID: req.TurnID}
			close(events)
			return events, nil
		}
		h.driver.mu.Unlock()
		prompted := make(chan string, 1)
		go func() {
			events, err := h.manager.Prompt(t.Context(), active.ID, "admitted behind the live apply")
			if err != nil {
				t.Errorf("Prompt() error = %v", err)
				prompted <- ""
				return
			}
			collectEvents(t, events)
			prompted <- "done"
		}()
		var turnID string
		deadline := time.Now().Add(5 * time.Second)
		for turnID == "" && time.Now().Before(deadline) {
			turnID = active.CurrentTurnID()
			time.Sleep(time.Millisecond)
		}
		close(unblock)
		if err := <-applied; err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		if outcome := <-prompted; outcome != "done" || turnID == "" {
			t.Fatalf("prompt outcome = %q turn = %q, want a dispatched turn", outcome, turnID)
		}
		if effort := liveAgentMessageEffort(t, h, active, turnID); effort != "medium" {
			t.Fatalf("waiting prompt message effort = %q, want the applied medium", effort)
		}
		markers := transcriptMarkersOfKind(t, h.manager, active.ID, transcript.MarkerRuntimeChanged)
		if len(markers) != 1 || markers[0].Evidence["during_turn"] != false {
			t.Fatalf("markers = %#v, want no during-turn claim for an undispatched prompt", markers)
		}
	})

	t.Run("Should leave a canceled prompt waiting on a live apply", func(t *testing.T) {
		t.Parallel()
		entered, unblock := make(chan struct{}), make(chan struct{})
		var once sync.Once
		blockMedium := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "medium" {
				once.Do(func() { close(entered) })
				<-unblock
			}
			return nil
		}
		h, _, active := newLiveRuntimeHarness(t, runtimeProviderClaude, blockMedium)
		applied := make(chan error, 1)
		go func() {
			_, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
			applied <- err
		}()
		waitLiveApplyEntered(t, entered)
		process := active.processHandle()
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := h.manager.ensurePromptRuntime(canceled, active, nil, process)
		close(unblock)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("ensurePromptRuntime(canceled) error = %v, want context.Canceled", err)
		}
		if err := <-applied; err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		for range 32 { // The slot is free now; a canceled caller must still never take it.
			_, err := h.manager.ensurePromptRuntime(canceled, active, nil, process)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("ensurePromptRuntime(canceled, free slot) error = %v, want context.Canceled", err)
			}
		}
	})

	t.Run("Should defer removing an ACP option the provider cannot unset", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, nil)
		snapshot := active.runtimeBindingSnapshot()
		option := acp.SessionConfigOptionSelection{ID: "thinking", ValueID: "on"}
		selection := snapshot.selection
		selection.ACPOptions = []acp.SessionConfigOptionSelection{option}
		active.completeRuntimeTransition(snapshot.process, selection, RuntimeTransitionInitialBind, time.Now())

		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		removed := liveEffortSelection(active, "medium")
		removed.ACPOptions = nil
		updated, err = h.manager.SetRuntimeSelection(t.Context(), active.ID, removed, updated.RuntimeSelectionRevision)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(removal) error = %v", err)
		}
		if got := driver.configSnapshots(); len(got) != 1 || !hasACPOption(updated.ACPOptions, "thinking") {
			t.Fatalf("removal configs = %#v options = %#v, want it deferred with the option still effective",
				got, updated.ACPOptions)
		}
	})

	t.Run("Should reconfigure a reattached process after a release rejected the live commit", func(t *testing.T) {
		t.Parallel()
		var active *Session
		var detached *AgentProcess
		detachOnMedium := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "medium" {
				active.mu.Lock()
				detached, active.process = active.process, nil
				active.mu.Unlock()
			}
			return nil
		}
		h, driver, session := newLiveRuntimeHarness(t, runtimeProviderClaude, detachOnMedium)
		active = session
		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		active.mu.Lock()
		active.process = detached
		active.mu.Unlock()
		snapshot := active.runtimeBindingSnapshot()
		if updated.ReasoningEffort != "xhigh" || !snapshot.configUnverified || !runtimeControlsDrifted(&snapshot) {
			t.Fatalf("rejected commit info = %#v, want effective xhigh with a required reconfigure", updated)
		}
		// With no stored selection the effective runtime already matches, so only the
		// unverified config can make admission send this reconfigure.
		if _, err := h.manager.ClearRuntimeSelection(t.Context(), active.ID, 1); err != nil {
			t.Fatalf("ClearRuntimeSelection() error = %v", err)
		}
		events, err := h.manager.Prompt(t.Context(), active.ID, "dispatch on the reattached process")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		collectEvents(t, events)
		configs := driver.configSnapshots()
		if len(configs) != 2 || configs[1].ReasoningEffort != "xhigh" ||
			active.runtimeBindingSnapshot().configUnverified {
			t.Fatalf("configs = %#v, want admission to reconfigure the recorded runtime before dispatch", configs)
		}
	})

	t.Run("Should apply a selection saved under a provider alias", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, nil)
		selection := liveEffortSelection(active, "medium")
		selection.Provider = "claude-code"
		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, selection, 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(alias) error = %v", err)
		}
		if got := driver.configSnapshots(); len(got) != 1 || updated.ReasoningEffort != "medium" ||
			updated.SelectedRuntime == nil || updated.SelectedRuntime.Provider != runtimeProviderClaude {
			t.Fatalf("alias selection configs = %#v info = %#v, want a canonical live apply", got, updated)
		}
	})

	t.Run("Should keep a failed rollback unverified when a release detached the process", func(t *testing.T) {
		t.Parallel()
		var active *Session
		var detached *AgentProcess
		detachAndRefuse := func(acp.RuntimeConfig) error {
			active.mu.Lock()
			defer active.mu.Unlock()
			if active.process != nil {
				detached, active.process = active.process, nil
			}
			return errors.New("provider transport closed")
		}
		h, _, session := newLiveRuntimeHarness(t, runtimeProviderClaude, detachAndRefuse)
		active = session
		maxSelection := liveEffortSelection(active, "max")
		if _, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, maxSelection, 0); err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		active.mu.Lock()
		active.process = detached
		active.mu.Unlock()
		if !active.runtimeBindingSnapshot().configUnverified {
			t.Fatal("a failed rollback on a detached process lost its unverified mark")
		}
	})

	t.Run("Should reconfigure before dispatch after a failed rollback with a matching selection", func(t *testing.T) {
		t.Parallel()
		var rollbackFails atomic.Bool
		rollbackFails.Store(true)
		hook := func(config acp.RuntimeConfig) error {
			switch {
			case config.ReasoningEffort == "max":
				return &acp.NegotiationError{Code: acp.NegotiationCodeReasoningEffortUnsupported, Requested: "max"}
			case config.ReasoningEffort == "xhigh" && rollbackFails.CompareAndSwap(true, false):
				return errors.New("provider transport closed during rollback")
			}
			return nil
		}
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, hook)
		maxSelection := liveEffortSelection(active, "max")
		if _, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, maxSelection, 0); err != nil {
			t.Fatalf("SetRuntimeSelection(max) error = %v", err)
		}
		if !active.runtimeBindingSnapshot().configUnverified {
			t.Fatal("failed rollback did not mark the provider config unverified")
		}
		reselected, err := h.manager.SetRuntimeSelection(
			t.Context(), active.ID, liveEffortSelection(active, "xhigh"), 1,
		)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(original) error = %v", err)
		}
		configs := driver.configSnapshots()
		if len(configs) != 3 || configs[2].ReasoningEffort != "xhigh" || reselected.RuntimeFailure != "" ||
			active.runtimeBindingSnapshot().configUnverified {
			t.Fatalf("configs = %#v info = %#v, want a verified reapply of the matching selection", configs, reselected)
		}
	})

	t.Run("Should not attach a superseded apply's failure to a newer selection", func(t *testing.T) {
		t.Parallel()
		entered, unblock := make(chan struct{}), make(chan struct{})
		var once sync.Once
		blockAndRefuseMax := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "max" {
				once.Do(func() { close(entered) })
				<-unblock
				return &acp.NegotiationError{Code: acp.NegotiationCodeReasoningEffortUnsupported, Requested: "max"}
			}
			return nil
		}
		h, _, active := newLiveRuntimeHarness(t, runtimeProviderClaude, blockAndRefuseMax)
		first := make(chan error, 1)
		go func() {
			_, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "max"), 0)
			first <- err
		}()
		waitLiveApplyEntered(t, entered)
		second := make(chan *Info, 1)
		go func() {
			info, err := h.manager.SetRuntimeSelection(
				t.Context(), active.ID, RuntimeSelection{Provider: "codex", Model: "gpt-5"}, 1,
			)
			if err != nil {
				t.Errorf("SetRuntimeSelection(newer) error = %v", err)
			}
			second <- info
		}()
		deadline := time.Now().Add(time.Second)
		for active.Info().RuntimeSelectionRevision != 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		close(unblock)
		if err := <-first; err != nil {
			t.Fatalf("SetRuntimeSelection(superseded) error = %v", err)
		}
		if info := <-second; info == nil || info.RuntimeFailure != "" || active.Info().RuntimeFailure != "" {
			t.Fatalf("newer selection info = %#v, want no failure from the superseded apply", info)
		}
	})

	t.Run("Should keep the turn and the stored selection when the provider refuses mid-turn", func(t *testing.T) {
		t.Parallel()
		refusal := &acp.NegotiationError{Code: acp.NegotiationCodeReasoningEffortUnsupported, Requested: "max"}
		refuseMax := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "max" {
				return refusal
			}
			return nil
		}
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, refuseMax)
		process := active.processHandle()
		events, _, release := startBlockedLivePrompt(t, h, active)

		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "max"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(refused) error = %v, want persisted selection", err)
		}
		if updated.SelectedRuntime == nil || updated.SelectedRuntime.ReasoningEffort != "max" ||
			updated.ReasoningEffort != "xhigh" || !strings.Contains(updated.RuntimeFailure, `"max"`) ||
			updated.RuntimeStatus != RuntimeStatusReady || active.processHandle() != process || !active.IsPrompting() {
			t.Fatalf("refused info = %#v, want stored max, effective xhigh, failure, same running process", updated)
		}
		if got := driver.configSnapshots(); len(got) != 2 || got[1].ReasoningEffort != "xhigh" {
			t.Fatalf("refused configs = %#v, want apply then rollback", got)
		}
		release()
		if last := collectEvents(t, events); len(last) == 0 || last[len(last)-1].Type != acp.EventTypeDone {
			t.Fatalf("refused turn events = %#v, want completed turn", last)
		}

		if _, err := h.manager.Prompt(t.Context(), active.ID, "retry the stored selection"); !errors.Is(err, refusal) {
			t.Fatalf("Prompt(retry) error = %v, want the provider refusal", err)
		}
		if got := driver.configSnapshots(); len(got) < 3 || got[2].ReasoningEffort != "max" {
			t.Fatalf("next prompt configs = %#v, want the stored selection retried", got)
		}
	})

	t.Run("Should clear a refused live apply failure when a newer selection supersedes it", func(t *testing.T) {
		t.Parallel()
		refuseMax := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "max" {
				return &acp.NegotiationError{Code: acp.NegotiationCodeReasoningEffortUnsupported, Requested: "max"}
			}
			return nil
		}
		h, _, active := newLiveRuntimeHarness(t, runtimeProviderClaude, refuseMax)
		refused, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "max"), 0)
		if err != nil || refused.RuntimeFailure == "" {
			t.Fatalf("SetRuntimeSelection(max) = %#v, %v; want recorded refusal", refused, err)
		}
		deferred, err := h.manager.SetRuntimeSelection(
			t.Context(), active.ID, RuntimeSelection{Provider: "codex", Model: "gpt-5"}, 1,
		)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(provider change) error = %v", err)
		}
		if deferred.RuntimeFailure != "" || deferred.ReasoningEffort != "xhigh" {
			t.Fatalf("superseding selection info = %#v, want stale refusal cleared and effective unchanged", deferred)
		}
	})

	t.Run("Should clear an earlier refusal when a save confirms the current runtime", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, nil)
		active.mu.Lock()
		active.RuntimeFailure = "session: configure runtime: an earlier prompt was refused"
		active.mu.Unlock()
		updated, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "xhigh"), 0)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(matching) error = %v", err)
		}
		if got := driver.configSnapshots(); len(got) != 0 || updated.RuntimeFailure != "" {
			t.Fatalf("configs = %#v info = %#v, want no reconfigure and no stale failure", got, updated)
		}
		if meta := readMeta(t, active.MetaPath()); meta.RuntimeFailureValue() != "" {
			t.Fatalf("durable failure = %q, want it cleared", meta.RuntimeFailureValue())
		}
	})

	t.Run("Should defer a provider change to the next prompt", func(t *testing.T) {
		t.Parallel()
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, nil)
		before := active.Info()
		updated, err := h.manager.SetRuntimeSelection(
			t.Context(), active.ID, RuntimeSelection{Provider: "codex", Model: "gpt-5"}, 0,
		)
		if err != nil {
			t.Fatalf("SetRuntimeSelection(provider change) error = %v", err)
		}
		h.driver.mu.Lock()
		starts := len(h.driver.startCalls)
		h.driver.mu.Unlock()
		if len(driver.configSnapshots()) != 0 || starts != 1 || updated.Provider != before.Provider ||
			updated.ReasoningEffort != before.ReasoningEffort {
			t.Fatalf("provider change info = %#v starts=%d, want no live apply", updated, starts)
		}
	})

	t.Run("Should serialize a live apply ahead of prompt runtime admission", func(t *testing.T) {
		t.Parallel()
		entered, unblock := make(chan struct{}), make(chan struct{})
		var once sync.Once
		blockMedium := func(config acp.RuntimeConfig) error {
			if config.ReasoningEffort == "medium" {
				once.Do(func() { close(entered) })
				<-unblock
			}
			return nil
		}
		h, driver, active := newLiveRuntimeHarness(t, runtimeProviderClaude, blockMedium)
		applied := make(chan error, 1)
		go func() {
			_, err := h.manager.SetRuntimeSelection(t.Context(), active.ID, liveEffortSelection(active, "medium"), 0)
			applied <- err
		}()
		waitLiveApplyEntered(t, entered)
		prompted := make(chan error, 1)
		go func() {
			events, err := h.manager.Prompt(t.Context(), active.ID, "admitted after the live apply")
			if err == nil {
				collectEvents(t, events)
			}
			prompted <- err
		}()
		select {
		case err := <-prompted:
			t.Fatalf("Prompt() finished during the live apply: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		close(unblock)
		if err := <-applied; err != nil {
			t.Fatalf("SetRuntimeSelection() error = %v", err)
		}
		if err := <-prompted; err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		if got := driver.configSnapshots(); len(got) != 1 || active.Info().ReasoningEffort != "medium" {
			t.Fatalf("configs = %#v effort = %q, want one apply and no admission reapply", got,
				active.Info().ReasoningEffort)
		}
	})
}

// liveRuntimeNextTurnProvider is a custom provider: it takes the default next_turn semantics
// without depending on a native CLI being installed on the host.
const liveRuntimeNextTurnProvider = "acme-next-turn"

// newLiveRuntimeHarness binds a Claude session at xhigh whose provider reports applied efforts.
func newLiveRuntimeHarness(
	t *testing.T,
	providerID string,
	hook func(acp.RuntimeConfig) error,
) (*harness, *runtimeConfigRecordingDriver, *Session) {
	t.Helper()
	h := newHarness(t)
	driver := &runtimeConfigRecordingDriver{fakeDriver: h.driver}
	h.manager.driver = driver
	if providerID != runtimeProviderClaude {
		resolved, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		resolved.Config.Providers[providerID] = compozyconfig.ProviderConfig{Command: providerID + " --acp"}
		for index := range resolved.Agents {
			if resolved.Agents[index].Name == "coder" {
				resolved.Agents[index].Provider = providerID
				resolved.Agents[index].Model = ""
			}
		}
		h.resolver.upsert(&resolved)
	}
	active := createSession(t, h)
	t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
	snapshot := active.runtimeBindingSnapshot()
	selection := snapshot.selection
	selection.ReasoningEffort = "xhigh"
	efforts := []acp.SessionConfigOptionValue{{Value: "medium"}, {Value: "xhigh"}, {Value: "max"}}
	snapshot.process.setCaps(acp.Caps{ConfigOptions: []acp.SessionConfigOption{{
		ID: "effort", Category: "thought_level", Kind: acp.SessionConfigOptionKindSelect,
		CurrentValueID: "xhigh", Values: efforts,
	}}})
	active.completeRuntimeTransition(snapshot.process, selection, RuntimeTransitionInitialBind, time.Now())
	driver.configHook = func(process *AgentProcess, config acp.RuntimeConfig) error {
		if hook != nil {
			if err := hook(config); err != nil {
				return err
			}
		}
		caps := process.CapsSnapshot()
		caps.ConfigOptions[0].CurrentValueID = config.ReasoningEffort
		process.setCaps(caps)
		return nil
	}
	return h, driver, active
}

func liveEffortSelection(active *Session, effort string) RuntimeSelection {
	selection := active.runtimeBindingSnapshot().selection
	selection.ReasoningEffort = effort
	return selection
}

func startBlockedLivePrompt(
	t *testing.T,
	h *harness,
	active *Session,
) (<-chan acp.AgentEvent, string, func()) {
	t.Helper()
	started, release := make(chan string, 1), make(chan struct{})
	h.driver.mu.Lock()
	h.driver.promptHook = func(_ *fakeProcess, req acp.PromptRequest) (<-chan acp.AgentEvent, error) {
		started <- req.TurnID
		events := make(chan acp.AgentEvent)
		go func() {
			defer close(events)
			<-release
			sessionID := active.Info().ACPSessionID
			events <- acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, SessionID: sessionID, TurnID: req.TurnID, Text: "after the change",
			}
			events <- acp.AgentEvent{Type: acp.EventTypeDone, SessionID: sessionID, TurnID: req.TurnID}
		}()
		return events, nil
	}
	h.driver.mu.Unlock()
	events, err := h.manager.Prompt(t.Context(), active.ID, "long turn")
	if err != nil {
		t.Fatalf("Prompt() error = %v", err)
	}
	var turnID string
	select {
	case turnID = <-started:
	case <-time.After(time.Second):
		t.Fatal("driver prompt did not start")
	}
	var once sync.Once
	releaseOnce := func() { once.Do(func() { close(release) }) }
	t.Cleanup(releaseOnce)
	return events, turnID, releaseOnce
}

func waitLiveApplyEntered(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("live apply did not reach ConfigureRuntime")
	}
}

func liveAgentMessageEffort(t *testing.T, h *harness, active *Session, turnID string) string {
	t.Helper()
	if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
		t.Fatal(err)
	}
	events, err := h.manager.Events(t.Context(), active.ID, store.EventQuery{Type: acp.EventTypeAgentMessage})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.TurnID != turnID || !strings.Contains(event.Content, "after the change") {
			continue
		}
		var payload struct {
			PromptRuntime struct {
				ReasoningEffort string `json:"reasoning_effort"`
			} `json:"prompt_runtime"`
		}
		if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
			t.Fatal(err)
		}
		return payload.PromptRuntime.ReasoningEffort
	}
	t.Fatalf("agent message after the change not recorded for turn %q", turnID)
	return ""
}

func liveRuntimeMarkerEvent(t *testing.T, h *harness, active *Session) store.SessionEvent {
	t.Helper()
	events, err := h.manager.Events(t.Context(), active.ID, store.EventQuery{Type: eventspkg.TranscriptMarkerCreated})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(event.Content, transcript.MarkerRuntimeChanged) {
			return event
		}
	}
	t.Fatal("runtime changed marker event not recorded")
	return store.SessionEvent{}
}

type runtimeConfigRecordingDriver struct {
	*fakeDriver
	configMu       sync.Mutex
	configs        []acp.RuntimeConfig
	configErr      error
	configHook     func(*AgentProcess, acp.RuntimeConfig) error
	startupPrompts []string
}

func (d *runtimeConfigRecordingDriver) ReplacePendingStartupPrompt(
	_ *AgentProcess,
	prompt string,
	_ acp.StartupManifest,
) bool {
	d.configMu.Lock()
	defer d.configMu.Unlock()
	d.startupPrompts = append(d.startupPrompts, prompt)
	return true
}

func (d *runtimeConfigRecordingDriver) replacedStartupPrompts() []string {
	d.configMu.Lock()
	defer d.configMu.Unlock()
	return append([]string(nil), d.startupPrompts...)
}

func (d *runtimeConfigRecordingDriver) ConfigureRuntime(
	_ context.Context,
	process *AgentProcess,
	config acp.RuntimeConfig,
) error {
	d.configMu.Lock()
	defer d.configMu.Unlock()
	config.ACPOptions = acp.CloneSessionConfigOptionSelections(config.ACPOptions)
	d.configs = append(d.configs, config)
	if d.configHook != nil {
		return d.configHook(process, config)
	}
	return d.configErr
}

func (d *runtimeConfigRecordingDriver) configSnapshots() []acp.RuntimeConfig {
	d.configMu.Lock()
	defer d.configMu.Unlock()
	result := append([]acp.RuntimeConfig(nil), d.configs...)
	for index := range result {
		result[index].ACPOptions = acp.CloneSessionConfigOptionSelections(result[index].ACPOptions)
	}
	return result
}

type observedQuestionScan struct {
	*globaldb.GlobalDB
	empty chan struct{}
}

func (s *observedQuestionScan) NextRestartQuestion(ctx context.Context) (string, string, time.Time, error) {
	id, question, deadline, err := s.GlobalDB.NextRestartQuestion(ctx)
	if err == nil && question == "" {
		select {
		case s.empty <- struct{}{}:
		default:
		}
	}
	return id, question, deadline, err
}

func newOrphanResolutionHarness(
	t *testing.T,
	kind string,
	payload store.PendingInteractionPayload,
) (*harness, *Manager, *globaldb.GlobalDB, string) {
	t.Helper()
	return newScopedOrphanResolutionHarness(t, kind, payload, false)
}

// newScopedOrphanResolutionHarness orphans one interaction of a project session, or of a
// User-scope session (empty workspace in metadata and catalog) when userScope is set.
func newScopedOrphanResolutionHarness(
	t *testing.T,
	kind string,
	payload store.PendingInteractionPayload,
	userScope bool,
) (*harness, *Manager, *globaldb.GlobalDB, string) {
	t.Helper()

	ctx := testutil.Context(t)
	h := newHarness(t)
	cleanupTestManager(t, h.manager)
	catalog := openManagerInputQueueStore(t)
	registerManagerInputQueueWorkspace(t, catalog, h)
	var (
		target      *Session
		restartOpts []Option
	)
	if userScope {
		resolved, err := h.resolver.Resolve(ctx, h.workspaceID)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		resolved.ID, resolved.WorkspaceID, resolved.Scope = "", "", workspacepkg.ScopeUser
		restartOpts = append(restartOpts, WithWorkspaceResolver(
			&userLifecycleResolver{WorkspaceResolver: h.resolver, resolved: resolved},
		))
		// The owner records the User session and its creation witness in the shared catalog,
		// which Global ownership requires on restart.
		owner := newManagerWithHarness(t, h, append(restartOpts,
			WithSessionCatalog(catalog), WithEventLedger(catalog), WithSessionPromptAdmissionStore(catalog),
		)...)
		cleanupTestManager(t, owner)
		target, err = owner.Create(ctx, &CreateOpts{Scope: workspacepkg.ScopeUser, AgentName: "coder"})
		if err != nil {
			t.Fatalf("Create(User scope) error = %v", err)
		}
		if err := owner.Stop(ctx, target.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
	} else {
		target = createSession(t, h)
		if err := h.manager.Stop(ctx, target.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		registerManagerInputQueueSession(t, catalog, h, target)
	}
	if _, err := catalog.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
		InteractionID:     "interaction-orphan",
		SessionID:         target.ID,
		Kind:              kind,
		ProviderRequestID: "request-orphan",
		TurnID:            "turn-orphan",
		Title:             "Which path?",
		Payload:           payload,
		CreatedAt:         time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("CreatePendingInteraction() error = %v", err)
	}
	restarted := newManagerWithHarness(
		t,
		h,
		append(restartOpts, WithSessionCatalog(catalog), WithSessionInputQueueStore(catalog))...,
	)
	cleanupTestManager(t, restarted)
	if kind == store.PendingInteractionKindPermission {
		// Model a legacy row from a release that could orphan permission requests.
		if _, err := catalog.TransitionPendingInteraction(ctx, store.PendingInteractionTransition{
			InteractionID: "interaction-orphan", Status: store.PendingInteractionStatusOrphaned, At: restarted.now(),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := restarted.ApprovePermission(ctx, target.ID, acp.ApproveRequest{
			RequestID: "request-orphan", Decision: "allow-once",
		}); !errors.Is(err, ErrPendingPermissionCanceled) {
			t.Fatalf("legacy orphan approval = %v", err)
		}
		return h, restarted, catalog, target.ID
	}
	orphaned, err := restarted.RecoverPendingInteractions(ctx, target.ID)
	if err != nil {
		t.Fatalf("RecoverPendingInteractions() error = %v", err)
	}
	if orphaned != 1 {
		t.Fatalf("RecoverPendingInteractions() = %d, want 1", orphaned)
	}
	// The queue assertions inspect the committed answer before dispatch. Reopen the
	// fixture first, then hold selection just as boot does for a recovered session.
	if _, err := restarted.Resume(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	hold := restarted.claimRestartInput(target.ID)
	if hold == nil {
		t.Fatal("could not hold the answer queue")
	}
	t.Cleanup(func() { restarted.finishRestartInput(testutil.Context(t), target.ID, hold, false, false) })
	return h, restarted, catalog, target.ID
}

// assertOrphanContinuationOrigin proves an agent's orphan answer is queued as that agent's input, so a paused
// lineage holds it, it never resets the unattended counter, and a child it spawns is not human provenance.
func assertOrphanContinuationOrigin(t *testing.T, queueStore store.SessionInputQueueStore, sessionID, actorID string) {
	t.Helper()
	entries, err := queueStore.ListPendingSessionInputs(testutil.Context(t), sessionID)
	if err != nil {
		t.Fatalf("ListPendingSessionInputs() error = %v", err)
	}
	if len(entries) != 1 || entries[0].OriginClass != store.SessionInputOriginClassAgent ||
		entries[0].OriginSessionID != actorID || entries[0].HumanIngress {
		t.Fatalf("orphan continuation = %+v, want agent input from %s", entries, actorID)
	}
}

func assertOrphanResolutionQueue(
	t *testing.T,
	queueStore store.SessionInputQueueStore,
	sessionID string,
	wantText string,
) {
	t.Helper()

	entries, err := queueStore.ListPendingSessionInputs(testutil.Context(t), sessionID)
	if err != nil {
		t.Fatalf("ListPendingSessionInputs() error = %v", err)
	}
	if len(entries) != 1 || !strings.Contains(entries[0].Text, wantText) {
		t.Fatalf("queued orphan resolution = %#v, want one entry containing %q", entries, wantText)
	}
}

type recordingSessionCatalog struct {
	listErr         error
	mu              sync.Mutex
	sessions        map[string]store.SessionInfo
	registerHook    func(context.Context, *store.SessionInfo) error
	updateErr       error
	updateHook      func(store.SessionStateUpdate) error
	deleteErr       error
	deleteHook      func(context.Context, string) error
	attachErr       error
	archiveReadHook func()
	strictUpdates   bool
}

func newRecordingSessionCatalog() *recordingSessionCatalog {
	return &recordingSessionCatalog{sessions: make(map[string]store.SessionInfo)}
}

func (c *recordingSessionCatalog) RegisterSession(ctx context.Context, sessionInput *store.SessionInfo) error {
	session := *sessionInput

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.registerHook != nil {
		if err := c.registerHook(ctx, &(session)); err != nil {
			return err
		}
	}
	c.sessions[session.ID] = session
	return nil
}

func (c *recordingSessionCatalog) UpdateSessionState(_ context.Context, update store.SessionStateUpdate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.updateHook != nil {
		if err := c.updateHook(update); err != nil {
			return err
		}
	}
	if c.updateErr != nil {
		return c.updateErr
	}
	current, ok := c.sessions[update.ID]
	if c.strictUpdates && !ok {
		return errRecordingCatalogMissingSession
	}
	current.State = update.State
	current.ACPSessionID = update.ACPSessionID
	if update.RuntimeSet {
		current.Provider = update.Provider
		current.Model = update.Model
		current.ReasoningEffort = update.ReasoningEffort
		current.Speed = update.Speed
		current.SpeedResolution = speedpkg.CloneResolution(update.SpeedResolution)
		current.RuntimeStatus = update.RuntimeStatus
		current.RuntimeTransition = update.RuntimeTransition
		current.RuntimeFailure = update.RuntimeFailure
	}
	if update.SelectedRuntimeSet {
		current.SelectedRuntime = store.CloneSessionRuntimeSelection(update.SelectedRuntime)
		current.RuntimeSelectionRevision = update.RuntimeSelectionRevision
	}
	if update.StopReasonSet {
		current.StopReason = store.StopReason("")
		if update.StopReason != nil {
			current.StopReason = store.StopReason(*update.StopReason)
		}
		current.StopDetail = update.StopDetail
	}
	if update.FailureSet {
		current.Failure = store.CloneSessionFailure(update.Failure)
	}
	if update.AttentionTransition {
		attention := current.AttentionSnapshot()
		attention.AttentionRevision++
		changedAt := update.UpdatedAt.UTC()
		attention.AttentionChangedAt = &changedAt
		current.Attention = &attention
	}
	current.Liveness = store.CloneSessionLivenessMeta(update.Liveness)
	current.UpdatedAt = update.UpdatedAt
	c.sessions[update.ID] = current
	return nil
}

func (c *recordingSessionCatalog) DeleteSession(ctx context.Context, id string) error {
	if c.deleteHook != nil {
		if err := c.deleteHook(ctx, id); err != nil {
			return err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.deleteErr != nil {
		return c.deleteErr
	}
	if _, ok := c.sessions[id]; !ok {
		return store.ErrSessionNotFound
	}
	delete(c.sessions, id)
	return nil
}

func (c *recordingSessionCatalog) SessionArchivedAt(
	_ context.Context,
	workspaceID string,
	sessionID string,
) (*time.Time, error) {
	if c.archiveReadHook != nil {
		c.archiveReadHook()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.sessions[sessionID]
	if !ok || current.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("%w: %s", store.ErrSessionNotFound, sessionID)
	}
	return cloneTimePointer(current.ArchivedAt), nil
}

func (c *recordingSessionCatalog) SetSessionArchived(
	_ context.Context,
	workspaceID string,
	sessionID string,
	archived bool,
) (store.SessionInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.sessions[sessionID]
	if !ok || current.WorkspaceID != workspaceID {
		return store.SessionInfo{}, fmt.Errorf("%w: %s", store.ErrSessionNotFound, sessionID)
	}
	if archived && current.State != string(StateStopped) {
		return store.SessionInfo{}, fmt.Errorf("%w: %s", store.ErrSessionArchiveRequiresStopped, sessionID)
	}
	if archived == (current.ArchivedAt != nil) {
		return current, nil
	}
	if archived {
		now := time.Now().UTC()
		current.ArchivedAt = &now
	} else {
		current.ArchivedAt = nil
	}
	c.sessions[sessionID] = current
	return current, nil
}
func (c *recordingSessionCatalog) ListSessions(
	_ context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listErr != nil {
		return nil, c.listErr
	}
	out := make([]store.SessionInfo, 0, len(c.sessions))
	for id := range c.sessions {
		if query.WorkspaceID != "" && c.sessions[id].WorkspaceID != query.WorkspaceID {
			continue
		}
		out = append(out, c.sessions[id])
	}
	return out, nil
}

func (c *recordingSessionCatalog) SessionInstanceID(_ context.Context, sessionID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.sessions[sessionID]
	if !ok {
		return "", fmt.Errorf("%w: %s", store.ErrSessionNotFound, sessionID)
	}
	return current.InstanceID, nil
}

func (c *recordingSessionCatalog) AttachSession(
	_ context.Context,
	req store.SessionAttachRequest,
) (store.SessionAttach, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.attachErr != nil {
		return store.SessionAttach{}, c.attachErr
	}
	normalized := req.Normalize()
	current, ok := c.sessions[normalized.SessionID]
	if !ok {
		return store.SessionAttach{}, store.ErrSessionNotFound
	}
	if current.State != string(StateActive) {
		return store.SessionAttach{}, store.ErrSessionNotAttachable
	}
	attachExpiresAt := current.AttachExpiresAtValue()
	if current.AttachedToValue() != "" && attachExpiresAt != nil && attachExpiresAt.After(normalized.Now) {
		return store.SessionAttach{}, store.ErrSessionAttachLocked
	}
	expiresAt := normalized.Now.Add(normalized.TTL).UTC()
	current.SetAttach(normalized.AttachedTo, &expiresAt)
	current.UpdatedAt = normalized.Now
	c.sessions[normalized.SessionID] = current
	return store.SessionAttach{
		SessionID:       normalized.SessionID,
		AttachedTo:      normalized.AttachedTo,
		AttachedAt:      normalized.Now,
		AttachExpiresAt: expiresAt,
	}, nil
}

func (c *recordingSessionCatalog) ReconcileSessions(
	_ context.Context,
	sessions []store.SessionInfo,
) (store.ReconcileResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	indexed := make([]string, 0, len(sessions))
	for index := range sessions {
		session := &sessions[index]
		c.sessions[session.ID] = *session
		indexed = append(indexed, session.ID)
	}
	return store.ReconcileResult{Indexed: indexed}, nil
}

func (c *recordingSessionCatalog) get(id string) (store.SessionInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	session, ok := c.sessions[id]
	return session, ok
}

func (c *recordingSessionCatalog) setUpdateErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.updateErr = err
}

func (c *recordingSessionCatalog) setAttachErr(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.attachErr = err
}

func (c *recordingSessionCatalog) requireExistingUpdates() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.strictUpdates = true
}

func assertStartupFailureMeta(t *testing.T, meta *store.SessionMeta) {
	t.Helper()

	if meta.State != string(StateStopped) {
		t.Fatalf("failed meta state = %q, want %q", meta.State, StateStopped)
	}
	if meta.Failure == nil {
		t.Fatal("failed meta failure = nil, want startup failure")
	}
	if got, want := meta.Failure.Kind, store.FailureStartup; got != want {
		t.Fatalf("failed meta failure kind = %q, want %q", got, want)
	}
}

func assertStartupFailureCatalog(t *testing.T, info *store.SessionInfo) {
	t.Helper()

	if info.State != string(StateStopped) {
		t.Fatalf("failed catalog state = %q, want %q", info.State, StateStopped)
	}
	if info.Failure == nil {
		t.Fatal("failed catalog failure = nil, want startup failure")
	}
	if got, want := info.Failure.Kind, store.FailureStartup; got != want {
		t.Fatalf("failed catalog failure kind = %q, want %q", got, want)
	}
}

func assertRestoredResumeMeta(t *testing.T, after, before *store.SessionMeta) {
	t.Helper()

	if after.State != before.State {
		t.Fatalf("restored meta state = %q, want %q", after.State, before.State)
	}
	if derefString(after.ACPSessionID) != derefString(before.ACPSessionID) {
		t.Fatalf(
			"restored meta acp session id = %q, want %q",
			derefString(after.ACPSessionID),
			derefString(before.ACPSessionID),
		)
	}
	if sessionMetaStopReason(after) != sessionMetaStopReason(before) {
		t.Fatalf(
			"restored meta stop reason = %q, want %q",
			sessionMetaStopReason(after),
			sessionMetaStopReason(before),
		)
	}
	assertSameSessionFailure(t, after.Failure, before.Failure, "restored meta")
}

func assertRestoredResumeCatalog(t *testing.T, after, before *store.SessionInfo) {
	t.Helper()

	if after.State != before.State {
		t.Fatalf("restored catalog state = %q, want %q", after.State, before.State)
	}
	if derefString(after.ACPSessionID) != derefString(before.ACPSessionID) {
		t.Fatalf(
			"restored catalog acp session id = %q, want %q",
			derefString(after.ACPSessionID),
			derefString(before.ACPSessionID),
		)
	}
	if after.StopReason != before.StopReason {
		t.Fatalf("restored catalog stop reason = %q, want %q", after.StopReason, before.StopReason)
	}
	if after.StopDetail != before.StopDetail {
		t.Fatalf("restored catalog stop detail = %q, want %q", after.StopDetail, before.StopDetail)
	}
	assertSameSessionFailure(t, after.Failure, before.Failure, "restored catalog")
}

func assertSameSessionFailure(
	t *testing.T,
	after *store.SessionFailure,
	before *store.SessionFailure,
	label string,
) {
	t.Helper()

	if before == nil || after == nil {
		if before != after {
			t.Fatalf("%s failure = %#v, want %#v", label, after, before)
		}
		return
	}
	if after.Kind != before.Kind {
		t.Fatalf("%s failure kind = %q, want %q", label, after.Kind, before.Kind)
	}
	if after.Summary != before.Summary {
		t.Fatalf("%s failure summary = %q, want %q", label, after.Summary, before.Summary)
	}
}

func TestPromptRuntimePiStartupRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should clear unavailable tools when a non-Pi replacement commits", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		active.mu.Lock()
		active.nativeToolsUnavailable = true
		active.mu.Unlock()
		plan, err := h.manager.preparePromptRuntimePlan(t.Context(), active,
			RuntimeSelection{Provider: "codex", Model: "gpt-6.1-sol"})
		if err != nil {
			t.Fatal(err)
		}
		snapshot := active.runtimeBindingSnapshot()
		if _, err := h.manager.replacePromptRuntime(t.Context(), active, &snapshot, plan); err != nil {
			t.Fatal(err)
		}
		if active.NativeToolsUnavailable() {
			t.Fatal("non-Pi runtime retained failed Pi availability")
		}
	})

	t.Run("Should preserve Pi guidance after bridge materialization fails", func(t *testing.T) {
		t.Parallel()
		h := newHostedMCPHarness(t)
		active := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		plan, err := h.manager.preparePromptRuntimePlan(t.Context(), active,
			RuntimeSelection{Provider: "pi", Model: "test-model"})
		if err != nil {
			t.Fatal(err)
		}
		// A custom command can resemble Claude while the provider still owns a Pi harness.
		plan.runtime.agent.Command = "claude-agent-acp"
		plan.runtime.mcpServers = []compozyconfig.MCPServer{{Command: "unused-test-command"}}
		// Block materialization at its filesystem boundary.
		if err := os.WriteFile(
			filepath.Join(active.sessionDir, "provider-runtime"),
			[]byte("blocked"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		opts, err := h.manager.prepareSessionLaunch(t.Context(), &plan.spec, active, &plan.runtime, nil)
		if err != nil {
			t.Fatal(err)
		}
		prompt, _, err := opts.FinalizeStartup(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !active.NativeToolsUnavailable() || active.AgentDefinition().Prompt != prompt {
			t.Fatal("Pi finalizer did not commit unavailable-tool guidance")
		}
	})

	// Invariant: a removed definition cannot make Pi wrap accepted startup guidance on each idle reload.
	t.Run("Should preserve accepted Pi guidance when its definition disappears", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, WithPromptAssembler(startupPromptAssemblerFunc(
			func(_ context.Context, _ StartupPromptContext, agent compozyconfig.AgentDef, _ *workspacepkg.ResolvedWorkspace) (string, error) {
				return agent.Prompt + "\nFresh Pi guidance.", nil
			},
		)))
		parent := createSession(t, h)
		t.Cleanup(func() { reportSessionStop(t, h, parent.ID) })
		active, err := h.manager.Create(t.Context(), &CreateOpts{
			AgentName: "coder", Workspace: h.workspaceID, Provider: "pi", Model: "test-model",
			Lineage: &store.SessionLineage{ParentSessionID: parent.ID, RootSessionID: parent.ID,
				SpawnDepth: 1, Kind: store.LineageKindProvenance},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		selection := active.runtimeBindingSnapshot().selection
		plan, err := h.manager.preparePromptRuntimePlan(t.Context(), active, selection)
		if err != nil {
			t.Fatal(err)
		}
		start := acp.StartOpts{Command: "pi-acp", Cwd: t.TempDir()}
		opts := h.manager.preparePiBridgeStartup(&plan.spec, active, &plan.runtime, start)
		accepted, _, err := opts.FinalizeStartup(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		active.mu.RLock()
		progress := active.supervisionProgressAt
		active.mu.RUnlock()
		if err := h.manager.releaseIdleRuntime(t.Context(), active, progress); err != nil {
			t.Fatal(err)
		}
		if active.Info().RuntimeStatus != RuntimeStatusUnbound {
			t.Fatal("child was not idle-released")
		}
		resolved, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		resolved.Agents = nil
		h.resolver.upsert(&resolved)
		for range 3 {
			plan, err := h.manager.preparePromptRuntimePlan(t.Context(), active, selection)
			if err != nil {
				t.Fatal(err)
			}
			opts := h.manager.preparePiBridgeStartup(&plan.spec, active, &plan.runtime, start)
			prompt, _, err := opts.FinalizeStartup(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if prompt != accepted || active.AgentDefinition().Prompt != accepted {
				t.Fatalf("Pi reload duplicated accepted guidance: %q, want %q", prompt, accepted)
			}
		}
	})

	t.Run("Should rebuild from authored instructions on every Pi recovery", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		const overlay = "Focus only on tests."
		active, err := h.manager.Create(t.Context(), new(CreateOpts{
			AgentName: "coder", Name: "session", Workspace: h.workspaceID, PromptOverlay: overlay,
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { reportSessionStop(t, h, active.ID) })
		original := active.AgentDefinition()
		for attempt := range 3 {
			prior := active.AgentDefinition()
			prior.Prompt = original.Prompt + "\nPreviously assembled native tool instructions."
			active.setAgentDefinition(prior, acp.OpaqueStartupManifest(prior.Prompt, false))
			plan, err := h.manager.preparePromptRuntimePlan(
				t.Context(),
				active,
				RuntimeSelection{Provider: "pi", Model: "test-model"},
			)
			if err != nil {
				t.Fatal(err)
			}
			startOpts := acp.StartOpts{Command: "pi-acp", Cwd: t.TempDir()}
			if attempt > 0 {
				startOpts.MCPServers = []compozyconfig.MCPServer{{Command: "unused-test-command"}}
			}
			opts := h.manager.preparePiBridgeStartup(&plan.spec, active, &plan.runtime, startOpts)
			if attempt > 0 {
				config := readProviderJSON[piBridgeConfig](t, envValue(opts.Env, piBridgeConfigEnv))
				status := piBridgeStatus{Nonce: config.Nonce, Code: "pi_native_tools_connection_failed"}
				if attempt == 2 {
					status.Code, status.Count = "ready", 4
				}
				if err := writeProviderJSON(config.Status, status); err != nil {
					t.Fatal(err)
				}
			}
			prompt, _, err := opts.FinalizeStartup(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if active.AgentDefinition().Prompt != prompt {
				t.Fatal("stored session definition differs from finalized guidance")
			}
			if !strings.HasPrefix(prompt, original.Prompt) || strings.Count(prompt, overlay) != 1 ||
				strings.Contains(prompt, "Previously assembled") || active.NativeToolsUnavailable() != (attempt != 2) {
				t.Fatalf("recovery retained stale guidance: %q", prompt)
			}
		}
	})
}

func TestQuestionnairePendingAttention(t *testing.T) {
	t.Parallel()
	t.Run("Should retain nonblocking questions without waiting for operator input", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		request := toolspkg.ClarifyPending{
			RequestID: "nonblocking-question", SessionID: target.ID, WorkspaceID: h.workspaceID,
			AgentName: target.Info().AgentName, Question: "Choose", Mode: toolspkg.ClarifyModeNonblocking,
			Description: "Context", Choices: []string{"A", "B"}, ChoiceDescriptions: []string{"First", "Second"},
			Recommended: new(0), ChoicesOnly: true, AskedAt: h.manager.now(),
		}
		if err := h.manager.PublishClarifyEvent(
			t.Context(),
			toolspkg.ClarifyEvent{Status: toolspkg.ClarifyStatusPending, Request: request, At: request.AskedAt},
		); err != nil {
			t.Fatal(err)
		}
		info := target.Info()
		if info.PendingClarifyCount != 0 || len(info.PendingInteractions) != 1 {
			t.Fatalf("attention = %#v", info)
		}
		payload := info.PendingInteractions[0].Payload
		if payload.Mode != request.Mode || payload.Description != "Context" || !payload.ChoicesOnly ||
			payload.Recommended == nil ||
			*payload.Recommended != 0 ||
			len(payload.ChoiceDescriptions) != 2 {
			t.Fatalf("payload = %#v", payload)
		}
	})
}

func TestQuestionnaireOrphanResolution(t *testing.T) {
	t.Parallel()
	for _, cancel := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should retain canonical orphan outcome when canceled is %t", cancel), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			catalog := openManagerInputQueueStore(t)
			registerManagerInputQueueWorkspace(t, catalog, h)
			h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog), WithSessionInputQueueStore(catalog))
			cleanupTestManager(t, h.manager)
			target := createSession(t, h)
			request := toolspkg.ClarifyPending{
				RequestID:   "orphan-batch",
				SessionID:   target.ID,
				WorkspaceID: h.workspaceID,
				AgentName:   target.Info().AgentName,
				Question:    "Question",
				Mode:        toolspkg.ClarifyModeNonblocking,
				AskedAt:     h.manager.now(),
			}
			prefix := strings.Repeat("x", 120)
			for range 20 {
				request.Questions = append(
					request.Questions,
					toolspkg.ClarifyItem{
						Question:           "Question",
						Description:        strings.Repeat("Context ", 100),
						Choices:            []string{prefix + "-staging", prefix + "-production"},
						ChoiceDescriptions: []string{"First", "Second"},
					},
				)
			}
			ctx := t.Context()
			if err := h.manager.PublishClarifyEvent(
				ctx,
				toolspkg.ClarifyEvent{Status: toolspkg.ClarifyStatusPending, Request: request, At: request.AskedAt},
			); err != nil {
				t.Fatal(err)
			}
			interaction := target.Info().PendingInteractions[0]
			if _, err := h.manager.transitionPendingInteraction(
				ctx,
				target.ID,
				store.PendingInteractionTransition{
					InteractionID: interaction.InteractionID,
					Status:        store.PendingInteractionStatusOrphaned,
					At:            h.manager.now(),
				},
			); err != nil {
				t.Fatal(err)
			}
			manager := h.manager
			var live <-chan store.SessionEvent
			if cancel {
				manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog), WithSessionInputQueueStore(catalog))
				cleanupTestManager(t, manager)
				if _, loaded := manager.Get(target.ID); loaded {
					t.Fatal("orphaned session already loaded")
				}
				stream, unsubscribe, err := manager.SubscribeSessionEvents(ctx, target.ID, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer unsubscribe()
				live = stream
			}
			submitted := toolspkg.ClarifyAnswerRequest{Cancel: cancel}
			if !cancel {
				for range 20 {
					submitted.Answers = append(
						submitted.Answers,
						toolspkg.ClarifyItemAnswerRequest{Text: strings.Repeat("Original answer ", 40)},
					)
				}
				submitted.Answers[0].Text = strings.Repeat("Long response ", 700)
				submitted.Answers[1] = toolspkg.ClarifyItemAnswerRequest{ChoiceIndex: new(1)}
			}
			scope := toolspkg.Scope{
				SessionID:   target.ID,
				WorkspaceID: h.workspaceID,
				AgentName:   target.Info().AgentName,
				Operator:    true,
			}
			var release func()
			if !cancel {
				hold := manager.claimRestartInput(target.ID)
				if hold == nil {
					t.Fatal("could not hold questionnaire input")
				}
				release = sync.OnceFunc(
					func() { manager.finishRestartInput(testutil.Context(t), target.ID, hold, false, false) },
				)
				t.Cleanup(release)
			}
			first, err := manager.ResolveOrphanedClarification(ctx, scope, request.RequestID, submitted)
			if err != nil {
				t.Fatal(err)
			}
			if cancel {
				if !first.Canceled {
					t.Fatalf("result = %#v", first)
				}
			} else if len(first.Answers) != 20 || first.Answers[0].Text != strings.TrimSpace(submitted.Answers[0].Text) {
				t.Fatalf("winner = %#v", first)
			}
			if !cancel {
				for i := range submitted.Answers {
					submitted.Answers[i] = toolspkg.ClarifyItemAnswerRequest{Text: "Losing retry"}
				}
			}
			retry, err := manager.ResolveOrphanedClarification(ctx, scope, request.RequestID, submitted)
			if err != nil {
				t.Fatal(err)
			}
			if cancel && !retry.Canceled {
				t.Fatalf("retry = %#v", retry)
			}
			queued, queueErr := catalog.ListPendingSessionInputs(ctx, target.ID)
			if queueErr != nil {
				t.Fatal(queueErr)
			}
			if cancel {
				select {
				case event := <-live:
					if event.ID != request.RequestID+"-canceled" || event.Type != EventTypeClarify {
						t.Fatalf("unexpected live cancellation: %#v", event)
					}
				case <-testutil.Context(t).Done():
					t.Fatal("unloaded session did not broadcast its cancellation")
				}
				select {
				case duplicate := <-live:
					t.Fatalf("retry published another event: %#v", duplicate)
				default:
				}
				if len(queued) != 0 {
					t.Fatalf("cancellation queued input: %#v", queued)
				}
				events, eventErr := manager.Events(ctx, target.ID, store.EventQuery{Type: EventTypeClarify})
				if eventErr != nil {
					t.Fatal(eventErr)
				}
				canceled := 0
				for _, event := range events {
					if event.ID == request.RequestID+"-canceled" {
						canceled++
					}
				}
				if canceled != 1 {
					t.Fatalf("canceled event count = %d", canceled)
				}
			} else {
				if len(queued) != 1 {
					t.Fatalf("queued inputs = %#v", queued)
				}
				fullResolution := first.Resolution(request.AsQuestion())
				if first.ResolvedAnswer != fullResolution || retry.ResolvedAnswer != fullResolution {
					t.Fatal("the answer response used the abbreviated display resolution")
				}
				expected := "Questionnaire responses\n" + fullResolution
				if queued[0].Text != expected {
					t.Fatal("ordered continuation was truncated or changed")
				}
			}

			if !cancel && (len(retry.Answers) != 20 || retry.Answers[0].Text != first.Answers[0].Text) {
				t.Fatalf("retry changed winner: %#v", retry)
			}
			if !cancel {
				release()
				waitForCondition(
					t,
					"one answer on the idle session",
					func() bool { return len(managerPromptCalls(h)) >= 1 },
				)
				if err := manager.WaitForPromptDrains(ctx); err != nil {
					t.Fatal(err)
				}
				if calls := managerPromptCalls(
					h,
				); len(calls) != 1 ||
					!strings.Contains(calls[0].Message, queued[0].Text) {
					t.Fatalf("questionnaire deliveries = %d", len(calls))
				}
			}
		})
	}
}

func TestQuestionnaireActiveContinuation(t *testing.T) {
	t.Parallel()
	t.Run("Should queue full native answers while the originating run remains active", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		catalog := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, catalog, h)
		h.manager = newManagerWithHarness(t, h, WithSessionCatalog(catalog), WithSessionInputQueueStore(catalog))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		source := make(chan acp.AgentEvent, 1)
		h.driver.promptHook = func(*fakeProcess, acp.PromptRequest) (<-chan acp.AgentEvent, error) { return source, nil }
		ctx := t.Context()
		output, err := h.manager.Prompt(ctx, target.ID, "Work while I answer")
		if err != nil {
			t.Fatal(err)
		}
		run, err := h.manager.ActivePromptRun(ctx, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			h.driver.mu.Lock()
			h.driver.promptHook = nil
			h.driver.mu.Unlock()
			source <- acp.AgentEvent{Type: acp.EventTypeDone, TurnID: run.TurnID, PromptStopReason: acp.PromptStopReasonEndTurn}
			close(source)
			drainPromptEvents(t, output)
		}()
		request := toolspkg.ClarifyPending{
			RequestID:   "active-question",
			SessionID:   target.ID,
			WorkspaceID: h.workspaceID,
			AgentName:   target.Info().AgentName,
			Question:    "Details?",
			Mode:        toolspkg.ClarifyModeNonblocking,
			AskedAt:     h.manager.now(),
		}
		if err := h.manager.PublishClarifyEvent(
			ctx,
			toolspkg.ClarifyEvent{Status: toolspkg.ClarifyStatusPending, Request: request, At: request.AskedAt},
		); err != nil {
			t.Fatal(err)
		}
		if target.Info().PendingClarifyCount != 0 {
			t.Fatal("nonblocking request changed waiting count")
		}
		target.mu.RLock()
		waitingOnAgent := target.turnAwaitsAgentLocked()
		target.mu.RUnlock()
		if !waitingOnAgent {
			t.Fatal("nonblocking request suppressed active agent work")
		}
		answer := toolspkg.ClarifyAnswer{Text: strings.Repeat("Full answer ", 100)}
		wake, err := h.manager.PublishClarifyAnswer(
			ctx,
			toolspkg.ClarifyEvent{
				Status:  toolspkg.ClarifyStatusResolved,
				Request: request,
				Answer:  &answer,
				At:      h.manager.now(),
			},
			toolspkg.Scope{RunID: run.RunID, Generation: run.Generation},
			nil,
		)
		if err != nil || wake == nil {
			t.Fatalf("wake=%v error=%v", wake != nil, err)
		}
		wake()
		queued, err := catalog.ListPendingSessionInputs(ctx, target.ID)
		if err != nil || len(queued) != 1 || queued[0].Text != "Details?\nResponse: "+strings.TrimSpace(answer.Text) {
			t.Fatalf("queue=%#v error=%v", queued, err)
		}
	})
}
