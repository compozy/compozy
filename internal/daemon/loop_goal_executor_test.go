package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	workspacepkg "github.com/compozy/compozy/internal/workspace"

	"github.com/compozy/compozy/internal/acp"
	eventspkg "github.com/compozy/compozy/internal/events"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/loop/gate"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
)

// TestComposeLoopGoalExecutorShouldRegisterThroughParentActionBoundary
// Checks Goal composition through the parent action registry.
func TestComposeLoopGoalExecutorShouldRegisterThroughParentActionBoundary(t *testing.T) {
	t.Run("Should compose through the real production session Manager", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		store, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(t.TempDir(), "compozy.db"))
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := store.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		})
		manager, err := session.NewManager(session.WithHomePaths(testHomePaths(t)))
		if err != nil {
			t.Fatalf("session.NewManager() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Shutdown(testutil.Context(t)); err != nil {
				t.Errorf("Manager.Shutdown() error = %v", err)
			}
		})

		runtime := newLoopGoalProductionRuntime(
			store,
			manager,
			&loopSessionPolicyGate{},
			time.Now,
			discardLogger(),
			nil,
		)
		option, err := composeLoopGoalExecutor(
			store,
			runtime,
			inertGateEvaluator{},
			newLoopJudgeExecutionRegistry(),
			nil,
		)
		if err != nil {
			t.Fatalf("composeLoopGoalExecutor(real Manager) error = %v", err)
		}
		registry, err := looppkg.NewActionRegistry(inertActionToolRegistry{}, option)
		if err != nil {
			t.Fatalf("NewActionRegistry() error = %v", err)
		}
		executor, err := registry.Resolve(ctx, tools.Scope{}, string(dsl.ActionGoal))
		if err != nil {
			t.Fatalf("Resolve(goal) error = %v", err)
		}
		if _, ok := executor.(*goalpkg.Executor); !ok {
			t.Fatalf("resolved Goal executor = %T", executor)
		}
	})
}

func TestLoopGoalContextRuntimeShouldUseLatestTypedSessionEvidence(t *testing.T) {
	t.Run("Should return sequenced context usage and replace the advertised command set", func(t *testing.T) {
		t.Parallel()

		used := int64(8)
		size := int64(10)
		reader := staticLoopSessionEventReader{events: []store.SessionEvent{
			managedGoalContextEvent(t, 1, (acp.AgentEvent{
				Type: acp.EventTypeAvailableCommands, Title: acp.SystemEventTitleAvailableCommandsUpdate,
			}).WithAvailableCommands([]store.SessionAdvertisedCommand{{Name: "compact"}})),
			managedGoalContextEvent(t, 2, acp.AgentEvent{
				Type:  acp.EventTypeUsage,
				Usage: &acp.TokenUsage{ContextUsed: &used, ContextSize: &size},
			}),
			managedGoalContextEvent(t, 3, (acp.AgentEvent{
				Type: acp.EventTypeAvailableCommands, Title: acp.SystemEventTitleAvailableCommandsUpdate,
			}).WithAvailableCommands([]store.SessionAdvertisedCommand{{Name: "review"}})),
		}}
		runtime := &loopGoalContextRuntime{sessions: reader}
		binding := looppkg.ActionSessionBinding{SessionID: "session-context"}

		usage, err := runtime.Usage(testutil.Context(t), binding)
		if err != nil {
			t.Fatalf("Usage() error = %v", err)
		}
		if !usage.Known || usage.Used != used || usage.Size != size || usage.Sequence != 2 {
			t.Fatalf("Usage() = %#v", usage)
		}
		command, ok, err := runtime.CompactionCommand(testutil.Context(t), binding)
		if err != nil {
			t.Fatal(err)
		}
		if ok || command != "" {
			t.Fatalf("command=%q/%v", command, ok)
		}
	})
	t.Run("Should invalidate occupancy until newer usage after the terminal boundary", func(t *testing.T) {
		t.Parallel()
		reader := staticLoopSessionEventReader{events: []store.SessionEvent{
			managedGoalContextEvent(
				t,
				10,
				acp.AgentEvent{
					Type:  acp.EventTypeUsage,
					Usage: &acp.TokenUsage{ContextUsed: new(int64(190000)), ContextSize: new(int64(200000))},
				},
			),
			managedGoalContextEvent(
				t,
				12,
				acp.AgentEvent{
					Type:       acp.EventTypeCompaction,
					Compaction: &acp.CompactionObservation{CompactionID: "c1", Status: "completed", Terminal: true},
				},
			),
			managedGoalContextEvent(
				t,
				13,
				acp.AgentEvent{Type: acp.EventTypeDone, Usage: &acp.TokenUsage{InputTokens: new(int64(100))}},
			),
		}}
		runtime := loopGoalContextRuntime{sessions: reader}
		binding := looppkg.ActionSessionBinding{SessionID: "session-context"}
		usage, err := runtime.Usage(t.Context(), binding)
		if err != nil {
			t.Fatal(err)
		}
		if usage.Known {
			t.Fatalf("stale usage=%#v", usage)
		}
		pinned, err := runtime.UsageAtSequence(t.Context(), binding, 10)
		if err != nil || pinned.Known {
			t.Fatalf("stale pinned=%#v %v", pinned, err)
		}
		service := daemonLoopAPIService{goalContext: &runtime}
		snapshot, err := service.goalContextSnapshot(
			t.Context(),
			"workspace",
			goalpkg.SessionProjection{
				Checkpoint: &goalpkg.Checkpoint{
					SessionID:         binding.SessionID,
					ContextState:      "known",
					UsageSequence:     new(int64(10)),
					ContextNudgeRatio: 0.8,
				},
			},
		)
		if err != nil || snapshot.State != "unknown" || snapshot.Used != nil || snapshot.Size != nil ||
			snapshot.Ratio != nil {
			t.Fatalf("stale Goal snapshot=%#v %v", snapshot, err)
		}

		reader.events = append(
			reader.events,
			managedGoalContextEvent(
				t,
				14,
				acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{ContextUsed: new(int64(40000))}},
			),
		)
		runtime.sessions = reader
		usage, err = runtime.Usage(t.Context(), binding)
		if err != nil || usage.Known {
			t.Fatalf("used-only occupancy=%#v err=%v", usage, err)
		}
		pinned, err = runtime.UsageAtSequence(t.Context(), binding, 14)
		if err != nil || pinned.Known {
			t.Fatalf("used-only pinned occupancy=%#v err=%v", pinned, err)
		}
		reader.events = append(
			reader.events,
			managedGoalContextEvent(
				t,
				15,
				acp.AgentEvent{
					Type:  acp.EventTypeUsage,
					Usage: &acp.TokenUsage{ContextUsed: new(int64(40000)), ContextSize: new(int64(200000))},
				},
			),
		)
		runtime.sessions = reader
		usage, err = runtime.Usage(t.Context(), binding)
		if err != nil {
			t.Fatal(err)
		}
		if !usage.Known || usage.Used != 40000 || usage.Sequence != 15 {
			t.Fatalf("usage=%#v", usage)
		}
		pinned, err = runtime.UsageAtSequence(t.Context(), binding, 15)
		if err != nil || !pinned.Known || pinned.Used != 40000 {
			t.Fatalf("fresh pinned=%#v %v", pinned, err)
		}
	})
	for _, test := range []struct {
		name        string
		newer       int64
		compaction  bool
		wantUsed    int64
		wantContent int
	}{
		{name: "Should read the newest usage without the older observations", wantUsed: 2000, wantContent: 256},
		{name: "Should find an old usage behind events without occupancy", newer: 3000, wantUsed: 2000, wantContent: 2000},
		{name: "Should stop at a terminal compaction behind newer events", newer: 3000, compaction: true, wantContent: 2001},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var events []store.SessionEvent
			add := func(event acp.AgentEvent) {
				events = append(events, managedGoalContextEvent(t, int64(len(events)+1), event))
			}
			for used := int64(1); used <= 2000; used++ {
				add(acp.AgentEvent{
					Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{ContextUsed: &used, ContextSize: new(int64(4000))},
				})
			}
			if test.compaction {
				add(acp.AgentEvent{
					Type:       acp.EventTypeCompaction,
					Compaction: &acp.CompactionObservation{CompactionID: "c1", Status: "completed", Terminal: true},
				})
			}
			for range test.newer {
				add(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "work"})
			}
			content := 0
			runtime := loopGoalContextRuntime{sessions: staticLoopSessionEventReader{
				events: events, onContent: func(store.SessionEvent) { content++ },
			}}
			usage, err := runtime.Usage(t.Context(), looppkg.ActionSessionBinding{SessionID: "session-context"})
			if err != nil {
				t.Fatalf("Usage() error = %v", err)
			}
			if usage.Known == test.compaction || usage.Used != test.wantUsed {
				t.Fatalf("Usage() = %#v, want used %d", usage, test.wantUsed)
			}
			if content > test.wantContent {
				t.Fatalf("Usage() read the content of %d events, want at most %d", content, test.wantContent)
			}
		})
	}
	for _, commands := range [][]store.SessionAdvertisedCommand{{{Name: "compress"}}, {{Name: "compress"}, {Name: "compact"}}, {{Name: "Compact"}}, {{Name: "review"}}} {
		t.Run("Should share compaction command resolution for "+commands[0].Name, func(t *testing.T) {
			t.Parallel()
			runtime := loopGoalContextRuntime{
				sessions: staticLoopSessionEventReader{
					events: []store.SessionEvent{
						managedGoalContextEvent(
							t,
							1,
							(acp.AgentEvent{Type: acp.EventTypeAvailableCommands, Title: acp.SystemEventTitleAvailableCommandsUpdate}).WithAvailableCommands(
								commands,
							),
						),
					},
				},
			}
			got, ok, err := runtime.CompactionCommand(t.Context(), looppkg.ActionSessionBinding{})
			if err != nil {
				t.Fatal(err)
			}
			want, wantOK := session.ResolveCompactionCommand(commands)
			if got != want || ok != wantOK {
				t.Fatalf("command=%q/%v want=%q/%v", got, ok, want, wantOK)
			}
		})
	}
}

