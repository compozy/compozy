package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const expectedHookEventCount = 116

func TestAllHookEvents(t *testing.T) {
	t.Run("Should expose a complete unique event taxonomy", func(t *testing.T) {
		t.Parallel()

		events := AllHookEvents()
		// Assert the exact count so accidental taxonomy additions/removals are caught explicitly.
		if len(events) != expectedHookEventCount {
			t.Fatalf("len(AllHookEvents()) = %d, want %d", len(events), expectedHookEventCount)
		}

		seen := make(map[HookEvent]struct{}, len(events))
		for _, event := range events {
			if event == "" {
				t.Fatal("AllHookEvents() contains an empty event")
			}
			if err := event.Validate(); err != nil {
				t.Fatalf("event.Validate() error = %v", err)
			}
			if _, ok := seen[event]; ok {
				t.Fatalf("AllHookEvents() contains duplicate event %q", event)
			}
			seen[event] = struct{}{}
		}
	})
}

func TestSyncEligibleClassification(t *testing.T) {
	t.Run("Should classify every hook event by dispatch mode", func(t *testing.T) {
		t.Parallel()

		asyncOnly := map[HookEvent]struct{}{
			HookDaemonRestartSettled:         {},
			HookAgentInstanceFollowUpChanged: {},
			HookAgentInstanceContentHeld:     {},
			HookAgentInstanceProposalPicked:  {},
			HookAgentInstanceCreated:         {},
			HookAgentInstancePaused:          {},
			HookAgentInstanceResumed:         {},
			HookAgentInstanceArchived:        {},
			HookAgentInstanceAdopted:         {},

			HookSubagentSettled:                 {},
			HookMessageDelta:                    {},
			HookEventPreRecord:                  {},
			HookEventPostRecord:                 {},
			HookAutomationJobPostFire:           {},
			HookAutomationTriggerPostFire:       {},
			HookAutomationRunCompleted:          {},
			HookAutomationRunFailed:             {},
			HookCredentialRequested:             {},
			HookCredentialDecided:               {},
			HookCredentialUsed:                  {},
			HookTurnDeliveryChecked:             {},
			HookApprovalHeld:                    {},
			HookOperationUncertain:              {},
			HookApprovalExecuted:                {},
			HookPermissionReviewed:              {},
			HookPermissionResolved:              {},
			HookPermissionDenied:                {},
			HookAgentSoulSnapshotResolved:       {},
			HookAgentSoulMutationAfter:          {},
			HookAgentHeartbeatPolicyResolved:    {},
			HookAgentHeartbeatWakeAfter:         {},
			HookSessionHealthUpdateAfter:        {},
			HookSessionAttentionChanged:         {},
			HookSessionRuntimeRecoveryStarted:   {},
			HookSessionRuntimeRecoverySucceeded: {},
			HookSessionRuntimeRecoveryExhausted: {},
			HookSessionMessagePersisted:         {},
			HookLoopStarted:                     {},
			HookLoopGenerationPost:              {},
			HookLoopGatePost:                    {},
			HookLoopNodeTerminal:                {},
			HookLoopTerminal:                    {},
			HookWindowManagerLayoutApplied:      {},
			HookWindowManagerDesktopCreated:     {},
			HookWindowManagerDesktopDeleted:     {},
			HookWindowManagerWindowMoved:        {},
			HookWindowManagerWindowOpened:       {},
			HookWindowManagerWindowClosed:       {},
			HookWindowManagerTabSplit:           {},
			HookWindowManagerTabUnsplit:         {},
			HookWindowManagerTabActivated:       {},
			HookWorktreeCreated:                 {},
			HookWorktreeAdopted:                 {},
			HookWorktreeRemoved:                 {},
			HookBrowserNavigated:                {},
			HookBrowserConsoleError:             {},
			HookBrowserControlTaken:             {},
			HookBrowserLoginRequested:           {},
			HookBrowserTabOpened:                {},
			HookBrowserTabClosed:                {},
			HookTerminalOpened:                  {},
			HookTerminalClosed:                  {},
			HookTerminalCommandStarted:          {},
			HookTerminalCommandFinished:         {},
			HookTerminalInputRequested:          {},
			HookTerminalInputProvided:           {},
			HookTerminalRecordingStarted:        {},
			HookTerminalRecordingStopped:        {},
			HookTerminalSubscriberEvicted:       {},
			HookTerminalLimitRejected:           {},
			HookRemotePushSent:                  {},
			HookRemotePushFailed:                {},
		}

		if !HookSessionPreCreate.SyncEligible() {
			t.Fatal("HookSessionPreCreate.SyncEligible() = false, want true")
		}
		if HookMessageDelta.SyncEligible() {
			t.Fatal("HookMessageDelta.SyncEligible() = true, want false")
		}

		for _, event := range AllHookEvents() {
			_, wantAsyncOnly := asyncOnly[event]
			got := event.SyncEligible()
			if wantAsyncOnly && got {
				t.Fatalf("%s.SyncEligible() = true, want false", event)
			}
			if !wantAsyncOnly && !got {
				t.Fatalf("%s.SyncEligible() = false, want true", event)
			}
		}
	})
}

