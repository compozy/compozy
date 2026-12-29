package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
)

func TestSessionStateTransitions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	session := &Session{
		ID:        "sess-1",
		AgentName: "coder",
		Workspace: t.TempDir(),
		State:     StateStarting,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := session.activate(now.Add(time.Second), false); err != nil {
		t.Fatalf("activate() error = %v", err)
	}
	if got := session.Info().State; got != StateActive {
		t.Fatalf("activate() state = %q, want %q", got, StateActive)
	}

	if err := session.beginStopping(now.Add(2 * time.Second)); err != nil {
		t.Fatalf("beginStopping() error = %v", err)
	}
	if got := session.Info().State; got != StateStopping {
		t.Fatalf("beginStopping() state = %q, want %q", got, StateStopping)
	}

	if err := session.markStopped(now.Add(3 * time.Second)); err != nil {
		t.Fatalf("markStopped() error = %v", err)
	}
	info := session.Info()
	if info.State != StateStopped {
		t.Fatalf("markStopped() state = %q, want %q", info.State, StateStopped)
	}
	if !info.UpdatedAt.Equal(now.Add(3 * time.Second)) {
		t.Fatalf("UpdatedAt = %s, want %s", info.UpdatedAt, now.Add(3*time.Second))
	}
}

func TestSessionInvalidTransitionRejected(t *testing.T) {
	t.Parallel()

	session := &Session{
		ID:        "sess-1",
		AgentName: "coder",
		Workspace: t.TempDir(),
		State:     StateStopped,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	err := session.activate(time.Now().UTC(), false)
	if err == nil {
		t.Fatal("activate() error = nil, want non-nil")
	}
	if !errors.Is(err, ErrInvalidStateTransition) {
		t.Fatalf("activate() error = %v, want ErrInvalidStateTransition", err)
	}
}

func TestSessionInfoCopiesCapabilities(t *testing.T) {
	t.Parallel()

	t.Run("Should persist speed and permissions from one capability snapshot", func(t *testing.T) {
		t.Parallel()
		reads := 0
		session := &Session{
			Speed:           speedpkg.SpeedFast,
			SpeedResolution: &speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied},
			process: NewAgentProcess(AgentProcessOptions{CapsSnapshot: func() acp.Caps {
				reads++
				if reads > 1 {
					return acp.Caps{}
				}
				return acp.Caps{
					SpeedResolution: &speedpkg.Resolution{
						Requested: speedpkg.SpeedFast,
						Status:    speedpkg.ResolutionRejected,
					},
					PermissionModeDegraded: true,
				}
			}}),
		}
		meta := session.Meta()
		if reads != 1 || meta.SpeedResolution == nil || meta.SpeedResolution.Status != speedpkg.ResolutionRejected ||
			!meta.PermissionModeDegraded {
			t.Fatalf("reads = %d, speed = %+v, degraded = %t", reads, meta.SpeedResolution, meta.PermissionModeDegraded)
		}
		meta = session.Meta()
		if reads != 2 || meta.SpeedResolution != nil || meta.PermissionModeDegraded {
			t.Fatalf("reads = %d, speed = %+v, degraded = %t", reads, meta.SpeedResolution, meta.PermissionModeDegraded)
		}
	})

	t.Run("Should report provider runtime changes without losing requested intent", func(t *testing.T) {
		t.Parallel()
		applied := &speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied}
		session := &Session{
			Provider:        "claude",
			ReasoningEffort: "max",
			Speed:           speedpkg.SpeedFast,
			SpeedResolution: applied,
		}
		proc := NewAgentProcess(AgentProcessOptions{PID: 42, Caps: acp.Caps{SpeedResolution: applied}})
		session.updateFromProcessLocked(proc, time.Now(), false)
		proc.setCaps(acp.Caps{
			SpeedResolution: &speedpkg.Resolution{
				Requested: speedpkg.SpeedFast,
				Status:    speedpkg.ResolutionRejected,
				Reason:    speedpkg.ReasonProviderRejected,
			},
			ConfigOptions: []acp.SessionConfigOption{
				{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "high"},
				{
					ID:             "fast",
					Category:       "model_config",
					Kind:           acp.SessionConfigOptionKindSelect,
					CurrentValueID: "off",
					Values:         []acp.SessionConfigOptionValue{{Value: "off"}, {Value: "on"}},
				},
			},
		})
		info := session.Info()
		effective := info.EffectiveRuntime()
		if effective.Speed != speedpkg.SpeedNormal || effective.ReasoningEffort != "high" ||
			info.SpeedResolution.Status != speedpkg.ResolutionRejected {
			t.Fatalf(
				"effective runtime = %s/%s/%#v, want normal/high/rejected",
				effective.Speed,
				effective.ReasoningEffort,
				info.SpeedResolution,
			)
		}
		intent := session.runtimeBindingSnapshot().selection
		if intent.Speed != speedpkg.SpeedFast || intent.ReasoningEffort != "max" {
			t.Fatalf("requested intent changed: %#v", intent)
		}
		event := promptRuntimeFallbackForEvent(session, acp.AgentEvent{Type: acp.EventTypeDone})
		if got := event.PromptRuntimeSnapshot(); got.Speed != speedpkg.SpeedNormal || got.ReasoningEffort != "high" {
			t.Fatalf("event runtime = %#v, want observed normal/high", got)
		}
		meta := session.Meta()
		catalog := sessionCatalogStateUpdate(info)
		if meta.Speed != speedpkg.SpeedFast || meta.SpeedResolution.Status != speedpkg.ResolutionRejected ||
			catalog.Speed != speedpkg.SpeedFast || catalog.SpeedResolution.Requested != catalog.Speed {
			t.Fatalf("persisted intent = %#v/%#v, want requested Fast with rejected outcome", meta, catalog)
		}
		session.markExited(time.Now())
		session.clearProcess(time.Now())
		last := session.Info()
		if last.Liveness.SubprocessPID != 0 || last.Liveness.SubprocessStartedAt != nil {
			t.Fatalf("released runtime restored stopped process liveness: %#v", last.Liveness)
		}
		if last.EffectiveRuntime().Speed != speedpkg.SpeedNormal ||
			last.SpeedResolution.Status != speedpkg.ResolutionRejected ||
			session.Meta().SpeedResolution.Status != speedpkg.ResolutionRejected {
			t.Fatalf("released runtime = %#v, want latest rejected Fast observation retained", last)
		}
	})

	t.Run("Should preserve known empty ACP capabilities in Info", func(t *testing.T) {
		t.Parallel()

		now := time.Now().UTC()
		session := &Session{
			ID:              "sess-1",
			AgentName:       "coder",
			Provider:        "claude",
			ReasoningEffort: "max",
			Workspace:       t.TempDir(),
			State:           StateStarting,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		proc := NewAgentProcess(AgentProcessOptions{Caps: acp.Caps{}})
		if err := session.activateWithProcess(proc, now, false, false); err != nil {
			t.Fatalf("activateWithProcess() error = %v", err)
		}

		info := session.Info()
		if !info.ACPCapsKnown {
			t.Fatal("Info().ACPCapsKnown = false, want true for negotiated empty capabilities")
		}
		if info.EffectiveRuntime().ReasoningEffort != "" || info.ReasoningEffort != "max" {
			t.Fatalf("missing selector = %#v, want unknown effective effort with max intent retained", info)
		}
		if info.ACPCaps.PromptImage ||
			info.ACPCaps.PromptAudio ||
			info.ACPCaps.PromptEmbeddedContext {
			t.Fatalf("Info().ACPCaps = %#v, want negotiated all-false capabilities", info.ACPCaps)
		}
	})

	t.Run("Should return deep-copied ACP capabilities from Info", func(t *testing.T) {
		t.Parallel()

		session := &Session{
			ID:           "sess-1",
			AgentName:    "coder",
			Workspace:    t.TempDir(),
			State:        StateActive,
			ACPSessionID: "acp-1",
			ACPCaps: acp.Caps{
				SupportsLoadSession: true,
				SupportedModes:      []string{"chat"},
				ConfigOptions: []acp.SessionConfigOption{{
					ID:             "model",
					Kind:           acp.SessionConfigOptionKindSelect,
					CurrentValueID: "gpt",
					Values: []acp.SessionConfigOptionValue{
						{Value: "gpt", Label: "GPT"},
					},
				}},
			},
			CreatedAt: time.Now().UTC(),
			UpdatedAt: time.Now().UTC(),
		}

		info := session.Info()
		info.ACPCaps.SupportedModes[0] = "mutated"
		info.ACPCaps.ConfigOptions[0].CurrentValueID = "mutated"
		info.ACPCaps.ConfigOptions[0].Values[0].Value = "mutated"

		latest := session.Info()
		if latest.ACPCaps.SupportedModes[0] != "chat" {
			t.Fatalf("SupportedModes mutated through Info() copy: %#v", latest.ACPCaps.SupportedModes)
		}
		if latest.ACPCaps.ConfigOptions[0].CurrentValueID != "gpt" ||
			latest.ACPCaps.ConfigOptions[0].Values[0].Value != "gpt" {
			t.Fatalf("ConfigOptions mutated through Info() copy: %#v", latest.ACPCaps.ConfigOptions)
		}
	})

	t.Run("Should isolate live process capabilities from retained and returned snapshots", func(t *testing.T) {
		t.Parallel()
		caps := acp.Caps{SupportedModes: []string{"live"}, ConfigOptions: []acp.SessionConfigOption{{
			ID: "model", CurrentValueID: "live-model", Values: []acp.SessionConfigOptionValue{{Value: "live-model"}},
		}}}
		target := &Session{
			ACPCaps: acp.Caps{SupportedModes: []string{"retained"}},
			process: NewAgentProcess(AgentProcessOptions{Caps: caps}),
		}
		first := target.Info()
		if first.ACPCaps.SupportedModes[0] != "live" || !first.ACPCapsKnown {
			t.Fatalf("live capabilities = %#v", first.ACPCaps)
		}
		first.ACPCaps.SupportedModes[0] = "changed"
		first.ACPCaps.ConfigOptions[0].CurrentValueID = "changed"
		first.ACPCaps.ConfigOptions[0].Values[0].Value = "changed"
		if got := target.Info().ACPCaps; !reflect.DeepEqual(got, caps) {
			t.Fatalf("mutated future capabilities = %#v, want %#v", got, caps)
		}
	})
}