func TestReconstructManagedGoalPromptResultShouldRequireExactOrderedTerminalWindow(t *testing.T) {
	for _, test := range []struct{ first, current string }{
		{"completed", "failed"},
		{"failed", "completed"},
	} {
		t.Run("Should use corrected "+test.current+" status for live and recovered compaction", func(t *testing.T) {
			t.Parallel()
			promptID := "corrected-compaction"
			rows := []store.SessionEvent{
				managedGoalRecoveryEvent(t, 1, promptID, acp.AgentEvent{
					Type:       acp.EventTypeCompaction,
					Compaction: &acp.CompactionObservation{CompactionID: "c1", Status: test.first, Terminal: true},
				}),
				managedGoalRecoveryEvent(t, 2, promptID, acp.AgentEvent{
					Type:       acp.EventTypeCompaction,
					Compaction: &acp.CompactionObservation{CompactionID: "c1", Status: test.current},
				}),
				managedGoalRecoveryEvent(t, 3, promptID, acp.AgentEvent{
					Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn,
				}),
			}
			reader := staticLoopSessionEventReader{events: rows}
			result := looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 1, EventEndSeq: 3}
			live, err := readManagedGoalCompaction(t.Context(), reader,
				&store.SessionInputQueueEntry{SessionID: "session-corrected", PromptID: promptID}, result)
			if err != nil || live == nil || live.CompactionID != "c1" || live.Status != test.current {
				t.Fatalf("live compaction=%#v err=%v", live, err)
			}
			recovered, _, found, err := reconstructManagedGoalPromptResult(
				t.Context(),
				reader,
				"session-corrected",
				promptID,
			)
			if err != nil || !found || recovered.Compaction == nil || recovered.Compaction.CompactionID != "c1" ||
				recovered.Compaction.Status != test.current {
				t.Fatalf("recovered result=%#v found=%v err=%v", recovered, found, err)
			}
		})
	}
	t.Run(
		"Should recover ordered text structured output and reported zero usage across unrelated sequence gaps",
		func(t *testing.T) {
			t.Parallel()

			promptID := "goal-prompt-recovery"
			zero := int64(0)
			events := []store.SessionEvent{
				managedGoalRecoveryEvent(t, 11, promptID, acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, Text: `{"status":"complete"}`,
				}),
				managedGoalRecoveryEvent(t, 13, promptID, acp.AgentEvent{
					Type:             acp.EventTypeDone,
					StopReason:       string(looppkg.ActionStopEndTurn),
					PromptStopReason: acp.PromptStopReasonEndTurn,
					Usage:            &acp.TokenUsage{TotalTokens: &zero},
				}),
				managedGoalRecoveryEvent(t, 14, promptID, acp.AgentEvent{
					Type: eventspkg.TranscriptMarkerCreated, Text: "terminal metadata",
				}),
			}
			result, terminalAt, found, err := reconstructManagedGoalPromptResult(
				testutil.Context(t), staticLoopSessionEventReader{events: events}, "session-recovery", promptID,
			)
			if err != nil {
				t.Fatalf("reconstructManagedGoalPromptResult() error = %v", err)
			}
			if !found || result.PromptID != promptID || result.Outcome != looppkg.ActionPromptOutcomeCompleted ||
				result.StopReason != looppkg.ActionStopEndTurn || result.Text != `{"status":"complete"}` ||
				string(result.Structured) != `{"status":"complete"}` || result.EventStartSeq != 11 ||
				result.EventEndSeq != 13 || result.TokensUsed != 0 || !result.TokensReported ||
				!terminalAt.Equal(events[1].Timestamp) {
				t.Fatalf("recovered terminal = %#v at %s found=%t", result, terminalAt, found)
			}
		},
	)

	t.Run("Should reject negative or overflowing cumulative usage", func(t *testing.T) {
		t.Parallel()

		negative := int64(-1)
		maximum := int64(math.MaxInt64)
		one := int64(1)
		cases := []struct {
			name  string
			usage *acp.TokenUsage
		}{
			{name: "negative total", usage: &acp.TokenUsage{TotalTokens: &negative}},
			{name: "overflowing components", usage: &acp.TokenUsage{InputTokens: &maximum, OutputTokens: &one}},
		}
		for _, tc := range cases {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()

				promptID := "goal-prompt-invalid-usage"
				events := []store.SessionEvent{
					managedGoalRecoveryEvent(t, 31, promptID, acp.AgentEvent{
						Type: acp.EventTypeAgentMessage, Text: "partial", Usage: tc.usage,
					}),
					managedGoalRecoveryEvent(t, 32, promptID, acp.AgentEvent{
						Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn,
					}),
				}
				if _, _, _, err := reconstructManagedGoalPromptResult(
					testutil.Context(t), staticLoopSessionEventReader{events: events}, "session-recovery", promptID,
				); err == nil {
					t.Fatal("reconstructManagedGoalPromptResult(invalid usage) error = nil")
				}
			})
		}
	})

	t.Run("Should reject unordered foreign or multiply terminal windows", func(t *testing.T) {
		t.Parallel()

		promptID := "goal-prompt-invalid-window"
		validMessage := managedGoalRecoveryEvent(t, 21, promptID, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, Text: "partial",
		})
		validDone := managedGoalRecoveryEvent(t, 22, promptID, acp.AgentEvent{
			Type:             acp.EventTypeDone,
			StopReason:       string(looppkg.ActionStopEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		})
		foreign := managedGoalRecoveryEvent(t, 22, "goal-prompt-other", acp.AgentEvent{
			Type:             acp.EventTypeDone,
			StopReason:       string(looppkg.ActionStopEndTurn),
			PromptStopReason: acp.PromptStopReasonEndTurn,
		})
		duplicate := validDone
		duplicate.Sequence = validMessage.Sequence
		descending := validDone
		descending.Sequence = validMessage.Sequence - 1
		secondTerminal := managedGoalRecoveryEvent(t, 23, promptID, acp.AgentEvent{
			Type: acp.EventTypeError, Error: "late duplicate terminal",
		})
		cases := []struct {
			name   string
			events []store.SessionEvent
		}{
			{name: "duplicate sequence", events: []store.SessionEvent{validMessage, duplicate}},
			{name: "descending sequence", events: []store.SessionEvent{validMessage, descending}},
			{name: "foreign prompt", events: []store.SessionEvent{validMessage, foreign}},
			{name: "multiple terminals", events: []store.SessionEvent{validMessage, validDone, secondTerminal}},
		}
		for _, tc := range cases {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()

				result, _, found, err := reconstructManagedGoalPromptResult(
					testutil.Context(t), staticLoopSessionEventReader{events: tc.events},
					"session-recovery", promptID,
				)
				if err != nil {
					t.Fatalf("reconstructManagedGoalPromptResult() error = %v", err)
				}
				if found || result.PromptID != "" {
					t.Fatalf("invalid recovery result = %#v found=%t", result, found)
				}
			})
		}
	})
}