func TestDaemonRestartHookContract(t *testing.T) {
	t.Parallel()
	descriptors := FilterEventDescriptors(EventFilter{Family: HookEventFamilyDaemon})
	want := EventDescriptor{
		Event: HookDaemonRestartSettled, Family: HookEventFamilyDaemon,
		PayloadSchema: "DaemonRestartSettledPayload", PatchSchema: "DaemonRestartObservationPatch",
	}
	if len(descriptors) != 1 || descriptors[0] != want {
		t.Fatalf("daemon descriptors = %+v", descriptors)
	}
	if err := ValidateMatcherForEvent(want.Event, HookMatcher{WorkspaceID: "ws"}); err == nil {
		t.Fatal("daemon hook accepted a workspace filter")
	}
}

func TestTerminalHookEventsHaveExpectedContracts(t *testing.T) {
	t.Parallel()

	t.Run("Should publish ten async-only terminal descriptors with observation patches", func(t *testing.T) {
		t.Parallel()
		descriptors := FilterEventDescriptors(EventFilter{Family: HookEventFamilyTerminal})
		if len(descriptors) != 10 {
			t.Fatalf("terminal descriptor count = %d, want 10", len(descriptors))
		}
		for _, descriptor := range descriptors {
			if descriptor.SyncEligible || descriptor.PayloadSchema == "" ||
				descriptor.PatchSchema != "TerminalObservationPatch" {
				t.Fatalf("terminal descriptor = %#v", descriptor)
			}
		}
	})

	t.Run("Should carry the profile through every terminal payload", func(t *testing.T) {
		t.Parallel()
		context := TerminalContext{ProfileID: "profile-a"}
		payloads := []profileOwnedHookPayload{
			TerminalOpenedPayload{TerminalContext: context},
			TerminalClosedPayload{TerminalContext: context},
			TerminalCommandStartedPayload{TerminalContext: context},
			TerminalCommandFinishedPayload{TerminalContext: context},
			TerminalInputRequestedPayload{TerminalContext: context},
			TerminalInputProvidedPayload{TerminalContext: context},
			TerminalRecordingStartedPayload{TerminalContext: context},
			TerminalRecordingStoppedPayload{TerminalContext: context},
			TerminalSubscriberEvictedPayload{TerminalContext: context},
			TerminalLimitRejectedPayload{TerminalContext: context},
		}
		for _, payload := range payloads {
			if got := payload.HookProfileID(); got != "profile-a" {
				t.Fatalf("%T.HookProfileID() = %q, want profile-a", payload, got)
			}
		}
	})
}