func TestRuntimeBindingSnapshotRestore(t *testing.T) {
	t.Parallel()

	t.Run("Should restore the agent definition with the runtime binding", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
		session := &Session{
			ID:        "sess-1",
			AgentName: "coder",
			Workspace: t.TempDir(),
			State:     StateActive,
			agentDef: compozyconfig.AgentDef{
				Name:   "coder",
				Prompt: "previous definition",
				Tools:  []string{"read"},
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		previousManifest := acp.OpaqueStartupManifest("previous startup", true)
		session.setAgentDefinition(session.AgentDefinition(), previousManifest)
		session.replaceAdvertisedCommands([]store.SessionAdvertisedCommand{{Name: "compact"}}, now)
		session.nativeToolsUnavailable = true
		snapshot := session.runtimeBindingSnapshot()
		session.nativeToolsUnavailable = false
		session.replaceAdvertisedCommands(nil, now)
		session.setAgentDefinition(compozyconfig.AgentDef{
			Name:   "coder",
			Prompt: "candidate definition",
			Tools:  []string{"write"},
		}, acp.OpaqueStartupManifest("candidate startup", false))

		session.restoreRuntimeBinding(&snapshot, "catalog persistence failed", now.Add(time.Second))
		if !session.NativeToolsUnavailable() {
			t.Fatal("runtime rollback lost native tool availability")
		}
		if commands := session.Info().AdvertisedCommands; len(commands) != 1 || commands[0].Name != "compact" {
			t.Fatalf("restored command advertisements = %#v", commands)
		}
		_, manifest := session.startupDefinition()
		if !reflect.DeepEqual(manifest, previousManifest) {
			t.Fatalf("restored startup manifest = %#v, want %#v", manifest, previousManifest)
		}
		definition := session.AgentDefinition()
		if definition.Prompt != "previous definition" {
			t.Fatalf("AgentDefinition().Prompt = %q, want prior definition", definition.Prompt)
		}
		if len(definition.Tools) != 1 || definition.Tools[0] != "read" {
			t.Fatalf("AgentDefinition().Tools = %#v, want prior definition tools", definition.Tools)
		}
	})
}

func TestSessionActivateCanPreserveRecoveredStopClassification(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 4, 11, 18, 0, 0, 0, time.UTC)
	session := &Session{
		ID:         "sess-recovered",
		AgentName:  "coder",
		Workspace:  t.TempDir(),
		State:      StateStarting,
		stopReason: store.StopAgentCrashed,
		stopDetail: resumeStopDetailAgentCrashed,
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	if err := session.activate(now.Add(time.Second), true); err != nil {
		t.Fatalf("activate(preserve) error = %v", err)
	}

	info := session.Info()
	if got := info.State; got != StateActive {
		t.Fatalf("State = %q, want %q", got, StateActive)
	}
	if got := info.StopReason; got != store.StopAgentCrashed {
		t.Fatalf("StopReason = %q, want %q", got, store.StopAgentCrashed)
	}
	if got := info.StopDetail; got != resumeStopDetailAgentCrashed {
		t.Fatalf("StopDetail = %q, want %q", got, resumeStopDetailAgentCrashed)
	}
}

func TestSessionIdentityInfoMatchesInfo(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	lineage := &store.SessionLineage{
		ParentSessionID: " parent ",
		RootSessionID:   "root",
		SpawnRole:       "worker",
		Kind:            store.LineageKindSide,
		PermissionPolicy: store.FreezePermissionPolicy(
			store.SessionPermissionPolicy{Tools: []string{"compozy__session_list"}},
		),
	}
	for _, tc := range []struct {
		name    string
		session *Session
	}{
		{name: "Should keep the hook and catalog identity of a child session", session: &Session{
			ID: "child", ProfileID: "profile", Name: "Child", AgentName: "coder", WorkspaceID: "ws",
			Workspace: "/workspace", WorktreeID: "wt", Type: SessionTypeSpawned, Lineage: lineage, State: StateActive,
			ACPSessionID: "acp", SoulSnapshotID: "soul", SoulDigest: "digest", CreatedAt: now, UpdatedAt: now,
			Provider: "cursor", Model: "model", ReasoningEffort: "high", Speed: speedpkg.SpeedFast,
			ACPOptions: []acp.SessionConfigOptionSelection{{ID: "mode", ValueID: "plan"}}, RuntimeSelectionRevision: 3,
		}},
		{name: "Should report the degraded permissions and the observed runtime of a live process", session: &Session{
			ID: "live", WorkspaceID: "ws", State: StateActive, Provider: "claude", Model: "model",
			ReasoningEffort: "max", Speed: speedpkg.SpeedFast, EffectivePermissions: "auto",
			process: NewAgentProcess(AgentProcessOptions{Caps: acp.Caps{
				PermissionModeDegraded: true,
				SpeedResolution: &speedpkg.Resolution{
					Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionRejected,
				},
				ConfigOptions: []acp.SessionConfigOption{
					{ID: "effort", Kind: acp.SessionConfigOptionKindSelect, CurrentValueID: "low"},
				},
			}}),
		}},
		{name: "Should keep the hook and catalog identity of a root session", session: &Session{
			ID: "root", WorkspaceID: "ws", State: StateStopped,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			full, identity := tc.session.Info(), tc.session.IdentityInfo()
			gotHook, wantHook := hookSessionContextFromInfo(identity), hookSessionContextFromInfo(full)
			if !reflect.DeepEqual(gotHook, wantHook) {
				t.Fatalf("identity hook context = %#v, want %#v", gotHook, wantHook)
			}
			got := sessionCatalogEventFromInfo(CatalogEventUpserted, identity)
			if want := sessionCatalogEventFromInfo(CatalogEventUpserted, full); !reflect.DeepEqual(got, want) {
				t.Fatalf("identity catalog event = %#v, want %#v", got, want)
			}
			if identity.Provider != full.Provider || identity.Model != full.Model ||
				identity.EffectivePermissions != full.EffectivePermissions ||
				identity.RuntimeSelectionRevision != full.RuntimeSelectionRevision {
				t.Fatalf("identity runtime = %#v, want the runtime of %#v", identity, full)
			}
			gotRuntime, wantRuntime := tc.session.promptRuntimeForEventTurn(""), full.EffectiveRuntime()
			if !reflect.DeepEqual(gotRuntime, wantRuntime) {
				t.Fatalf("event runtime = %#v, want %#v", gotRuntime, wantRuntime)
			}
		})
	}
	if len(lineage.PermissionPolicy.Thaw().Tools) != 1 {
		t.Fatal("identity read changed the lineage of the session")
	}
}

func TestSessionInfoAndMetaIncludeStopFields(t *testing.T) {
	t.Run("Should include stop fields in info and metadata", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 9, 12, 0, 0, 0, time.UTC)
		session := &Session{
			ID:          "sess-stop",
			Name:        "Stopped Session",
			AgentName:   "coder",
			WorkspaceID: "ws-stop",
			Workspace:   t.TempDir(),
			Type:        SessionTypeSystem,
			State:       StateStopped,
			stopCause:   CauseShutdown,
			stopReason:  store.StopShutdown,
			stopDetail:  "daemon shutdown",
			CreatedAt:   now,
			UpdatedAt:   now.Add(time.Minute),
		}

		info := session.Info()
		if info.StopReason != store.StopShutdown {
			t.Fatalf("Info().StopReason = %q, want %q", info.StopReason, store.StopShutdown)
		}
		if info.StopDetail != "daemon shutdown" {
			t.Fatalf("Info().StopDetail = %q, want %q", info.StopDetail, "daemon shutdown")
		}

		meta := session.Meta()
		if meta.StopReason == nil {
			t.Fatal("Meta().StopReason = nil, want non-nil")
		}
		if *meta.StopReason != store.StopShutdown {
			t.Fatalf("Meta().StopReason = %q, want %q", *meta.StopReason, store.StopShutdown)
		}
		if meta.StopDetail != "daemon shutdown" {
			t.Fatalf("Meta().StopDetail = %q, want %q", meta.StopDetail, "daemon shutdown")
		}
	})
}

func TestSessionMetadataRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("Should persist and reload provider and selected runtime in session metadata", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 4, 21, 12, 0, 0, 0, time.UTC)
		session := &Session{
			ID:        "sess-provider",
			Name:      "Provider Session",
			AgentName: "coder",
			Provider:  "codex",
			SelectedRuntime: &RuntimeSelection{
				Provider:        "claude",
				Model:           "claude-fable-5",
				ReasoningEffort: "max",
				Speed:           speedpkg.SpeedFast,
			},
			RuntimeSelectionRevision: 3,
			RuntimeStatus:            RuntimeStatusReady,
			RuntimeTransition:        RuntimeTransitionInitialBind,
			ACPSessionID:             "acp-provider",
			WorkspaceID:              "ws-provider",
			Workspace:                t.TempDir(),
			State:                    StateActive,
			CreatedAt:                now,
			UpdatedAt:                now,
		}

		meta := session.Meta()
		selectedRuntime, selectionRevision := store.SessionRuntimeSelectionStateValues(meta.RuntimeSelection)
		if got := meta.Provider; got != "codex" {
			t.Fatalf("Meta().Provider = %q, want %q", got, "codex")
		}
		if selectedRuntime == nil || selectedRuntime.Provider != "claude" ||
			selectedRuntime.Model != "claude-fable-5" || selectedRuntime.ReasoningEffort != "max" ||
			selectedRuntime.Speed != speedpkg.SpeedFast || selectionRevision != 3 {
			t.Fatalf(
				"Meta() selected runtime = %#v revision %d, want durable Claude selection at revision 3",
				selectedRuntime,
				selectionRevision,
			)
		}
		if meta.RuntimeStatus != RuntimeStatusReady || meta.RuntimeTransition != RuntimeTransitionInitialBind ||
			derefString(meta.ACPSessionID) != "acp-provider" {
			t.Fatalf("Meta() runtime = %#v, want ready initial bind with ACP session", meta)
		}
		info := session.Info()
		if got := info.Provider; got != "codex" {
			t.Fatalf("Info().Provider = %q, want %q", got, "codex")
		}
		if info.SelectedRuntime == nil || info.SelectedRuntime.Provider != "claude" ||
			info.SelectedRuntime.Model != "claude-fable-5" || info.SelectedRuntime.ReasoningEffort != "max" ||
			info.SelectedRuntime.Speed != speedpkg.SpeedFast || info.RuntimeSelectionRevision != 3 {
			t.Fatalf(
				"Info() selected runtime = %#v revision %d, want durable Claude selection at revision 3",
				info.SelectedRuntime,
				info.RuntimeSelectionRevision,
			)
		}
		if info.RuntimeStatus != RuntimeStatusReady || info.RuntimeTransition != RuntimeTransitionInitialBind ||
			info.ACPSessionID != "acp-provider" {
			t.Fatalf("Info() runtime = %#v, want ready initial bind with ACP session", info)
		}

		metaPath := filepath.Join(t.TempDir(), "meta.json")
		if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		rawMeta, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatalf("os.ReadFile(meta) error = %v", err)
		}
		var persisted struct {
			RuntimeSelection struct {
				Selected map[string]json.RawMessage `json:"selected"`
			} `json:"runtime_selection"`
		}
		if err := json.Unmarshal(rawMeta, &persisted); err != nil {
			t.Fatalf("json.Unmarshal(meta) error = %v", err)
		}
		if _, ok := persisted.RuntimeSelection.Selected["reasoning_effort"]; !ok {
			t.Fatalf(
				"persisted selected runtime keys = %#v, want reasoning_effort",
				persisted.RuntimeSelection.Selected,
			)
		}
		if _, ok := persisted.RuntimeSelection.Selected["ReasoningEffort"]; ok {
			t.Fatalf(
				"persisted selected runtime keys = %#v, want no ReasoningEffort",
				persisted.RuntimeSelection.Selected,
			)
		}

		readBack, err := store.ReadSessionMeta(metaPath)
		if err != nil {
			t.Fatalf("ReadSessionMeta() error = %v", err)
		}
		if got := readBack.Provider; got != "codex" {
			t.Fatalf("ReadSessionMeta().Provider = %q, want %q", got, "codex")
		}
		readSelection, readRevision := store.SessionRuntimeSelectionStateValues(readBack.RuntimeSelection)
		if readSelection == nil || readSelection.Provider != "claude" ||
			readSelection.Model != "claude-fable-5" ||
			readSelection.ReasoningEffort != "max" ||
			readSelection.Speed != speedpkg.SpeedFast || readRevision != 3 {
			t.Fatalf(
				"ReadSessionMeta() selected runtime = %#v revision %d, want durable Claude selection at revision 3",
				readSelection,
				readRevision,
			)
		}
		if readBack.RuntimeStatus != RuntimeStatusReady ||
			readBack.RuntimeTransition != RuntimeTransitionInitialBind ||
			derefString(readBack.ACPSessionID) != "acp-provider" {
			t.Fatalf("ReadSessionMeta() runtime = %#v, want ready initial bind with ACP session", readBack)
		}
	})

	t.Run("Should persist and clone the current advertised command replacement set", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
		commands := []store.SessionAdvertisedCommand{{
			Name:        "compact",
			Description: "Compact context",
			Input:       &store.SessionAdvertisedCommandInput{Hint: "optional focus"},
		}}
		session := &Session{
			ID:                 "sess-commands",
			AgentName:          "coder",
			RuntimeStatus:      RuntimeStatusUnbound,
			WorkspaceID:        "ws-commands",
			Workspace:          t.TempDir(),
			State:              StateActive,
			AdvertisedCommands: commands,
			CreatedAt:          now,
			UpdatedAt:          now,
		}

		meta := session.Meta()
		info := session.Info()
		if meta.RuntimeStatus != RuntimeStatusUnbound || info.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf(
				"logical session runtime = meta %q / info %q, want unbound",
				meta.RuntimeStatus,
				info.RuntimeStatus,
			)
		}
		commands[0].Name = "mutated-source"
		if got := meta.AdvertisedCommands[0].Name; got != "compact" {
			t.Fatalf("Meta().AdvertisedCommands[0].Name = %q, want compact", got)
		}
		if got := info.AdvertisedCommands[0].Name; got != "compact" {
			t.Fatalf("Info().AdvertisedCommands[0].Name = %q, want compact", got)
		}

		metaPath := filepath.Join(t.TempDir(), "meta.json")
		if err := store.WriteSessionMeta(metaPath, &meta); err != nil {
			t.Fatalf("WriteSessionMeta() error = %v", err)
		}
		readBack, err := store.ReadSessionMeta(metaPath)
		if err != nil {
			t.Fatalf("ReadSessionMeta() error = %v", err)
		}
		if !store.SessionAdvertisedCommandsEqual(readBack.AdvertisedCommands[0], meta.AdvertisedCommands[0]) {
			t.Fatalf(
				"ReadSessionMeta().AdvertisedCommands = %#v, want %#v",
				readBack.AdvertisedCommands,
				meta.AdvertisedCommands,
			)
		}
		if readBack.RuntimeStatus != RuntimeStatusUnbound {
			t.Fatalf("ReadSessionMeta().RuntimeStatus = %q, want %q", readBack.RuntimeStatus, RuntimeStatusUnbound)
		}
	})
}