func TestReadManagedGoalPromptOutputShouldIgnoreOnlyCorrelatedAuxiliaryEvents(t *testing.T) {
	t.Run("Should preserve streamed JSON and whitespace during read and recovery", func(t *testing.T) {
		t.Parallel()

		promptID := "goal-prompt-streamed-output"
		chunks := []string{
			`{"sta`,
			`tus":"complete","summary":"Studio`,
			" ",
			`delivery finished","tasks":[{"id":"task_01"},{"id":"task_02"}]}`,
		}
		want := strings.Join(chunks, "")
		events := make([]store.SessionEvent, 0, len(chunks)+1)
		for index, chunk := range chunks {
			events = append(events, managedGoalRecoveryEvent(t, int64(index+1), promptID, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, Text: chunk,
			}))
		}
		endSequence := int64(len(events) + 1)
		events = append(events, managedGoalRecoveryEvent(t, endSequence, promptID, acp.AgentEvent{
			Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn,
		}))
		reader := staticLoopSessionEventReader{events: events}
		text, structured, err := readManagedGoalPromptOutput(
			t.Context(), reader,
			&store.SessionInputQueueEntry{SessionID: "session-streamed", PromptID: promptID},
			looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 1, EventEndSeq: endSequence},
		)
		if err != nil {
			t.Fatalf("readManagedGoalPromptOutput() error = %v", err)
		}
		if text != want || string(structured) != want {
			t.Errorf("managed Goal output = text:%q structured:%s, want %q", text, structured, want)
		}
		recovered, _, found, err := reconstructManagedGoalPromptResult(
			t.Context(),
			reader,
			"session-streamed",
			promptID,
		)
		if err != nil {
			t.Fatalf("reconstructManagedGoalPromptResult() error = %v", err)
		}
		if !found || recovered.Text != want || string(recovered.Structured) != want {
			t.Errorf("recovered Goal output = %#v found=%t, want %q", recovered, found, want)
		}
	})

	t.Run(
		"Should read an ordered prompt across foreign sequence gaps and trailing transcript metadata",
		func(t *testing.T) {
			t.Parallel()

			promptID := "goal-prompt-output"
			events := []store.SessionEvent{
				managedGoalRecoveryEvent(t, 31, promptID, acp.AgentEvent{
					Type: acp.EventTypeSyntheticReentry, Text: "managed objective",
				}),
				managedGoalRecoveryEvent(t, 33, promptID, acp.AgentEvent{
					Type: acp.EventTypeAgentMessage, Text: `{"status":"complete"}`,
				}),
				managedGoalRecoveryEvent(t, 34, promptID, acp.AgentEvent{
					Type:             acp.EventTypeDone,
					PromptStopReason: acp.PromptStopReasonEndTurn,
				}),
				managedGoalRecoveryEvent(t, 35, promptID, acp.AgentEvent{
					Type: eventspkg.TranscriptMarkerCreated, Text: "terminal metadata",
				}),
			}
			text, structured, err := readManagedGoalPromptOutput(
				testutil.Context(t),
				staticLoopSessionEventReader{events: events},
				&store.SessionInputQueueEntry{SessionID: "session-recovery", PromptID: promptID},
				looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 31, EventEndSeq: 34},
			)
			if err != nil {
				t.Fatalf("readManagedGoalPromptOutput() error = %v", err)
			}
			if text != `{"status":"complete"}` || string(structured) != text {
				t.Fatalf("managed Goal output = text:%q structured:%s", text, structured)
			}
		},
	)

	t.Run("Should preserve a terminal followed by provider telemetry", func(t *testing.T) {
		t.Parallel()
		promptID := "goal-prompt-telemetry"
		events := []store.SessionEvent{
			managedGoalRecoveryEvent(t, 41, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "reply"}),
			managedGoalRecoveryEvent(
				t,
				42,
				promptID,
				acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn},
			),
			managedGoalRecoveryEvent(
				t,
				43,
				promptID,
				acp.AgentEvent{Type: acp.EventTypeUsage, Usage: &acp.TokenUsage{InputTokens: new(int64(20))}},
			),
			managedGoalRecoveryEvent(
				t,
				44,
				promptID,
				acp.AgentEvent{Type: acp.EventTypeSystem, Title: "available_commands_update"},
			),
			managedGoalRecoveryEvent(t, 45, promptID, acp.AgentEvent{Type: eventspkg.SessionTurnQuiesced}),
		}
		text, _, err := readManagedGoalPromptOutput(t.Context(), staticLoopSessionEventReader{events: events},
			&store.SessionInputQueueEntry{SessionID: "session-recovery", PromptID: promptID},
			looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 41, EventEndSeq: 42})
		if err != nil || text != "reply" {
			t.Fatalf("terminal with telemetry = %q, %v", text, err)
		}
	})

	t.Run("Should ignore non-ACP session lifecycle and hook events during read and recovery", func(t *testing.T) {
		t.Parallel()

		promptID := "goal-prompt-mcp-lifecycle"
		ts := time.Date(2026, 7, 10, 21, 35, 0, 0, time.UTC)
		events := []store.SessionEvent{
			{
				Sequence: 50, SessionID: "session-recovery", TurnID: promptID,
				Type: session.EventTypeMCPChanged, Timestamp: ts,
				Content: `{"mcp_summary":{"usable":0,"attention":0,"pending_reload":false}}`,
			},
			{
				Sequence: 51, SessionID: "session-recovery", TurnID: promptID,
				Type: session.EventTypeMCPReloaded, Timestamp: ts.Add(time.Second),
				Content: `{"outcome":"applied"}`,
			},
			managedGoalRecoveryEvent(t, 52, promptID, acp.AgentEvent{
				Type: acp.EventTypeSyntheticReentry, Text: "managed objective",
			}),
			managedGoalRecoveryEvent(t, 53, promptID, acp.AgentEvent{
				Type: acp.EventTypeAgentMessage, Text: `{"status":"complete"}`,
			}),
			managedGoalRecoveryEvent(t, 54, promptID, acp.AgentEvent{
				Type:             acp.EventTypeDone,
				PromptStopReason: acp.PromptStopReasonEndTurn,
				Usage:            &acp.TokenUsage{TotalTokens: new(int64(4))},
			}),
			{
				Sequence: 55, SessionID: "session-recovery", TurnID: promptID,
				Type: session.EventTypeMCPChanged, Timestamp: ts.Add(2 * time.Second),
				Content: `{"mcp_summary":{"usable":1,"attention":0,"pending_reload":true}}`,
			},
			{
				Sequence: 56, SessionID: "session-recovery", TurnID: promptID,
				Type: eventspkg.HookDispatchComplete, Timestamp: ts.Add(3 * time.Second),
				Content: `{"type":"hook.dispatch.complete"}`,
			},
			managedGoalRecoveryEvent(t, 57, promptID, acp.AgentEvent{
				Type:  acp.EventTypeUsage,
				Usage: &acp.TokenUsage{TotalTokens: new(int64(11))},
			}),
			managedGoalRecoveryEvent(t, 58, promptID, acp.AgentEvent{
				Type: acp.EventTypeAvailableCommands,
			}),
		}
		reader := staticLoopSessionEventReader{events: events}
		entry := &store.SessionInputQueueEntry{SessionID: "session-recovery", PromptID: promptID}
		result := looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 52, EventEndSeq: 54}

		text, structured, err := readManagedGoalPromptOutput(t.Context(), reader, entry, result)
		if err != nil {
			t.Fatalf("readManagedGoalPromptOutput() error = %v", err)
		}
		if text != `{"status":"complete"}` || string(structured) != text {
			t.Fatalf("managed Goal output = text:%q structured:%s", text, structured)
		}

		recovered, _, found, err := reconstructManagedGoalPromptResult(
			t.Context(), reader, "session-recovery", promptID,
		)
		if err != nil {
			t.Fatalf("reconstructManagedGoalPromptResult() error = %v", err)
		}
		if !found || recovered.EventStartSeq != 52 || recovered.EventEndSeq != 54 ||
			recovered.Text != text || string(recovered.Structured) != text ||
			!recovered.TokensReported || recovered.TokensUsed != 11 ||
			recovered.Outcome != looppkg.ActionPromptOutcomeCompleted ||
			recovered.StopReason != looppkg.ActionStopEndTurn {
			t.Fatalf("recovered Goal result = %#v found=%t", recovered, found)
		}

		events = append(events, managedGoalRecoveryEvent(t, 59, promptID, acp.AgentEvent{
			Type: acp.EventTypeAgentMessage, Text: "late",
		}))
		lateReader := staticLoopSessionEventReader{events: events}
		if _, _, err := readManagedGoalPromptOutput(t.Context(), lateReader, entry, result); !errors.Is(
			err, looppkg.ErrTransitionConflict,
		) {
			t.Fatalf("readManagedGoalPromptOutput(late) error = %v, want transition conflict", err)
		}
		if lateResult, _, lateFound, lateErr := reconstructManagedGoalPromptResult(
			t.Context(), lateReader, "session-recovery", promptID,
		); lateErr != nil || lateFound || lateResult.PromptID != "" {
			t.Fatalf("reconstructManagedGoalPromptResult(late) = %#v found=%t err=%v", lateResult, lateFound, lateErr)
		}
	})

	t.Run("Should read and recover a prompt with tools without their payloads", func(t *testing.T) {
		t.Parallel()

		promptID := "goal-prompt-tools"
		tool := func(sequence int64, kind string) store.SessionEvent {
			return managedGoalRecoveryEvent(t, sequence, promptID, acp.AgentEvent{
				Type: kind, ToolCallID: "tool-1", Raw: json.RawMessage(`{"rawOutput":{"stdout":"payload"}}`),
			})
		}
		events := []store.SessionEvent{
			tool(61, acp.EventTypeToolCall),
			managedGoalRecoveryEvent(t, 62, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "first "}),
			tool(63, acp.EventTypeToolResult),
			managedGoalRecoveryEvent(t, 64, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "second"}),
			managedGoalRecoveryEvent(t, 65, promptID, acp.AgentEvent{
				Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn,
				Usage: &acp.TokenUsage{TotalTokens: new(int64(9))},
			}),
		}
		reader := staticLoopSessionEventReader{events: events, onContent: func(row store.SessionEvent) {
			if row.Type == acp.EventTypeToolCall || row.Type == acp.EventTypeToolResult {
				t.Errorf("read the payload of %s event %d", row.Type, row.Sequence)
			}
		}}
		entry := &store.SessionInputQueueEntry{SessionID: "session-recovery", PromptID: promptID}
		result := looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 61, EventEndSeq: 65}
		text, _, err := readManagedGoalPromptOutput(t.Context(), reader, entry, result)
		if err != nil || text != "first second" {
			t.Fatalf("readManagedGoalPromptOutput() = %q, %v", text, err)
		}
		recovered, _, found, err := reconstructManagedGoalPromptResult(
			t.Context(), reader, "session-recovery", promptID,
		)
		if err != nil || !found || recovered.Text != text || recovered.EventStartSeq != 61 ||
			recovered.EventEndSeq != 65 || recovered.TokensUsed != 9 {
			t.Fatalf("recovered Goal result = %#v found=%t err=%v", recovered, found, err)
		}

		reader.events = append(reader.events, tool(66, acp.EventTypeToolResult))
		if _, _, err := readManagedGoalPromptOutput(t.Context(), reader, entry, result); !errors.Is(
			err, looppkg.ErrTransitionConflict,
		) {
			t.Fatalf("readManagedGoalPromptOutput(late tool) error = %v, want transition conflict", err)
		}
		if _, _, found, err := reconstructManagedGoalPromptResult(
			t.Context(), reader, "session-recovery", promptID,
		); err != nil || found {
			t.Fatalf("reconstructManagedGoalPromptResult(late tool) found=%t err=%v", found, err)
		}
	})

	t.Run("Should reject a turn that changes between the metadata read and the content read", func(t *testing.T) {
		t.Parallel()

		promptID := "goal-prompt-changed"
		events := []store.SessionEvent{
			managedGoalRecoveryEvent(t, 71, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "first "}),
			managedGoalRecoveryEvent(t, 72, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "second"}),
			managedGoalRecoveryEvent(t, 73, promptID, acp.AgentEvent{
				Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn,
			}),
		}
		// The content read misses a message that the metadata read returned.
		reader := staticLoopSessionEventReader{events: events, content: []store.SessionEvent{events[0], events[2]}}
		text, _, err := readManagedGoalPromptOutput(
			t.Context(),
			reader,
			&store.SessionInputQueueEntry{SessionID: "session-recovery", PromptID: promptID},
			looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 71, EventEndSeq: 73},
		)
		if !errors.Is(err, looppkg.ErrTransitionConflict) {
			t.Fatalf("readManagedGoalPromptOutput() = %q, %v, want transition conflict", text, err)
		}
	})

	t.Run("Should reject a result-bearing event after the terminal frame", func(t *testing.T) {
		t.Parallel()

		promptID := "goal-prompt-output-late"
		events := []store.SessionEvent{
			managedGoalRecoveryEvent(t, 41, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "reply"}),
			managedGoalRecoveryEvent(t, 42, promptID, acp.AgentEvent{
				Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonEndTurn,
			}),
			managedGoalRecoveryEvent(t, 43, promptID, acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "late"}),
		}
		_, _, err := readManagedGoalPromptOutput(
			testutil.Context(t),
			staticLoopSessionEventReader{events: events},
			&store.SessionInputQueueEntry{SessionID: "session-recovery", PromptID: promptID},
			looppkg.ActionPromptResult{PromptID: promptID, EventStartSeq: 41, EventEndSeq: 42},
		)
		if !errors.Is(err, looppkg.ErrTransitionConflict) {
			t.Fatalf("readManagedGoalPromptOutput() error = %v, want transition conflict", err)
		}
	})
}

