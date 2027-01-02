package core_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/api/testutil"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type unpagedSessionManager struct {
	core.SessionManager
}

type sessionHealthReaderFunc func(context.Context, string) (heartbeat.SessionHealth, error)

func (f sessionHealthReaderFunc) GetSessionHealth(
	ctx context.Context,
	sessionID string,
) (heartbeat.SessionHealth, error) {
	return f(ctx, sessionID)
}

type sessionHealthPageReaderStub struct {
	getFn  func(context.Context, string) (heartbeat.SessionHealth, error)
	pageFn func(context.Context, []*session.Info) (map[string]heartbeat.SessionHealth, error)
}

func (s sessionHealthPageReaderStub) GetSessionHealth(
	ctx context.Context,
	sessionID string,
) (heartbeat.SessionHealth, error) {
	return s.getFn(ctx, sessionID)
}

func (s sessionHealthPageReaderStub) SessionHealthForPage(
	ctx context.Context,
	infos []*session.Info,
) (map[string]heartbeat.SessionHealth, error) {
	return s.pageFn(ctx, infos)
}

type bufferFlusher struct {
	bytes.Buffer
}

func (bufferFlusher) Flush() {}

type failingFlusher struct {
	writes int
}

func (f *failingFlusher) Write([]byte) (int, error) {
	f.writes++
	return 0, io.ErrClosedPipe
}

func (*failingFlusher) Flush() {}

type failNthWriteFlusher struct {
	writes int
	failAt int
	err    error
}

func (f *failNthWriteFlusher) Write(p []byte) (int, error) {
	f.writes++
	if f.writes == f.failAt {
		if f.err != nil {
			return 0, f.err
		}
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func (*failNthWriteFlusher) Flush() {}

func TestObserveAndSSEHelpers(t *testing.T) {
	t.Parallel()

	timestamp := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	event := store.EventSummary{
		ID:        "ev-1",
		SessionID: "sess-1",
		Sequence:  7,
		Type:      "agent_message",
		AgentName: "coder",
		Timestamp: timestamp,
	}

	if !core.LogEventAfterCursor(event, core.LogsCursor{}) {
		t.Fatal("LogEventAfterCursor(empty cursor) = false, want true")
	}
	if core.LogEventAfterCursor(event, core.LogsCursor{Timestamp: timestamp.Add(time.Second), ID: "older"}) {
		t.Fatal("LogEventAfterCursor(newer cursor) = true, want false")
	}
	if core.LogEventAfterCursor(event, core.LogsCursor{Timestamp: timestamp, Sequence: 9}) {
		t.Fatal("LogEventAfterCursor(same timestamp higher sequence) = true, want false")
	}
	if got, want := core.LogEventID(event), "2026-04-03T12:00:00Z|00000000000000000007"; got != want {
		t.Fatalf("LogEventID() = %q, want %q", got, want)
	}

	writer := &bufferFlusher{}
	next := core.EmitLogs(writer, []store.EventSummary{event}, core.LogsCursor{})
	if next.Sequence != event.Sequence || next.Timestamp.IsZero() {
		t.Fatalf("EmitLogs() cursor = %#v", next)
	}
	if writer.Len() == 0 {
		t.Fatal("expected SSE output to be written")
	}

	failingWriter := &failingFlusher{}
	prior := core.LogsCursor{Timestamp: timestamp.Add(-time.Second), Sequence: 3, ID: "legacy"}
	if got := core.EmitLogs(failingWriter, []store.EventSummary{event}, prior); got != prior {
		t.Fatalf("EmitLogs(failing writer) cursor = %#v, want %#v", got, prior)
	}

	if err := core.WriteSSE(
		writer,
		core.SSEMessage{ID: "2", Name: "done", Data: map[string]string{"ok": "true"}},
	); err != nil {
		t.Fatalf("WriteSSE() error = %v", err)
	}
	if err := core.WriteSSERaw(writer, "3", `"raw"`, "raw"); err != nil {
		t.Fatalf("WriteSSERaw() error = %v", err)
	}
	if err := core.WriteSSE(nil, core.SSEMessage{}); err == nil {
		t.Fatal("WriteSSE(nil) error = nil, want non-nil")
	}
	if err := core.WriteSSERaw(nil, "", "null"); err == nil {
		t.Fatal("WriteSSERaw(nil) error = nil, want non-nil")
	}
}

func TestWriteSSERawWrapsStepFailuresWithContext(t *testing.T) {
	t.Parallel()

	t.Run("ShouldCoalesceIntoOneWriteAndWrapFailureWithContext", func(t *testing.T) {
		t.Parallel()

		writer := &failNthWriteFlusher{failAt: 1, err: io.ErrClosedPipe}
		err := core.WriteSSERaw(writer, "msg-1", `"raw"`, "done")
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("WriteSSERaw() error = %v, want %v", err, io.ErrClosedPipe)
		}
		if err == nil || !strings.Contains(err.Error(), "write sse message") {
			t.Fatalf("WriteSSERaw() error = %v, want context %q", err, "write sse message")
		}
		if writer.writes != 1 {
			t.Fatalf("WriteSSERaw() writes = %d, want 1 coalesced write", writer.writes)
		}
	})

	t.Run("ShouldWrapCommentWriteFailureWithContext", func(t *testing.T) {
		t.Parallel()

		writer := &failNthWriteFlusher{failAt: 1, err: io.ErrClosedPipe}
		err := core.WriteSSEComment(writer, "keepalive")
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("WriteSSEComment() error = %v, want %v", err, io.ErrClosedPipe)
		}
		if err == nil || !strings.Contains(err.Error(), "write sse comment") {
			t.Fatalf("WriteSSEComment() error = %v, want context %q", err, "write sse comment")
		}
		if writer.writes != 1 {
			t.Fatalf("WriteSSEComment() writes = %d, want 1 coalesced write", writer.writes)
		}
	})
}

func TestConversionAndStatusHelpers(t *testing.T) {
	t.Parallel()

	usageValue := int64(10)
	goalTurn := 2
	messageID := "client-message-1"
	event := acp.AgentEvent{
		Type:      acp.EventTypePermission,
		SessionID: "sess-1",
		TurnID:    "turn-1",
		Timestamp: time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC),
		Action:    "fs/read_text_file",
		Failure: &store.SessionFailure{
			Kind:    store.FailurePermission,
			Summary: "permission policy denied",
		},
		Usage: &acp.TokenUsage{
			InputTokens: &usageValue,
			Timestamp:   time.Date(2026, 4, 3, 12, 0, 1, 0, time.UTC),
		},
		Raw: []byte(`{"ok":true}`),
	}.WithMessageID(messageID).WithGoalPromptMeta(&acp.GoalPromptMeta{
		Kind: "goal-continuation", RunID: "run-goal", NodeID: "converge", Generation: 3,
		ItemIndex: 1, Turn: &goalTurn, PromptAttempt: 2, PromptID: "goal-prompt-2",
	})
	agentEvent := core.AgentEventPayloadFromEvent(event)
	if agentEvent.Type != acp.EventTypePermission || agentEvent.Usage == nil || agentEvent.Usage.InputTokens == nil {
		t.Fatalf("agent event payload = %#v", agentEvent)
	}
	if got, want := agentEvent.MessageID, "client-message-1"; got != want {
		t.Fatalf("agent event message_id = %q, want %q", got, want)
	}
	if agentEvent.Failure == nil || agentEvent.Failure.Kind != store.FailurePermission {
		t.Fatalf("agent event failure = %#v", agentEvent.Failure)
	}
	if agentEvent.Goal == nil || agentEvent.Goal.Kind != contract.GoalPromptContinuation ||
		agentEvent.Goal.RunID != "run-goal" || agentEvent.Goal.Turn == nil || *agentEvent.Goal.Turn != goalTurn {
		t.Fatalf("agent event Goal metadata = %#v", agentEvent.Goal)
	}
	storedGoalEvent, err := transcript.MarshalAgentEvent(acp.AgentEvent{}.WithGoalPromptMeta(&acp.GoalPromptMeta{
		Kind: "goal-continuation", RunID: "run-goal", NodeID: "converge", Generation: 3,
		ItemIndex: 1, Turn: &goalTurn, PromptAttempt: 2, PromptID: "goal-prompt-2",
	}))
	if err != nil {
		t.Fatalf("MarshalAgentEvent(Goal) error = %v", err)
	}
	sessionEvent := core.SessionEventPayloadFromEvent(store.SessionEvent{Content: storedGoalEvent}, nil)
	if sessionEvent.Goal == nil || sessionEvent.Goal.Kind != contract.GoalPromptContinuation ||
		sessionEvent.Goal.PromptID != "goal-prompt-2" {
		t.Fatalf("session event Goal metadata = %#v", sessionEvent.Goal)
	}
	if got := string(agentEvent.Raw); got != `{"ok":true}` {
		t.Fatalf("agent event raw payload = %s, want valid JSON passthrough", got)
	}
	plainRawEvent := core.AgentEventPayloadFromEvent(acp.AgentEvent{Raw: []byte("plain-text")})
	if got := string(plainRawEvent.Raw); got != `"plain-text"` {
		t.Fatalf("plain raw payload = %s, want quoted string", got)
	}
	if payload := core.PayloadJSON("plain-text"); string(payload) == "plain-text" {
		t.Fatalf("PayloadJSON() = %s, want quoted JSON", string(payload))
	}
	if status := core.StatusForWorkspaceError(workspacepkg.ErrWorkspacePathTaken); status != http.StatusConflict {
		t.Fatalf("StatusForWorkspaceError() = %d, want %d", status, http.StatusConflict)
	}

	sessions := core.SessionPayloadsForWorkspace([]*session.Info{
		{ID: "sess-1", ProfileID: store.DefaultProfileID, WorkspaceID: "ws_alpha"},
		{ID: "sess-2", WorkspaceID: "ws_beta"},
		{ID: "foreign-profile", ProfileID: "foreign-profile", WorkspaceID: "ws_alpha"},
		{ID: "hidden-triage", WorkspaceID: "ws_alpha", Type: session.SessionTypeTriage},
		{
			ID:          "sess-5",
			WorkspaceID: "ws_alpha",
			Type:        session.SessionTypeSpawned,
			Lineage: &store.SessionLineage{
				ParentSessionID: "sess-1",
				RootSessionID:   "sess-1",
				SpawnDepth:      1,
				SpawnRole:       session.SpawnRoleAutoTitle,
			},
		},
	}, "ws_alpha", store.ReadScope{ProfileID: store.DefaultProfileID}, 0)
	if len(sessions) != 1 || sessions[0].ID != "sess-1" {
		t.Fatalf("SessionPayloadsForWorkspace() = %#v", sessions)
	}
}