func TestBeginPromptSetupReturnsErrSessionNotActive(t *testing.T) {
	t.Parallel()

	session := &Session{
		ID:        "sess-1",
		AgentName: "coder",
		Workspace: t.TempDir(),
		State:     StateStopped,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	err := session.beginPromptSetup()
	if !errors.Is(err, ErrSessionNotActive) {
		t.Fatalf("beginPromptSetup() error = %v, want ErrSessionNotActive", err)
	}
	if !strings.Contains(err.Error(), "sess-1") {
		t.Fatalf("beginPromptSetup() error = %v, want session id context", err)
	}
}

func TestBeginPromptSetupRejectsReservedConversationRewind(t *testing.T) {
	t.Parallel()

	t.Run("Should reject prompt setup during rewind", func(t *testing.T) {
		t.Parallel()

		session := &Session{
			ID:                         "sess-rewind-reserved",
			State:                      StateActive,
			conversationRewindReserved: true,
		}

		err := session.beginPromptSetup()
		if !errors.Is(err, ErrSessionNotActive) {
			t.Fatalf("beginPromptSetup() error = %v, want ErrSessionNotActive", err)
		}
	})
}

func TestNormalizeSessionTypeDefaultsToUser(t *testing.T) {
	t.Parallel()

	t.Run("Should normalize supported types and default unknown types to user", func(t *testing.T) {
		t.Parallel()

		if got := normalizeSessionType(""); got != SessionTypeUser {
			t.Fatalf("normalizeSessionType(\"\") = %q, want %q", got, SessionTypeUser)
		}

		if got := normalizeSessionType(" coordinator "); got != SessionTypeCoordinator {
			t.Fatalf("normalizeSessionType(\" coordinator \") = %q, want %q", got, SessionTypeCoordinator)
		}
		if got := normalizeSessionType(" spawned "); got != SessionTypeSpawned {
			t.Fatalf("normalizeSessionType(\" spawned \") = %q, want %q", got, SessionTypeSpawned)
		}
		if got := normalizeSessionType("unknown"); got != SessionTypeUser {
			t.Fatalf("normalizeSessionType(\"unknown\") = %q, want %q", got, SessionTypeUser)
		}
	})
}

func TestResolveCompactionCommand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		commands []store.SessionAdvertisedCommand
		want     string
		ok       bool
	}{
		{name: "Should resolve compact", commands: []store.SessionAdvertisedCommand{{Name: "compact"}}, want: "compact", ok: true},
		{name: "Should resolve compress", commands: []store.SessionAdvertisedCommand{{Name: "compress"}}, want: "compress", ok: true},
		{name: "Should prefer compact", commands: []store.SessionAdvertisedCommand{{Name: "compress"}, {Name: "compact"}}, want: "compact", ok: true},
		{name: "Should reject other commands", commands: []store.SessionAdvertisedCommand{{Name: "review"}}},
		{name: "Should reject an empty command set"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ResolveCompactionCommand(tc.commands)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("ResolveCompactionCommand=%q,%t want %q,%t", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestTurnUsageProjection(t *testing.T) {
	t.Parallel()
	t.Run("Should skip turn projections when usage has no turn", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		probe := &idleUsageRecorder{EventRecorder: target.recorderHandle()}
		target.setRecorder(probe)
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		h.manager.recordPromptTokenUsageProjection(t.Context(), target, probe, acp.AgentEvent{
			Type: acp.EventTypeUsage, Timestamp: at,
			Usage: &acp.TokenUsage{ContextUsed: new(int64(0)), ContextSize: new(int64(1048576)), Timestamp: at},
		})
		if probe.writes != 0 {
			t.Fatalf("idle usage wrote %d turn projections", probe.writes)
		}
		h.manager.recordPromptTokenUsageProjection(t.Context(), target, probe, acp.AgentEvent{
			Type: acp.EventTypeUsage, TurnID: "active-turn",
			Usage: &acp.TokenUsage{TurnID: "active-turn", TotalTokens: new(int64(5)), Timestamp: at},
		})
		if probe.writes != 1 {
			t.Fatalf("active usage wrote %d turn projections, want 1", probe.writes)
		}
	})
}

type idleUsageRecorder struct {
	EventRecorder
	writes int
}

func (r *idleUsageRecorder) RecordTokenUsage(ctx context.Context, usage store.TokenUsage) error {
	r.writes++
	return r.EventRecorder.RecordTokenUsage(ctx, usage)
}

func TestLatestProcessAdvertisements(t *testing.T) {
	t.Parallel()
	t.Run("Should apply idle snapshots without events and reject stale process triggers", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		var latest atomic.Pointer[[]store.SessionAdvertisedCommand]
		latest.Store(new([]store.SessionAdvertisedCommand{{Name: "initial"}}))
		source := &acp.AgentProcess{}
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "current-native")
			proc.handle.native = source
			proc.handle.commandsSnapshotFn = func() ([]store.SessionAdvertisedCommand, bool) {
				return store.CloneSessionAdvertisedCommands(*latest.Load()), true
			}
			return proc, nil
		}
		target := createSession(t, h)
		proc := target.processHandle()
		if target.Info().AdvertisedCommands[0].Name != "initial" {
			t.Fatal("bind omitted latest snapshot")
		}
		catalog, cancel, err := h.manager.SubscribeSessionCatalogEvents(t.Context(),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		latest.Store(new([]store.SessionAdvertisedCommand{{Name: "idle"}}))
		target.mu.Lock()
		h.manager.sessionStateHandler(target)(source)
		target.mu.Unlock()
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if target.Info().AdvertisedCommands[0].Name != "idle" {
			t.Fatal("idle snapshot did not apply")
		}
		if readMeta(t, target.MetaPath()).AdvertisedCommands[0].Name != "idle" {
			t.Fatal("idle snapshot was not persisted")
		}
		select {
		case <-catalog:
		default:
			t.Fatal("idle snapshot was not published")
		}
		rows, err := h.manager.Events(t.Context(), target.ID, store.EventQuery{Type: acp.EventTypeAvailableCommands})
		if err != nil || len(rows) != 0 {
			t.Fatalf("idle transcript rows = %v, error %v", rows, err)
		}
		originalPath := target.MetaPath()
		target.mu.Lock()
		target.metaPath = t.TempDir()
		target.mu.Unlock()
		if err := h.manager.applyLatestAdvertisedCommands(target, proc); err != nil {
			t.Fatalf("identical announcement attempted a write: %v", err)
		}
		err = h.manager.persistAdvertisedCommandsFromEvent(t.Context(), target,
			acp.AgentEvent{Type: acp.EventTypeAvailableCommands, SessionID: proc.SessionID}.
				WithAvailableCommands([]store.SessionAdvertisedCommand{{Name: "stale"}}))
		target.mu.Lock()
		target.metaPath = originalPath
		target.mu.Unlock()
		if err != nil {
			t.Fatalf("equal latest snapshot attempted a write: %v", err)
		}
		if target.Info().AdvertisedCommands[0].Name != "idle" {
			t.Fatal("late event replaced latest snapshot")
		}
		select {
		case event := <-catalog:
			t.Fatalf("duplicate catalog event: %#v", event)
		default:
		}
		candidate := NewAgentProcess(AgentProcessOptions{SessionID: "candidate-native",
			LatestAdvertisedCommands: func() ([]store.SessionAdvertisedCommand, bool) {
				return []store.SessionAdvertisedCommand{{Name: "candidate"}}, true
			},
		})
		if err := h.manager.applyLatestAdvertisedCommands(target, candidate); err != nil {
			t.Fatal(err)
		}
		if target.Info().AdvertisedCommands[0].Name != "idle" {
			t.Fatal("uncommitted candidate replaced commands")
		}
		selection := target.Info().EffectiveRuntime()
		target.completeRuntimeTransition(candidate, selection, RuntimeTransitionProcessReplacement, h.manager.now())
		defer target.completeRuntimeTransition(proc, selection, RuntimeTransitionProcessReplacement, h.manager.now())
		if err := h.manager.persistSessionMetadataOnly(target); err != nil {
			t.Fatal(err)
		}
		if readMeta(t, target.MetaPath()).AdvertisedCommands[0].Name != "candidate" {
			t.Fatal("committed snapshot was not persisted")
		}
		latest.Store(new([]store.SessionAdvertisedCommand{{Name: "superseded"}}))
		h.manager.sessionStateHandler(target)(source)
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if target.Info().AdvertisedCommands[0].Name != "candidate" {
			t.Fatal("superseded process replaced commands")
		}
	})
}

func TestProcessBindingAdvertisedCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                    string
		sameProcess, advertised bool
		want                    string
	}{
		{name: "Should clear old commands when a new process has no snapshot"},
		{name: "Should apply the new process snapshot after clearing old commands", advertised: true, want: "new"},
		{name: "Should preserve commands when the same process has no snapshot", sameProcess: true, want: "old"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			previous := NewAgentProcess(AgentProcessOptions{SessionID: "previous"})
			target := &Session{process: previous, AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "old"}}}
			next := previous
			if !tc.sameProcess {
				next = NewAgentProcess(AgentProcessOptions{
					SessionID: "next",
					LatestAdvertisedCommands: func() ([]store.SessionAdvertisedCommand, bool) {
						return []store.SessionAdvertisedCommand{{Name: "new"}}, tc.advertised
					},
				})
			}
			target.mu.Lock()
			target.updateFromProcessLocked(next, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), false)
			target.mu.Unlock()
			got := target.Info().AdvertisedCommands
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("old commands survived process replacement: %#v", got)
				}
			} else if len(got) != 1 || got[0].Name != tc.want {
				t.Fatalf("commands = %#v, want %q", got, tc.want)
			}
		})
	}
}

func TestAdvertisedCommandsPersistence(t *testing.T) {
	t.Parallel()
	t.Run("Should retain turn commands from a driver without snapshots", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		if len(target.Info().AdvertisedCommands) != 0 {
			t.Fatal("first announcement fixture already has commands")
		}
		proc := target.processHandle()
		event := acp.AgentEvent{Type: acp.EventTypeAvailableCommands, SessionID: proc.SessionID}.
			WithAvailableCommands([]store.SessionAdvertisedCommand{{Name: "compact"}})
		if err := h.manager.persistAdvertisedCommandsFromEvent(t.Context(), target, event); err != nil {
			t.Fatal(err)
		}
		if got := target.Info().AdvertisedCommands; len(got) != 1 || got[0].Name != "compact" {
			t.Fatalf("commands = %#v", got)
		}
		if got := readMeta(t, target.MetaPath()).AdvertisedCommands; len(got) != 1 || got[0].Name != "compact" {
			t.Fatalf("persisted commands = %#v", got)
		}
	})
	t.Run("Should preserve published commands after a durability failure without locking readers", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		proc := target.processHandle()
		commands := []store.SessionAdvertisedCommand{{Name: "compact"}}
		write := func(path string, meta *store.SessionMeta) error {
			_ = target.Info()
			if err := store.WriteSessionMeta(path, meta); err != nil {
				return err
			}
			return fileutil.ErrPublishedNotDurable
		}
		err := h.manager.applyAdvertisedCommands(target, proc, commands, write)
		if !errors.Is(err, fileutil.ErrPublishedNotDurable) {
			t.Fatalf("error = %v", err)
		}
		if !reflect.DeepEqual(target.Info().AdvertisedCommands, commands) {
			t.Fatal("published commands lost")
		}
		if !reflect.DeepEqual(readMeta(t, target.MetaPath()).AdvertisedCommands, commands) {
			t.Fatal("disk and memory differ")
		}
		catalog, cancel, err := h.manager.SubscribeSessionCatalogEvents(t.Context(),
			CatalogScope{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true})
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		err = h.manager.applyAdvertisedCommands(target, proc, nil,
			func(string, *store.SessionMeta) error { return os.ErrPermission })
		if !errors.Is(err, os.ErrPermission) {
			t.Fatalf("error = %v", err)
		}
		if len(target.Info().AdvertisedCommands) != 0 {
			t.Fatal("failed write retained withdrawn commands")
		}
		if !target.commandsWriteFailed {
			t.Fatal("failed write lost retry state")
		}
		select {
		case <-catalog:
		default:
			t.Fatal("withdrawn commands were not published after write failure")
		}
	})
	t.Run("Should coalesce idle bursts and persist the newest snapshot", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		var latest atomic.Pointer[[]store.SessionAdvertisedCommand]
		latest.Store(new([]store.SessionAdvertisedCommand{}))
		source := &acp.AgentProcess{}
		h.driver.startHook = func(opts acp.StartOpts, _ int) (*fakeProcess, error) {
			proc := newFakeProcess(opts.AgentName, opts.Command, opts.Cwd, "burst")
			proc.handle.native = source
			proc.handle.commandsSnapshotFn = func() ([]store.SessionAdvertisedCommand, bool) {
				return store.CloneSessionAdvertisedCommands(*latest.Load()), true
			}
			return proc, nil
		}
		target := createSession(t, h)
		handler := h.manager.sessionStateHandler(target)
		target.persistMu.Lock()
		for range 1000 {
			handler(source)
		}
		latest.Store(new([]store.SessionAdvertisedCommand{{Name: "compact"}}))
		handler(source)
		h.manager.mu.RLock()
		pending := len(h.manager.promptDrains)
		h.manager.mu.RUnlock()
		target.persistMu.Unlock()
		if pending != 1 {
			t.Fatalf("pending tasks = %d", pending)
		}
		if err := h.manager.WaitForPromptDrains(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := readMeta(t, target.MetaPath()).AdvertisedCommands; len(got) != 1 || got[0].Name != "compact" {
			t.Fatalf("persisted commands = %#v", got)
		}
	})
}