func TestLoopGoalManagedLifecycleShouldInvalidateAfterClaim(t *testing.T) {
	t.Run("Should invalidate after claim and before returning submission", func(t *testing.T) {
		t.Parallel()
		s, owner := newManagedLifecycleClaimStore()
		s.claimed = goalpkg.ClaimedPrompt{Checkpoint: goalpkg.Checkpoint{Phase: "prompting"}, DispatchToken: "token"}
		invalidations := 0
		lifecycle := &loopGoalManagedInputLifecycle{store: s, now: time.Now, binder: &loopActionSessionBinder{
			goalToolsChanged: func() {
				if s.claimCalls != 1 || s.checkpoint.Phase != "prompting" {
					t.Fatalf("claim calls = %d, phase = %q at invalidation", s.claimCalls, s.checkpoint.Phase)
				}
				invalidations++
			},
		}}
		_, err := lifecycle.BeginSubmission(t.Context(), session.ManagedInputClaim{Owner: owner})
		if err != nil || invalidations != 1 {
			t.Fatalf("submission error=%v invalidations=%d", err, invalidations)
		}
	})
}

func TestLoopGoalManagedLifecycleShouldClassifyClaimCommitEvidence(t *testing.T) {
	t.Run("Should defer a queued ticket before claim when preceding input registered a wait", func(t *testing.T) {
		t.Parallel()
		s, owner := newManagedLifecycleClaimStore()
		lifecycle := &loopGoalManagedInputLifecycle{
			store: s,
			waits: daemonGoalWaitReaderFunc(
				func(context.Context, looppkg.ActionSessionBinding) (bool, error) { return true, nil },
			),
		}
		_, err := lifecycle.BeginSubmission(t.Context(), session.ManagedInputClaim{Owner: owner})
		effect, ok := errors.AsType[*session.ManagedInputEffectError](err)
		if !ok || effect.Certainty != session.EffectKnownFalse || effect.Finalized ||
			effect.ReasonCode != string(looppkg.ReasonCodeGoalWaitDeferred) ||
			s.claimCalls != 0 {
			t.Fatalf("defer = %#v; claim calls=%d", err, s.claimCalls)
		}
	})
	// IT-032: a pause that commits after selection makes the store refuse the claim; the never-submitted
	// ticket is deferred like a wait, not recorded as a failed Goal attempt.
	t.Run("Should defer a claim refused because the instance paused", func(t *testing.T) {
		t.Parallel()
		storeStub, owner := newManagedLifecycleClaimStore()
		storeStub.claimErr = &looppkg.ReasonError{
			Code: "agent_instance_paused",
			Err:  fmt.Errorf("%w: resume agent instance ainst-1 first", looppkg.ErrTransitionConflict),
		}
		lifecycle := &loopGoalManagedInputLifecycle{store: storeStub, now: time.Now}
		_, err := lifecycle.BeginSubmission(testutil.Context(t), session.ManagedInputClaim{Owner: owner})
		effect, ok := errors.AsType[*session.ManagedInputEffectError](err)
		if !ok || effect.Certainty != session.EffectKnownFalse || effect.Finalized ||
			effect.ReasonCode != string(looppkg.ReasonCodeGoalWaitDeferred) {
			t.Fatalf("paused claim = %#v, want a non-final wait deferral", err)
		}
	})
	t.Run("Should recover a committed claim only from its exact durable token digest", func(t *testing.T) {
		t.Parallel()

		claimErr := errors.New("commit acknowledgement lost")
		token := "dispatch-token-committed"
		storeStub, owner := newManagedLifecycleClaimStore()
		storeStub.claimed = goalpkg.ClaimedPrompt{
			Checkpoint:    goalpkg.Checkpoint{TurnsUsed: 1},
			DispatchToken: token,
		}
		storeStub.claimErr = claimErr
		storeStub.entry.Status = store.SessionInputQueueStatusDispatching
		storeStub.entry.DispatchTokenHash = managedGoalDispatchTokenHash(token)
		lifecycle := &loopGoalManagedInputLifecycle{store: storeStub, now: time.Now}

		submission, err := lifecycle.BeginSubmission(testutil.Context(t), session.ManagedInputClaim{Owner: owner})
		if err != nil {
			t.Fatalf("BeginSubmission() error = %v", err)
		}
		if submission.Owner != owner || submission.DispatchToken != token {
			t.Fatalf("recovered submission = %#v", submission)
		}
	})

	t.Run("Should prove known false only from an unchanged prepared row", func(t *testing.T) {
		t.Parallel()

		claimErr := errors.New("claim rolled back")
		storeStub, owner := newManagedLifecycleClaimStore()
		storeStub.claimErr = claimErr
		lifecycle := &loopGoalManagedInputLifecycle{store: storeStub, now: time.Now}

		_, err := lifecycle.BeginSubmission(testutil.Context(t), session.ManagedInputClaim{Owner: owner})
		effectErr, effectErrMatched := errors.AsType[*session.ManagedInputEffectError](err)
		if !effectErrMatched || effectErr.Certainty != session.EffectKnownFalse ||
			effectErr.Finalized || !errors.Is(err, claimErr) {
			t.Fatalf("BeginSubmission() error = %#v, want non-final known-false claim", err)
		}
	})

	t.Run("Should classify unavailable durable proof as effect unknown", func(t *testing.T) {
		t.Parallel()

		claimErr := errors.New("claim outcome unknown")
		lookupErr := errors.New("durable lookup unavailable")
		storeStub, owner := newManagedLifecycleClaimStore()
		storeStub.claimErr = claimErr
		storeStub.entryErr = lookupErr
		storeStub.entryErrAfter = 1
		lifecycle := &loopGoalManagedInputLifecycle{store: storeStub, now: time.Now}

		_, err := lifecycle.BeginSubmission(testutil.Context(t), session.ManagedInputClaim{Owner: owner})
		effectErr, effectErrMatched := errors.AsType[*session.ManagedInputEffectError](err)
		if !effectErrMatched || effectErr.Certainty != session.EffectUnknown ||
			effectErr.Finalized || !errors.Is(err, claimErr) || !errors.Is(err, lookupErr) {
			t.Fatalf("BeginSubmission() error = %#v, want non-final effect-unknown claim", err)
		}
	})

	t.Run("Should durably finalize a conflicting intermediate claim as ambiguous", func(t *testing.T) {
		t.Parallel()

		claimErr := errors.New("claim acknowledgement conflicted")
		storeStub, owner := newManagedLifecycleClaimStore()
		storeStub.claimErr = claimErr
		storeStub.entry.Status = store.SessionInputQueueStatusDispatching
		storeStub.entry.DispatchTokenHash = managedGoalDispatchTokenHash("different-token")
		lifecycle := &loopGoalManagedInputLifecycle{store: storeStub, now: time.Now}

		_, err := lifecycle.BeginSubmission(testutil.Context(t), session.ManagedInputClaim{Owner: owner})
		effectErr, effectErrMatched := errors.AsType[*session.ManagedInputEffectError](err)
		if !effectErrMatched || effectErr.Certainty != session.EffectUnknown ||
			!effectErr.Finalized || storeStub.ambiguousCalls != 1 || !errors.Is(err, claimErr) {
			t.Fatalf(
				"BeginSubmission() error = %#v ambiguous calls = %d, want finalized effect-unknown",
				err,
				storeStub.ambiguousCalls,
			)
		}
	})
}