func TestWorktreeHookEventsHaveExpectedContracts(t *testing.T) {
	t.Parallel()

	t.Run("Should expose complete worktree hook contracts", func(t *testing.T) {
		t.Parallel()
		expected := map[HookEvent]bool{
			HookWorktreePreCreate: true,
			HookWorktreePreRemove: true,
			HookWorktreeCreated:   false,
			HookWorktreeAdopted:   false,
			HookWorktreeRemoved:   false,
		}
		descriptors := FilterEventDescriptors(EventFilter{Family: HookEventFamilyWorktree})
		if len(descriptors) != len(expected) {
			t.Fatalf("worktree descriptors = %d, want %d", len(descriptors), len(expected))
		}
		for _, descriptor := range descriptors {
			wantSync, ok := expected[descriptor.Event]
			if !ok {
				t.Fatalf("unexpected worktree descriptor %#v", descriptor)
			}
			if descriptor.Family != HookEventFamilyWorktree || descriptor.SyncEligible != wantSync ||
				descriptor.PayloadSchema == "" || descriptor.PatchSchema == "" {
				t.Fatalf("worktree descriptor = %#v, want complete contract", descriptor)
			}
		}
	})
}

func TestLoopHookEventsHaveExpectedFamiliesAndSyncEligibility(t *testing.T) {
	t.Parallel()

	expected := map[HookEvent]bool{
		HookLoopExecutionEnqueued:       true,
		HookLoopExecutionPreClaim:       true,
		HookLoopExecutionClaimed:        true,
		HookLoopExecutionLeaseExtended:  true,
		HookLoopExecutionLeaseExpired:   true,
		HookLoopExecutionLeaseRecovered: true,
		HookLoopExecutionReleased:       true,
		HookLoopExecutionCompleted:      true,
		HookLoopExecutionFailed:         true,
		HookLoopStarted:                 false,
		HookLoopGenerationPre:           true,
		HookLoopGenerationPost:          false,
		HookLoopGatePre:                 true,
		HookLoopGatePost:                false,
		HookLoopNodeTerminal:            false,
		HookLoopTerminal:                false,
	}
	seen := make(map[HookEvent]struct{}, len(AllHookEvents()))
	for _, event := range AllHookEvents() {
		seen[event] = struct{}{}
	}
	for event, syncEligible := range expected {
		if _, ok := seen[event]; !ok {
			t.Fatalf("AllHookEvents() missing %q", event)
		}
		if got := event.Family(); got != HookEventFamilyLoop {
			t.Fatalf("%s.Family() = %q, want %q", event, got, HookEventFamilyLoop)
		}
		if got := event.SyncEligible(); got != syncEligible {
			t.Fatalf("%s.SyncEligible() = %v, want %v", event, got, syncEligible)
		}
	}
}

func TestHookEventFamilyAndInvalidValidation(t *testing.T) {
	t.Parallel()

	if got := HookToolPostCall.Family(); got != HookEventFamilyTool {
		t.Fatalf("HookToolPostCall.Family() = %q, want %q", got, HookEventFamilyTool)
	}

	var invalid HookEvent = "nope.invalid"
	if got := invalid.Family(); got != "" {
		t.Fatalf("invalid.Family() = %q, want empty string", got)
	}
	if err := invalid.Validate(); err == nil {
		t.Fatal("invalid.Validate() error = nil, want non-nil")
	}
}

func TestWindowManagerHookEventsHaveExpectedFamilyAndSyncEligibility(t *testing.T) {
	t.Parallel()

	t.Run("Should classify every window-manager event as async-only", func(t *testing.T) {
		t.Parallel()

		expected := []HookEvent{
			HookWindowManagerLayoutApplied,
			HookWindowManagerDesktopCreated,
			HookWindowManagerDesktopDeleted,
			HookWindowManagerWindowMoved,
			HookWindowManagerWindowOpened,
			HookWindowManagerWindowClosed,
			HookWindowManagerTabSplit,
			HookWindowManagerTabUnsplit,
			HookWindowManagerTabActivated,
		}
		seen := make(map[HookEvent]struct{}, len(AllHookEvents()))
		for _, event := range AllHookEvents() {
			seen[event] = struct{}{}
		}
		for _, event := range expected {
			if _, ok := seen[event]; !ok {
				t.Fatalf("AllHookEvents() missing %q", event)
			}
			if got := event.Family(); got != HookEventFamilyWindowManager {
				t.Fatalf("%s.Family() = %q, want %q", event, got, HookEventFamilyWindowManager)
			}
			if event.SyncEligible() {
				t.Fatalf("%s.SyncEligible() = true, want false", event)
			}
		}
	})
}