func TestRuntimeRollbackLatestCommands(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	target := createSession(t, h)
	proc := target.processHandle()
	latest := []store.SessionAdvertisedCommand{{Name: "compact"}}
	proc.commandsSnapshotFn = func() ([]store.SessionAdvertisedCommand, bool) { return latest, true }
	target.replaceAdvertisedCommands(latest, h.manager.now())
	snapshot := target.runtimeBindingSnapshot()
	latest = []store.SessionAdvertisedCommand{{Name: "compress"}}
	target.restoreRuntimeBinding(&snapshot, "candidate failed", h.manager.now())
	if err := h.manager.persistSessionMetadataOnly(target); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(target.Info().AdvertisedCommands, latest) {
		t.Fatal("rollback restored stale commands")
	}
	if !reflect.DeepEqual(readMeta(t, target.MetaPath()).AdvertisedCommands, latest) {
		t.Fatal("rollback persisted stale commands")
	}
}

func TestAdvertisedCommandsNewerDuringWrite(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a list installed while the metadata write runs", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		target := createSession(t, h)
		proc := target.processHandle()
		captured := []store.SessionAdvertisedCommand{{Name: "compact"}}
		newer := []store.SessionAdvertisedCommand{{Name: "compress"}}
		writes := 0
		write := func(path string, meta *store.SessionMeta) error {
			writes++
			if writes == 1 {
				target.mu.Lock()
				target.AdvertisedCommands = store.CloneSessionAdvertisedCommands(newer)
				target.mu.Unlock()
			}
			return store.WriteSessionMeta(path, meta)
		}
		if err := h.manager.applyAdvertisedCommands(target, proc, captured, write); err != nil {
			t.Fatal(err)
		}
		if got := target.Info().AdvertisedCommands; !slices.EqualFunc(
			got,
			newer,
			store.SessionAdvertisedCommandsEqual,
		) {
			t.Fatalf("memory after a superseded write = %#v, want %#v", got, newer)
		}
		if err := h.manager.applyAdvertisedCommands(target, proc, newer, write); err != nil {
			t.Fatal(err)
		}
		if writes != 2 {
			t.Fatalf("writes = %d, want the equal list written again", writes)
		}
		persisted := readMeta(t, target.MetaPath())
		if !slices.EqualFunc(persisted.AdvertisedCommandsValue(), newer, store.SessionAdvertisedCommandsEqual) {
			t.Fatalf("disk after the second write = %#v, want %#v", persisted.AdvertisedCommandsValue(), newer)
		}
	})
}