func TestLoopGoalJudgeEvaluatorShouldReturnAggregateUsage(t *testing.T) {
	t.Run("Should return the exact gate judge token total including reported zero semantics", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 7, 10, 21, 0, 0, 0, time.UTC)
		run := looppkg.Run{
			ID: "looprun-goal-judge-usage", WorkspaceID: "workspace-goal-judge-usage",
			ProfileID: "profile-marketing",
			LoopName:  "goal-judge-usage", Status: looppkg.StatusRunning,
			CreatedAt: now, StartedAt: now, Inputs: map[string]any{},
		}

		applyLoopRunPinningForTest(t, &run, now)
		storeStub := goalJudgeLoopStore{
			run: run,
			snapshot: looppkg.DefinitionSnapshot{
				WorkspaceID: run.WorkspaceID, Digest: run.DefinitionDigest,
				Version: run.DefinitionVersion, Definition: run.DefinitionSnapshot,
			},
		}
		var gotJudgeReq gate.JudgeRequest
		evaluator := gate.NewEvaluator(gate.WithJudgeRunner(goalJudgeRunnerFunc(
			func(_ context.Context, req gate.JudgeRequest) (gate.JudgeResponse, error) {
				gotJudgeReq = req
				const evidenceHeading = "\nJudge rubric:\nCheck\n\n" +
					"Authoritative completed candidate evidence"
				if strings.Contains(req.Rubric, "Review attempt:") ||
					!strings.Contains(req.Rubric, evidenceHeading) ||
					!strings.Contains(req.Rubric, "Candidate text:\nThe implementation satisfies the criterion.") ||
					!strings.Contains(req.Rubric, "Candidate structured output:\n{\"status\":\"complete\"}") {
					t.Fatalf("Goal judge rubric = %q, want unchanged rubric plus authoritative candidate", req.Rubric)
				}
				if req.ParentSessionID != "sess-bound-goal" {
					t.Fatalf("judge parent = %q", req.ParentSessionID)
				}
				if req.CorrelationID != "judge-attempt-usage" {
					t.Fatalf("Goal judge correlation id = %q, want judge-attempt-usage", req.CorrelationID)
				}
				return gate.JudgeResponse{
					Raw:        `{"verdict":"approved","evidence":{"checked":true}}`,
					TokensUsed: 9, TokensReported: true,
				}, nil
			},
		)))
		adapter := &loopGoalJudgeEvaluator{
			store: &storeStub, evaluator: evaluator, executions: newLoopJudgeExecutionRegistry(),
		}
		result, err := adapter.EvaluateGoal(testutil.Context(t), goalpkg.JudgeRequest{
			SessionID: "sess-bound-goal",
			AttemptID: "judge-attempt-usage",
			Key: goalpkg.TurnKey{
				WorkspaceID: run.WorkspaceID, LoopRunID: run.ID,
				Generation: 1, NodeID: "converge", ItemIndex: 0,
			},
			Turn: 1,
			Criteria: []dsl.GateCriterion{{
				ID: "judge", Type: dsl.CriterionAgentJudge, Agent: "reviewer", Rubric: "Check",
			}},
			Result: looppkg.ActionPromptResult{
				Text:       "The implementation satisfies the criterion.",
				Structured: json.RawMessage(`{"status":"complete"}`),
			},
		})
		if err != nil {
			t.Fatalf("EvaluateGoal() error = %v", err)
		}
		if got, want := gotJudgeReq.LoopRunID, string(run.ID); got != want {
			t.Fatalf("JudgeRequest.LoopRunID = %q, want %q", got, want)
		}

		if got, want := gotJudgeReq.ProfileID, run.ProfileID; got != want {
			t.Fatalf("JudgeRequest.ProfileID = %q, want %q", got, want)
		}
		if result.Verdict.Outcome != gate.VerdictOutcomeApproved ||
			result.TokensUsed != 9 || !result.TokensReported {
			t.Fatalf("Goal judge result = %#v", result)
		}
	})
}