func TestPromptResponseFromSessionShouldEnforceClosedGoalOutcomeMatrix(t *testing.T) {
	t.Parallel()

	snapshot := &session.GoalSnapshot{
		RunID: "run-1", NodeID: "goal", Objective: "Ship the release",
		OriginSessionID: "session-1", BoundSessionID: "session-1",
		Status: "active", RunStatus: "running", TurnsUsed: 0, TurnLimit: 7, Live: true,
		ContractSummary: "Ship the release",
		Context:         session.GoalContextSnapshot{State: "unknown", NudgeRatio: 0},
	}
	replacedRunID := "run-old"
	blankRunID := "   "
	used, size, ratio := int64(10), int64(20), 1.1
	reportedAt := time.Date(2026, 7, 11, 12, 0, 0, 0, time.UTC)
	invalidContextSnapshot := *snapshot
	invalidContextSnapshot.Context = session.GoalContextSnapshot{
		State: "known", Used: &used, Size: &size, Ratio: &ratio, ReportedAt: &reportedAt,
		NudgeRatio: 0.8,
	}
	replaceRequired := session.GoalReasonReplaceRequired
	replaceStale := session.GoalReasonReplaceStale
	controlStale := session.GoalReasonCode(contract.GoalReasonControlStale)
	notActive := session.GoalReasonNotActive
	invalid := session.GoalReasonCommandInvalid
	tests := []struct {
		name       string
		result     *session.GoalCommandResult
		replayed   bool
		wantStatus int
		wantError  bool
		wantErrMsg string
	}{
		{
			name:       "Should map started to accepted",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeStarted, Snapshot: snapshot},
			wantStatus: http.StatusAccepted,
		},
		{
			name: "Should map replaced to accepted",
			result: &session.GoalCommandResult{
				Outcome:       session.GoalOutcomeReplaced,
				Snapshot:      snapshot,
				ReplacedRunID: &replacedRunID,
			},
			wantStatus: http.StatusAccepted,
		},
		{
			name:       "Should map status to OK",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeStatus, Snapshot: snapshot},
			wantStatus: http.StatusOK,
		},
		{
			name:       "Should map stop to OK with retained audit",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeStopped, Snapshot: snapshot},
			wantStatus: http.StatusOK,
		},
		{
			name:       "Should map clear to OK",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeCleared},
			wantStatus: http.StatusOK,
		},
		{
			name:       "Should map not active to not found",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeError, ReasonCode: &notActive},
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "Should preserve not found for replayed Goal error",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeError, ReasonCode: &notActive},
			replayed:   true,
			wantStatus: http.StatusNotFound,
		},
		{
			name: "Should map replace required to conflict",
			result: &session.GoalCommandResult{
				Outcome:    session.GoalOutcomeError,
				ReasonCode: &replaceRequired,
				Snapshot:   snapshot,
			},
			wantStatus: http.StatusConflict,
		},
		{
			name: "Should map replace stale to conflict",
			result: &session.GoalCommandResult{
				Outcome:    session.GoalOutcomeError,
				ReasonCode: &replaceStale,
				Snapshot:   snapshot,
			},
			wantStatus: http.StatusConflict,
		},
		{
			// Invariant: stale controls keep their typed conflict status without a success snapshot.
			// Owner: HTTP Goal result conversion; canonical closed-outcome matrix.
			name:       "Should map stale control to conflict",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeError, ReasonCode: &controlStale},
			wantStatus: http.StatusConflict,
		},
		{
			name: "Should return a conflict when a request ID identifies a different objective",
			result: &session.GoalCommandResult{
				Outcome:    session.GoalOutcomeError,
				ReasonCode: new(session.GoalReasonCode(contract.GoalReasonRequestConflict)),
			},
			wantStatus: http.StatusConflict,
		},
		{
			name: "Should return a conflict when the agent is paused",
			result: &session.GoalCommandResult{
				Outcome:    session.GoalOutcomeError,
				ReasonCode: new(session.GoalReasonCode(contract.GoalReasonInstancePaused)),
			},
			wantStatus: http.StatusConflict,
		},
		{
			name: "Should return a conflict when the agent reaches its budget",
			result: &session.GoalCommandResult{
				Outcome:    session.GoalOutcomeError,
				ReasonCode: new(session.GoalReasonCode(contract.GoalReasonInstanceBudgetExhausted)),
			},
			wantStatus: http.StatusConflict,
		},
		{
			name:       "Should map invalid command to unprocessable content",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeError, ReasonCode: &invalid},
			wantStatus: http.StatusUnprocessableEntity,
		},
		{
			name:       "Should reject started without a snapshot",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeStarted},
			wantError:  true,
			wantErrMsg: "Goal started result requires a snapshot",
		},
		{
			name:       "Should reject stale replace without a current snapshot",
			result:     &session.GoalCommandResult{Outcome: session.GoalOutcomeError, ReasonCode: &replaceStale},
			wantError:  true,
			wantErrMsg: `Goal error reason "goal_replace_stale" requires current snapshot: true`,
		},
		{
			name: "Should reject a whitespace-only replacement run ID",
			result: &session.GoalCommandResult{
				Outcome:       session.GoalOutcomeReplaced,
				Snapshot:      snapshot,
				ReplacedRunID: &blankRunID,
			},
			wantError:  true,
			wantErrMsg: "Goal replacement run ID must not be blank",
		},
		{
			name: "Should reject a known context ratio above one",
			result: &session.GoalCommandResult{
				Outcome:  session.GoalOutcomeStatus,
				Snapshot: &invalidContextSnapshot,
			},
			wantError:  true,
			wantErrMsg: "known Goal context requires valid usage metrics",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			status, body, err := core.PromptResponseFromSession(
				session.SendPromptResult{Status: "goal", Goal: tt.result, Replayed: tt.replayed},
			)
			if tt.wantError {
				if err == nil {
					t.Fatal("PromptResponseFromSession() error = nil")
				}
				if !strings.Contains(err.Error(), tt.wantErrMsg) {
					t.Fatalf("PromptResponseFromSession() error = %v, want substring %q", err, tt.wantErrMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("PromptResponseFromSession() error = %v", err)
			}
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d", status, tt.wantStatus)
			}
			response, ok := body.(contract.SendPromptResultResponse)
			if !ok {
				t.Fatalf("body type = %T, want contract.SendPromptResultResponse", body)
			}
			if response.Prompt.Goal == nil {
				t.Fatal("body prompt goal = nil")
			}
			result := *response.Prompt.Goal
			if result.Outcome != contract.GoalCommandOutcome(tt.result.Outcome) {
				t.Fatalf("body outcome = %q, want %q", result.Outcome, tt.result.Outcome)
			}
			if result.Outcome == contract.GoalOutcomeStopped {
				got, want := result.Snapshot, tt.result.Snapshot
				if got == nil || got.RunID != want.RunID || got.NodeID != want.NodeID ||
					got.OriginSessionID != want.OriginSessionID || got.BoundSessionID != want.BoundSessionID ||
					got.TurnsUsed != want.TurnsUsed || got.TurnLimit != want.TurnLimit ||
					string(got.RunStatus) != want.RunStatus || got.Live != want.Live {
					t.Fatalf("stopped snapshot audit = %#v, want %#v", got, want)
				}
			}
			if (result.ReasonCode == nil) != (tt.result.ReasonCode == nil) ||
				(result.ReasonCode != nil && string(*result.ReasonCode) != string(*tt.result.ReasonCode)) {
				t.Fatalf("body reason = %v, want %v", result.ReasonCode, tt.result.ReasonCode)
			}
			if (result.ReplacedRunID == nil) != (tt.result.ReplacedRunID == nil) ||
				(result.ReplacedRunID != nil && *result.ReplacedRunID != strings.TrimSpace(*tt.result.ReplacedRunID)) {
				t.Fatalf("body replaced_run_id = %v, want %v", result.ReplacedRunID, tt.result.ReplacedRunID)
			}
		})
	}
}

func TestCorePromptDispatchShouldBuildOneCanonicalSessionCommand(t *testing.T) {
	t.Parallel()
	t.Run("Should expose each live steering delivery through the shared busy envelope", func(t *testing.T) {
		t.Parallel()
		for _, delivery := range []store.SteerDeliveryMode{store.SteerDeliveryInjected, store.SteerDeliveryPendingInjection, store.SteerDeliveryInterruptFallback} {
			t.Run("Should return "+string(delivery), func(t *testing.T) {
				t.Parallel()
				manager := &testutil.StubSessionManager{
					StatusFn: func(_ context.Context, id string) (*session.Info, error) {
						return &session.Info{ID: id, WorkspaceID: "ws-workspace"}, nil
					},
					SendPromptFn: func(_ context.Context, _ string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
						if opts.ExpectedTurnID != "" || opts.Mode != session.BusyInputModeSteer {
							t.Fatalf("canonical command = %#v", opts)
						}
						return session.SendPromptResult{
							Status:         "steering",
							Mode:           session.BusyInputModeSteer,
							Delivery:       store.SessionInputDeliveryInterruptThenPrompt,
							SteerDelivery:  delivery,
							MessageID:      opts.MessageID,
							IdempotencyKey: opts.IdempotencyKey,
							PreviousTurnID: "turn-live",
							QueueEntryID:   "steer-entry",
						}, nil
					},
				}
				fixture := newHandlerFixture(
					t,
					manager,
					testutil.StubObserver{},
					testutil.StubWorkspaceService{},
				)
				fixture.Engine.POST("/workspaces/:workspace_id/sessions/:session_id/prompt", func(c *gin.Context) {
					if dispatch, ok := fixture.Handlers.DispatchSessionPrompt(c); ok {
						fixture.Handlers.RespondPromptV1(c, dispatch)
					}
				})
				recorder := performRequest(
					t,
					fixture.Engine,
					http.MethodPost,
					"/workspaces/ws-workspace/sessions/sess-1/prompt",
					[]byte(
						`{"message":"redirect","mode":"steer","message_id":"msg-steer","idempotency_key":"idem-steer"}`,
					),
				)
				var body contract.SendPromptResultResponse
				if recorder.Code != http.StatusAccepted {
					t.Fatalf("status=%d, body=%s", recorder.Code, recorder.Body.String())
				}
				if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				got := body.Prompt
				if got.Disposition != session.DispositionSteering || got.SteerDelivery != delivery ||
					got.TurnID != "turn-live" ||
					got.EntryID != "steer-entry" ||
					got.MessageID != "msg-steer" ||
					got.IdempotencyKey != "idem-steer" ||
					got.QueuePosition != 0 ||
					got.Replayed {
					t.Fatalf("busy outcome=%#v", got)
				}
			})
		}
	})
	t.Run("Should preserve canonical prompt admission semantics", func(t *testing.T) {
		t.Parallel()

		events := make(chan acp.AgentEvent)
		close(events)
		executionContexts := make(chan context.Context, 1)
		deliveryContexts := make(chan context.Context, 1)
		var gotOpts session.SendPromptOpts
		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, WorkspaceID: "ws-workspace"}, nil
			},
			SendPromptFn: func(ctx context.Context, id string, opts session.SendPromptOpts) (session.SendPromptResult, error) {
				if id != "sess-123" {
					t.Fatalf("SendPrompt() session id = %q, want sess-123", id)
				}
				executionContexts <- ctx
				deliveryContexts <- opts.DeliveryContext
				gotOpts = opts
				return session.SendPromptResult{Status: "accepted", Events: events, NewTurnID: "turn-123"}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Engine.POST("/workspaces/:workspace_id/sessions/:session_id/prompt", func(c *gin.Context) {
			dispatch, ok := fixture.Handlers.DispatchSessionPrompt(c)
			if !ok {
				return
			}
			fixture.Handlers.RespondPromptV1(c, dispatch)
		})

		recorder := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-123/prompt",
			[]byte(`{"message":"inspect the release","message_id":"msg-core-dispatch",`+
				`"idempotency_key":"idem-core-dispatch","runtime":{"provider":"codex","model":"gpt-5.6-sol",`+
				`"reasoning_effort":"high","speed":"fast","acp_options":[{"id":"context","value_id":"1m"},`+
				`{"id":"thinking","bool_value":true}]}}`),
		)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
		}
		if !strings.Contains(recorder.Body.String(), `"type":"start","messageId":"turn-123"`) {
			t.Fatalf("body = %q, want accepted stream start", recorder.Body.String())
		}
		if gotOpts.Message != "inspect the release" || gotOpts.MessageID != "msg-core-dispatch" ||
			gotOpts.IdempotencyKey != "idem-core-dispatch" || !gotOpts.AllowCommands {
			t.Fatalf("SendPrompt() opts = %#v, want canonical prompt metadata", gotOpts)
		}
		if gotOpts.Runtime == nil || gotOpts.Runtime.Provider != "codex" || gotOpts.Runtime.Model != "gpt-5.6-sol" ||
			gotOpts.Runtime.ReasoningEffort != "high" || gotOpts.Runtime.Speed != contract.SpeedFast ||
			len(gotOpts.Runtime.ACPOptions) != 2 || gotOpts.Runtime.ACPOptions[0].ID != "context" ||
			gotOpts.Runtime.ACPOptions[0].ValueID != "1m" || gotOpts.Runtime.ACPOptions[1].ID != "thinking" ||
			gotOpts.Runtime.ACPOptions[1].BoolValue == nil || !*gotOpts.Runtime.ACPOptions[1].BoolValue {
			t.Fatalf("SendPrompt() runtime = %#v, want selected codex runtime", gotOpts.Runtime)
		}
		if gotOpts.Caller.Kind != "human" || gotOpts.Caller.ID != "local-user" || gotOpts.Caller.Source != "http" {
			t.Fatalf("SendPrompt() caller = %#v, want authenticated HTTP human", gotOpts.Caller)
		}
		executionContext := <-executionContexts
		if err := executionContext.Err(); err != nil {
			t.Fatalf("execution context err = %v, want nil", err)
		}
		deliveryContext := <-deliveryContexts
		if !errors.Is(deliveryContext.Err(), context.Canceled) {
			t.Fatalf("delivery context err = %v, want context.Canceled after response", deliveryContext.Err())
		}
	})

	t.Run("Should enforce the configured attachment count before manager dispatch", func(t *testing.T) {
		t.Parallel()

		managerCalled := false
		manager := &testutil.StubSessionManager{
			SendPromptFn: func(
				context.Context,
				string,
				session.SendPromptOpts,
			) (session.SendPromptResult, error) {
				managerCalled = true
				return session.SendPromptResult{}, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Handlers.Config.Session.Attachments.MaxFilesPerPrompt = 1
		fixture.Engine.POST("/workspaces/:workspace_id/sessions/:session_id/prompt", func(c *gin.Context) {
			fixture.Handlers.DispatchSessionPrompt(c)
		})
		attachmentID := "att_" + strings.Repeat("a", 64)
		body := fmt.Appendf(nil,
			`{"message_id":"msg-count","idempotency_key":"idem-count","attachments":[`+
				`{"id":%q,"name":"one.txt","mime_type":"text/plain","bytes":1,"sha256":%q,"kind":"file"},`+
				`{"id":%q,"name":"two.txt","mime_type":"text/plain","bytes":1,"sha256":%q,"kind":"file"}]}`,
			attachmentID,
			strings.Repeat("a", 64),
			attachmentID,
			strings.Repeat("a", 64),
		)
		recorder := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-123/prompt",
			body,
		)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
		}
		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, recorder, &payload)
		if !strings.Contains(payload.Error, "attachments exceed max count 1") {
			t.Fatalf("error = %q, want configured attachment-count rejection", payload.Error)
		}
		if managerCalled {
			t.Fatal("SendPrompt() called after configured attachment-count rejection")
		}
	})

	t.Run("Should return not found when prompt attachment resolution fails", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			StatusFn: func(_ context.Context, id string) (*session.Info, error) {
				return &session.Info{ID: id, WorkspaceID: "ws-workspace"}, nil
			},
			SendPromptFn: func(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error) {
				return session.SendPromptResult{}, fmt.Errorf("open prompt attachment: %w", attachmentspkg.ErrNotFound)
			},
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		fixture.Engine.POST("/workspaces/:workspace_id/sessions/:session_id/prompt", func(c *gin.Context) {
			fixture.Handlers.DispatchSessionPrompt(c)
		})

		recorder := performRequest(
			t,
			fixture.Engine,
			http.MethodPost,
			"/workspaces/ws-workspace/sessions/sess-123/prompt",
			[]byte(
				`{"message":"inspect attachment","message_id":"msg-missing-attachment","idempotency_key":"idem-missing-attachment"}`,
			),
		)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusNotFound, recorder.Body.String())
		}
		var payload contract.ErrorPayload
		testutil.DecodeJSONResponse(t, recorder, &payload)
		if !strings.Contains(payload.Error, attachmentspkg.ErrNotFound.Error()) {
			t.Fatalf("error = %q, want %q", payload.Error, attachmentspkg.ErrNotFound.Error())
		}
	})
}