func TestAdvertisedCommandsWriteRetry(t *testing.T) {
	t.Parallel()
	for _, failure := range []error{fileutil.ErrPublishedNotDurable, errors.New("directory close failed")} {
		t.Run("Should retry an equal announcement after "+failure.Error(), func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			target := createSession(t, h)
			proc := target.processHandle()
			commands := []store.SessionAdvertisedCommand{{Name: "compact"}}
			writes := 0
			write := func(path string, meta *store.SessionMeta) error {
				writes++
				if err := store.WriteSessionMeta(path, meta); err != nil {
					return err
				}
				if writes == 1 {
					return failure
				}
				return nil
			}
			if err := h.manager.applyAdvertisedCommands(target, proc, commands, write); !errors.Is(err, failure) {
				t.Fatalf("first write = %v", err)
			}
			retry := target.Info().AdvertisedCommands
			if !slices.EqualFunc(retry, commands, store.SessionAdvertisedCommandsEqual) {
				t.Fatalf("memory after failure = %#v", retry)
			}
			if err := h.manager.applyAdvertisedCommands(target, proc, retry, write); err != nil {
				t.Fatal(err)
			}
			if writes != 2 {
				t.Fatalf("retry writes = %d", writes)
			}
			persisted := readMeta(t, target.MetaPath())
			if !slices.EqualFunc(persisted.AdvertisedCommandsValue(),
				retry, store.SessionAdvertisedCommandsEqual) {
				t.Fatal("retry did not reconcile disk")
			}
			if err := h.manager.applyAdvertisedCommands(target, proc, retry, write); err != nil {
				t.Fatal(err)
			}
			if writes != 2 {
				t.Fatalf("successful retry left pending writes: %d", writes)
			}
		})
	}
}