func TestLoopGoalJudgeEvaluatorShouldEvaluateDeterministicJudges(t *testing.T) {
	t.Run("Should approve a command-only Goal judge without an agent verdict source", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 8, 8, 3, 0, 0, 0, time.UTC)
		run := looppkg.Run{
			ID: "looprun-goal-judge-command", WorkspaceID: "workspace-goal-judge-command",
			LoopName: "goal-judge-command", Status: looppkg.StatusRunning,
			CreatedAt: now, StartedAt: now, Inputs: map[string]any{},
		}

		applyLoopRunPinningForTest(t, &run, now)
		storeStub := goalJudgeLoopStore{
			run: run,
			snapshot: looppkg.DefinitionSnapshot{
				WorkspaceID: run.WorkspaceID, Digest: run.DefinitionDigest,
				Version: run.DefinitionVersion, Definition: run.DefinitionSnapshot,
			},
		}
		var gotCommand gate.CommandRequest
		evaluator := gate.NewEvaluator(gate.WithCommandRunner(goalCommandRunnerFunc(
			func(_ context.Context, req gate.CommandRequest) (gate.CommandResult, error) {
				gotCommand = req
				return gate.CommandResult{ExitCode: 0}, nil
			},
		)))
		adapter := &loopGoalJudgeEvaluator{
			store: &storeStub, evaluator: evaluator, executions: newLoopJudgeExecutionRegistry(),
		}
		result, err := adapter.EvaluateGoal(testutil.Context(t), goalpkg.JudgeRequest{
			AttemptID: "judge-attempt-command",
			Key: goalpkg.TurnKey{
				WorkspaceID: run.WorkspaceID, LoopRunID: run.ID,
				Generation: 1, NodeID: "implementar", ItemIndex: 0,
			},
			Turn: 1,
			Criteria: []dsl.GateCriterion{{
				ID: "tasks_completed", Type: dsl.CriterionCommand, Check: "check-tasks-completed",
			}},
			Result: looppkg.ActionPromptResult{Text: "all tasks are completed"},
		})
		if err != nil {
			t.Fatalf("EvaluateGoal(command-only judge) error = %v", err)
		}
		if result.Verdict.Outcome != gate.VerdictOutcomeApproved || result.Verdict.Broken {
			t.Fatalf("command-only Goal judge verdict = %#v, want approved", result.Verdict)
		}
		if gotCommand.Command != "check-tasks-completed" || gotCommand.GateID != "implementar:goal-judge" {
			t.Fatalf("command request = %#v, want the authored check on the goal-judge gate", gotCommand)
		}
	})
}

type goalJudgeLoopStore struct {
	looppkg.Store
	run      looppkg.Run
	snapshot looppkg.DefinitionSnapshot
}

func (s *goalJudgeLoopStore) GetLoopRun(
	context.Context,
	looppkg.WorkspaceID,
	looppkg.RunID,
) (looppkg.Run, error) {
	return s.run, nil
}