func TestBaseHandlersWorkspaceFilteringAndDefaults(t *testing.T) {
	t.Parallel()

	var listQuery session.ListQuery
	manager := &testutil.StubSessionManager{
		ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
			listQuery = query
			return session.ListPage{}, nil
		},
	}
	workspaces := testutil.StubWorkspaceService{
		GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
			if ref != "alpha" {
				t.Fatalf("Get workspace ref = %q, want alpha", ref)
			}
			return workspacepkg.Workspace{ID: "ws_alpha", RootDir: "/workspace"}, nil
		},
	}
	fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, workspaces)
	fixture.Handlers.Settings = &stubSettingsService{
		PendingRestartFn: func(context.Context) (bool, error) { return true, nil },
	}

	resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?workspace_id=alpha&worktree=wt-bound", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("filtered list status = %d, want %d", resp.Code, http.StatusOK)
	}
	if listQuery.WorkspaceID != "ws_alpha" || listQuery.WorktreeID != "wt-bound" {
		t.Fatalf("session list query = %#v, want resolved workspace and exact worktree", listQuery)
	}

	fixture.Handlers.SetHTTPPort(4321)
	recorder := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("daemon status = %d, want %d", recorder.Code, http.StatusOK)
	}
	var payload struct {
		Daemon contract.DaemonStatusPayload        `json:"daemon"`
		Config contract.ConfigRuntimeStatusPayload `json:"config"`
	}
	testutil.DecodeJSONResponse(t, recorder, &payload)
	if payload.Daemon.HTTPPort != 4321 {
		t.Fatalf("daemon http port = %d, want 4321", payload.Daemon.HTTPPort)
	}
	if !payload.Config.RestartRequired || payload.Config.ApplyState != "pending_restart" ||
		payload.Config.Status != "warn" {
		t.Fatalf("config status = %#v, want pending restart warning", payload.Config)
	}
	resolvedUserHomeDir, err := compozyconfig.ResolvePath(os.Getenv("HOME"))
	if err != nil {
		t.Fatalf("ResolvePath(HOME) error = %v", err)
	}
	if payload.Daemon.UserHomeDir != resolvedUserHomeDir {
		t.Fatalf("daemon user home dir = %q, want %q", payload.Daemon.UserHomeDir, resolvedUserHomeDir)
	}

	t.Run("Should expose unavailable config apply state when drift inspection fails", func(t *testing.T) {
		t.Parallel()

		errorFixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		errorFixture.Handlers.Settings = &stubSettingsService{
			PendingRestartFn: func(context.Context) (bool, error) {
				return false, errors.New("active config state unavailable")
			},
		}
		errorRecorder := performRequest(t, errorFixture.Engine, http.MethodGet, "/status", nil)
		if errorRecorder.Code != http.StatusOK {
			t.Fatalf("status code = %d, want %d", errorRecorder.Code, http.StatusOK)
		}
		var errorPayload struct {
			Config contract.ConfigRuntimeStatusPayload `json:"config"`
		}
		testutil.DecodeJSONResponse(t, errorRecorder, &errorPayload)
		if errorPayload.Config.Status != "error" || errorPayload.Config.ApplyState != "unavailable" ||
			errorPayload.Config.Validated ||
			!strings.Contains(errorPayload.Config.ValidationError, "active config state unavailable") {
			t.Fatalf("config status = %#v, want an unavailable error with its cause", errorPayload.Config)
		}

		// Invariant: doctor never reports a broken config file as valid.
		doctorRecorder := performRequest(t, errorFixture.Engine, http.MethodGet, "/doctor?only=config", nil)
		var doctorPayload contract.DoctorPayload
		testutil.DecodeJSONResponse(t, doctorRecorder, &doctorPayload)
		if len(doctorPayload.Items) != 1 || doctorPayload.Items[0].Severity != contract.SeverityError ||
			doctorPayload.Items[0].SuggestedCommand != "compozy config validate" {
			t.Fatalf("doctor config items = %#v, want the config error and its next command", doctorPayload.Items)
		}
	})

	t.Run("Should warn about config that waits for a restart and refuse an unknown filter", func(t *testing.T) {
		t.Parallel()

		doctorRecorder := performRequest(t, fixture.Engine, http.MethodGet, "/doctor?only=config", nil)
		var doctorPayload contract.DoctorPayload
		testutil.DecodeJSONResponse(t, doctorRecorder, &doctorPayload)
		if len(doctorPayload.Items) != 1 || doctorPayload.Items[0].Code != contract.CodeConfigRestartRequired ||
			doctorPayload.Items[0].SuggestedCommand != "compozy daemon restart" {
			t.Fatalf("doctor config items = %#v, want the pending restart", doctorPayload.Items)
		}

		unknownRecorder := performRequest(t, fixture.Engine, http.MethodGet, "/doctor?only=providers", nil)
		if unknownRecorder.Code != http.StatusBadRequest ||
			!strings.Contains(unknownRecorder.Body.String(), "runtime.providers") {
			t.Fatalf("unknown filter = %d %s, want 400 with the valid names",
				unknownRecorder.Code, unknownRecorder.Body.String())
		}
	})

	handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{})
	if handlers.TransportName != "" {
		t.Fatalf("TransportName default = %q, want empty", handlers.TransportName)
	}
}

func TestHealthHandlerReturnsRetentionAndPersistencePayload(t *testing.T) {
	t.Parallel()

	lastSweepAt := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
	lastCutoffAt := lastSweepAt.AddDate(0, 0, -14)
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{
			HealthFn: func(context.Context) (observe.Health, error) {
				return observe.Health{
					Status:             "degraded",
					ActiveSessions:     2,
					GlobalDBSizeBytes:  4096,
					SessionDBSizeBytes: 2048,
					Persistence: observe.PersistenceHealth{
						Status:             "degraded",
						GlobalDBSizeBytes:  4096,
						SessionDBSizeBytes: 2048,
					},
					Retention: observe.RetentionHealth{
						Enabled:                  true,
						RetentionDays:            14,
						SweepIntervalSeconds:     int64((24 * time.Hour).Seconds()),
						LastSweepStatus:          "error",
						LastSweepAt:              &lastSweepAt,
						LastCutoffAt:             &lastCutoffAt,
						LastSweepError:           "disk full",
						DeletedEventSummaries:    3,
						DeletedTokenStats:        2,
						DeletedPermissionLogRows: 1,
					},
					Failures: observe.FailureHealth{
						Status: "degraded",
						Total:  1,
						ByKind: map[store.FailureKind]int{store.FailureProcess: 1},
						Recent: []observe.SessionFailureHealth{{
							SessionID:       "sess-crash",
							AgentName:       "coder",
							Provider:        "claude",
							WorkspaceID:     "ws-1",
							State:           "stopped",
							FailureKind:     store.FailureProcess,
							Summary:         "provider crashed",
							CrashBundlePath: "/tmp/crash.json",
							UpdatedAt:       lastSweepAt,
						}},
					},
					AgentProbes: []acp.ProbeResult{{
						AgentName:  "coder",
						Provider:   "claude",
						Command:    "missing-agent",
						Status:     acp.ProbeStatusMissing,
						Error:      "not found",
						CheckedAt:  lastSweepAt,
						DurationMS: 7,
					}},
					Version: "dev",
				}, nil
			},
		},
		testutil.StubWorkspaceService{},
	)

	resp := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("health status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
	}

	var payload contract.StatusPayload
	decodeJSON(t, resp.Body.Bytes(), &payload)
	if payload.Daemon.MinAppVersion == "" {
		t.Fatal("daemon.min_app_version is empty")
	}
	if payload.Health.Persistence.Status != "degraded" ||
		payload.Health.Persistence.GlobalDBSizeBytes != 4096 ||
		payload.Health.Persistence.SessionDBSizeBytes != 2048 {
		t.Fatalf("health.persistence = %#v, want degraded persistence payload", payload.Health.Persistence)
	}
	if !payload.Health.Retention.Enabled ||
		payload.Health.Retention.RetentionDays != 14 ||
		payload.Health.Retention.LastSweepStatus != "error" ||
		payload.Health.Retention.LastSweepError != "disk full" ||
		payload.Health.Retention.DeletedEventSummaries != 3 ||
		payload.Health.Retention.DeletedTokenStats != 2 ||
		payload.Health.Retention.DeletedPermissionLogRows != 1 {
		t.Fatalf("health.retention = %#v, want typed retention payload", payload.Health.Retention)
	}
	if payload.Health.Retention.LastSweepAt == nil || !payload.Health.Retention.LastSweepAt.Equal(lastSweepAt) {
		t.Fatalf("health.retention.last_sweep_at = %#v, want %s", payload.Health.Retention.LastSweepAt, lastSweepAt)
	}
	if payload.Health.Retention.LastCutoffAt == nil || !payload.Health.Retention.LastCutoffAt.Equal(lastCutoffAt) {
		t.Fatalf("health.retention.last_cutoff_at = %#v, want %s", payload.Health.Retention.LastCutoffAt, lastCutoffAt)
	}
	if payload.Health.Failures.Status != "degraded" ||
		payload.Health.Failures.Total != 1 ||
		payload.Health.Failures.ByKind[store.FailureProcess] != 1 ||
		len(payload.Health.Failures.Recent) != 1 {
		t.Fatalf("health.failures = %#v, want lifecycle failure payload", payload.Health.Failures)
	}
	if payload.Health.AgentProbes == nil ||
		len(payload.Health.AgentProbes) != 1 ||
		payload.Health.AgentProbes[0].Status != acp.ProbeStatusMissing {
		t.Fatalf("health.agent_probes = %#v, want missing probe payload", payload.Health.AgentProbes)
	}
}