func TestSessionInfoFrozenPolicy(t *testing.T) {
	t.Run("Should share the policy without allocating atom lists", func(t *testing.T) {
		// AllocsPerRun needs an exclusive measurement and panics in parallel tests.
		s := &Session{
			ID: "policy",
			Lineage: &store.SessionLineage{
				PermissionPolicy: store.FreezePermissionPolicy(store.SessionPermissionPolicy{}),
			},
		}
		var snapshot *Info
		measure := func() float64 {
			t.Helper()
			return testing.AllocsPerRun(100, func() { snapshot = s.Info() })
		}
		empty := measure()
		policy := store.FreezePermissionPolicy(store.SessionPermissionPolicy{
			Tools: []string{"compozy__session_list"}, Skills: []string{"review"}, MCPServers: []string{"docs"},
			WorkspacePaths: []string{"/project"}, AncestorMCPCeiling: new([]string{"docs"}),
		})
		s.Lineage.PermissionPolicy = policy
		got := measure()
		if got != empty || snapshot.Lineage.PermissionPolicy != policy || s.Info().Lineage.PermissionPolicy != policy {
			t.Fatalf("Info() allocations = %v, want %v and a shared policy", got, empty)
		}
	})
	t.Run("Should isolate each concurrent reader of a thawed policy", func(t *testing.T) {
		t.Parallel()
		input := store.SessionPermissionPolicy{
			Tools: []string{"compozy__session_list"}, Skills: []string{"review"}, MCPServers: []string{"docs"},
			WorkspacePaths: []string{"/project"}, AncestorMCPCeiling: new([]string{"docs"}),
		}
		want := store.NormalizeSessionPermissionPolicy(input)
		frozen := store.FreezePermissionPolicy(input)
		s := &Session{ID: "policy", Lineage: &store.SessionLineage{PermissionPolicy: frozen}}
		input.Tools[0] = "changed"
		(*input.AncestorMCPCeiling)[0] = "changed"
		var readers sync.WaitGroup
		for range 8 {
			readers.Go(func() {
				for range 16 {
					p := s.Info().Lineage.PermissionPolicy.Thaw()
					if !reflect.DeepEqual(p, want) {
						t.Errorf("shared policy changed: %+v", p)
						return
					}
					p.Tools[0] = "changed"
					p.Skills = append(p.Skills[:0], "changed")
					p.MCPServers[0] = "changed"
					p.WorkspacePaths = append(p.WorkspacePaths[:0], "changed")
					(*p.AncestorMCPCeiling)[0] = "changed"
					*p.AncestorMCPCeiling = append((*p.AncestorMCPCeiling)[:0], "other")
				}
			})
		}
		readers.Wait()
		if got := s.Info().Lineage.PermissionPolicy.Thaw(); !reflect.DeepEqual(got, want) {
			t.Fatalf("policy = %+v, want %+v", got, want)
		}
	})
}