func (s *goalJudgeLoopStore) GetLoopDefinitionSnapshot(
	context.Context,
	looppkg.WorkspaceID, string,
	string,
) (looppkg.DefinitionSnapshot, error) {
	return s.snapshot, nil
}

type goalJudgeRunnerFunc func(context.Context, gate.JudgeRequest) (gate.JudgeResponse, error)

func (f goalJudgeRunnerFunc) Judge(
	ctx context.Context,
	req gate.JudgeRequest,
) (gate.JudgeResponse, error) {
	return f(ctx, req)
}

type goalCommandRunnerFunc func(context.Context, gate.CommandRequest) (gate.CommandResult, error)

func (f goalCommandRunnerFunc) RunCommand(
	ctx context.Context,
	req gate.CommandRequest,
) (gate.CommandResult, error) {
	return f(ctx, req)
}

type managedLifecycleClaimStore struct {
	loopGoalManagedRuntimeStore
	entry          store.SessionInputQueueEntry
	entryErr       error
	entryErrAfter  int
	entryCalls     int
	exec           execution.Execution
	run            looppkg.Run
	checkpoint     goalpkg.Checkpoint
	claimed        goalpkg.ClaimedPrompt
	claimCalls     int
	claimErr       error
	ambiguousCalls int
}

func newManagedLifecycleClaimStore() (*managedLifecycleClaimStore, session.ManagedInputOwner) {
	runGeneration := int64(1)
	controlEpoch := int64(2)
	bindingEpoch := int64(3)
	owner := session.ManagedInputOwner{
		QueueEntryID: "goalq-claim", SessionID: "session-claim", OwnerKind: "goal",
		LoopRunID: "looprun-claim", TaskRunID: "taskrun-claim", RunGeneration: runGeneration,
		PromptAttempt: 0, ControlEpoch: controlEpoch, BindingEpoch: bindingEpoch,
		PromptID: "goal-prompt-claim", PromptKind: "work",
	}
	key := goalpkg.TurnKey{
		WorkspaceID: "workspace-claim", LoopRunID: looppkg.RunID(owner.LoopRunID),
		Generation: 1, NodeID: "converge", ItemIndex: 0,
	}
	return &managedLifecycleClaimStore{
		entry: store.SessionInputQueueEntry{
			ID: owner.QueueEntryID, SessionID: owner.SessionID, Status: store.SessionInputQueueStatusQueued,
			OwnerKind: owner.OwnerKind, LoopRunID: owner.LoopRunID, TaskRunID: owner.TaskRunID,
			RunGeneration: &runGeneration, OwnerEpoch: &controlEpoch, BindingEpoch: &bindingEpoch,
			PromptID: owner.PromptID, PromptKind: owner.PromptKind, PromptAttempt: owner.PromptAttempt,
		},
		exec: execution.Execution{
			ID: owner.TaskRunID, LoopRunID: owner.LoopRunID,
			Metadata: json.RawMessage(
				`{"generation":1,"node_id":"converge","item_index":0,"attempt":1,"epoch":0,"goal_segment_epoch":2}`,
			),
		},
		run: looppkg.Run{ID: key.LoopRunID, WorkspaceID: key.WorkspaceID},
		checkpoint: goalpkg.Checkpoint{
			Key: key, ControlEpoch: controlEpoch, BindingEpoch: bindingEpoch,
			ExecutionID: owner.TaskRunID, QueueEntryID: owner.QueueEntryID,
			PromptID: owner.PromptID, PromptKind: owner.PromptKind, PromptAttempt: owner.PromptAttempt,
			SessionID: owner.SessionID, BindingHandle: "goal:claim", Phase: "queued", Status: "active",
			TurnLimit: 3, ContextState: loopManagedContextStateUnknown, ContextNudgeRatio: 0.8,
		},
	}, owner
}

func (s *managedLifecycleClaimStore) GetSessionInputQueueEntryByID(
	context.Context,
	string,
) (store.SessionInputQueueEntry, error) {
	s.entryCalls++
	if s.entryErr != nil && (s.entryErrAfter == 0 || s.entryCalls > s.entryErrAfter) {
		return store.SessionInputQueueEntry{}, s.entryErr
	}
	return s.entry, nil
}

func (s *managedLifecycleClaimStore) GetExecution(context.Context, string) (execution.Execution, error) {
	return s.exec, nil
}

func (s *managedLifecycleClaimStore) GetLoopRunByID(context.Context, looppkg.RunID) (looppkg.Run, error) {
	return s.run, nil
}

func (s *managedLifecycleClaimStore) LoadCheckpoint(
	context.Context,
	goalpkg.TurnKey,
) (goalpkg.Checkpoint, error) {
	return s.checkpoint, nil
}

func (s *managedLifecycleClaimStore) FlushAndCheck(
	context.Context,
	goalpkg.BudgetBoundarySnapshot,
) (goalpkg.BudgetDecision, error) {
	return goalpkg.BudgetDecision{Allowed: true, BudgetVersion: 7}, nil
}

func (s *managedLifecycleClaimStore) BudgetAllows(
	context.Context,
	goalpkg.BudgetBoundarySnapshot,
) (bool, error) {
	return true, nil
}

func (s *managedLifecycleClaimStore) ClaimPreparedWorkPrompt(
	context.Context,
	goalpkg.ClaimPreparedWorkPromptRequest,
) (goalpkg.ClaimedPrompt, error) {
	s.claimCalls++
	if s.claimErr == nil {
		s.checkpoint.Phase = "prompting"
	}
	return s.claimed, s.claimErr
}

func (s *managedLifecycleClaimStore) MarkAmbiguous(
	context.Context,
	goalpkg.AmbiguousRequest,
) error {
	s.ambiguousCalls++
	return nil
}

// staticLoopSessionEventReader applies the type, sequence and limit filters of the session ledger.
// It ignores the turn filter, so a test can present a row that belongs to a different prompt.
type staticLoopSessionEventReader struct {
	events []store.SessionEvent
	// content replaces the rows of content reads, for a ledger that changes after a metadata read.
	content []store.SessionEvent
	// onContent observes each row whose content leaves the ledger.
	onContent func(store.SessionEvent)
}

func (r staticLoopSessionEventReader) Events(
	_ context.Context,
	_ string,
	query store.EventQuery,
) ([]store.SessionEvent, error) {
	if r.content != nil {
		r.events = r.content
	}
	rows := r.query(query)
	if r.onContent != nil {
		for _, row := range rows {
			r.onContent(row)
		}
	}
	return rows, nil
}

func (r staticLoopSessionEventReader) EventMetadata(
	_ context.Context,
	_ string,
	query store.EventQuery,
) ([]store.EventMetadata, error) {
	var metadata []store.EventMetadata
	for _, row := range r.query(query) {
		metadata = append(metadata, store.EventMetadata{
			ID: row.ID, SessionID: row.SessionID, Sequence: row.Sequence, TurnID: row.TurnID,
			Type: row.Type, AgentName: row.AgentName, Timestamp: row.Timestamp,
		})
	}
	return metadata, nil
}

func (r staticLoopSessionEventReader) query(query store.EventQuery) []store.SessionEvent {
	var rows []store.SessionEvent
	for _, row := range r.events {
		if len(query.Types) > 0 && !slices.Contains(query.Types, row.Type) ||
			row.Sequence <= query.AfterSequence && query.AfterSequence > 0 ||
			row.Sequence >= query.BeforeSequence && query.BeforeSequence > 0 {
			continue
		}
		rows = append(rows, row)
	}
	if query.Limit > 0 && len(rows) > query.Limit {
		if query.Forward || query.AfterSequence > 0 {
			return rows[:query.Limit]
		}
		return rows[len(rows)-query.Limit:]
	}
	return rows
}