func TestBaseHandlersHealthAndDaemonStatusErrorBranches(t *testing.T) {
	t.Parallel()

	t.Run("Should health automation failure", func(t *testing.T) {
		fixture := newHandlerFixtureWithAutomation(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{
				HealthFn: func(context.Context) (observe.Health, error) {
					return observe.Health{Status: "ok", Version: "dev"}, nil
				},
			},
			testutil.StubAutomationManager{
				StatusFn: func(context.Context) (automationpkg.ManagerStatus, error) {
					return automationpkg.ManagerStatus{}, errors.New("automation status failed")
				},
			},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf(
				"health status = %d, want %d; body=%s",
				resp.Code,
				http.StatusInternalServerError,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should daemon status session list failure", func(t *testing.T) {
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{
				ListAllFn: func(context.Context) ([]*session.Info, error) {
					return nil, errors.New("list failed")
				},
			},
			testutil.StubObserver{
				HealthFn: func(context.Context) (observe.Health, error) {
					return observe.Health{Status: "ok", Version: "dev"}, nil
				},
			},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf(
				"daemon status = %d, want %d; body=%s",
				resp.Code,
				http.StatusInternalServerError,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should daemon status observer failure", func(t *testing.T) {
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{
				HealthFn: func(context.Context) (observe.Health, error) {
					return observe.Health{}, errors.New("observer failed")
				},
			},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/status", nil)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf(
				"daemon status = %d, want %d; body=%s",
				resp.Code,
				http.StatusInternalServerError,
				resp.Body.String(),
			)
		}
	})
}

func TestBaseHandlersStatusProjectsWorkspaceMCPDeadState(t *testing.T) {
	t.Parallel()

	settingsService := &stubSettingsService{
		ListCollectionFn: func(
			_ context.Context,
			req settingspkg.CollectionRequest,
		) (settingspkg.CollectionEnvelope, error) {
			return settingspkg.CollectionEnvelope{
				Collection:  req.Collection,
				Scope:       req.Scope,
				WorkspaceID: req.WorkspaceID,
				MCPServers: []settingspkg.MCPServerItem{{
					Name:        "dead-docs",
					Transport:   compozyconfig.MCPServerTransportStdio,
					Scope:       settingspkg.ScopeWorkspace,
					WorkspaceID: req.WorkspaceID,
					RuntimeStatus: &settingspkg.MCPServerRuntimeStatus{
						Configured: true,
						State:      settingspkg.MCPServerRuntimeStateDead,
						Probe:      settingspkg.MCPServerProbeSkipped,
						Reason:     "backend_dead",
						Diagnostic: "sidecar terminated",
					},
				}},
			}, nil
		},
	}
	fixture := newHandlerFixture(
		t,
		&testutil.StubSessionManager{},
		testutil.StubObserver{
			HealthFn: func(context.Context) (observe.Health, error) {
				return observe.Health{Status: "ok", Version: "dev"}, nil
			},
		},
		testutil.StubWorkspaceService{},
	)
	fixture.Handlers.Settings = settingsService

	response := performRequest(t, fixture.Engine, http.MethodGet, "/status?workspace_id=ws-dead", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusOK, response.Body.String())
	}
	if settingsService.LastListCollectionRequest.Scope != settingspkg.ScopeWorkspace ||
		settingsService.LastListCollectionRequest.WorkspaceID != "ws-dead" {
		t.Fatalf(
			"MCP collection request = %#v, want workspace ws-dead",
			settingsService.LastListCollectionRequest,
		)
	}
	var payload contract.StatusPayload
	decodeJSON(t, response.Body.Bytes(), &payload)
	if len(payload.MCPServers) != 1 {
		t.Fatalf("status.mcp_servers = %#v, want one dead server", payload.MCPServers)
	}
	server := payload.MCPServers[0]
	if server.Name != "dead-docs" || server.WorkspaceID != "ws-dead" ||
		server.State != "dead" || server.RuntimeStatus != "unavailable" ||
		server.Reason != "backend_dead" || server.Diagnostic != "sidecar terminated" {
		t.Fatalf("status.mcp_servers[0] = %#v, want dead unavailable server with reason", server)
	}
}

func TestBaseHandlersListSessionsPageContract(t *testing.T) {
	t.Parallel()
	// Invariant: both catalog modes retain missing-root sessions with a diagnostic.
	for _, tc := range []struct{ attention, unavailable bool }{{false, false}, {true, false}, {false, true}} {
		t.Run(
			fmt.Sprintf(
				"Should retain sessions with attention=%t and diagnostics unavailable=%t",
				tc.attention,
				tc.unavailable,
			),
			func(t *testing.T) {
				t.Parallel()
				manager := &testutil.StubSessionManager{
					ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
						if query.AttentionOnly != tc.attention {
							t.Fatalf("attention = %v", query.AttentionOnly)
						}
						return session.ListPage{
							Sessions: []*session.Info{
								{ID: "retained", WorkspaceID: "ws-missing"},
								{ID: "healthy", WorkspaceID: "ws-healthy"},
							},
							Total: 2,
							Limit: 50,
						}, nil
					},
				}
				fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
					ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
						if tc.unavailable {
							return nil, errors.New("workspace catalog unavailable")
						}
						return []workspacepkg.Workspace{{ID: "ws-missing", RootMissing: true}, {ID: "ws-healthy"}}, nil
					},
				})
				response := performRequest(
					t,
					fixture.Engine,
					http.MethodGet,
					fmt.Sprintf(
						"/sessions?all_workspaces=true&workspace_ids=ws-missing&workspace_ids=ws-healthy&attention=%t",
						tc.attention,
					),
					nil,
				)
				var payload contract.SessionCatalogResponse
				testutil.DecodeJSONResponse(t, response, &payload)
				if response.Code != http.StatusOK || len(payload.Sessions) != 2 || payload.Page.Total == nil ||
					*payload.Page.Total != 2 {
					t.Fatalf("catalog = %d %s", response.Code, response.Body)
				}
				if tc.unavailable {
					if len(payload.Sessions[0].Diagnostics) != 0 || len(payload.Sessions[1].Diagnostics) != 0 {
						t.Fatalf("unavailable diagnostics = %#v", payload.Sessions)
					}
					return
				}
				if len(payload.Sessions[0].Diagnostics) != 1 ||
					payload.Sessions[0].Diagnostics[0].Code != "workspace_root_missing" ||
					len(payload.Sessions[1].Diagnostics) != 0 {
					t.Fatalf("diagnostics = %#v", payload.Sessions)
				}
			},
		)
	}

	t.Run("Should reject invalid board and child selectors", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, query := range []string{"board_column=blocked", "children=only"} {
			resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true&"+query, nil)
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, resp, &payload)
			if resp.Code != http.StatusBadRequest || payload.Code != "session_list_query_invalid" {
				t.Fatalf("selector %s: status=%d body=%s", query, resp.Code, resp.Body.String())
			}
		}
	})
	t.Run("Should reject conflicting agents and invalid facet selectors", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, tc := range []struct{ query, message string }{
			{"agent=&agents=reviewer", "agent and agents cannot be combined"},
			{"workspace_match=is", "workspace_match requires workspace_ids"},
			{"kind=fork", "invalid kind"},
			{"kind_match=not", "unsupported kind_match"},
			{"model=codex", "invalid model"},
			{"ancestor_scope=full", "unsupported ancestor_scope"},
			{"search_fields=body", "unsupported search_fields"},
		} {
			resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true&"+tc.query, nil)
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, resp, &payload)
			if resp.Code != http.StatusBadRequest || payload.Code != "invalid_request" ||
				!strings.Contains(payload.Error, tc.message) {
				t.Fatalf("selector %s: status=%d body=%s", tc.query, resp.Code, resp.Body.String())
			}
		}
	})
	t.Run("Should mask a registry failure while resolving excluded projects", func(t *testing.T) {
		t.Parallel()
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
					return nil, errors.New("workspace registry is unavailable")
				},
			},
		)
		fixture.Handlers.MaskInternalErrors = true
		fixture.Engine.GET("/sessions/facets", fixture.Handlers.ListSessionFacets)
		for _, route := range []string{"/sessions", "/sessions/facets"} {
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodGet,
				route+"?all_workspaces=true&workspace_ids=ws-a&workspace_match=is_not",
				nil,
			)
			var payload contract.ErrorPayload
			testutil.DecodeJSONResponse(t, response, &payload)
			if response.Code != http.StatusInternalServerError ||
				payload.Error != http.StatusText(http.StatusInternalServerError) {
				t.Fatalf("%s: status=%d body=%s", route, response.Code, response.Body.String())
			}
		}
	})
	t.Run("Should forward repeatable facets and keep the active project scope for negation", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				facets := query.Facets
				if facets == nil || !slices.Equal(facets.Kinds, []string{"child", "root"}) ||
					!slices.Equal(
						facets.Agents,
						[]string{"reviewer"},
					) || !slices.Equal(facets.Models, []string{"codex/*"}) ||
					facets.AgentsMatch != store.SessionFacetIsNot || facets.WorkspaceMatch != store.SessionFacetIsNot ||
					!slices.Equal(query.WorkspaceIDs, []string{"ws-a"}) ||
					!slices.Equal(facets.WorkspaceScopeIDs, []string{"@user", "ws-a"}) ||
					!query.IncludeAncestors || query.AncestorScope != session.AncestorScopeThread {
					t.Fatalf("query = %#v facets = %#v", query, facets)
				}
				return session.ListPage{Limit: 50}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{
			ListFn: func(context.Context) ([]workspacepkg.Workspace, error) {
				return []workspacepkg.Workspace{{ID: "ws-a"}, {ID: "ws-b", ArchivedAt: new(time.Time{})}}, nil
			},
		})
		resp := performRequest(t, fixture.Engine, http.MethodGet,
			"/sessions?all_workspaces=true&kind=root&kind=child&agents=reviewer&agents_match=is_not"+
				"&model=codex%2F%2A&workspace_ids=ws-a&workspace_match=is_not&include_ancestors=true&ancestor_scope=thread",
			nil,
		)
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusOK || payload.Page.Limit != 50 {
			t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
		}
	})
	t.Run("Should pass board and child selectors to the catalog owner", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if len(query.Columns) != 2 || query.Columns[0] != "working" || query.Columns[1] != "in_review" ||
					!query.HideChildren {
					t.Fatalf("query=%#v", query)
				}
				return session.ListPage{Sessions: []*session.Info{}, Limit: 50}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions?all_workspaces=true&board_column=working&board_column=in_review&children=exclude",
			nil,
		)
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusOK || payload.Page.Limit != 50 {
			t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
		}
	})

	t.Run("Should pass the folder partition and cursor to the catalog owner", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if query.Folder != store.SessionCatalogRootFolder || query.Cursor != "root-cursor" {
					t.Fatalf("query = %#v", query)
				}
				return session.ListPage{Total: 3, Limit: 1, HasMore: true, NextCursor: "next-root"}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		resp := performRequest(
			t, fixture.Engine, http.MethodGet,
			"/sessions?workspace_id=%40user&folder=%40root&cursor=root-cursor&limit=1", nil,
		)
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if resp.Code != http.StatusOK || payload.Page.Total == nil || *payload.Page.Total != 3 ||
			!payload.Page.HasMore || payload.Page.NextCursor != "next-root" {
			t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
		}
	})

	createdAt := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
	updatedAt := createdAt.Add(time.Minute)
	workerLineage := &store.SessionLineage{
		ParentSessionID: "sess-user",
		RootSessionID:   "sess-user",
		SpawnDepth:      1,
		SpawnRole:       "worker",
	}

	t.Run("Should expose metadata facets with operator scope and explicit search semantics", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			CatalogFacetsFn: func(_ context.Context, query session.ListQuery) (store.SessionCatalogFacetResult, error) {
				if !query.AllWorkspaces || query.Archive != store.SessionArchiveOnly ||
					query.Facets == nil || query.Facets.KindMatch != store.SessionFacetIsNot ||
					!slices.Equal(query.Facets.Kinds, []string{"root"}) ||
					query.Facets.WorkspaceMatch != store.SessionFacetIsNot ||
					!slices.Equal(query.WorkspaceIDs, []string{"ws_excluded"}) {
					t.Fatalf("facet query=%#v", query)
				}
				return store.SessionCatalogFacetResult{
					Facets: store.SessionCatalogFacets{
						All:               200,
						NeedsYou:          2,
						Working:           1,
						Finished:          3,
						Idle:              4,
						TerminalApprovals: 7,
					},
					ByWorkspace: []store.WorkspaceSessionCatalogFacets{
						{WorkspaceID: "ws_alpha", Facets: store.SessionCatalogFacets{All: 200}},
					},
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Engine.GET("/sessions/facets", fixture.Handlers.ListSessionFacets)
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions/facets?all_workspaces=true&archive=only&kind=root&kind_match=is_not"+
				"&workspace_ids=ws_excluded&workspace_match=is_not",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("facets status=%d body=%s", resp.Code, resp.Body.String())
		}
		var payload contract.SessionCatalogFacetsResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if payload.Facets.All != 200 || payload.Facets.NeedsYou != 2 || payload.Facets.TerminalApprovals != 7 ||
			len(payload.ByWorkspace) != 1 {
			t.Fatalf("facets payload=%#v", payload)
		}
	})

	t.Run("Should omit total only for an explicit count-free cursor read", func(t *testing.T) {
		t.Parallel()
		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if !query.SkipTotal {
					t.Fatal("skip_total did not reach the catalog owner")
				}
				return session.ListPage{
					Sessions:   []*session.Info{},
					Total:      999,
					Limit:      1,
					HasMore:    true,
					NextCursor: "next",
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions?all_workspaces=true&skip_total=true&limit=1",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", resp.Code, resp.Body.String())
		}
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if payload.Page.Total != nil || payload.Page.NextCursor != "next" || !payload.Page.HasMore {
			t.Fatalf("count-free page=%#v", payload.Page)
		}
	})

	t.Run("Should return the bounded visible session page", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if query.Limit != 0 {
					t.Fatalf("session page limit = %d, want server default request", query.Limit)
				}
				return session.ListPage{Sessions: []*session.Info{
					{
						ID:          "sess-user",
						Name:        "Operator session",
						AgentName:   "coder",
						Provider:    "codex",
						WorkspaceID: "ws_alpha",
						Type:        session.SessionTypeUser,
						State:       session.StateActive,
						CreatedAt:   createdAt,
						UpdatedAt:   updatedAt,
					},
					{
						ID:          "sess-worker",
						Name:        "Worker session",
						AgentName:   "coder",
						Provider:    "codex",
						WorkspaceID: "ws_alpha",
						Type:        session.SessionTypeSpawned,
						Lineage:     workerLineage,
						State:       session.StateActive,
						CreatedAt:   createdAt,
						UpdatedAt:   updatedAt,
					},
				}, Total: 2, Limit: session.DefaultListLimit}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true", nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("list sessions status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)

		ids := make([]string, 0, len(payload.Sessions))
		for _, sessionPayload := range payload.Sessions {
			ids = append(ids, sessionPayload.ID)
		}
		if got, want := strings.Join(ids, ","), "sess-user,sess-worker"; got != want {
			t.Fatalf("session ids = %q, want %q", got, want)
		}
		if payload.Page.Total == nil || *payload.Page.Total != 2 || payload.Page.Limit != session.DefaultListLimit {
			t.Fatalf("session page = %#v, want truthful total/default limit", payload.Page)
		}
	})

	t.Run("Should preserve the page contract for resumable lists", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, query session.ListQuery) (session.ListPage, error) {
				if !query.Resumable {
					t.Fatalf("resumable query = false, want true")
				}
				if query.AgentName != "coder" {
					t.Fatalf("agent query = %q, want coder", query.AgentName)
				}
				if query.SessionType != session.SessionTypeUser {
					t.Fatalf("type query = %q, want %q", query.SessionType, session.SessionTypeUser)
				}
				return session.ListPage{Sessions: []*session.Info{
					{
						ID:          "sess-user",
						Name:        "Operator session",
						AgentName:   "coder",
						Provider:    "codex",
						WorkspaceID: "ws_alpha",
						Type:        session.SessionTypeUser,
						State:       session.StateActive,
						CreatedAt:   createdAt,
						UpdatedAt:   updatedAt,
					},
					{
						ID:          "sess-worker",
						Name:        "Worker session",
						AgentName:   "coder",
						Provider:    "codex",
						WorkspaceID: "ws_alpha",
						Type:        session.SessionTypeSpawned,
						Lineage:     workerLineage,
						State:       session.StateActive,
						CreatedAt:   createdAt,
						UpdatedAt:   updatedAt,
					},
				}, Total: 2, Limit: session.DefaultListLimit}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions?all_workspaces=true&resumable=true&agent=coder&type=user",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf(
				"list resumable sessions status = %d, want %d; body=%s",
				resp.Code,
				http.StatusOK,
				resp.Body.String(),
			)
		}
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)

		ids := make([]string, 0, len(payload.Sessions))
		for _, sessionPayload := range payload.Sessions {
			ids = append(ids, sessionPayload.ID)
		}
		if got, want := strings.Join(ids, ","), "sess-user,sess-worker"; got != want {
			t.Fatalf("session ids = %q, want %q", got, want)
		}
	})

	t.Run("Should hydrate health only for sessions returned by the page", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			ListPageFn: func(_ context.Context, _ session.ListQuery) (session.ListPage, error) {
				return session.ListPage{
					Sessions: []*session.Info{{
						ID:          "sess-returned",
						AgentName:   "coder",
						WorkspaceID: "ws-alpha",
						Type:        session.SessionTypeUser,
						State:       session.StateActive,
						CreatedAt:   createdAt,
						UpdatedAt:   updatedAt,
					}},
					Total: 100,
					Limit: 1,
				}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		pageHealthCalls := 0
		singleHealthCalls := 0
		fixture.Handlers.SessionHealth = sessionHealthPageReaderStub{
			getFn: func(context.Context, string) (heartbeat.SessionHealth, error) {
				singleHealthCalls++
				return heartbeat.SessionHealth{}, errors.New("unexpected single health read")
			},
			pageFn: func(
				_ context.Context,
				infos []*session.Info,
			) (map[string]heartbeat.SessionHealth, error) {
				pageHealthCalls++
				if len(infos) != 1 || infos[0].ID != "sess-returned" {
					t.Fatalf("SessionHealthForPage() infos = %#v, want returned page only", infos)
				}
				return map[string]heartbeat.SessionHealth{
					"sess-returned": {
						SessionID:   "sess-returned",
						WorkspaceID: "ws-alpha",
						AgentName:   "coder",
						State:       heartbeat.SessionHealthStateIdle,
						Health:      heartbeat.SessionHealthHealthy,
						Attachable:  true,
						UpdatedAt:   updatedAt,
					},
				}, nil
			},
		}

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions?all_workspaces=true&include_health=true&limit=1",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf("list sessions status = %d, want %d; body=%s", resp.Code, http.StatusOK, resp.Body.String())
		}
		var payload contract.SessionCatalogResponse
		testutil.DecodeJSONResponse(t, resp, &payload)
		if pageHealthCalls != 1 || singleHealthCalls != 0 ||
			len(payload.Sessions) != 1 || payload.Sessions[0].Health == nil {
			t.Fatalf(
				"health calls = (page %d, single %d) payload = %#v, want one batched page hydration",
				pageHealthCalls,
				singleHealthCalls,
				payload,
			)
		}
	})
}