func TestAutonomyHookEventsHaveExpectedFamiliesAndSyncEligibility(t *testing.T) {
	t.Parallel()

	retiredEvents := []HookEvent{
		HookCoordinatorPreSpawn,
		HookCoordinatorSpawned,
		HookCoordinatorDecision,
		HookCoordinatorStopped,
		HookCoordinatorFailed,
		HookTaskBlocked,
		HookTaskUnblocked,
		HookTaskNeedsAttention,
		HookTaskRecovered,
		HookTaskStatusChanged,
		HookTaskRunEnqueued,
		HookTaskRunPreClaim,
		HookTaskRunPostClaim,
		HookTaskRunLeaseExtended,
		HookTaskRunLeaseExpired,
		HookTaskRunLeaseRecovered,
		HookTaskRunReleased,
		HookTaskRunCompleted,
		HookTaskRunFailed,
	}
	expected := map[HookEvent]struct {
		family       HookEventFamily
		syncEligible bool
	}{
		HookSubagentSettled:    {HookEventFamilySubagent, false},
		HookSpawnPreCreate:     {HookEventFamilySpawn, true},
		HookSpawnCreated:       {HookEventFamilySpawn, true},
		HookSpawnParentStopped: {HookEventFamilySpawn, true},
		HookSpawnTTLExpired:    {HookEventFamilySpawn, true},
		HookSpawnReaped:        {HookEventFamilySpawn, true},
	}
	seen := make(map[HookEvent]struct{}, len(AllHookEvents()))
	for _, event := range AllHookEvents() {
		seen[event] = struct{}{}
	}
	for _, event := range retiredEvents {
		if _, ok := seen[event]; ok {
			t.Fatalf("AllHookEvents() still includes retired event %q", event)
		}
		if err := event.Validate(); !errors.Is(err, ErrHookEventRetired) {
			t.Fatalf("%s.Validate() = %v, want ErrHookEventRetired", event, err)
		}
		if err := event.ValidateStored(); err != nil {
			t.Fatalf("%s.ValidateStored() = %v, want nil", event, err)
		}
	}
	for event, want := range expected {
		if _, ok := seen[event]; !ok {
			t.Fatalf("AllHookEvents() missing %q", event)
		}
		if got := event.Family(); got != want.family {
			t.Fatalf("%s.Family() = %q, want %q", event, got, want.family)
		}
		if got := event.SyncEligible(); got != want.syncEligible {
			t.Fatalf("%s.SyncEligible() = %v, want %v", event, got, want.syncEligible)
		}
	}
}

func TestSchedulerObservabilityNamesAreNotHookEvents(t *testing.T) {
	t.Parallel()

	for _, event := range []HookEvent{
		"scheduler.wake",
		"scheduler.no_match",
		"scheduler.recovery",
		"task.run.scheduler_wake",
	} {
		if err := event.Validate(); err == nil {
			t.Fatalf("%q validated as a hook event, want absent from taxonomy", event)
		}
	}
}

func TestPublishedHookEventCatalog(t *testing.T) {
	t.Parallel()

	row := regexp.MustCompile("(?m)^\\|\\s*`([a-z0-9_.]+)`\\s*\\|\\s*(yes|no|async only|Sim|Não|Só assíncrono)\\s*\\|")
	for _, lang := range []string{"docs", "docs-pt-BR"} {
		t.Run("Should publish the complete hook catalog in "+lang, func(t *testing.T) {
			t.Parallel()

			name := filepath.Join("..", "..", "packages", "site", "content", lang, "hooks", "event-catalog.mdx")
			page, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			seen := make(map[HookEvent]bool)
			for _, match := range row.FindAllStringSubmatch(string(page), -1) {
				event := HookEvent(match[1])
				if seen[event] {
					t.Errorf("duplicate event %s", event)
				}
				seen[event] = true
				if err := event.Validate(); err != nil {
					t.Error(err)
				}
				if syncMode := match[2] == "yes" || match[2] == "Sim"; syncMode != event.SyncEligible() {
					t.Errorf("%s documents sync=%t, want %t", event, syncMode, event.SyncEligible())
				}
			}
			for _, event := range AllHookEvents() {
				if !seen[event] {
					t.Errorf("missing event %s", event)
				}
			}
		})
	}
}
