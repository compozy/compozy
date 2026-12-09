package loop_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/loop"
)

const (
	watchEventsTestLoopStream       = "loop_run_events"
	watchEventsTestAutomationStream = "automation_runs"
	watchEventsTestSessionStream    = "session_events"

	loopRunEventTestStatusChanged      = "status_changed"
	loopRunEventTestNodeSucceeded      = "node_succeeded"
	loopRunEventTestNodeFailed         = "node_failed"
	loopRunEventTestExecutionCompleted = "execution.completed"
	loopRunEventTestExecutionFailed    = "execution.failed"
)

func TestSupportedWatchEventsShouldExposeSupportedContracts(t *testing.T) {
	t.Parallel()

	t.Run("Should expose exactly the shipped post-state watch event contracts", func(t *testing.T) {
		t.Parallel()

		contracts := loop.SupportedWatchEvents()
		if len(contracts) != 7 {
			t.Fatalf("SupportedWatchEvents() len = %d, want 7", len(contracts))
		}
		expected := map[hooks.HookEvent]struct {
			stream      string
			ledgerTypes []string
		}{
			hooks.HookLoopTerminal: {
				stream:      watchEventsTestLoopStream,
				ledgerTypes: []string{loopRunEventTestStatusChanged},
			},
			hooks.HookLoopNodeTerminal: {
				stream:      watchEventsTestLoopStream,
				ledgerTypes: []string{loopRunEventTestNodeSucceeded, loopRunEventTestNodeFailed},
			},
			hooks.HookLoopExecutionCompleted: {
				stream:      watchEventsTestLoopStream,
				ledgerTypes: []string{loopRunEventTestExecutionCompleted},
			},
			hooks.HookLoopExecutionFailed: {
				stream:      watchEventsTestLoopStream,
				ledgerTypes: []string{loopRunEventTestExecutionFailed},
			},
			hooks.HookAutomationRunCompleted: {
				stream:      watchEventsTestAutomationStream,
				ledgerTypes: []string{string(hooks.HookAutomationRunCompleted)},
			},
			hooks.HookAutomationRunFailed: {
				stream:      watchEventsTestAutomationStream,
				ledgerTypes: []string{string(hooks.HookAutomationRunFailed)},
			},
			hooks.HookEventPostRecord: {
				stream:      watchEventsTestSessionStream,
				ledgerTypes: []string{string(hooks.HookEventPostRecord)},
			},
		}
		catalog := hookCatalogForTest()
		for kind, contract := range contracts {
			if _, ok := catalog[kind]; !ok {
				t.Fatalf("SupportedWatchEvents()[%q] is not in AllHookEvents()", kind)
			}
			if kind == hooks.HookEventPostRecord {
				if !slices.Equal(contract.RequiredVars, []string{"session_id"}) {
					t.Fatalf(
						"SupportedWatchEvents()[%q].RequiredVars = %#v, want session_id",
						kind,
						contract.RequiredVars,
					)
				}
			} else if len(contract.RequiredVars) != 0 {
				t.Fatalf(
					"SupportedWatchEvents()[%q].RequiredVars = %#v, want empty",
					kind,
					contract.RequiredVars,
				)
			}
			if len(contract.PayloadFields) == 0 {
				t.Fatalf("SupportedWatchEvents()[%q].PayloadFields is empty", kind)
			}
			want, ok := expected[kind]
			if !ok {
				t.Fatalf("SupportedWatchEvents() contains unexpected kind %q", kind)
			}
			if contract.Stream != want.stream {
				t.Fatalf(
					"SupportedWatchEvents()[%q].Stream = %q, want %q",
					kind,
					contract.Stream,
					want.stream,
				)
			}
			if !reflect.DeepEqual(contract.LedgerTypes, want.ledgerTypes) {
				t.Fatalf(
					"SupportedWatchEvents()[%q].LedgerTypes = %#v, want %#v",
					kind,
					contract.LedgerTypes,
					want.ledgerTypes,
				)
			}
		}
		for _, unsupportedKind := range []hooks.HookEvent{
			hooks.HookAutomationJobPreFire,
			hooks.HookAutomationJobPostFire,
			hooks.HookEventPreRecord,
			hooks.HookLoopGenerationPre,
			hooks.HookLoopGatePre,
			hooks.HookLoopExecutionPreClaim,
			hooks.HookEvent("task.status_changed"),
			hooks.HookEvent("task.run.completed"),
			hooks.HookEvent("coordinator.spawned"),
			hooks.HookEvent("coordinator.stopped"),
		} {
			if _, ok := contracts[unsupportedKind]; ok {
				t.Fatalf("SupportedWatchEvents() contains unsupported or retired hook %q", unsupportedKind)
			}
		}
		nodeTerminal := contracts[hooks.HookLoopNodeTerminal]
		if !slices.Contains(nodeTerminal.LedgerTypes, loopRunEventTestNodeSucceeded) ||
			!slices.Contains(nodeTerminal.LedgerTypes, loopRunEventTestNodeFailed) {
			t.Fatalf(
				"loop.node.terminal LedgerTypes = %#v, want succeeded and failed",
				nodeTerminal.LedgerTypes,
			)
		}
		if !slices.Contains(nodeTerminal.PayloadFields, "execution_id") ||
			slices.Contains(nodeTerminal.PayloadFields, "task_id") ||
			slices.Contains(nodeTerminal.PayloadFields, "task_run_id") {
			t.Fatalf(
				"loop.node.terminal PayloadFields = %#v, want execution_id without task ids",
				nodeTerminal.PayloadFields,
			)
		}
		execCompleted := contracts[hooks.HookLoopExecutionCompleted]
		if !slices.Contains(execCompleted.PayloadFields, "execution_id") {
			t.Fatalf("loop.execution.completed PayloadFields = %#v, want execution_id", execCompleted.PayloadFields)
		}
		eventPostRecord := contracts[hooks.HookEventPostRecord]
		if slices.Contains(eventPostRecord.PayloadFields, "content") {
			t.Fatalf("event.post_record PayloadFields = %#v, want content excluded", eventPostRecord.PayloadFields)
		}
		if !slices.Contains(eventPostRecord.PayloadFields, "sequence") ||
			!slices.Contains(eventPostRecord.PayloadFields, "record_type") {
			t.Fatalf(
				"event.post_record PayloadFields = %#v, want sequence and record_type",
				eventPostRecord.PayloadFields,
			)
		}
	})
}

func hookCatalogForTest() map[hooks.HookEvent]struct{} {
	catalog := make(map[hooks.HookEvent]struct{}, len(hooks.AllHookEvents()))
	for _, event := range hooks.AllHookEvents() {
		catalog[event] = struct{}{}
	}
	return catalog
}