func TestBaseHandlersListSessionsErrorBranches(t *testing.T) {
	t.Parallel()

	t.Run("Should list all failure", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{
				ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
					return session.ListPage{}, errors.New("list failed")
				},
			},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true", nil)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf(
				"list sessions status = %d, want %d; body=%s",
				resp.Code,
				http.StatusInternalServerError,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should reject an invalid session type before paging", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{
				ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
					t.Fatal("ListPage() called for invalid session type")
					return session.ListPage{}, nil
				},
			},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true&type=temporary", nil)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf(
				"list sessions status = %d, want %d; body=%s",
				resp.Code,
				http.StatusBadRequest,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should reject an unsupported session type before paging", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{
				ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
					t.Fatal("ListPage() called for unsupported session type")
					return session.ListPage{}, nil
				},
			},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?all_workspaces=true&type=unsupported", nil)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf(
				"list sessions status = %d, want %d; body=%s",
				resp.Code,
				http.StatusBadRequest,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should report an unavailable paged catalog", func(t *testing.T) {
		t.Parallel()

		manager := unpagedSessionManager{SessionManager: &testutil.StubSessionManager{}}
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			TransportName:      "api-core-test",
			MaskInternalErrors: false,
			Sessions:           manager,
		})
		engine := gin.New()
		engine.GET("/sessions", handlers.ListSessions)
		resp := performRequest(t, engine, http.MethodGet, "/sessions?all_workspaces=true", nil)
		if resp.Code != http.StatusServiceUnavailable {
			t.Fatalf(
				"list sessions status = %d, want %d; body=%s",
				resp.Code,
				http.StatusServiceUnavailable,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should reject per-session health fallback for a catalog page", func(t *testing.T) {
		t.Parallel()

		manager := &testutil.StubSessionManager{
			ListPageFn: func(context.Context, session.ListQuery) (session.ListPage, error) {
				return session.ListPage{Sessions: []*session.Info{{ID: "sess-returned"}}, Total: 1, Limit: 1}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		singleCalls := 0
		fixture.Handlers.SessionHealth = sessionHealthReaderFunc(func(
			context.Context,
			string,
		) (heartbeat.SessionHealth, error) {
			singleCalls++
			return heartbeat.SessionHealth{}, nil
		})
		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions?all_workspaces=true&include_health=true",
			nil,
		)
		if resp.Code != http.StatusServiceUnavailable || singleCalls != 0 {
			t.Fatalf(
				"list sessions status = %d single calls = %d, want 503 with no per-session fallback; body=%s",
				resp.Code,
				singleCalls,
				resp.Body.String(),
			)
		}
	})

	t.Run("Should workspace lookup failure", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{
				ListAllFn: func(context.Context) ([]*session.Info, error) {
					return []*session.Info{{ID: "sess-1", WorkspaceID: "ws_alpha"}}, nil
				},
			},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceNotFound
				},
			},
		)

		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?workspace_id=alpha", nil)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("list sessions status = %d, want %d; body=%s", resp.Code, http.StatusNotFound, resp.Body.String())
		}
	})

	t.Run("Should preserve missing workspace root status", func(t *testing.T) {
		t.Parallel()

		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			testutil.StubObserver{},
			testutil.StubWorkspaceService{
				GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
					return workspacepkg.Workspace{}, workspacepkg.ErrWorkspaceRootMissing
				},
			},
		)
		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions?workspace_id=missing-root", nil)
		if resp.Code != http.StatusGone {
			t.Fatalf("list sessions status = %d, want %d; body=%s", resp.Code, http.StatusGone, resp.Body.String())
		}
	})

	for _, path := range []string{
		"/sessions?all_workspaces=true&resumable=not-a-bool",
		"/sessions?all_workspaces=true&include_health=not-a-bool",
		"/sessions?all_workspaces=true&limit=not-an-int",
	} {
		t.Run("Should reject invalid query "+path, func(t *testing.T) {
			t.Parallel()

			fixture := newHandlerFixture(
				t,
				&testutil.StubSessionManager{},
				testutil.StubObserver{},
				testutil.StubWorkspaceService{},
			)
			resp := performRequest(t, fixture.Engine, http.MethodGet, path, nil)
			if resp.Code != http.StatusBadRequest {
				t.Fatalf(
					"list sessions status = %d, want %d; body=%s",
					resp.Code,
					http.StatusBadRequest,
					resp.Body.String(),
				)
			}
		})
	}
}

// lineageOnlyCallers refuses the policy read that a catalog event does not need.
type lineageOnlyCallers struct{ instanceID string }

func (lineageOnlyCallers) InstanceCaller(context.Context, string) (agentinstance.Caller, error) {
	return agentinstance.Caller{}, errors.New("unexpected caller policy read")
}

func (c lineageOnlyCallers) OriginatingInstanceID(context.Context, string) (string, error) {
	return c.instanceID, nil
}