func managedGoalContextEvent(t *testing.T, sequence int64, event acp.AgentEvent) store.SessionEvent {
	t.Helper()
	event.SessionID = "session-context"
	event.TurnID = "turn-context"
	event.Timestamp = time.Date(2026, 7, 10, 20, 0, int(sequence), 0, time.UTC)
	payload, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		t.Fatalf("MarshalAgentEvent() error = %v", err)
	}
	return store.SessionEvent{
		Sequence: sequence, SessionID: event.SessionID, TurnID: event.TurnID,
		Type: event.Type, Content: payload, Timestamp: event.Timestamp,
	}
}

func managedGoalRecoveryEvent(
	t *testing.T,
	sequence int64,
	promptID string,
	event acp.AgentEvent,
) store.SessionEvent {
	t.Helper()
	event.SessionID = "session-recovery"
	event.TurnID = promptID
	event.Timestamp = time.Date(2026, 7, 10, 21, 30, int(sequence%60), 0, time.UTC)
	payload, err := transcript.MarshalAgentEvent(event)
	if err != nil {
		t.Fatalf("MarshalAgentEvent() error = %v", err)
	}
	return store.SessionEvent{
		Sequence: sequence, SessionID: event.SessionID, TurnID: promptID,
		Type: event.Type, Content: payload, Timestamp: event.Timestamp,
	}
}

type inertGateEvaluator struct{}

func (inertGateEvaluator) Evaluate(context.Context, gate.Gate, gate.GateInput) (gate.Verdict, error) {
	return gate.Verdict{}, nil
}

type inertActionToolRegistry struct{}

func (inertActionToolRegistry) List(context.Context, tools.Scope) ([]tools.ToolView, error) {
	return nil, nil
}

func (inertActionToolRegistry) Search(
	context.Context,
	tools.Scope,
	tools.SearchQuery,
) ([]tools.ToolView, error) {
	return nil, nil
}

func (inertActionToolRegistry) Get(context.Context, tools.Scope, tools.ToolID) (tools.ToolView, error) {
	return tools.ToolView{}, nil
}

func (inertActionToolRegistry) Call(context.Context, tools.Scope, tools.CallRequest) (tools.ToolResult, error) {
	return tools.ToolResult{}, nil
}

// Invariant: goal_report availability follows Goal binding and prompt state. The runtime decorator
// owns binding transitions, and the managed binder owns prompt bind, settle, and cancellation so
// each transition advances the epoch once (internal/daemon/loop_managed_prompt_test.go).
// Owner: daemon Goal runtime composition.
func TestGoalToolProjectionRuntimeShouldInvalidateOnGoalBindingTransitions(t *testing.T) {
	t.Parallel()

	t.Run("Should invalidate once after a binding transition", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		runtime := &loopGoalRuntime{loopActionSessionBinder: &loopActionSessionBinder{}}
		invalidations := 0
		decorated := withGoalToolProjection(runtime, func() { invalidations++ })

		if _, err := decorated.BindActionSession(ctx, looppkg.ActionSessionBindRequest{}); err == nil {
			t.Fatal("BindActionSession() error = nil, want missing session runtime")
		}
		if invalidations != 1 {
			t.Fatalf("projection invalidations = %d, want 1", invalidations)
		}
		if undecorated := withGoalToolProjection(runtime, nil); undecorated != loopGoalBinderRuntime(runtime) {
			t.Fatal("withGoalToolProjection(nil) wrapped the runtime, want it unchanged")
		}
	})
}

type loopPolicyUserResolver struct{ root string }

func (r loopPolicyUserResolver) Resolve(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (r loopPolicyUserResolver) ResolveOrRegister(context.Context, string) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{}, workspacepkg.ErrWorkspaceNotFound
}

func (r loopPolicyUserResolver) ResolveUser(
	_ context.Context,
	profileID string,
) (workspacepkg.ResolvedWorkspace, error) {
	return workspacepkg.ResolvedWorkspace{
		Scope:     workspacepkg.ScopeUser,
		ProfileID: profileID,
		RootDir:   r.root,
		Agents: []compozyconfig.AgentDef{
			{Name: "judge", Provider: "claude", Model: "sonnet", Prompt: "Judge the work."},
		},
	}, nil
}

func TestLoopSessionPolicyGateUserScope(t *testing.T) {
	t.Parallel()
	t.Run("Should leave the User work directory to session creation instead of a caller CWD", func(t *testing.T) {
		t.Parallel()
		gate := &loopSessionPolicyGate{workspaceResolver: loopPolicyUserResolver{root: t.TempDir()}}
		opts := session.CreateOpts{Scope: workspacepkg.ScopeUser, ProfileID: "profile-a"}
		if _, err := gate.applyResolved(t.Context(), &opts, "judge", nil); err != nil {
			t.Fatalf("applyResolved(User) error = %v", err)
		}
		if opts.CWD != "" {
			t.Fatalf("CreateOpts.CWD = %q, want empty: User sessions reject a caller directory", opts.CWD)
		}
	})
}

type daemonGoalWaitReaderFunc func(context.Context, looppkg.ActionSessionBinding) (bool, error)

func (f daemonGoalWaitReaderFunc) HasLiveWait(ctx context.Context, binding looppkg.ActionSessionBinding) (bool, error) {
	return f(ctx, binding)
}

type liveGoalCommandReader struct {
	staticLoopSessionEventReader
	target *session.Session
}

func (r liveGoalCommandReader) Get(string) (*session.Session, bool) { return r.target, r.target != nil }

func TestGoalStoredCompactionCommands(t *testing.T) {
	t.Parallel()
	reader := liveGoalCommandReader{
		events: []store.SessionEvent{managedGoalContextEvent(t, 1,
			acp.AgentEvent{Type: acp.EventTypeAvailableCommands, Title: acp.SystemEventTitleAvailableCommandsUpdate}.
				WithAvailableCommands([]store.SessionAdvertisedCommand{{Name: "compress"}}))},
	}
	reader.target = &session.Session{State: session.StateStopped}
	runtime := loopGoalContextRuntime{sessions: reader}
	got, ok, err := runtime.CompactionCommand(t.Context(), looppkg.ActionSessionBinding{})
	if err != nil || got != "compress" || !ok {
		t.Fatalf("stopped fallback = %q/%v/%v", got, ok, err)
	}
	reader.target = nil
	runtime = loopGoalContextRuntime{sessions: reader}
	got, ok, err = runtime.CompactionCommand(t.Context(), looppkg.ActionSessionBinding{})
	if err != nil || got != "compress" || !ok {
		t.Fatalf("fallback = %q/%v/%v", got, ok, err)
	}
}

func TestGoalIdleReleasedCompactionCommands(t *testing.T) {
	t.Parallel()
	// Idle release preserves the active session and its commands but removes the process.
	reader := liveGoalCommandReader{
		target: &session.Session{
			State:              session.StateActive,
			RuntimeStatus:      session.RuntimeStatusUnbound,
			AdvertisedCommands: []store.SessionAdvertisedCommand{{Name: "compact"}},
		},
	}
	runtime := loopGoalContextRuntime{sessions: reader}
	command, supported, err := runtime.CompactionCommand(t.Context(), looppkg.ActionSessionBinding{})
	if err != nil || !supported || command != "compact" {
		t.Fatalf("idle-released command = %q/%v/%v", command, supported, err)
	}
}