func TestBaseHandlersStreamSessionCatalog(t *testing.T) {
	t.Parallel()

	for _, device := range []struct {
		name    string
		request func(*testing.T, ...remoteproto.Scope) context.Context
	}{{"phone", testutil.MobileRemoteRequestContext}, {"remote desktop", testutil.RemoteRequestContext}} {
		t.Run("Should exclude "+device.name+" subscriptions from operator notice delivery", func(t *testing.T) {
			t.Parallel()
			var excluded bool
			manager := &testutil.StubSessionManager{
				SubscribeCatalogFn: func(_ context.Context, scope session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
					excluded = scope.ExcludeOperatorNotifications
					events := make(chan session.CatalogEvent)
					close(events)
					return events, func() {}, nil
				},
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			ctx := device.request(t, remoteproto.ScopeSessions)
			req := httptest.NewRequestWithContext(
				ctx,
				http.MethodGet,
				"/sessions/catalog-stream?all_workspaces=true",
				nil,
			)
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, req)
			if response.Code != http.StatusOK || !excluded {
				t.Fatalf("subscription excluded=%t, response=%d %s", excluded, response.Code, response.Body)
			}
		})
	}
	for _, operator := range []bool{false, true} {
		name := "Should filter foreign instance events for a granted agent"
		if operator {
			name = "Should retain all in-scope instance events for the operator"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "stream.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			repo := db.Instances()
			own, _, err := repo.AdmitCreate(
				t.Context(),
				agentinstance.Instance{
					AgentName:         "coder",
					ProfileID:         store.DefaultProfileID,
					CreatedByKind:     "human",
					PermissionCeiling: "{}",
				},
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			foreign, _, err := repo.AdmitCreate(
				t.Context(),
				agentinstance.Instance{
					AgentName:         "other",
					ProfileID:         store.DefaultProfileID,
					CreatedByKind:     "human",
					PermissionCeiling: "{}",
				},
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan session.CatalogEvent, 2)
			events <- session.CatalogEvent{Sequence: 1, InstanceID: foreign.ID, ProfileID: store.DefaultProfileID}
			events <- session.CatalogEvent{Sequence: 2, InstanceID: own.ID, ProfileID: store.DefaultProfileID}
			close(events)
			manager := &testutil.StubSessionManager{
				StatusFn: func(context.Context, string) (*session.Info, error) {
					return &session.Info{
						ID:        "caller",
						AgentName: "coder",
						ProfileID: store.DefaultProfileID,
						State:     session.StateActive,
					}, nil
				},
				SubscribeCatalogFn: func(context.Context, session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
					return events, func() {}, nil
				},
			}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
				Store:     repo,
				Authority: agentinstance.Authority{Callers: instanceAPIInputs{instance: own}},
			}
			fixture.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
				AuthorizeFn: func(context.Context, workspaceaccess.Request) (workspaceaccess.Decision, error) {
					return workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourceAgentGrant}, nil
				},
			}
			req := httptest.NewRequestWithContext(
				t.Context(),
				"GET",
				"/sessions/catalog-stream?all_workspaces=true",
				nil,
			)
			if !operator {
				req.Header.Set(agentidentity.HeaderSessionID, "caller")
				req.Header.Set(agentidentity.HeaderAgent, "coder")
			}
			response := httptest.NewRecorder()
			fixture.Engine.ServeHTTP(response, req)
			body := response.Body.String()
			if response.Code != 200 || !strings.Contains(body, own.ID) ||
				strings.Contains(body, foreign.ID) != operator {
				t.Fatalf("stream %d: %s", response.Code, body)
			}
		})
	}

	t.Run("Should resolve a session event to its instance without reading the caller policy", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "stream.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		events := make(chan session.CatalogEvent, 1)
		events <- session.CatalogEvent{Sequence: 1, SessionID: "descendant", ProfileID: store.DefaultProfileID}
		close(events)
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{
			SubscribeCatalogFn: func(context.Context, session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
				return events, func() {}, nil
			},
		}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:     db.Instances(),
			Authority: agentinstance.Authority{Callers: lineageOnlyCallers{instanceID: instance.ID}},
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(
			t.Context(), "GET", "/sessions/catalog-stream?all_workspaces=true", nil,
		))
		body := response.Body.String()
		if response.Code != 200 || strings.Count(body, "event: agent_instance.updated\n") != 1 ||
			!strings.Contains(body, instance.ID) {
			t.Fatalf("stream %d: %s", response.Code, body)
		}
	})

	// Invariant: catalog events that arrive together cause one instance payload read for each instance.
	t.Run("Should write one instance update for catalog events that arrive together", func(t *testing.T) {
		t.Parallel()
		db, err := globaldb.OpenGlobalDB(t.Context(), filepath.Join(t.TempDir(), "stream.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		instance, _, err := db.Instances().AdmitCreate(t.Context(), agentinstance.Instance{
			AgentName: "coder", ProfileID: store.DefaultProfileID, CreatedByKind: "human", PermissionCeiling: "{}",
		}, 10)
		if err != nil {
			t.Fatal(err)
		}
		events := make(chan session.CatalogEvent, 4)
		for sequence, sessionID := range []string{"child-a", "child-b", "child-a"} {
			events <- session.CatalogEvent{
				Sequence: int64(sequence + 1), SessionID: sessionID, ProfileID: store.DefaultProfileID,
			}
		}
		events <- session.CatalogEvent{Sequence: 4, InstanceID: instance.ID, ProfileID: store.DefaultProfileID}
		close(events)
		fixture := newHandlerFixture(t, &testutil.StubSessionManager{
			SubscribeCatalogFn: func(context.Context, session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
				return events, func() {}, nil
			},
		}, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		var heldReads atomic.Int32
		fixture.Handlers.AgentInstances = &core.AgentInstanceAPI{
			Store:     db.Instances(),
			Authority: agentinstance.Authority{Callers: lineageOnlyCallers{instanceID: instance.ID}},
			HeldWakes: func(context.Context, string) (int64, error) {
				heldReads.Add(1)
				return 0, nil
			},
		}
		response := httptest.NewRecorder()
		fixture.Engine.ServeHTTP(response, httptest.NewRequestWithContext(
			t.Context(), "GET", "/sessions/catalog-stream?all_workspaces=true", nil,
		))
		body := response.Body.String()
		if response.Code != 200 || strings.Count(body, "event: agent_instance.updated\n") != 1 ||
			strings.Count(body, "event: session_catalog_changed\n") != 3 || heldReads.Load() != 1 {
			t.Fatalf("stream %d with %d held reads: %s", response.Code, heldReads.Load(), body)
		}
	})

	t.Run("Should upgrade a scoped resumable stream and release its subscription on disconnect", func(t *testing.T) {
		t.Parallel()
		scopes := make(chan session.CatalogScope, 1)
		canceled := make(chan struct{})
		events := make(chan session.CatalogEvent, 1)
		events <- session.CatalogEvent{
			Sequence: 18, Kind: session.CatalogEventUpserted, ExecutionLocationChanged: true,
			ProfileID: store.DefaultProfileID, WorkspaceID: "ws_beta", SessionID: "sess_beta",
		}
		manager := &testutil.StubSessionManager{SubscribeCatalogFn: func(
			_ context.Context, scope session.CatalogScope,
		) (<-chan session.CatalogEvent, func(), error) {
			scopes <- scope
			return events, func() { close(canceled) }, nil
		}}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		server := httptest.NewServer(fixture.Engine)
		t.Cleanup(server.Close)
		dialer := websocket.Dialer{HandshakeTimeout: time.Second}
		connection, response, err := dialer.DialContext(
			t.Context(),
			"ws"+strings.TrimPrefix(
				server.URL,
				"http",
			)+"/sessions/catalog-stream?all_workspaces=true&last_event_id=17",
			nil,
		)
		if response != nil && response.Body != nil {
			if closeErr := response.Body.Close(); closeErr != nil {
				t.Errorf("close upgrade response: %v", closeErr)
			}
		}
		if err != nil {
			t.Fatalf("upgrade catalog stream: %v", err)
		}
		t.Cleanup(func() {
			if closeErr := connection.Close(); closeErr != nil {
				t.Errorf("close catalog connection: %v", closeErr)
			}
		})
		if response.StatusCode != http.StatusSwitchingProtocols {
			t.Fatalf("upgrade status = %d", response.StatusCode)
		}
		if err := connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{": session catalog stream ready\n\n", "event: session_catalog_changed\n"} {
			kind, payload, err := connection.ReadMessage()
			if err != nil || kind != websocket.TextMessage || !strings.Contains(string(payload), want) {
				t.Fatalf("frame = %d %q, error = %v; want %q", kind, payload, err, want)
			}
			if strings.Contains(want, "event:") && (!strings.Contains(string(payload), "id: 18\n") ||
				!strings.Contains(string(payload), `"workspace_id":"ws_beta"`) ||
				!strings.Contains(string(payload), `"execution_location_changed":true`)) {
				t.Fatalf("catalog identity or cursor missing: %s", payload)
			}
		}
		scope := <-scopes
		if !scope.AllWorkspaces || !scope.Replay || scope.ReplayAfter != 17 ||
			scope.ReadScope.ProfileID != store.DefaultProfileID {
			t.Fatalf("upgrade lost scope or cursor: %#v", scope)
		}
		if err := connection.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("disconnected catalog subscription was not released")
		}
	})

	t.Run("Should identify both children when they request Browser sign-in at the same time", func(t *testing.T) {
		t.Parallel()
		parent := &session.Info{
			ID: "parent", ProfileID: store.DefaultProfileID, WorkspaceID: "ws_beta", State: session.StateActive,
		}
		sources := []string{"child-a", "child-b"}
		manager := &testutil.StubSessionManager{SubscribeCatalogFn: func(
			ctx context.Context, scope session.CatalogScope,
		) (<-chan session.CatalogEvent, func(), error) {
			catalog := new(session.Manager)
			events, cancel, err := catalog.SubscribeSessionCatalogEvents(ctx, scope)
			if err != nil {
				return nil, nil, err
			}
			at := time.Now().UTC()
			for _, source := range sources {
				catalog.PublishBrowserLoginAttention(ctx, parent, source, at)
			}
			cancel()
			return events, func() {}, nil
		}}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
		resp := performRequest(t, fixture.Engine, http.MethodGet, "/sessions/catalog-stream?all_workspaces=true", nil)
		body := resp.Body.String()
		if resp.Code != http.StatusOK || strings.Count(body, "event: session_attention_changed\n") != len(sources) ||
			strings.Count(body, `"session_id":"parent"`) != len(sources) {
			t.Fatalf("parent attention stream = %d %s", resp.Code, body)
		}
		for _, source := range sources {
			if strings.Count(body, `"source_session_id":"`+source+`"`) != 1 {
				t.Fatalf("expected one sign-in from %s in %s", source, body)
			}
		}
	})

	t.Run("Should stream workspace-identified catalog wakes through one global endpoint", func(t *testing.T) {
		t.Parallel()

		events := make(chan session.CatalogEvent, 3)
		events <- session.CatalogEvent{
			Kind:         session.CatalogEventUpserted,
			WorkspaceID:  "ws_beta",
			SessionID:    "sess_beta",
			TurnProgress: true,
		}
		events <- session.CatalogEvent{
			Kind:        session.CatalogEventDeleted,
			WorkspaceID: "ws_alpha",
			SessionID:   "sess_deleted",
		}
		events <- session.CatalogEvent{
			Name: session.CatalogEventNameAttention, ProfileID: store.DefaultProfileID,
			WorkspaceID: "ws_direct", SessionID: "sess_direct",
			Attention: &session.AttentionEvent{
				SessionID: "sess_direct", WorkspaceID: "ws_direct", Class: session.AttentionNeedsYou,
				From: session.BadgeRunning, To: session.BadgeWaitingForInput, At: time.Now().UTC(),
			},
		}
		close(events)
		canceled := false
		var subscribedScope session.CatalogScope
		manager := &testutil.StubSessionManager{
			SubscribeCatalogFn: func(
				_ context.Context,
				scope session.CatalogScope,
			) (<-chan session.CatalogEvent, func(), error) {
				subscribedScope = scope
				return events, func() { canceled = true }, nil
			},
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)

		resp := performRequest(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions/catalog-stream?all_workspaces=true",
			nil,
		)
		if resp.Code != http.StatusOK {
			t.Fatalf(
				"session catalog stream status = %d, want %d; body=%s",
				resp.Code,
				http.StatusOK,
				resp.Body.String(),
			)
		}
		if contentType := resp.Header().Get("Content-Type"); contentType != "text/event-stream" {
			t.Fatalf("session catalog stream content type = %q, want text/event-stream", contentType)
		}
		if !canceled {
			t.Fatal("session catalog subscription was not canceled")
		}
		if !subscribedScope.AllWorkspaces || subscribedScope.WorkspaceID != "" || subscribedScope.Replay {
			t.Fatalf("subscribed scope = %#v, want non-replay aggregate", subscribedScope)
		}
		body := resp.Body.String()
		if strings.Contains(body, `"source_session_id"`) {
			t.Fatalf("direct attention included a source session: %s", body)
		}
		if strings.Count(body, `"activity_only"`) != 1 || !strings.Contains(body, `"activity_only":true`) {
			t.Fatalf("only the wake of a running turn must say activity_only: %s", body)
		}
		for _, want := range []string{
			"event: session_catalog_changed",
			"event: session_attention_changed",
			`"kind":"upserted"`,
			`"workspace_id":"ws_beta"`,
			`"session_id":"sess_beta"`,
			`"kind":"deleted"`,
			`"workspace_id":"ws_alpha"`,
			`"session_id":"sess_deleted"`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("session catalog stream body = %q, want %q", body, want)
			}
		}
	})

	t.Run("Should resolve a workspace replay scope before subscribing", func(t *testing.T) {
		t.Parallel()

		events := make(chan session.CatalogEvent)
		close(events)
		var subscribedScope session.CatalogScope
		manager := &testutil.StubSessionManager{
			SubscribeCatalogFn: func(
				_ context.Context,
				scope session.CatalogScope,
			) (<-chan session.CatalogEvent, func(), error) {
				subscribedScope = scope
				return events, func() {}, nil
			},
		}
		workspaces := testutil.StubWorkspaceService{
			GetFn: func(_ context.Context, ref string) (workspacepkg.Workspace, error) {
				if ref != "repo" {
					t.Fatalf("workspace ref = %q, want repo", ref)
				}
				return workspacepkg.Workspace{ID: "ws-resolved"}, nil
			},
		}
		fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, workspaces)

		resp := testutil.PerformRequestWithHeaders(
			t,
			fixture.Engine,
			http.MethodGet,
			"/sessions/catalog-stream?workspace_id=repo&last_event_id=2",
			nil,
			map[string]string{"Last-Event-ID": "17"},
		)
		if resp.Code != http.StatusOK {
			t.Fatalf(
				"session catalog replay status = %d, want %d; body=%s",
				resp.Code,
				http.StatusOK,
				resp.Body.String(),
			)
		}
		want := session.CatalogScope{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-resolved", Replay: true, ReplayAfter: 17,
		}
		if subscribedScope != want {
			t.Fatalf("subscribed scope = %#v, want %#v", subscribedScope, want)
		}
	})

	t.Run("Should reject missing, conflicting, or malformed scopes before subscribing", func(t *testing.T) {
		t.Parallel()

		subscribeCalls := 0
		manager := &testutil.StubSessionManager{
			SubscribeCatalogFn: func(
				context.Context,
				session.CatalogScope,
			) (<-chan session.CatalogEvent, func(), error) {
				subscribeCalls++
				return nil, nil, errors.New("unexpected subscription")
			},
		}
		fixture := newHandlerFixture(
			t,
			manager,
			testutil.StubObserver{},
			testutil.StubWorkspaceService{},
		)
		for _, test := range []struct {
			path    string
			headers map[string]string
		}{
			{path: "/sessions/catalog-stream"},
			{path: "/sessions/catalog-stream?workspace_id=repo&all_workspaces=true"},
			{path: "/sessions/catalog-stream?all_workspaces=true", headers: map[string]string{"Last-Event-ID": "invalid"}},
			{path: "/sessions/catalog-stream?all_workspaces=true&last_event_id=invalid"},
		} {
			t.Run("Should reject "+test.path, func(t *testing.T) {
				resp := testutil.PerformRequestWithHeaders(
					t,
					fixture.Engine,
					http.MethodGet,
					test.path,
					nil,
					test.headers,
				)
				if resp.Code != http.StatusBadRequest {
					t.Fatalf(
						"GET %s status = %d, want %d; body=%s",
						test.path,
						resp.Code,
						http.StatusBadRequest,
						resp.Body.String(),
					)
				}
				var payload contract.ErrorPayload
				testutil.DecodeJSONResponse(t, resp, &payload)
				if strings.TrimSpace(payload.Error) == "" {
					t.Fatalf("GET %s error payload is empty: %s", test.path, resp.Body.String())
				}
			})
		}
		if subscribeCalls != 0 {
			t.Fatalf("SubscribeSessionCatalogEvents() calls = %d, want 0", subscribeCalls)
		}
	})
}

func TestObserveStreamAndParseObserveQuery(t *testing.T) {
	t.Parallel()

	t.Run("Should resume filtered WebSocket logs after their composite cursor", func(t *testing.T) {
		t.Parallel()
		queries := make(chan store.EventSummaryQuery, 1)
		timestamp := time.Date(2026, 10, 2, 23, 0, 0, 0, time.UTC)
		observer := testutil.StubObserver{QueryEventsFn: func(
			_ context.Context, query store.EventSummaryQuery,
		) ([]store.EventSummary, error) {
			queries <- query
			return []store.EventSummary{{
				ID: "profile-18", Sequence: 18, Type: "profile.renamed", Timestamp: timestamp,
				Summary: "renamed profile",
			}}, nil
		}}
		fixture := newHandlerFixture(
			t,
			&testutil.StubSessionManager{},
			observer,
			testutil.StubWorkspaceService{},
		)
		server := httptest.NewServer(fixture.Engine)
		t.Cleanup(server.Close)
		connection := dialEventStream(t, server.URL,
			"/logs/stream?component=profile&replay=false&last_event_id=2026-10-02T23%3A00%3A00Z%7C17")
		kind, payload, err := connection.ReadMessage()
		if err != nil || kind != websocket.TextMessage ||
			!strings.Contains(string(payload), "event: profile.renamed\n") ||
			!strings.Contains(string(payload), "id: 2026-10-02T23:00:00Z|00000000000000000018\n") ||
			!strings.Contains(string(payload), "renamed profile") {
			t.Fatalf("log frame = %d %q, error = %v", kind, payload, err)
		}
		query := <-queries
		if query.AfterSequence != 17 || !query.Forward || query.Component != "profile" ||
			query.ReadScope.ProfileID != store.DefaultProfileID || query.Limit != 200 {
			t.Fatalf("resume changed log scope: %#v", query)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := fixture.Handlers.ShutdownEventStreams(ctx); err != nil {
			t.Fatal(err)
		}
		if _, payload, err := connection.ReadMessage(); err == nil {
			t.Fatalf("shutdown did not close socket: %q", payload)
		}
	})

	done := make(chan struct{})
	callCount := 0
	observer := testutil.StubObserver{
		QueryEventsFn: func(_ context.Context, _ store.EventSummaryQuery) ([]store.EventSummary, error) {
			callCount++
			ts := time.Date(2026, 4, 3, 12, 0, 0, 0, time.UTC)
			switch callCount {
			case 1:
				return []store.EventSummary{
					{ID: "sum-1", SessionID: "sess-1", Type: "agent_message", AgentName: "coder", Timestamp: ts},
				}, nil
			case 2:
				close(done)
				return []store.EventSummary{
					{
						ID:        "sum-2",
						SessionID: "sess-1",
						Type:      "done",
						AgentName: "coder",
						Timestamp: ts.Add(time.Second),
					},
				}, nil
			default:
				return nil, nil
			}
		},
	}
	fixture := newHandlerFixture(t, &testutil.StubSessionManager{}, observer, testutil.StubWorkspaceService{})
	fixture.Handlers.SetStreamDone(done)

	resp := performRequest(
		t,
		fixture.Engine,
		http.MethodGet,
		"/logs/stream?workspace_id=ws-workspace&agent_name=coder",
		nil,
	)
	if resp.Code != http.StatusOK {
		t.Fatalf("observe stream status = %d, want %d", resp.Code, http.StatusOK)
	}
	if records := testutil.ParseSSE(t, resp.Body.String()); len(records) < 2 {
		t.Fatalf("observe stream records = %d, want at least 2", len(records))
	}
}

func dialEventStream(t *testing.T, origin, path string) *websocket.Conn {
	t.Helper()
	dialer := websocket.Dialer{HandshakeTimeout: time.Second}
	connection, response, err := dialer.DialContext(t.Context(), "ws"+strings.TrimPrefix(origin, "http")+path, nil)
	if response != nil && response.Body != nil {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("close stream upgrade response: %v", closeErr)
		}
	}
	if err != nil {
		t.Fatalf("upgrade stream: %v", err)
	}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Errorf("close event stream: %v", err)
		}
	})
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade status = %d", response.StatusCode)
	}
	if err := connection.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	return connection
}

type accountStreamStub struct {
	core.AccountService
	subscribe func(string) (account.Subscription, error)
}

func (s accountStreamStub) Subscribe(after string) (account.Subscription, error) {
	return s.subscribe(after)
}

// Invariant: both transports of the account stream resume from the same cursor and send the replay,
// the live events, and the final eviction event before they end.
// Owner: shared HTTP/UDS handlers; canonical stream handler edge suite.
func TestBaseHandlersStreamAccountTransports(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, query, cursor string
		upgrade             bool
	}{
		{name: "Should stream SSE after the sequence parameter", query: "?after_sequence=7", cursor: "7"},
		{name: "Should stream SSE after the shared cursor", query: "?last_event_id=8&after_sequence=7", cursor: "8"},
		{name: "Should upgrade after the shared cursor", query: "?last_event_id=8", cursor: "8", upgrade: true},
		{name: "Should upgrade after the sequence parameter", query: "?after_sequence=7", cursor: "7", upgrade: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			cursors, events, done := make(chan string, 1), make(chan account.Event), make(chan struct{})
			event := func(id string) account.Event { return account.Event{ID: id, Event: "account_changed"} }
			handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{Account: accountStreamStub{
				subscribe: func(after string) (account.Subscription, error) {
					cursors <- after
					return account.Subscription{
						Replay: []account.Event{event("9")}, Events: events, Done: done, Close: func() {},
						Eviction: func() *account.Event { return new(event("11")) },
					}, nil
				},
			}})
			router := gin.New()
			router.GET("/account/stream", handlers.StreamAccount)
			server := httptest.NewServer(router)
			t.Cleanup(server.Close)
			go func() {
				defer close(done)
				select {
				case events <- event("10"):
				case <-t.Context().Done():
				}
			}()

			var stream strings.Builder
			if testCase.upgrade {
				connection := dialEventStream(t, server.URL, "/account/stream"+testCase.query)
				for range 3 {
					_, payload, err := connection.ReadMessage()
					if err != nil {
						t.Fatalf("read frame after %q: %v", stream.String(), err)
					}
					stream.Write(payload)
				}
				if _, payload, err := connection.ReadMessage(); err == nil {
					t.Fatalf("socket stayed open after eviction: %q", payload)
				}
			} else {
				request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
					server.URL+"/account/stream"+testCase.query, http.NoBody)
				if err != nil {
					t.Fatal(err)
				}
				response, err := server.Client().Do(request)
				if err != nil {
					t.Fatal(err)
				}
				_, err = io.Copy(&stream, response.Body)
				if err := errors.Join(err, response.Body.Close()); err != nil {
					t.Fatal(err)
				}
				if got := response.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
					t.Fatalf("content type = %q", got)
				}
			}
			if got := <-cursors; got != testCase.cursor {
				t.Fatalf("cursor = %q, want %q", got, testCase.cursor)
			}
			var ids []string
			for line := range strings.Lines(stream.String()) {
				if id, ok := strings.CutPrefix(strings.TrimSpace(line), "id: "); ok {
					ids = append(ids, id)
				}
			}
			if !slices.Equal(ids, []string{"9", "10", "11"}) {
				t.Fatalf("event IDs = %v in %q", ids, stream.String())
			}
		})
	}
}

// Invariant: an upgraded event stream sends heartbeat comments that a browser page can see, and a
// heartbeat never mixes with the frame of an event.
// Owner: shared HTTP/UDS handlers; canonical stream handler edge suite.
func TestBaseHandlersEventStreamHeartbeat(t *testing.T) {
	t.Parallel()
	t.Run("Should send complete heartbeats between the events of an upgraded stream", func(t *testing.T) {
		t.Parallel()
		const total = 200
		events := make(chan account.Event)
		handlers := core.NewBaseHandlers(&core.BaseHandlerConfig{
			EventStreamPingInterval: time.Millisecond,
			Account: accountStreamStub{subscribe: func(string) (account.Subscription, error) {
				return account.Subscription{Events: events, Close: func() {}}, nil
			}},
		})
		router := gin.New()
		router.GET("/account/stream", handlers.StreamAccount)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		connection := dialEventStream(t, server.URL, "/account/stream")
		if err := connection.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
			t.Fatal(err)
		}
		go func() {
			for index := range total {
				select {
				case events <- account.Event{ID: strconv.Itoa(index), Event: "account_changed"}:
				case <-t.Context().Done():
					return
				}
			}
		}()

		var received, heartbeats int
		for received < total || heartbeats == 0 {
			_, payload, err := connection.ReadMessage()
			if err != nil {
				t.Fatalf("read frame after %d events and %d heartbeats: %v", received, heartbeats, err)
			}
			switch frame := string(payload); {
			case frame == ": heartbeat\n\n":
				heartbeats++
			case strings.HasPrefix(frame, fmt.Sprintf("id: %d\n", received)) &&
				strings.Count(frame, "\n\n") == 1 && strings.HasSuffix(frame, "\n\n"):
				received++
			default:
				t.Fatalf("frame after %d events = %q", received, frame)
			}
		}
	})
}

// Invariant: explicit refresh distinguishes missing branches, unavailable providers and cached facts.
// Owner: shared HTTP/UDS handlers; canonical session handler edge suite.
func TestBaseHandlersRefreshSessionPullRequest(t *testing.T) {
	t.Parallel()
	observed := time.Now().UTC()
	retry := observed.Add(time.Hour).Truncate(time.Second)
	for _, testCase := range []struct {
		name   string
		query  string
		view   session.PullRequestProjection
		err    error
		status int
		code   string
	}{
		{name: "no branch", status: http.StatusConflict, code: "session_branch_unavailable"},
		{name: "provider failure", view: session.PullRequestProjection{Branch: "topic", PullRequestView: session.PullRequestView{Lookup: session.PullRequestLookup{State: session.LookupError, Cause: "rate_limited"}}}, err: errors.New("provider failed"), status: http.StatusBadGateway, code: "forge_unavailable"},
		{name: "cached failure", view: session.PullRequestProjection{Branch: "topic", PullRequestView: session.PullRequestView{Lookup: session.PullRequestLookup{State: session.LookupError, Cause: "rate_limited", ObservedAt: observed, Stale: true, RetryAfter: &retry}, PullRequest: &session.PullRequest{Number: 42, State: session.PullRequestOpen}}}, err: errors.New("provider failed"), status: http.StatusOK},
		// The refresh is a write: the read-only aggregate lens cannot reach it (#1193).
		{name: "the read-only lens refusal for an aggregate refresh", query: "?all_profiles=true", view: session.PullRequestProjection{Branch: "topic", PullRequestView: session.PullRequestView{Lookup: session.PullRequestLookup{ObservedAt: observed}, PullRequest: &session.PullRequest{Number: 42, State: session.PullRequestOpen}}}, status: http.StatusBadRequest},
	} {
		t.Run("Should return "+testCase.name, func(t *testing.T) {
			t.Parallel()
			manager := &testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{ID: "session-pr", ProfileID: store.DefaultProfileID}, nil
			}}
			fixture := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			fixture.Handlers.Sessions = &pullRequestHandlerManager{
				StubSessionManager: *manager,
				view:               testCase.view,
				err:                testCase.err,
			}
			fixture.Engine.POST(
				"/sessions/:session_id/pull-request/refresh",
				fixture.Handlers.RefreshSessionPullRequest,
			)
			response := performRequest(
				t,
				fixture.Engine,
				http.MethodPost,
				"/sessions/session-pr/pull-request/refresh"+testCase.query,
				nil,
			)
			if response.Code != testCase.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			if testCase.query == "?all_profiles=true" {
				var payload struct {
					Error struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				testutil.DecodeJSONResponse(t, response, &payload)
				if payload.Error.Code != "profile_selection_conflict" ||
					payload.Error.Message != "all_profiles is only available for reads" {
					t.Fatalf("aggregate refresh = %s, want typed read-only lens refusal", response.Body)
				}
				return
			}
			var body map[string]any
			testutil.DecodeJSONResponse(t, response, &body)
			if testCase.code != "" && body["code"] != testCase.code {
				t.Fatalf("body=%#v", body)
			}
			if testCase.name == "cached failure" {
				lookup, ok := body["pull_request_lookup"].(map[string]any)
				if !ok || lookup["retry_after"] != retry.Format(time.RFC3339) {
					t.Fatalf("reset missing from response: %#v", body)
				}
			}
			if testCase.status == 200 && body["pull_request"] == nil {
				t.Fatalf("cached facts lost: %#v", body)
			}
		})
	}
}

type pullRequestHandlerManager struct {
	testutil.StubSessionManager
	view session.PullRequestProjection
	err  error
}

func (m *pullRequestHandlerManager) RefreshSessionPullRequest(
	context.Context,
	*session.Info,
) (session.PullRequestProjection, error) {
	return m.view, m.err
}

// Invariant: optional family and PR projections cannot fail a durable detail read.
// Owner: shared API detail boundary; canonical handler edge-case suite.
func TestSessionPayloadOptionalRelations(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name                        string
		relationsErr, projectionErr error
	}{
		{name: "Should retain detail when relations fail", relationsErr: errors.New("relations unavailable")},
		{name: "Should retain detail when PR projection fails", projectionErr: errors.New("projection unavailable")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			reader := &detailRelationsReader{relationsErr: testCase.relationsErr, projectionErr: testCase.projectionErr}
			payload, err := core.SessionPayloadWithQueue(
				t.Context(),
				reader,
				&session.Info{ID: "detail", Name: "Detail"},
				0,
			)
			if err != nil || payload.ID != "detail" || payload.Name != "Detail" || payload.Queue == nil ||
				payload.Queue.Cap != 7 {
				t.Fatalf("detail=%#v error=%v", payload, err)
			}
		})
	}
}

type detailRelationsReader struct {
	relationsErr, projectionErr error
}

func (r *detailRelationsReader) InputQueueSummary(context.Context, string) (session.InputQueueSummary, error) {
	return session.InputQueueSummary{Cap: 7}, nil
}
func (r *detailRelationsReader) PopulateSessionRelations(context.Context, *session.Info) error {
	return r.relationsErr
}

func (r *detailRelationsReader) SessionPullRequests(
	context.Context,
	[]*session.Info,
) (map[string]session.PullRequestProjection, error) {
	return nil, r.projectionErr
}

func TestBaseHandlersHiddenTriage(t *testing.T) {
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/sessions/hidden", ""},
		{"GET", "/workspaces/ws-hidden/sessions/hidden", ""},
		{"POST", "/workspaces/ws-hidden/sessions/hidden/stop", "{}"},
		{"POST", "/workspaces/ws-hidden/sessions/hidden/archive", "{}"},
		{"POST", "/workspaces/ws-hidden/sessions/hidden/prompt", `{"message":"Run work","message_id":"msg-hidden","idempotency_key":"hidden-key"}`},
	} {
		t.Run("Should refuse triage through "+route.method+" "+route.path, func(t *testing.T) {
			t.Parallel()
			manager := &testutil.StubSessionManager{StatusFn: func(context.Context, string) (*session.Info, error) {
				return &session.Info{
					ID:          "hidden",
					ProfileID:   store.DefaultProfileID,
					WorkspaceID: "ws-hidden",
					Type:        session.SessionTypeTriage,
					State:       session.StateActive,
				}, nil
			}, StopFn: func(context.Context, string) error { t.Error("public stop reached triage"); return nil }, SendPromptFn: func(context.Context, string, session.SendPromptOpts) (session.SendPromptResult, error) {
				t.Error("public prompt reached triage")
				return session.SendPromptResult{}, nil
			}}
			fixture := newHandlerFixture(
				t,
				manager,
				testutil.StubObserver{},
				testutil.StubWorkspaceService{GetFn: func(context.Context, string) (workspacepkg.Workspace, error) {
					return workspacepkg.Workspace{ID: "ws-hidden"}, nil
				}},
			)
			fixture.Engine.POST("/workspaces/:workspace_id/sessions/:session_id/prompt", func(c *gin.Context) {
				if _, ok := fixture.Handlers.DispatchSessionPrompt(c); ok {
					t.Error("triage prompt admitted")
				}
			})
			response := performRequest(t, fixture.Engine, route.method, route.path, []byte(route.body))
			if response.Code != 404 {
				t.Fatalf("response=%d %s", response.Code, response.Body.String())
			}
		})
	}
}

// IT-011 projects the same catalog record for each live or replay subscriber.
func TestSessionMessageStream(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		caller       string
		deny         bool
		replay       bool
		visible      bool
		localProfile string
	}{
		{"operator", "", false, false, true, ""},
		{"receiving agent", "receiver", false, true, true, ""},
		{"unrelated agent", "caller", false, false, false, ""},
		{"unrelated agent on replay", "caller", false, true, false, ""},
		{"denied receiver", "caller", true, false, false, ""},
		{"different profile", "caller", false, false, false, "other"},
		{"different profile on replay", "caller", false, true, false, "other"},
		{"same profile", "caller", false, true, true, store.DefaultProfileID},
	} {
		t.Run("Should apply message visibility for "+tc.name, func(t *testing.T) {
			t.Parallel()
			id := store.SessionMessageReceiptID("msg:receiver:original")
			manager := &testutil.StubSessionManager{
				StatusFn: func(_ context.Context, id string) (*session.Info, error) {
					return &session.Info{
						ID:        id,
						AgentName: "coder",
						ProfileID: store.DefaultProfileID,
						State:     session.StateActive,
					}, nil
				},
				SubscribeCatalogFn: func(_ context.Context, scope session.CatalogScope) (<-chan session.CatalogEvent, func(), error) {
					if scope.Replay != tc.replay {
						t.Fatalf("replay = %t", scope.Replay)
					}
					ch := make(chan session.CatalogEvent, 1)
					event := session.CatalogEvent{
						Name: session.CatalogEventNameMessage, Sequence: 12, ProfileID: store.DefaultProfileID,
						SessionID: "receiver", WorkspaceID: "ws-target",
						Message: &store.SessionMessageReceipt{
							ItemID:              id,
							Kind:                "message",
							ReceiverSessionID:   "receiver",
							ReceiverWorkspaceID: "ws-target",
							SenderKind:          "computer",
							SenderComputerID:    "cmp_other",
							SenderSessionID:     "private",
							SenderKey:           "dev_secret",
						},
					}
					if tc.localProfile != "" {
						event.Message.SenderKind = "session"
						event.Message.SenderComputerID = ""
						event.Message.SenderProfileID = tc.localProfile
						event.Message.SenderWorkspaceID = event.WorkspaceID
					}
					ch <- event
					close(ch)
					return ch, func() {}, nil
				},
			}
			f := newHandlerFixture(t, manager, testutil.StubObserver{}, testutil.StubWorkspaceService{})
			f.Handlers.WorkspaceAccess = testutil.StubWorkspaceAccessPolicy{
				AuthorizeFn: func(_ context.Context, r workspaceaccess.Request) (workspaceaccess.Decision, error) {
					return workspaceaccess.Decision{
						Allowed: (!tc.deny && r.Target.ProfileID != "other") ||
							r.Target.Kind == workspaceaccess.TargetAggregate,
						Source: workspaceaccess.SourceAgentGrant,
					}, nil
				},
			}
			path := "/sessions/catalog-stream?all_workspaces=true"
			if tc.replay {
				path += "&last_event_id=11"
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
			if tc.caller != "" {
				req.Header.Set(agentidentity.HeaderSessionID, tc.caller)
				req.Header.Set(agentidentity.HeaderAgent, "coder")
			}
			res := httptest.NewRecorder()
			f.Engine.ServeHTTP(res, req)
			body := res.Body.String()
			if res.Code != 200 || strings.Contains(body, "event: session.message") == tc.deny ||
				strings.Contains(body, id) == tc.deny ||
				strings.Contains(body, "private") != tc.visible ||
				strings.Contains(body, "cmp_other") != (tc.visible && tc.localProfile == "") ||
				strings.Contains(body, "dev_secret") ||
				strings.Contains(body, `"from":{"hidden":true}`) != (!tc.deny && !tc.visible) {
				t.Fatalf("stream = %d %s", res.Code, body)
			}
		})
	}
}
