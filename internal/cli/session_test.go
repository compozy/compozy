package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	protocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/spf13/cobra"
)

func TestParseSinceFlagRFC3339(t *testing.T) {
	t.Parallel()

	got, err := parseSinceFlag("2026-04-03T11:55:00Z", func() time.Time { return fixedTestNow })
	if err != nil {
		t.Fatalf("parseSinceFlag(RFC3339) error = %v", err)
	}
	if want := time.Date(2026, 4, 3, 11, 55, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("parseSinceFlag(RFC3339) = %s, want %s", got, want)
	}
}

func TestParseSinceFlagRelativeDuration(t *testing.T) {
	t.Parallel()

	got, err := parseSinceFlag("5m", func() time.Time { return fixedTestNow })
	if err != nil {
		t.Fatalf("parseSinceFlag(5m) error = %v", err)
	}
	if want := fixedTestNow.Add(-5 * time.Minute); !got.Equal(want) {
		t.Fatalf("parseSinceFlag(5m) = %s, want %s", got, want)
	}
}

func TestSessionPromptPassesRuntimeSelection(t *testing.T) {
	t.Parallel()

	t.Run("Should serialize the runtime with the prompt", func(t *testing.T) {
		t.Parallel()

		var gotRequest SessionPromptRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(_ context.Context, id string, request SessionPromptRequest) (SessionPromptRecord, error) {
				if id != "sess-1" {
					t.Fatalf("SendSessionPrompt() id = %q, want sess-1", id)
				}
				gotRequest = request
				return SessionPromptRecord{
					Prompt: SessionPromptResultRecord{Status: "accepted", NewTurnID: "turn-1"},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"prompt",
			"sess-1",
			"Investigate the failing build",
			"--provider",
			"codex",
			"--model",
			"gpt-5.6-sol",
			"--reasoning-effort",
			"high",
			"--speed",
			"fast",
			"--acp-option",
			"context=1m",
			"--acp-toggle",
			"thinking=true",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt) error = %v", err)
		}
		if gotRequest.Message != "Investigate the failing build" || gotRequest.Runtime == nil {
			t.Fatalf("SendSessionPrompt() request = %#v", gotRequest)
		}
		if gotRequest.MessageID == "" || gotRequest.IdempotencyKey == "" {
			t.Fatalf(
				"SendSessionPrompt() identity = %q/%q, want generated non-empty values",
				gotRequest.MessageID,
				gotRequest.IdempotencyKey,
			)
		}
		if gotRequest.Runtime.Provider != "codex" || gotRequest.Runtime.Model != "gpt-5.6-sol" ||
			gotRequest.Runtime.ReasoningEffort != "high" || gotRequest.Runtime.Speed != contract.SpeedFast ||
			len(gotRequest.Runtime.ACPOptions) != 2 {
			t.Fatalf("SendSessionPrompt() Runtime = %#v", gotRequest.Runtime)
		}
		assertACPOptions(t, gotRequest.Runtime.ACPOptions, "context", "1m", "thinking", true)
		var decoded SessionPromptRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session prompt) error = %v", err)
		}
		if decoded.Prompt.NewTurnID != "turn-1" {
			t.Fatalf("decoded prompt = %#v", decoded)
		}
	})
}

// Invariant: a prompt resolves and mutates its session inside the profile
// selected by the operator. The canonical CLI session command suite owns this
// command-context boundary.
func TestSessionPromptPreservesProfileScope(t *testing.T) {
	t.Parallel()

	t.Run("Should send the prompt in the selected profile", func(t *testing.T) {
		t.Parallel()

		client := &profileTestDaemonClient{
			DaemonClient: withWorkspaceResolution(&stubClient{
				sendSessionPromptFn: func(
					ctx context.Context,
					_ string,
					_ SessionPromptRequest,
				) (SessionPromptRecord, error) {
					if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "research" {
						t.Fatalf("SendSessionPrompt() profile query = %q, want research", got)
					}
					return SessionPromptRecord{
						Prompt: SessionPromptResultRecord{Status: "accepted", NewTurnID: "turn-1"},
					}, nil
				},
			}),
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "research", State: "active"},
			}},
		}
		deps := newWorkspaceTestDeps(t, client)

		_, _, err := executeRootCommand(
			t,
			deps,
			"--profile",
			"research",
			"session",
			"prompt",
			"sess-1",
			"Investigate the failing build",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt --profile research) error = %v", err)
		}
	})
}

// Invariant: the session Goal CLI forwards the typed operation, target, and
// caller-selected runtime through the direct mutation API and preserves its
// structured result output. The canonical CLI session command suite owns this
// transport boundary.
func TestSessionGoalCommandForwardsTypedMutation(t *testing.T) {
	t.Parallel()

	t.Run("Should stop the Goal through its typed mutation", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{
			mutateSessionGoalFn: func(_ context.Context, id string,
				request contract.SessionGoalCommandRequest) (contract.GoalCommandResult, error) {
				if id != "sess-1" || request.Operation != contract.SessionGoalOperationStop {
					t.Fatalf("stop mutation = %q %#v", id, request)
				}
				return contract.GoalCommandResult{
					Outcome:  contract.GoalOutcomeStopped,
					Snapshot: &contract.GoalSnapshot{RunID: "run-stopped"},
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "goal", "stop", "sess-1", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var result contract.GoalCommandResult
		if err := json.Unmarshal(
			[]byte(stdout),
			&result,
		); err != nil || result.Outcome != contract.GoalOutcomeStopped ||
			result.Snapshot == nil ||
			result.Snapshot.RunID != "run-stopped" {
			t.Fatalf("stop result = %#v, %v", result, err)
		}
	})

	t.Run("Should forward a typed Goal replacement mutation", func(t *testing.T) {
		t.Parallel()

		var gotID string
		var gotRequest contract.SessionGoalCommandRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			mutateSessionGoalFn: func(
				_ context.Context,
				id string,
				request contract.SessionGoalCommandRequest,
			) (contract.GoalCommandResult, error) {
				gotID = id
				gotRequest = request
				return contract.GoalCommandResult{Outcome: contract.GoalOutcomeReplaced}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "goal", "replace", "sess-1", "Ship the replacement",
			"--expected-run-id", "run-1",
			"--provider", "cursor",
			"--model", "grok-4.5",
			"--reasoning-effort", "high",
			"--speed", "fast",
			"--acp-option", "context=1m",
			"--acp-toggle", "thinking=true",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session goal replace) error = %v", err)
		}
		if gotID != "sess-1" || gotRequest.Operation != contract.SessionGoalOperationReplace ||
			gotRequest.Objective != "Ship the replacement" || gotRequest.ExpectedRunID != "run-1" ||
			gotRequest.Runtime == nil {
			t.Fatalf("MutateSessionGoal() = %q/%#v", gotID, gotRequest)
		}
		if gotRequest.Runtime.Provider != "cursor" || gotRequest.Runtime.Model != "grok-4.5" ||
			gotRequest.Runtime.ReasoningEffort != contract.ReasoningEffort("high") ||
			gotRequest.Runtime.Speed != contract.SpeedFast || len(gotRequest.Runtime.ACPOptions) != 2 {
			t.Fatalf("MutateSessionGoal() runtime = %#v", gotRequest.Runtime)
		}
		assertACPOptions(t, gotRequest.Runtime.ACPOptions, "context", "1m", "thinking", true)
		var decoded contract.GoalCommandResult
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session goal result) error = %v", err)
		}
		if decoded.Outcome != contract.GoalOutcomeReplaced {
			t.Fatalf("session goal output = %#v", decoded)
		}
	})
}

func TestSessionRewindLanguage(t *testing.T) {
	t.Run("Should translate rewind quantities but preserve draft text, cursors and retry flags", func(t *testing.T) {
		preview := contract.SessionRewindPreviewResponse{
			TargetMessageID: "msg-1", TargetPromptPreview: "running", DiscardedTurns: 1, DiscardedMessages: 1250,
			TranscriptEpoch: 1234, Generation: 42, MaxSequence: 123456, FilesNextCursor: "pending",
		}
		bundle := rewindPreviewBundle(preview)
		t.Setenv("COMPOZY_LANG", "")
		before, err := bundle.toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		text, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"running", "1 turno e 1.250 mensagens", "pending",
			"--expected-epoch 1234 --expected-generation 42 --expected-max-sequence 123456"} {
			if !strings.Contains(text, want) {
				t.Fatalf("rewind output = %q, want %q", text, want)
			}
		}
		if got, err := bundle.toon(); err != nil || got != before {
			t.Fatalf("rewind TOON = %q, %v, want %q", got, err, before)
		}
	})
}

func TestSessionRewindForwardsTranscriptFences(t *testing.T) {
	t.Parallel()

	t.Run("Should forward the selected message identity and render the rewind result", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			rewindSessionFn: func(
				_ context.Context,
				id string,
				request SessionRewindRequest,
			) (SessionRewindRecord, error) {
				if id != "sess-1" || request.MessageID != "msg-user-2" ||
					request.IdempotencyKey != "idem-rewind-1" || request.ExpectedEpoch == nil ||
					*request.ExpectedEpoch != 3 || request.ExpectedGeneration == nil ||
					*request.ExpectedGeneration != 8 || request.ExpectedMaxSequence == nil ||
					*request.ExpectedMaxSequence != 42 {
					t.Fatalf("RewindSession() id = %q request = %#v", id, request)
				}
				return SessionRewindRecord{
					Session: contract.SessionPayload{ID: id},
					Rewind: contract.SessionConversationRewindPayload{
						TranscriptEpoch: 4,
						TargetMessageID: "msg-user-2",
						ArchivedEvents:  7,
						Generation:      9,
						MaxSequence:     18,
						DraftText:       "Try a different direction",
					},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "rewind", "sess-1",
			"--message-id", "msg-user-2",
			"--idempotency-key", "idem-rewind-1",
			"--expected-epoch", "3",
			"--expected-generation", "8",
			"--expected-max-sequence", "42",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session rewind) error = %v", err)
		}
		var decoded SessionRewindRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session rewind) error = %v", err)
		}
		if decoded.Rewind.TargetMessageID != "msg-user-2" || decoded.Rewind.DraftText != "Try a different direction" {
			t.Fatalf("session rewind output = %#v", decoded)
		}
	})

	t.Run("Should read current transcript fences when no overrides are provided", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionTranscriptFn: func(_ context.Context, id string) (SessionTranscriptRecord, error) {
				if id != "sess-1" {
					t.Fatalf("GetSessionTranscript() id = %q, want sess-1", id)
				}
				return SessionTranscriptRecord{Epoch: 5, Generation: 9, MaxSequence: 44}, nil
			},
			rewindSessionFn: func(
				_ context.Context,
				_ string,
				request SessionRewindRequest,
			) (SessionRewindRecord, error) {
				if request.ExpectedEpoch == nil || *request.ExpectedEpoch != 5 ||
					request.ExpectedGeneration == nil || *request.ExpectedGeneration != 9 ||
					request.ExpectedMaxSequence == nil || *request.ExpectedMaxSequence != 44 {
					t.Fatalf("RewindSession() request = %#v", request)
				}
				return SessionRewindRecord{
					Session: contract.SessionPayload{ID: "sess-1"},
					Rewind:  contract.SessionConversationRewindPayload{TargetMessageID: "msg-user-2"},
				}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"session", "rewind", "sess-1",
			"--message-id", "msg-user-2",
			"--idempotency-key", "idem-auto-fence",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session rewind auto fence) error = %v", err)
		}
	})
}

func TestSessionSelectionLanguage(t *testing.T) {
	t.Run("Should explain session selection errors and keep original flags and errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{})
		for _, tc := range []struct {
			args                []string
			english, portuguese string
		}{
			{[]string{"new", "--lineage-kind", "recovery"}, "--lineage-kind requires --parent", "--lineage-kind exige --parent"},
			{[]string{"resume", "--latest", "active"}, "--latest cannot be combined", "não combine --latest"},
			{[]string{"runtime", "set", "active"}, "--provider is required", "informe --provider"},
			{
				[]string{"approve", "active", "--decision", "allow-once"},
				"--request-id or --turn-id", "informe --request-id ou --turn-id",
			},
		} {
			_, _, err := executeRootCommand(t, deps, append([]string{"session"}, tc.args...)...)
			if err == nil || !strings.Contains(err.Error(), tc.english) {
				t.Fatalf("session %v error = %v", tc.args, err)
			}
			if text, ok := renderHumanExecutionError(err); !ok || !strings.Contains(text, tc.portuguese) {
				t.Fatalf("session %v message = %q", tc.args, text)
			}
		}
	})
}

func TestSessionRuntimeCommandsPersistSelection(t *testing.T) {
	t.Parallel()

	t.Run("Should fetch the current revision before setting runtime", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
				return SessionRecord{ID: id, Runtime: contract.SessionRuntimePayload{SelectionRevision: 5}}, nil
			},
			setSessionRuntimeFn: func(
				_ context.Context,
				id string,
				request SetSessionRuntimeRequest,
			) (SessionRecord, error) {
				if id != "sess-1" || request.ExpectedRevision == nil || *request.ExpectedRevision != 5 ||
					request.Runtime.Provider != "claude" || request.Runtime.Model != "claude-fable-5" ||
					request.Runtime.ReasoningEffort != "max" || request.Runtime.Speed != contract.SpeedNormal ||
					len(request.Runtime.ACPOptions) != 2 {
					t.Fatalf("SetSessionRuntime() id = %q request = %#v", id, request)
				}
				assertACPOptions(t, request.Runtime.ACPOptions, "context", "1m", "thinking", false)
				return SessionRecord{
					ID: id,
					Runtime: contract.SessionRuntimePayload{
						Selected:          &request.Runtime,
						SelectionRevision: 6,
					},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "runtime", "set", "sess-1",
			"--provider", "claude", "--model", "claude-fable-5", "--reasoning-effort", "max",
			"--acp-option", "context=1m", "--acp-toggle", "thinking=false",
			"-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session runtime set) error = %v", err)
		}
		var decoded SessionRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Runtime.Selected == nil || decoded.Runtime.Selected.Model != "claude-fable-5" ||
			decoded.Runtime.SelectionRevision != 6 {
			t.Fatalf("decoded runtime = %#v, want selected Claude runtime at revision 6", decoded.Runtime)
		}
	})

	t.Run("Should pass an explicit revision when clearing runtime", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			clearSessionRuntimeFn: func(_ context.Context, id string, revision int64) (SessionRecord, error) {
				if id != "sess-1" || revision != 8 {
					t.Fatalf("ClearSessionRuntime() id = %q revision = %d", id, revision)
				}
				return SessionRecord{ID: id, Runtime: contract.SessionRuntimePayload{SelectionRevision: 9}}, nil
			},
		})
		if _, _, err := executeRootCommand(
			t,
			deps,
			"session", "runtime", "clear", "sess-1", "--expected-revision", "8", "-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(session runtime clear) error = %v", err)
		}
	})
}

func TestSessionPromptOriginLanguage(t *testing.T) {
	t.Run("Should report operator waits in both languages and preserve the TOON reason", func(t *testing.T) {
		bundle := sessionPromptBundle(SessionPromptRecord{Prompt: SessionPromptResultRecord{
			Status: "queued", WaitingForOperator: true, StopReason: "user_canceled",
		}})
		t.Setenv("COMPOZY_LANG", "en")
		english, err := bundle.human()
		english = strings.Join(strings.Fields(english), " ")
		if err != nil || !strings.Contains(english, "Waiting for operator: true") ||
			!strings.Contains(english, "Stop Reason: user_canceled") {
			t.Fatalf("English operator wait = %q, %v", english, err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		portuguese, err := bundle.human()
		portuguese = strings.Join(strings.Fields(portuguese), " ")
		if err != nil || !strings.Contains(portuguese, "Aguardando o operador: sim") ||
			!strings.Contains(portuguese, "Motivo da interrupção: cancelada pelo usuário") {
			t.Fatalf("Portuguese operator wait = %q, %v", portuguese, err)
		}
		toon, err := bundle.toon()
		header, values, ok := strings.Cut(toon, "\n")
		if err != nil || !ok || !strings.HasSuffix(header, ",waiting_for_operator,stop_reason}:") ||
			!strings.HasSuffix(values, ",true,user_canceled") {
			t.Fatalf("TOON operator wait = %q, %v", toon, err)
		}
	})

	t.Run("Should localize a reply refusal without a sender session", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newWorkspaceTestDeps(t, &stubClient{})
		args := []string{"session", "prompt", "target", "message", "--in-reply-to", "msg-1"}
		_, _, err := executeRootCommand(t, deps, args...)
		if !errors.Is(err, errPromptReplyRequiresSession) {
			t.Fatalf("reply error = %v, want %v", err, errPromptReplyRequiresSession)
		}
		if text, ok := renderHumanExecutionError(err); !ok || !strings.Contains(text, "--in-reply-to exige") {
			t.Fatalf("localized reply error = %q", text)
		}
	})

	t.Run("Should localize stream failures without translating the provider response", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var state sessionPromptStreamState
		event := SSEEvent{
			Event: "error",
			Data:  []byte("{\"errorText\":\"session prompt response exceeds size limit\"}"),
		}
		if err := state.observe(event); err != nil {
			t.Fatal(err)
		}
		if text, ok := renderHumanExecutionError(state.failure); !ok ||
			!strings.Contains(text, "falha no fluxo do prompt da sessão: session prompt response exceeds size limit") {
			t.Fatalf("stream error = %q", text)
		}
	})
}

func TestSessionPromptIdentity(t *testing.T) {
	t.Parallel()

	t.Run("Should forward an explicit durable identity pair", func(t *testing.T) {
		t.Parallel()

		var received SessionPromptRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			uploadSessionAttachmentFn: func(context.Context, string, string) (SessionAttachmentRecord, error) {
				return SessionAttachmentRecord{ID: "att-image"}, nil
			},
			sendSessionPromptFn: func(_ context.Context, _ string, request SessionPromptRequest) (SessionPromptRecord, error) {
				received = request
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status: "accepted", MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps,
			"session", "prompt", "sess-1", "retry safely",
			"--message-id", "msg-explicit", "--idempotency-key", "idem-explicit", "-o", "json",
			"--attachment", "screen.png",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt explicit identity) error = %v", err)
		}
		if received.MessageID != "msg-explicit" || received.IdempotencyKey != "idem-explicit" ||
			len(received.Attachments) != 1 || received.Attachments[0].ID != "att-image" {
			t.Fatalf(
				"SendSessionPrompt() identity = %q/%q, want msg-explicit/idem-explicit",
				received.MessageID,
				received.IdempotencyKey,
			)
		}
		var decoded SessionPromptRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(explicit prompt response) error = %v", err)
		}
		if decoded.Prompt.MessageID != "msg-explicit" || decoded.Prompt.IdempotencyKey != "idem-explicit" {
			t.Fatalf(
				"prompt response identity = %q/%q, want msg-explicit/idem-explicit",
				decoded.Prompt.MessageID,
				decoded.Prompt.IdempotencyKey,
			)
		}
	})

	t.Run("Should reject incomplete or blank explicit identity pairs before submission", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			args []string
			want error
		}{
			{
				name: "Should reject only a message id",
				args: []string{"session", "prompt", "sess-1", "hello", "--message-id", "msg-only"},
				want: errPromptIdentityPairRequired,
			},
			{
				name: "Should reject only an idempotency key",
				args: []string{"session", "prompt", "sess-1", "hello", "--idempotency-key", "idem-only"},
				want: errPromptIdentityPairRequired,
			},
			{
				name: "Should reject blank identity values",
				args: []string{
					"session", "prompt", "sess-1", "hello",
					"--message-id", " ", "--idempotency-key", "idem",
				},
				want: errPromptIdentityBlank,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				uploads := 0
				deps := newWorkspaceTestDeps(t, &stubClient{
					uploadSessionAttachmentFn: func(context.Context, string, string) (SessionAttachmentRecord, error) {
						uploads++
						return SessionAttachmentRecord{ID: "att-image"}, nil
					},
					sendSessionPromptFn: func(context.Context, string, SessionPromptRequest) (SessionPromptRecord, error) {
						t.Fatal("SendSessionPrompt() called for invalid identity flags")
						return SessionPromptRecord{}, nil
					},
				})
				if _, _, err := executeRootCommand(
					t,
					deps,
					append(tt.args, "--attachment", "screen.png")...); !errors.Is(err, tt.want) {
					t.Fatalf("executeRootCommand(%#v) error = %v, want identity validation error", tt.args, err)
				}
				if uploads != 0 {
					t.Fatalf("invalid identity uploaded %d attachments", uploads)
				}
			})
		}
	})

	t.Run("Should preserve a replay admission envelope", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(_ context.Context, _ string, request SessionPromptRequest) (SessionPromptRecord, error) {
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status: "queued", MessageID: request.MessageID, IdempotencyKey: request.IdempotencyKey,
					Replayed: true, Delivery: contract.PromptDeliveryAfterTurn, QueueEntryID: "queue-replayed",
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps,
			"session", "prompt", "sess-1", "retry safely",
			"--message-id", "msg-replay", "--idempotency-key", "idem-replay", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt replay) error = %v", err)
		}
		var decoded SessionPromptRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(replay prompt response) error = %v", err)
		}
		if !decoded.Prompt.Replayed || decoded.Prompt.QueueEntryID != "queue-replayed" ||
			decoded.Prompt.MessageID != "msg-replay" || decoded.Prompt.IdempotencyKey != "idem-replay" {
			t.Fatalf("replay prompt response = %#v", decoded.Prompt)
		}
	})
}

func TestSessionPromptLiveAnswer(t *testing.T) {
	t.Parallel()

	report := func(ctx context.Context, events ...AgentEventRecord) error {
		for i := range events {
			if err := observeSessionPromptEvent(ctx, &events[i]); err != nil {
				return err
			}
		}
		return nil
	}
	args := []string{
		"session", "prompt", "sess-1", "hello", "--message-id", "msg-1", "--idempotency-key", "idem-1",
	}

	t.Run("Should write the answer to stdout and the state of the turn to stderr", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(ctx context.Context, _ string, _ SessionPromptRequest) (SessionPromptRecord, error) {
				events := []AgentEventRecord{
					{Type: acp.EventTypeThought, Text: "One"},
					{Type: acp.EventTypeThought, Text: "Two"},
					{Type: acp.EventTypeAgentMessage, Text: "I run "},
					{Type: acp.EventTypeUsage},
					{Type: acp.EventTypeAgentMessage, Text: "the \x1b[31mtests."},
					{Type: acp.EventTypeToolCall, ToolCallID: "tool-1"},
					{Type: acp.EventTypeToolCall, ToolCallID: "tool-1", Title: "go test\n./..."},
					{Type: acp.EventTypePermission, RequestID: "req-1", Title: "Run a command"},
					{Type: acp.EventTypePermission, RequestID: "req-1", Title: "Run a command", Decision: "allow-once"},
					{Type: acp.EventTypeToolResult, ToolCallID: "tool-1", Title: "go test ./..."},
					{Type: acp.EventTypeAgentMessage, Text: "They pass."},
					{Type: acp.EventTypeDone, PromptStopReason: "max_tokens"},
				}
				return SessionPromptRecord{Events: events}, report(ctx, events...)
			},
		})

		stdout, stderr, err := executeRootCommand(t, deps, args...)
		if err != nil {
			t.Fatalf("session prompt error = %v", err)
		}
		if want := "I run the [31mtests.\nThey pass.\n"; stdout != want {
			t.Fatalf("session prompt stdout = %q, want %q", stdout, want)
		}
		want := "Thinking.\nTool: go test ./...\nThe agent waits for a permission: Run a command. " +
			"Answer in the app or run `compozy session approve sess-1 --request-id req-1 --decision allow-once`.\n" +
			"The turn stopped: max_tokens.\n"
		if !strings.Contains(stderr, want) {
			t.Fatalf("session prompt stderr = %q, want %q", stderr, want)
		}
	})

	t.Run("Should keep the answer that arrived and name its message after a broken stream", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(ctx context.Context, _ string, _ SessionPromptRequest) (SessionPromptRecord, error) {
				event := AgentEventRecord{Type: acp.EventTypeAgentMessage, Text: "Half of the answer"}
				return SessionPromptRecord{Events: []AgentEventRecord{event}},
					errors.Join(report(ctx, event), errSessionPromptStreamIncomplete)
			},
		})

		code, stdout, stderr := executeRootCommandWithExit(t, deps, args...)
		if code != 1 || stdout != "Half of the answer\n" {
			t.Fatalf("session prompt = %d %q, want the partial answer and exit 1", code, stdout)
		}
		if !strings.Contains(stderr, "msg-1, run `compozy session history sess-1`") ||
			!strings.Contains(stderr, errSessionPromptStreamIncomplete.Error()) {
			t.Fatalf("session prompt stderr = %q, want the message ID and the cause", stderr)
		}
	})

	t.Run("Should tell a person how to stop a turn that continues after Ctrl-C", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(ctx context.Context, _ string, _ SessionPromptRequest) (SessionPromptRecord, error) {
				event := AgentEventRecord{Type: acp.EventTypeAgentMessage, Text: "I start."}
				err := report(ctx, event)
				cancel()
				return SessionPromptRecord{Events: []AgentEventRecord{event}}, errors.Join(err, ctx.Err())
			},
		})

		var stdout, stderr bytes.Buffer
		if code := executeContextWithDeps(ctx, deps, args, &stdout, &stderr); code != 1 {
			t.Fatalf("session prompt exit = %d, want 1", code)
		}
		if stdout.String() != "I start.\n" || !strings.Contains(stderr.String(), "The turn continues") ||
			!strings.Contains(stderr.String(), "`compozy session prompt-cancel sess-1`") ||
			!strings.HasSuffix(stderr.String(), "error: stopped by the user\n") {
			t.Fatalf("session prompt output = %q / %q, want the way to stop the turn", &stdout, &stderr)
		}
	})
}

func TestMessageFileFlag(t *testing.T) {
	t.Parallel()

	const brief = "Fix the \"parser\".\n\n  Keep the tests."
	path := filepath.Join(t.TempDir(), "brief.md")
	if err := os.WriteFile(path, []byte(brief+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(empty, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name string
		args []string
	}{
		{"Should read the prompt from a file", []string{"session", "prompt", "sess-1", "--message-file", path}},
		{"Should read the prompt from standard input", []string{"session", "prompt", "sess-1", "--message-file", "-"}},
		{
			"Should read the first message of a continued session from a file",
			[]string{"session", "continue", "sess-src", "--agent", "b", "--message-file", path},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got string
			deps := newWorkspaceTestDeps(t, repairingSourceReads(t, &stubClient{
				getSessionOwnerFn:      deriveSourceOwner,
				previewSessionDeriveFn: deriveSourcePreview(t),
				sendSessionPromptFn: func(_ context.Context, _ string, request SessionPromptRequest) (SessionPromptRecord, error) {
					got = request.Message
					return SessionPromptRecord{Prompt: SessionPromptResultRecord{Status: "accepted"}}, nil
				},
				continueSessionFn: func(_ context.Context, _ SessionDeriveTarget, request SessionContinueRequest) (SessionDeriveRecord, error) {
					got = request.Message
					return continuedRecord(false), nil
				},
			}))
			cmd := newRootCommand(deps)
			cmd.SetIn(strings.NewReader(brief + "\n"))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tt.args)
			if err := cmd.ExecuteContext(t.Context()); err != nil {
				t.Fatalf("command error = %v", err)
			}
			if got != brief {
				t.Fatalf("message = %q, want %q", got, brief)
			}
		})
	}

	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{
			"Should refuse a message argument with a message file",
			[]string{"session", "prompt", "sess-1", "hello", "--message-file", path}, "not both",
		},
		{
			"Should refuse a prompt without a message",
			[]string{"session", "prompt", "sess-1"}, "or --message-file",
		},
		{
			"Should refuse an empty message file",
			[]string{"session", "prompt", "sess-1", "--message-file", empty}, "is empty",
		},
		{
			"Should refuse two sources for the message of a continued session",
			[]string{"session", "continue", "sess-src", "--agent", "b", "--message", "go", "--message-file", path},
			"message message-file",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, &stubClient{}), tt.args...)
			assertErrorContains(t, err, tt.want)
		})
	}
}

func TestSessionRuntimeLanguage(t *testing.T) {
	t.Run("Should keep the rejected speed and accepted tokens in localized errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseAgentSpeedFlag(" active ")
		if err == nil || err.Error() != "cli: invalid --speed: speed \"active\" is invalid; expected normal or fast" {
			t.Fatalf("original speed error = %v", err)
		}
		text, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(text, "--speed: velocidade \"active\" inválida. Use normal ou fast") {
			t.Fatalf("localized speed error = %q", text)
		}
	})

	t.Run("Should preserve the conflicting ACP option ID and flag names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseACPFlags([]string{"active=fast"}, []string{"active=true"})
		if err == nil || !strings.Contains(err.Error(), "duplicate ACP option ID") {
			t.Fatalf("original option error = %v", err)
		}
		text, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(text, "\"active\" se repete em --acp-option e --acp-toggle") {
			t.Fatalf("localized option error = %q", text)
		}
	})
}

func TestSessionPromptRejectsInvalidSpeed(t *testing.T) {
	t.Parallel()

	t.Run("Should reject invalid speed before sending a prompt", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			sendSessionPromptFn: func(context.Context, string, SessionPromptRequest) (SessionPromptRecord, error) {
				t.Fatal("SendSessionPrompt() called with invalid speed")
				return SessionPromptRecord{}, nil
			},
		})
		if _, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"prompt",
			"sess-1",
			"hello",
			"--speed",
			"turbo",
		); err == nil {
			t.Fatal("executeRootCommand(session prompt --speed turbo) error = nil")
		}
	})
}

func TestSessionNewWorkspaceOptions(t *testing.T) {
	t.Parallel()

	t.Run("Should offer the original Auto key only within the retry window [IT-002]", func(t *testing.T) {
		t.Parallel()
		cmd := newSessionCreateCommand(newTestDeps(t, nil))
		if err := cmd.ParseFlags([]string{"--new-worktree", "--name", "two words"}); err != nil {
			t.Fatal(err)
		}
		req := CreateSessionRequest{Workspace: "ws-one", IdempotencyKey: "original"}
		api := &daemonAPIError{payload: contract.ErrorPayload{Code: "session_create_unconfirmed", Error: "Unconfirmed"}}
		if got := autoCreateFailure(cmd, &req, api); got != api || strings.Contains(got.Error(), "original") {
			t.Fatalf("expired key: %v", got)
		}
		api.payload.Retryable = true
		got := autoCreateFailure(cmd, &req, api)
		if !strings.Contains(got.Error(), "--new-worktree ") ||
			!strings.Contains(got.Error(), "--idempotency-key original") {
			t.Fatalf("missing retry command: %v", got)
		}
	})

	tests := []struct {
		name    string
		args    []string
		request CreateSessionRequest
	}{
		{
			name:    "Should select User with the shorthand",
			args:    []string{"session", "new", "--user", "-o", "json"},
			request: CreateSessionRequest{Workspace: workspaceaccess.UserSelector},
		},
		{
			name:    "Should forward the User reference",
			args:    []string{"session", "new", "--workspace", workspaceaccess.UserSelector, "-o", "json"},
			request: CreateSessionRequest{Workspace: workspaceaccess.UserSelector},
		},

		{
			name:    "Should forward the supplied session retry key [IT-002]",
			args:    []string{"session", "new", "--workspace", "ws_abc", "--idempotency-key", "retry", "-o", "json"},
			request: CreateSessionRequest{Workspace: "ws_abc", IdempotencyKey: "retry"},
		},
		{
			name: "Should use a registered workspace",
			args: []string{"session", "new", "--workspace", "ws_abc", "-o", "json"},
			request: CreateSessionRequest{
				Workspace: "ws_abc",
			},
		},
		{
			name: "Should use an explicit cwd",
			args: []string{"session", "new", "--cwd", "/tmp/proj", "-o", "json"},
			request: CreateSessionRequest{
				WorkspacePath: "/tmp/proj",
			},
		},
		{
			name: "Should infer a registered cwd and leave agent defaulting to the daemon",
			args: []string{"session", "new", "-o", "json"},
			request: CreateSessionRequest{
				Workspace: "/workspace/project",
			},
		},
		{
			name: "Should start in an existing worktree",
			args: []string{"session", "new", "--workspace", "ws_abc", "--worktree", "wt-ready", "-o", "json"},
			request: CreateSessionRequest{
				Workspace: "ws_abc",
				Worktree:  "wt-ready",
			},
		},
		{
			name: "Should create a named worktree before starting",
			args: []string{"session", "new", "--workspace", "ws_abc", "--new-worktree=feature-session", "-o", "json"},
			request: CreateSessionRequest{
				Workspace:   "ws_abc",
				NewWorktree: &contract.NewSessionWorktreeRequest{Name: "feature-session"},
			},
		},
		{
			name: "Should request an automatically named worktree",
			args: []string{"session", "new", "--workspace", "ws_abc", "--new-worktree", "-o", "json"},
			request: CreateSessionRequest{
				Workspace:   "ws_abc",
				NewWorktree: &contract.NewSessionWorktreeRequest{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := &stubClient{
				getSessionFn: func(context.Context, string) (SessionRecord, error) {
					t.Fatal("GetSession() called after logical session acceptance")
					return SessionRecord{}, nil
				},
				createSessionFn: func(_ context.Context, request CreateSessionRequest) (SessionRecord, error) {
					if request.AgentName != tt.request.AgentName ||
						request.Workspace != tt.request.Workspace ||
						request.IdempotencyKey != tt.request.IdempotencyKey ||
						request.WorkspacePath != tt.request.WorkspacePath ||
						request.Worktree != tt.request.Worktree ||
						!reflect.DeepEqual(request.NewWorktree, tt.request.NewWorktree) {
						t.Fatalf("CreateSession() request = %#v, want %#v", request, tt.request)
					}
					return SessionRecord{
						ID:            "sess-1",
						AgentName:     "general",
						WorkspaceID:   "ws-1",
						WorkspacePath: request.WorkspacePath,
						State:         session.StateActive,
						CreatedAt:     fixedTestNow,
						UpdatedAt:     fixedTestNow,
					}, nil
				},
			}
			if tt.name == "Should use an explicit cwd" {
				client.getWorkspaceFn = func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
					return WorkspaceDetailRecord{}, &workspacePathNotRegisteredError{path: ref}
				}
			}
			deps := newWorkspaceTestDeps(t, client)

			stdout, _, err := executeRootCommand(t, deps, tt.args...)
			if err != nil {
				t.Fatalf("executeRootCommand(%v) error = %v", tt.args, err)
			}

			var decoded SessionRecord
			if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
				t.Fatalf("json.Unmarshal(session new) error = %v", err)
			}
			if decoded.ID != "sess-1" || decoded.AgentName != "general" {
				t.Fatalf("decoded = %#v, want sess-1 with the daemon-selected general agent", decoded)
			}
			if tt.name == "Should use an explicit cwd" &&
				!strings.Contains(stdout, `"resolution_source": "cwd"`) {
				t.Fatalf("session new output = %s, want cwd resolution provenance", stdout)
			}
		})
	}

	t.Run("Should propagate non-fallback cwd resolution failures", func(t *testing.T) {
		t.Parallel()

		resolveErr := errors.New("workspace resolver unavailable")
		createCalls := 0
		deps := newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{}, resolveErr
			},
			createSessionFn: func(context.Context, CreateSessionRequest) (SessionRecord, error) {
				createCalls++
				return SessionRecord{ID: "unexpected"}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"new",
			"--cwd",
			"/workspace/project",
			"-o",
			"json",
		)
		if !errors.Is(err, resolveErr) {
			t.Fatalf("executeRootCommand(session new --cwd) error = %v, want resolver failure", err)
		}
		if createCalls != 0 {
			t.Fatalf("CreateSession() calls = %d, want 0 after resolver failure", createCalls)
		}
	})

	t.Run("Should reject mutually exclusive worktree selectors", func(t *testing.T) {
		t.Parallel()

		tests := [][]string{
			{"session", "new", "--cwd", "/tmp/proj", "--worktree", "wt-ready"},
			{"session", "new", "--cwd", "/tmp/proj", "--new-worktree"},
			{"session", "new", "--worktree", "wt-ready", "--new-worktree"},
		}
		for _, args := range tests {
			t.Run("Should reject "+strings.Join(args[2:], " "), func(t *testing.T) {
				t.Parallel()
				createCalls := 0
				deps := newWorkspaceTestDeps(t, &stubClient{
					createSessionFn: func(context.Context, CreateSessionRequest) (SessionRecord, error) {
						createCalls++
						return SessionRecord{}, nil
					},
				})
				_, _, err := executeRootCommand(t, deps, args...)
				if err == nil || !strings.Contains(err.Error(), "if any flags in the group") {
					t.Fatalf("executeRootCommand(%v) error = %v, want flag conflict", args, err)
				}
				if createCalls != 0 {
					t.Fatalf("CreateSession() calls = %d, want 0 for %v", createCalls, args)
				}
			})
		}
	})

	t.Run("Should forward the lineage kind with its parent", func(t *testing.T) {
		t.Parallel()

		var got CreateSessionRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			createSessionFn: func(_ context.Context, request CreateSessionRequest) (SessionRecord, error) {
				got = request
				return SessionRecord{ID: "sess-recovery", State: session.StateActive}, nil
			},
		})
		_, _, err := executeRootCommand(
			t, deps, "session", "new", "--workspace", "ws_abc",
			"--parent", "sess-parent", "--lineage-kind", "recovery", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session new --lineage-kind) error = %v", err)
		}
		if got.ParentSessionID != "sess-parent" || got.LineageKind != "recovery" {
			t.Fatalf("CreateSession() request = %#v, want parent sess-parent with recovery kind", got)
		}
	})

	t.Run("Should forward the target session folder", func(t *testing.T) {
		t.Parallel()

		var got CreateSessionRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			createSessionFn: func(_ context.Context, request CreateSessionRequest) (SessionRecord, error) {
				got = request
				return SessionRecord{ID: "sess-foldered", State: session.StateActive}, nil
			},
		})
		_, _, err := executeRootCommand(
			t, deps, "session", "new", "--workspace", "ws_abc", "--folder", "sfold-1", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session new --folder) error = %v", err)
		}
		if got.FolderID != "sfold-1" {
			t.Fatalf("CreateSession() request = %#v, want folder sfold-1", got)
		}
	})

	t.Run("Should reject a lineage kind without a parent", func(t *testing.T) {
		t.Parallel()

		createCalls := 0
		deps := newWorkspaceTestDeps(t, &stubClient{
			createSessionFn: func(context.Context, CreateSessionRequest) (SessionRecord, error) {
				createCalls++
				return SessionRecord{}, nil
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "new", "--lineage-kind", "recovery")
		if err == nil || !strings.Contains(err.Error(), "--lineage-kind requires --parent") {
			t.Fatalf("executeRootCommand(session new --lineage-kind) error = %v, want usage error", err)
		}
		if createCalls != 0 {
			t.Fatalf("CreateSession() calls = %d, want 0", createCalls)
		}
	})

	t.Run("Should defer a registered cross workspace cwd decision to the daemon", func(t *testing.T) {
		t.Parallel()

		client := &stubClient{
			createSessionFn: func(_ context.Context, request CreateSessionRequest) (SessionRecord, error) {
				if request.Workspace != "ws-foreign" {
					t.Fatalf("CreateSession() workspace = %q, want ws-foreign", request.Workspace)
				}
				return SessionRecord{
					ID:          "sess-foreign",
					AgentName:   "coder",
					WorkspaceID: request.Workspace,
					State:       session.StateActive,
				}, nil
			},
			getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
				return SessionRecord{
					ID:          id,
					ProfileID:   store.DefaultProfileID,
					AgentName:   "coder",
					WorkspaceID: "ws-session",
					State:       session.StateActive,
				}, nil
			},
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-foreign", RootDir: ref},
				}, nil
			},
		}
		deps := newWorkspaceTestDeps(t, client)
		deps.getenv = func(key string) string {
			switch key {
			case agentidentity.EnvSessionID:
				return "sess-agent"
			case agentidentity.EnvAgent:
				return "coder"
			default:
				return ""
			}
		}

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"new",
			"--cwd",
			"/workspace/foreign",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session new --cwd foreign) error = %v", err)
		}
		var output struct {
			ResolutionSource string `json:"resolution_source"`
		}
		if err := json.Unmarshal([]byte(stdout), &output); err != nil {
			t.Fatalf("json.Unmarshal(session new output) error = %v; output=%s", err, stdout)
		}
		if output.ResolutionSource != "cross_workspace_attempt" {
			t.Fatalf("session new resolution source = %q, want cross_workspace_attempt", output.ResolutionSource)
		}
	})
}

// Invariant: the create request names the session that creates the new one, and only that request does. The
// lookups before it keep the access of the operator. Owner: session new.
func TestSessionNewCreator(t *testing.T) {
	t.Parallel()

	managed := map[string]string{agentidentity.EnvSessionID: "sess-agent", agentidentity.EnvAgent: "coder"}
	record := func(id string) SessionRecord {
		agent := "coder"
		if id == "sess-other" {
			agent = "reviewer"
		}
		return SessionRecord{
			ID: id, ProfileID: store.DefaultProfileID, AgentName: agent,
			WorkspaceID: "ws_abc", State: session.StateActive,
		}
	}
	run := func(
		t *testing.T, env map[string]string, createErr error, extra ...string,
	) (creator agentidentity.Credentials, err error) {
		t.Helper()
		refuseIdentity := func(ctx context.Context, read string) {
			t.Helper()
			if hasOriginCredentials(clientAgentCredentials(ctx)) {
				t.Errorf("%s carries the creator identity", read)
			}
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(ctx context.Context, id string) (SessionRecord, error) {
				refuseIdentity(ctx, "session lookup")
				return record(id), nil
			},
			getWorkspaceFn: func(ctx context.Context, ref string) (WorkspaceDetailRecord, error) {
				refuseIdentity(ctx, "workspace lookup")
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: ref, RootDir: "/workspace/project"}}, nil
			},
			createSessionFn: func(ctx context.Context, _ CreateSessionRequest) (SessionRecord, error) {
				creator = clientAgentCredentials(ctx)
				return record("sess-new"), createErr
			},
		})
		deps.getenv = func(key string) string { return env[key] }
		args := append([]string{"session", "new", "--workspace", "ws_abc", "-o", "json"}, extra...)
		_, _, err = executeRootCommand(t, deps, args...)
		return creator, err
	}

	for _, tt := range []struct {
		name  string
		env   map[string]string
		args  []string
		want  agentidentity.Credentials
		fault error
	}{
		{
			name: "Should record the managed session for auto", env: managed, args: []string{"--from-session", "auto"},
			want: agentidentity.Credentials{SessionID: "sess-agent", AgentName: "coder"},
		},
		{name: "Should record the operator outside a managed session"},
		{
			name: "Should record the calling session by default", env: managed,
			want: agentidentity.Credentials{SessionID: "sess-agent", AgentName: "coder"},
		},
		{
			name: "Should keep the operator when only an agent name is present",
			env:  map[string]string{agentidentity.EnvAgent: "coder"},
		},
		{name: "Should record the operator for none", env: managed, args: []string{"--from-session", "none"}},
		{
			name: "Should record a named session", env: managed, args: []string{"--from-session", "sess-other"},
			want: agentidentity.Credentials{SessionID: "sess-other", AgentName: "reviewer"},
		},
		{
			name: "Should refuse auto outside a managed session", args: []string{"--from-session", "auto"},
			fault: errFromSessionAutoOutsideSession,
		},
		{
			name: "Should refuse a blank creator", env: managed, args: []string{"--from-session", " "},
			fault: errFromSessionBlank,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			creator, err := run(t, tt.env, nil, tt.args...)
			if !errors.Is(err, tt.fault) {
				t.Fatalf("session new error = %v, want %v", err, tt.fault)
			}
			if creator != tt.want {
				t.Fatalf("creator = %+v, want %+v", creator, tt.want)
			}
		})
	}

	t.Run("Should name none when the daemon refuses the creator", func(t *testing.T) {
		t.Parallel()
		refusal := diagnosticspkg.NewStructuredError(contract.DiagnosticItem{
			Code: contract.CodeIdentityStale, Title: "Agent identity error",
			Message: "agent session identity is not active",
		}, nil)
		creator, err := run(t, managed, refusal)
		if creator.SessionID != managed[agentidentity.EnvSessionID] {
			t.Fatalf("refused creator = %+v, want the calling session", creator)
		}
		if err == nil || !strings.Contains(err.Error(), "compozy session new --from-session none") {
			t.Fatalf("refused creator error = %v, want the operator alternative", err)
		}
	})
}

func TestSessionNewRejectsRemovedFlags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		flag  string
		value string
	}{
		{flag: "--provider", value: "fake-alt"},
		{flag: "--model", value: "gpt-5.6-sol"},
		{flag: "--prompt", value: "legacy prompt"},
		{flag: "--speed", value: "fast"},
		{flag: "--reasoning-effort", value: "high"},
		{flag: "--no-wait"},
	}
	for _, tt := range tests {
		t.Run("Should reject "+tt.flag, func(t *testing.T) {
			t.Parallel()

			deps := newWorkspaceTestDeps(t, &stubClient{
				createSessionFn: func(context.Context, CreateSessionRequest) (SessionRecord, error) {
					t.Fatal("CreateSession() called with a removed flag")
					return SessionRecord{}, nil
				},
			})
			args := []string{"session", "new", tt.flag}
			if tt.value != "" {
				args = append(args, tt.value)
			}
			_, _, err := executeRootCommand(t, deps, args...)
			if err == nil || !strings.Contains(err.Error(), "unknown flag") {
				t.Fatalf("executeRootCommand(%s) error = %v, want unknown flag", tt.flag, err)
			}
		})
	}
}

func TestSessionNewRejectsInvalidWorkspaceFlags(t *testing.T) {
	t.Parallel()

	code, _, stderr := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, &stubClient{}),
		"session", "new", "--workspace", "ws_abc", "--cwd", "/tmp/proj",
	)
	if code != 1 {
		t.Fatalf("executeRootCommandWithExit() code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "--workspace and --cwd are mutually exclusive") {
		t.Fatalf("stderr = %q, want workspace flag validation message", stderr)
	}
}

func TestSessionNewRejectsRelativeCWD(t *testing.T) {
	t.Parallel()

	tests := []string{".", "../project"}
	for _, cwd := range tests {
		t.Run(cwd, func(t *testing.T) {
			t.Parallel()

			code, _, stderr := executeRootCommandWithExit(t, newWorkspaceTestDeps(t, &stubClient{}),
				"session", "new", "--cwd", cwd,
			)
			if code != 1 {
				t.Fatalf("executeRootCommandWithExit(%q) code = %d, want 1", cwd, code)
			}
			if !strings.Contains(stderr, "--cwd must be an absolute path") {
				t.Fatalf("stderr = %q, want absolute path validation message", stderr)
			}
		})
	}
}

func TestSessionFilterLanguage(t *testing.T) {
	t.Run("Should retain rejected tokens, accepted values and the badge exit status", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, args := range [][]string{
			{"session", "list", "--badge", "not-a-badge"},
			{"session", "search", "--all", "example", "--badge", "not-a-badge"},
		} {
			deps := newWorkspaceTestDeps(t, &stubClient{})
			_, _, err := executeRootCommand(t, deps, args...)
			if !errors.Is(err, session.ErrBadgeFilterInvalid) || cliExitCodeForError(err) != 65 {
				t.Fatalf("%v badge failure = %v", args, err)
			}
			if text, ok := renderHumanExecutionError(
				err,
			); !ok || !strings.Contains(text, "indicador de sessão desconhecido") ||
				!strings.Contains(text, "not-a-badge") ||
				!strings.Contains(text, string(session.BadgeRunning)) {
				t.Fatalf("%v localized badge failure = %q", args, text)
			}
		}
	})

	t.Run("Should display the same label code and translation for local and remote failures", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		local := store.LabelFailure("stale", nil)
		remote := &daemonAPIError{
			statusCode: 409,
			payload:    contract.ErrorPayload{Code: local.Code, Error: local.Message},
		}
		for _, err := range []error{local, remote} {
			if text, ok := renderHumanExecutionError(
				err,
			); !ok ||
				!strings.Contains(text, "session_label_stale: Os rótulos mudaram.") {
				t.Fatalf("localized label failure = %q", text)
			}
			if err.Error() != "session_label_stale: Labels changed. Reload and try again." {
				t.Fatalf("original label failure = %v", err)
			}
		}
	})
}

func TestSessionListLanguage(t *testing.T) {
	t.Run("Should localize session state and dates but preserve names and machine values", func(t *testing.T) {
		item := SessionRecord{
			ID: "sess-x", Name: "active", AgentName: "running", State: session.StateActive,
			Badge: session.BadgeWaitingForInput, CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
		}
		now := func() time.Time { return fixedTestNow }
		t.Setenv("COMPOZY_LANG", "")
		original := sessionListToonRow(item)
		status := sessionBundle(&item, now)
		originalStatus, err := status.toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		row := sessionListHumanRow(now)(item)
		if row[2] != item.Name || row[3] != item.AgentName || row[6] != "ativa" || row[7] != "aguardando resposta" {
			t.Fatalf("human session row = %q", row)
		}
		text, err := status.human()
		if err != nil || !strings.Contains(text, fixedTestNow.UTC().Format("02/01/2006 15:04:05")) ||
			!strings.Contains(text, "aguardando resposta") {
			t.Fatalf("human status = %q, %v", text, err)
		}
		if got := sessionListToonRow(item); !reflect.DeepEqual(got, original) {
			t.Fatalf("TOON session row = %q, want %q", got, original)
		}
		if got, err := status.toon(); err != nil || got != originalStatus {
			t.Fatalf("TOON status = %q, %v, want %q", got, err, originalStatus)
		}
	})
}

func TestSessionListPassesServerOwnedPageFilters(t *testing.T) {
	t.Parallel()
	t.Run("Should encode repeatable facets and ancestor scope as catalog query parameters", func(t *testing.T) {
		t.Parallel()
		var seenQuery SessionListQuery
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				seenQuery = query
				return SessionListPage{
					Sessions:  []SessionRecord{{ID: "child"}},
					Ancestors: []SessionRecord{{ID: "parent"}},
					Page:      contract.CountedCursorPagePayload{Total: 1, Limit: 50},
				}, nil
			},
		})
		out, _, err := executeRootCommand(t, deps, "session", "list", "--all-workspaces", "--archived",
			"--workspace-ids", "ws-a", "--workspace-ids", "@user", "--workspace-match", "is_not",
			"--kind", "child", "--kind", "subagent", "--kind-match", "is",
			"--agents", "reviewer", "--agents", "coder", "--agents-match", "is_not",
			"--model", "codex/*", "--model", "openrouter/vendor/model", "--model-match", "is",
			"--include-ancestors", "--ancestor-scope", "thread", "-o", "json",
		)
		if err != nil {
			t.Fatal(err)
		}
		values := sessionListValues(seenQuery)
		for key, want := range map[string][]string{
			"workspace_ids": {"ws-a", "@user"}, "workspace_match": {"is_not"},
			"kind": {"child", "subagent"}, "kind_match": {"is"},
			"agents": {"reviewer", "coder"}, "agents_match": {"is_not"},
			"model": {"codex/*", "openrouter/vendor/model"}, "model_match": {"is"},
			"include_ancestors": {"true"}, "ancestor_scope": {"thread"},
		} {
			if !slices.Equal(values[key], want) {
				t.Fatalf("%s = %v, want %v", key, values[key], want)
			}
		}
		var page SessionListPage
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatal(err)
		}
		if page.Page.Total != 1 || len(page.Ancestors) != 1 || page.Ancestors[0].ID != "parent" {
			t.Fatalf("output = %s, want one ranked session and separate ancestor", out)
		}
	})
	t.Run("Should reject the aggregate workspace match flag for a scoped session list", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(context.Context, SessionListQuery) (SessionListPage, error) {
				t.Fatal("scoped request reached the catalog with an aggregate filter")
				return SessionListPage{}, nil
			},
		})
		_, _, err := executeRootCommand(
			t, deps, "session", "list", "--workspace", "ws-a", "--workspace-ids", "ws-b", "--workspace-match", "is_not",
		)
		if err == nil || !strings.Contains(err.Error(), "--workspace-ids requires --all-workspaces") {
			t.Fatalf("scoped workspace match error = %v", err)
		}
	})
	t.Run("Should pass every server-owned session page filter", func(t *testing.T) {
		t.Parallel()

		var seenQuery SessionListQuery

		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				seenQuery = query
				return SessionListPage{Sessions: []SessionRecord{{
					ID:            "sess-1",
					AgentName:     "general",
					WorkspaceID:   "ws-filtered",
					WorkspacePath: "/workspace/project",
					State:         session.StateActive,
					Health: &contract.SessionHealthPayload{
						State:  contract.SessionHealthStateIdle,
						Health: contract.SessionHealthHealthy,
					},
					CreatedAt: fixedTestNow,
					UpdatedAt: fixedTestNow,
				}}, Page: contract.CountedCursorPagePayload{
					NextCursor: "cursor-next",
					HasMore:    true,
					Total:      7,
					Limit:      2,
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"list",
			"--workspace",
			"ws-filtered",
			"--worktree",
			"wt-filtered",
			"--all",
			"--state",
			"stopped",
			"--type",
			"user",
			"--agent",
			"general",
			"--query",
			"demo",
			"--sort",
			"last_activity",
			"--cursor",
			"cursor-prev",
			"--limit",
			"2",
			"--include-health",
			"--archived",
			"--pinned",
			"exclude",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session list) error = %v", err)
		}
		if seenQuery.Pinned != string(session.PinnedExclude) {
			t.Fatalf("seenQuery.Pinned = %q, want exclude", seenQuery.Pinned)
		}
		if seenQuery.Workspace != "ws-filtered" || seenQuery.Worktree != "wt-filtered" ||
			seenQuery.State != "stopped" || seenQuery.Type != "user" ||
			seenQuery.Agent != "general" || seenQuery.Query != "demo" ||
			seenQuery.Archive != string(session.ArchiveOnly) ||
			!seenQuery.IncludeHealth ||
			seenQuery.Sort != "last_activity" || seenQuery.Cursor != "cursor-prev" || seenQuery.Limit != 2 {
			t.Fatalf("seenQuery = %#v, want all server-owned page filters", seenQuery)
		}

		var decoded SessionListPage
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session list) error = %v", err)
		}
		if len(decoded.Sessions) != 1 || decoded.Sessions[0].WorkspaceID != "ws-filtered" ||
			decoded.Sessions[0].Health == nil || decoded.Sessions[0].Health.Health != contract.SessionHealthHealthy ||
			decoded.Page.NextCursor != "cursor-next" || decoded.Page.Total != 7 || !decoded.Page.HasMore {
			t.Fatalf("decoded = %#v, want filtered session", decoded)
		}
	})
}

func TestSessionArchiveCommandsReturnUpdatedSession(t *testing.T) {
	t.Run("Should return the updated session from archive commands", func(t *testing.T) {
		t.Parallel()

		archivedAt := fixedTestNow.Add(time.Minute)
		var stopRequests []bool
		deps := newWorkspaceTestDeps(t, &stubClient{
			archiveSessionFn: func(
				_ context.Context, id string, stop bool, _ bool, _ contract.SessionProcessPolicy,
			) (SessionRecord, error) {
				stopRequests = append(stopRequests, stop)
				return SessionRecord{
					ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
					ArchivedAt: &archivedAt, CreatedAt: fixedTestNow, UpdatedAt: archivedAt,
				}, nil
			},
			unarchiveSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
				return SessionRecord{
					ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
					CreatedAt: fixedTestNow, UpdatedAt: archivedAt,
				}, nil
			},
		})

		archiveOutput, _, err := executeRootCommand(t, deps, "session", "archive", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session archive) error = %v", err)
		}
		var archived SessionRecord
		if err := json.Unmarshal([]byte(archiveOutput), &archived); err != nil {
			t.Fatalf("json.Unmarshal(session archive) error = %v", err)
		}
		if archived.ArchivedAt == nil || archived.ID != "sess-1" {
			t.Fatalf("session archive output = %#v, want archive marker", archived)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"archive",
			"sess-1",
			"--stop",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("executeRootCommand(session archive --stop) error = %v", err)
		}
		if len(stopRequests) != 2 || stopRequests[0] || !stopRequests[1] {
			t.Fatalf("archive stop requests = %v, want [false true]", stopRequests)
		}

		unarchiveOutput, _, err := executeRootCommand(t, deps, "session", "unarchive", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session unarchive) error = %v", err)
		}
		var restored SessionRecord
		if err := json.Unmarshal([]byte(unarchiveOutput), &restored); err != nil {
			t.Fatalf("json.Unmarshal(session unarchive) error = %v", err)
		}
		if restored.ArchivedAt != nil || restored.ID != "sess-1" {
			t.Fatalf("session unarchive output = %#v, want restored session", restored)
		}
	})
}

// Invariant (#1924): --stopped archives a whole project through one request, prints the
// response DTO unchanged with -o json, exits 1 when a thread failed, and refuses a session ID
// or the single-session flags as usage errors (exit 2) before any request.
func TestSessionHistoryLanguage(t *testing.T) {
	t.Run(
		"Should translate archive counts and skip reasons without changing workspace names or TOON",
		func(t *testing.T) {
			response := contract.SessionArchiveStoppedResponse{
				DryRun: true, ArchivedThreadCount: 1, ArchivedSessionCount: 1234,
				SkipCounts: map[string]int{"waiting_on_you": 2},
			}
			bundle := sessionArchiveStoppedBundle(response, "all projects")
			t.Setenv("COMPOZY_LANG", "")
			original, err := bundle.toon()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			text, err := bundle.human()
			if err != nil || !strings.Contains(text, "1 conversa (1.234 sessões) em all projects.") ||
				!strings.Contains(text, "2 aguardando sua resposta") {
				t.Fatalf("archive preview = %q, %v", text, err)
			}
			if got, err := bundle.toon(); err != nil || got != original {
				t.Fatalf("TOON archive preview = %q, %v, want %q", got, err, original)
			}
		},
	)
}

func TestSessionArchiveStoppedCommand(t *testing.T) {
	t.Parallel()

	newDeps := func(t *testing.T, requests *[]contract.SessionArchiveStoppedRequest,
		response contract.SessionArchiveStoppedResponse,
	) commandDeps {
		t.Helper()
		return newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
					ID: "ws-" + ref, Name: ref, RootDir: "/workspace/" + ref,
				}}, nil
			},
			archiveStoppedSessionsFn: func(
				_ context.Context, request contract.SessionArchiveStoppedRequest,
			) (contract.SessionArchiveStoppedResponse, error) {
				*requests = append(*requests, request)
				response.DryRun = request.DryRun
				return response, nil
			},
		})
	}
	report := contract.SessionArchiveStoppedResponse{
		Archived: []contract.SessionArchiveStoppedThread{
			{
				RootID:      "sess-root",
				WorkspaceID: "ws-platform",
				Title:       "Fix",
				SessionIDs:  []string{"sess-root", "sess-child"},
			},
		},
		ArchivedThreadCount:  1,
		ArchivedSessionCount: 2,
		SkipCounts:           map[string]int{"running": 1, "waiting_on_you": 2},
		Skipped: []contract.SessionArchiveStoppedSkip{
			{RootID: "sess-a", Reason: "waiting_on_you"},
			{RootID: "sess-b", Reason: "waiting_on_you"},
			{RootID: "sess-c", Reason: "running"},
		},
		Failures: []contract.SessionArchiveStoppedFailure{},
	}

	t.Run("Should preview and archive one project with the golden summary", func(t *testing.T) {
		t.Parallel()
		var requests []contract.SessionArchiveStoppedRequest
		deps := newDeps(t, &requests, report)
		preview, _, err := executeRootCommand(t, deps, "session", "archive", "--stopped",
			"--workspace", "platform", "--dry-run")
		if err != nil {
			t.Fatalf("executeRootCommand(session archive --stopped --dry-run) error = %v", err)
		}
		want := "Would archive 1 thread (2 sessions) in platform.\n" +
			"Skipped 3 threads: 2 waiting_on_you, 1 running."
		if strings.TrimSpace(preview) != want {
			t.Fatalf("dry run output = %q, want %q", preview, want)
		}
		archived, _, err := executeRootCommand(t, deps, "session", "archive", "--stopped", "--workspace", "platform")
		if err != nil {
			t.Fatalf("executeRootCommand(session archive --stopped) error = %v", err)
		}
		if !strings.HasPrefix(archived, "Archived 1 thread (2 sessions) in platform.") {
			t.Fatalf("archive output = %q, want the Archived summary", archived)
		}
		wantRequests := []contract.SessionArchiveStoppedRequest{
			{WorkspaceID: "ws-platform", DryRun: true},
			{WorkspaceID: "ws-platform"},
		}
		if !slices.Equal(requests, wantRequests) {
			t.Fatalf("requests = %+v, want %+v", requests, wantRequests)
		}
	})

	t.Run("Should print the response unchanged with -o json in either scope", func(t *testing.T) {
		t.Parallel()
		var requests []contract.SessionArchiveStoppedRequest
		deps := newDeps(t, &requests, report)
		// Serial subtests: every scope appends to the shared requests.
		for _, scope := range [][]string{{"--all-workspaces"}, {"--workspace", "platform"}} {
			args := append([]string{"session", "archive", "--stopped", "-o", "json"}, scope...)
			t.Run("Should print the DTO for "+strings.Join(scope, " "), func(t *testing.T) {
				output, _, err := executeRootCommand(t, deps, args...)
				if err != nil {
					t.Fatalf("executeRootCommand(%v) error = %v", args, err)
				}
				var decoded map[string]any
				if err := json.Unmarshal([]byte(output), &decoded); err != nil {
					t.Fatalf("json.Unmarshal(%v) error = %v", args, err)
				}
				var want map[string]any
				encoded, err := json.Marshal(report)
				if err != nil {
					t.Fatalf("json.Marshal(report) error = %v", err)
				}
				if err := json.Unmarshal(encoded, &want); err != nil {
					t.Fatalf("json.Unmarshal(report) error = %v", err)
				}
				if !reflect.DeepEqual(decoded, want) {
					t.Fatalf("%v output = %v, want the response DTO %v", args, decoded, want)
				}
			})
		}
		wantRequests := []contract.SessionArchiveStoppedRequest{{AllWorkspaces: true}, {WorkspaceID: "ws-platform"}}
		if !slices.Equal(requests, wantRequests) {
			t.Fatalf("requests = %+v, want %+v", requests, wantRequests)
		}
	})

	t.Run("Should exit 1 after printing when a thread failed", func(t *testing.T) {
		t.Parallel()
		failed := report
		failed.Failures = []contract.SessionArchiveStoppedFailure{{
			RootID: "sess-x", Title: "Broken", Code: "archive_failed", Message: "database is locked",
		}}
		var requests []contract.SessionArchiveStoppedRequest
		deps := newDeps(t, &requests, failed)
		code, stdout, _ := executeRootCommandWithExit(t, deps, "session", "archive", "--stopped",
			"--workspace", "platform")
		if code != 1 || !strings.Contains(stdout, "Failed 1 thread:") ||
			!strings.Contains(stdout, "sess-x Broken: database is locked") {
			t.Fatalf("exit = %d stdout = %q, want exit 1 listing the failure", code, stdout)
		}
	})

	for _, tc := range []struct {
		args []string
		want string
	}{
		{args: []string{"sess-1", "--stopped"}, want: "drop the session ID"},
		{args: []string{"--stopped", "--stop"}, want: "--stopped cannot be combined with --stop"},
		{args: []string{"--stopped", "--with-children"}, want: "--stopped cannot be combined with --with-children"},
		{
			args: []string{"--stopped", "--terminate-processes"},
			want: "--stopped cannot be combined with --terminate-processes",
		},
		{args: []string{"--stopped", "--keep-processes"}, want: "--stopped cannot be combined with --keep-processes"},
		{args: []string{"sess-1", "--dry-run"}, want: "--dry-run requires --stopped"},
	} {
		t.Run("Should refuse "+strings.Join(tc.args, " ")+" as a usage error", func(t *testing.T) {
			t.Parallel()
			var requests []contract.SessionArchiveStoppedRequest
			deps := newDeps(t, &requests, report)
			args := append([]string{"session", "archive"}, tc.args...)
			code, _, stderr := executeRootCommandWithExit(t, deps, args...)
			if code != 2 || len(requests) != 0 || !strings.Contains(stderr, tc.want) {
				t.Fatalf("exit = %d requests = %d stderr = %q, want usage exit 2 naming %q without a request",
					code, len(requests), stderr, tc.want)
			}
		})
	}
}

type batchSeenClient struct {
	*stubClient
	request contract.SessionMarkSeenBatchRequest
}

func (c *batchSeenClient) MarkSessionSeenWithOptions(
	_ context.Context,
	id string,
	req contract.SessionMarkSeenRequest,
) (SessionRecord, error) {
	c.request = contract.SessionMarkSeenBatchRequest{
		SessionIDs:          []string{id},
		AcknowledgeBlockers: req.AcknowledgeBlockers,
	}
	return SessionRecord{ID: id}, nil
}

func (c *batchSeenClient) MarkSessionsSeen(
	_ context.Context,
	req contract.SessionMarkSeenBatchRequest,
) (contract.SessionMarkSeenBatchResponse, error) {
	c.request = req
	return contract.SessionMarkSeenBatchResponse{DryRun: req.DryRun, Matched: 2, Marked: 2, Acknowledged: 1}, nil
}

func TestSessionMarkSeenCommandForwardsTheSession(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want contract.SessionMarkSeenBatchRequest
	}{
		{[]string{"a", "--acknowledge-blockers"}, contract.SessionMarkSeenBatchRequest{SessionIDs: []string{"a"}, AcknowledgeBlockers: true}},
		{[]string{"a", "b"}, contract.SessionMarkSeenBatchRequest{SessionIDs: []string{"a", "b"}}},
		{[]string{"--workspace", "ws"}, contract.SessionMarkSeenBatchRequest{WorkspaceID: "ws"}},
		{[]string{"--all-workspaces"}, contract.SessionMarkSeenBatchRequest{AllWorkspaces: true}},
		{[]string{"--root", "a", "--dry-run", "--acknowledge-blockers"}, contract.SessionMarkSeenBatchRequest{RootSessionID: "a", DryRun: true, AcknowledgeBlockers: true}},
	} {
		t.Run("Should forward "+strings.Join(tc.args, " "), func(t *testing.T) {
			t.Parallel()
			client := &batchSeenClient{stubClient: withWorkspaceResolution(&stubClient{})}
			args := append([]string{"session", "mark-seen", "-o", "json"}, tc.args...)
			_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			got := client.request
			if err != nil || !slices.Equal(got.SessionIDs, tc.want.SessionIDs) ||
				got.WorkspaceID != tc.want.WorkspaceID ||
				got.RootSessionID != tc.want.RootSessionID ||
				got.AllWorkspaces != tc.want.AllWorkspaces ||
				got.DryRun != tc.want.DryRun ||
				got.AcknowledgeBlockers != tc.want.AcknowledgeBlockers {
				t.Fatalf("request %+v, %v", got, err)
			}
		})
	}

	t.Run("Should mark the session as seen and surface a refusal", func(t *testing.T) {
		t.Parallel()

		var marked []string
		refuse := false
		deps := newWorkspaceTestDeps(t, &stubClient{
			markSessionSeenFn: func(_ context.Context, id string) (SessionRecord, error) {
				if refuse {
					return SessionRecord{}, errors.New("session sess-1 needs you to answer its question")
				}
				marked = append(marked, id)
				return SessionRecord{
					ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateActive,
					Badge: session.BadgeIdle, CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
				}, nil
			},
		})

		output, _, err := executeRootCommand(t, deps, "session", "mark-seen", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session mark-seen) error = %v", err)
		}
		var record SessionRecord
		if err := json.Unmarshal([]byte(output), &record); err != nil {
			t.Fatalf("json.Unmarshal(session mark-seen) error = %v", err)
		}
		if !slices.Equal(marked, []string{"sess-1"}) || record.Badge != session.BadgeIdle {
			t.Fatalf("session mark-seen = %#v marked=%v, want sess-1 out of Needs you", record, marked)
		}
		refuse = true
		_, _, err = executeRootCommand(t, deps, "session", "mark-seen", "sess-1")
		if err == nil || !strings.Contains(err.Error(), "answer its question") {
			t.Fatalf("executeRootCommand(session mark-seen refused) error = %v, want the blocker", err)
		}
	})
}

func TestSessionLaterCommandsForwardTheParkRequest(t *testing.T) {
	t.Run("Should forward reason and return time and bring the session back", func(t *testing.T) {
		t.Parallel()

		var requests []contract.MoveSessionToLaterRequest
		var withChildren []bool
		deps := newWorkspaceTestDeps(t, &stubClient{
			moveSessionToLaterFn: func(
				_ context.Context, id string, req contract.MoveSessionToLaterRequest,
			) (SessionRecord, error) {
				requests = append(requests, req)
				return SessionRecord{
					ID:          id,
					AgentName:   "coder",
					WorkspaceID: "ws-1",
					State:       session.StateStopped,
					Later: &contract.SessionLaterPayload{
						ParkedAt: fixedTestNow,
						Reason:   req.Reason,
						ReturnAt: req.ReturnAt,
					},
					CreatedAt: fixedTestNow,
					UpdatedAt: fixedTestNow,
				}, nil
			},
			resumeSessionFromLaterFn: func(_ context.Context, id string, children bool) (SessionRecord, error) {
				withChildren = append(withChildren, children)
				return SessionRecord{
					ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
					CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
				}, nil
			},
		})

		output, _, err := executeRootCommand(t, deps, "session", "later", "sess-1",
			"--reason", "after billing", "--return-at", "2026-11-03T09:00:00Z", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session later) error = %v", err)
		}
		var parked SessionRecord
		if err := json.Unmarshal([]byte(output), &parked); err != nil {
			t.Fatalf("json.Unmarshal(session later) error = %v", err)
		}
		want := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
		if parked.Later == nil || len(requests) != 1 || requests[0].Reason != "after billing" ||
			requests[0].ReturnAt == nil || !requests[0].ReturnAt.Equal(want) {
			t.Fatalf("session later = %#v requests=%#v, want reason and return time", parked.Later, requests)
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"later",
			"sess-1",
			"--return-at",
			"72h",
			"-o",
			"json",
		); err != nil {
			t.Fatalf("executeRootCommand(session later --return-at 72h) error = %v", err)
		}
		if got := requests[1].ReturnAt; got == nil || !got.Equal(fixedTestNow.Add(72*time.Hour)) {
			t.Fatalf("duration return time = %v, want now+72h", got)
		}
		_, _, err = executeRootCommand(t, deps, "session", "later", "sess-1", "--return-at", "soon")
		if err == nil || !strings.Contains(err.Error(), "invalid --return-at") {
			t.Fatalf("executeRootCommand(session later --return-at soon) error = %v, want invalid --return-at", err)
		}
		if _, _, err := executeRootCommand(
			t, deps, "session", "resume-later", "sess-1", "--with-children", "-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(session resume-later) error = %v", err)
		}
		if !slices.Equal(withChildren, []bool{true}) {
			t.Fatalf("resume-later with_children = %v, want [true]", withChildren)
		}
	})
}

func TestSessionPinCommandsReturnUpdatedSession(t *testing.T) {
	t.Run("Should pin and unpin through the session pin route and reject an unknown pinned filter", func(t *testing.T) {
		t.Parallel()
		var calls []bool
		var states []string
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				states = append(states, query.State)
				return SessionListPage{}, nil
			},
			setSessionPinnedFn: func(_ context.Context, workspace, id string, pinned bool) (SessionRecord, error) {
				if (pinned && workspace != "@user") || (!pinned && workspace != "") {
					t.Fatalf("pin=%v, workspace=%q", pinned, workspace)
				}
				calls = append(calls, pinned)
				record := SessionRecord{
					ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
					CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
				}
				if pinned {
					record.PinnedAt = new(fixedTestNow)
				}
				return record, nil
			},
		})
		output, _, err := executeRootCommand(t, deps, "session", "pin", "sess-1", "--workspace", "@user", "--json")
		if err != nil {
			t.Fatalf("executeRootCommand(session pin) error = %v", err)
		}
		var pinned SessionRecord
		if err := json.Unmarshal([]byte(output), &pinned); err != nil || pinned.PinnedAt == nil {
			t.Fatalf("session pin = %s, %v, want pinned_at", output, err)
		}
		if _, _, err := executeRootCommand(t, deps, "session", "unpin", "sess-1", "-o", "json"); err != nil {
			t.Fatalf("executeRootCommand(session unpin) error = %v", err)
		}
		if !slices.Equal(calls, []bool{true, false}) {
			t.Fatalf("pin calls = %v, want [true false]", calls)
		}
		_, _, err = executeRootCommand(t, deps, "session", "list", "--pinned", "first")
		if err == nil || !strings.Contains(err.Error(), "--pinned must be only, exclude, or include") {
			t.Fatalf("session list --pinned first error = %v, want a refusal", err)
		}
		// Pins outlive stop, so only --pinned only drops the default active state.
		for _, filter := range []string{"exclude", "only"} {
			_, _, err = executeRootCommand(t, deps, "session", "list", "--pinned", filter, "-o", "json")
			if err != nil {
				t.Fatalf("executeRootCommand(session list --pinned %s) error = %v", filter, err)
			}
		}
		if want := []string{string(session.StateActive), ""}; !slices.Equal(states, want) {
			t.Fatalf("session list --pinned states = %#v, want %#v", states, want)
		}
	})
}

func TestSessionCleanupCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should only preview by default, deleting whole threads archived over 7 days ago", func(t *testing.T) {
		t.Parallel()
		var previews []contract.SessionHistoryCleanupRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if ref == "checkout" {
					ref = "ws-checkout"
				}
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{ID: ref, RootDir: "/workspace/" + ref}}, nil
			},
			previewSessionHistoryCleanupFn: func(
				_ context.Context, request contract.SessionHistoryCleanupRequest,
			) (contract.SessionHistoryCleanupPreviewResponse, error) {
				previews = append(previews, request)
				return contract.SessionHistoryCleanupPreviewResponse{Plan: contract.SessionHistoryCleanupPlan{
					Counts: contract.SessionHistoryCleanupCounts{Sessions: 2, Total: 2}, Threads: 2,
				}}, nil
			},
		})
		output, _, err := executeRootCommand(t, deps, "session", "cleanup", "--workspace", "checkout", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session cleanup) error = %v", err)
		}
		var preview contract.SessionHistoryCleanupPreviewResponse
		if err := json.Unmarshal([]byte(output), &preview); err != nil {
			t.Fatalf("json.Unmarshal(session cleanup) error = %v", err)
		}
		if preview.Plan.Counts.Total != 2 || len(previews) != 1 {
			t.Fatalf("preview = %+v previews = %d, want one 2-session preview", preview.Plan, len(previews))
		}
		request := previews[0]
		everything := contract.SessionHistoryCleanupSelection{Everything: true, Children: true, Subagents: true}
		if request.WorkspaceID != "ws-checkout" || request.Delete != everything ||
			request.OlderThanDays == nil || *request.OlderThanDays != 7 || request.ArchivedBefore != nil {
			t.Fatalf("preview request = %+v, want everything older than 7 days in ws-checkout", request)
		}
	})

	t.Run("Should start the selected cleanup with --yes", func(t *testing.T) {
		t.Parallel()
		var starts []contract.SessionHistoryCleanupRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			startSessionHistoryCleanupFn: func(
				_ context.Context, request contract.SessionHistoryCleanupRequest,
			) (contract.SessionHistoryCleanupStartResponse, error) {
				starts = append(starts, request)
				return contract.SessionHistoryCleanupStartResponse{
					Run: contract.SessionHistoryCleanupRun{
						ID:        "run-1",
						State:     "running",
						Total:     4,
						StartedAt: fixedTestNow,
					},
				}, nil
			},
		})
		output, _, err := executeRootCommand(t, deps, "session", "cleanup",
			"--subagents", "--any-time", "--all-workspaces", "--yes", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session cleanup --yes) error = %v", err)
		}
		var started contract.SessionHistoryCleanupStartResponse
		if err := json.Unmarshal([]byte(output), &started); err != nil {
			t.Fatalf("json.Unmarshal(session cleanup --yes) error = %v", err)
		}
		if started.Run.ID != "run-1" || len(starts) != 1 {
			t.Fatalf("started = %+v starts = %d, want run-1 started once", started.Run, len(starts))
		}
		request := starts[0]
		if !request.AllWorkspaces || request.WorkspaceID != "" ||
			request.Delete != (contract.SessionHistoryCleanupSelection{Subagents: true}) ||
			request.OlderThanDays != nil || request.ArchivedBefore != nil {
			t.Fatalf("start request = %+v, want subagents at any time across workspaces", request)
		}
	})

	t.Run("Should refuse an unreadable --before date", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "session", "cleanup", "--before", "last week", "--all-workspaces")
		if err == nil || !strings.Contains(err.Error(), "--before must be") {
			t.Fatalf("executeRootCommand(session cleanup --before) error = %v, want an invalid --before", err)
		}
	})
}

func TestSessionRenameCommandReturnsUpdatedSession(t *testing.T) {
	t.Parallel()

	t.Run("Should rename a session and return the updated record", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			renameSessionFn: func(
				_ context.Context,
				id string,
				request RenameSessionRequest,
			) (SessionRecord, error) {
				if id != "sess-1" || request.Name != "Checkout retries" {
					t.Fatalf("RenameSession() = id %q request %#v", id, request)
				}
				return SessionRecord{
					ID:          id,
					Name:        request.Name,
					AgentName:   "coder",
					WorkspaceID: "ws-1",
					State:       session.StateStopped,
					CreatedAt:   fixedTestNow,
					UpdatedAt:   fixedTestNow.Add(time.Minute),
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"rename",
			"sess-1",
			"Checkout retries",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session rename) error = %v", err)
		}
		var renamed SessionRecord
		if err := json.Unmarshal([]byte(stdout), &renamed); err != nil {
			t.Fatalf("json.Unmarshal(session rename) error = %v", err)
		}
		if renamed.ID != "sess-1" || renamed.Name != "Checkout retries" {
			t.Fatalf("session rename output = %#v", renamed)
		}
	})
}

func TestSessionReparentCommand(t *testing.T) {
	t.Parallel()

	record := func(id string, parent string) SessionRecord {
		return SessionRecord{
			ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
			Lineage:   &contract.SessionLineagePayload{ParentSessionID: parent},
			CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
		}
	}
	newDeps := func(t *testing.T) commandDeps {
		t.Helper()
		return newWorkspaceTestDeps(t, &stubClient{
			setSessionParentFn: func(_ context.Context, id string, request SetSessionParentRequest) (SessionRecord, error) {
				if id != "sess-child" || request.ParentSessionID != "sess-parent" {
					t.Fatalf("SetSessionParent() = id %q request %#v", id, request)
				}
				return record(id, request.ParentSessionID), nil
			},
			clearSessionParentFn: func(_ context.Context, id string) (SessionRecord, error) {
				if id != "sess-child" {
					t.Fatalf("ClearSessionParent() id = %q", id)
				}
				return record(id, ""), nil
			},
		})
	}

	t.Run("Should adopt a session under --parent", func(t *testing.T) {
		t.Parallel()
		stdout, _, err := executeRootCommand(
			t, newDeps(t), "session", "reparent", "sess-child", "--parent", "sess-parent", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session reparent --parent) error = %v", err)
		}
		var adopted SessionRecord
		if err := json.Unmarshal([]byte(stdout), &adopted); err != nil {
			t.Fatalf("json.Unmarshal(session reparent) error = %v", err)
		}
		if adopted.Lineage == nil || adopted.Lineage.ParentSessionID != "sess-parent" {
			t.Fatalf("session reparent output = %#v", adopted)
		}
	})

	t.Run("Should detach a session with --top-level", func(t *testing.T) {
		t.Parallel()
		stdout, _, err := executeRootCommand(
			t, newDeps(t), "session", "reparent", "sess-child", "--top-level", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session reparent --top-level) error = %v", err)
		}
		var detached SessionRecord
		if err := json.Unmarshal([]byte(stdout), &detached); err != nil {
			t.Fatalf("json.Unmarshal(session reparent) error = %v", err)
		}
		if detached.Lineage == nil || detached.Lineage.ParentSessionID != "" {
			t.Fatalf("session reparent output = %#v", detached)
		}
	})

	t.Run("Should require exactly one of --parent or --top-level", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{
			{"session", "reparent", "sess-child"},
			{"session", "reparent", "sess-child", "--parent", "sess-parent", "--top-level"},
		} {
			if _, _, err := executeRootCommand(t, newDeps(t), args...); err == nil {
				t.Fatalf("executeRootCommand(%v) error = nil, want flag refusal", args)
			}
		}
	})
}

func TestSessionMoveToProfileCommand(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		moveSessionToProfileFn: func(
			_ context.Context, id string, request MoveSessionToProfileRequest,
		) (MoveSessionToProfileResponse, error) {
			if id != "sess-src" || request.TargetProfile != "work" {
				t.Fatalf("MoveSessionToProfile() = id %q request %#v", id, request)
			}
			return MoveSessionToProfileResponse{
				Session: SessionRecord{
					ID: "sess-copy", AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
					CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
				},
				Original: SessionRecord{
					ID: id, AgentName: "coder", WorkspaceID: "ws-1", State: session.StateStopped,
					CreatedAt: fixedTestNow, UpdatedAt: fixedTestNow,
				},
				WorktreeID: "wt-new", Branch: "feat/move",
			}, nil
		},
	})

	t.Run("Should print the copy, the archived original, and the new worktree", func(t *testing.T) {
		t.Parallel()
		stdout, _, err := executeRootCommand(t, deps, "session", "move-to-profile", "sess-src", "work", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session move-to-profile) error = %v", err)
		}
		var moved MoveSessionToProfileResponse
		if err := json.Unmarshal([]byte(stdout), &moved); err != nil {
			t.Fatalf("json.Unmarshal(session move-to-profile) error = %v", err)
		}
		if moved.Session.ID != "sess-copy" || moved.Original.ID != "sess-src" || moved.WorktreeID != "wt-new" {
			t.Fatalf("session move-to-profile output = %#v", moved)
		}
		toon, _, err := executeRootCommand(t, deps, "session", "move-to-profile", "sess-src", "work", "-o", "toon")
		const movedToon = "moved{original_id,worktree_id,branch}:\n  sess-src,wt-new,feat/move"
		if err != nil || !strings.Contains(toon, movedToon) {
			t.Fatalf("session move-to-profile toon output = %q, %v", toon, err)
		}
		human, _, err := executeRootCommand(t, deps, "session", "move-to-profile", "sess-src", "work")
		if err != nil || !strings.Contains(human, "sess-src (archived)") || !strings.Contains(human, "feat/move") {
			t.Fatalf("session move-to-profile human output = %q, %v", human, err)
		}
	})

	t.Run("Should require the session and the target profile", func(t *testing.T) {
		t.Parallel()
		if _, _, err := executeRootCommand(t, deps, "session", "move-to-profile", "sess-src"); err == nil {
			t.Fatal("executeRootCommand(session move-to-profile without profile) error = nil")
		}
	})
}

func TestSessionListRejectsConflictingArchiveFilters(t *testing.T) {
	t.Run("Should reject conflicting archive filters", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, &stubClient{}),
			"session",
			"list",
			"--archived",
			"--include-archived",
		)
		if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
			t.Fatalf("session list conflicting archive filters error = %v, want mutually exclusive", err)
		}
	})
}

func TestSessionListDefaultsToExactActiveState(t *testing.T) {
	t.Parallel()

	var seenQuery SessionListQuery
	deps := newWorkspaceTestDeps(t, &stubClient{
		listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
			seenQuery = query
			return SessionListPage{Page: contract.CountedCursorPagePayload{Limit: session.DefaultListLimit}}, nil
		},
	})
	if _, _, err := executeRootCommand(t, deps, "session", "list", "-o", "json"); err != nil {
		t.Fatalf("executeRootCommand(session list) error = %v", err)
	}
	if seenQuery.State != string(session.StateActive) {
		t.Fatalf("seenQuery.State = %q, want exact active hard cut", seenQuery.State)
	}
}

func TestSessionListAttentionFiltersAndSummary(t *testing.T) {
	t.Parallel()
	t.Run("Should forward board filters without implicit active state and reject invalid columns", func(t *testing.T) {
		t.Parallel()
		var seen SessionListQuery
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				seen = query
				return SessionListPage{Page: contract.CountedCursorPagePayload{Limit: 50}}, nil
			}},
		)
		if _, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"list",
			"--column",
			"waiting,in_review,done",
			"--hide-children",
			"-o",
			"json",
		); err != nil {
			t.Fatal(err)
		}
		if seen.State != "" || !seen.HideChildren ||
			!slices.Equal(seen.Columns, []string{"waiting", "in_review", "done"}) {
			t.Fatalf("query = %#v", seen)
		}
		values := sessionListValues(seen)
		if !slices.Equal(values["board_column"], seen.Columns) || values.Get("children") != "exclude" {
			t.Fatalf("wire query = %#v", values)
		}
		_, _, err := executeRootCommand(t, deps, "session", "list", "--column", "blocked")
		if err == nil || cliExitCodeForError(err) != 2 ||
			err.Error() != `invalid --column "blocked" (allowed: needs_you, working, waiting, in_review, done)` {
			t.Fatalf("invalid column = %v", err)
		}
	})

	t.Run("Should pass needs-you filtering with attention-first ordering", func(t *testing.T) {
		t.Parallel()

		var seenQuery SessionListQuery
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				seenQuery = query
				return SessionListPage{Page: contract.CountedCursorPagePayload{Limit: session.DefaultListLimit}}, nil
			},
		})
		if _, _, err := executeRootCommand(t, deps, "session", "list", "--attention", "-o", "json"); err != nil {
			t.Fatalf("executeRootCommand(session list --attention) error = %v", err)
		}
		if !seenQuery.Attention || seenQuery.Sort != session.ListSortAttention || seenQuery.State != "" {
			t.Fatalf("ListSessions() query = %#v, want attention filter without implicit state", seenQuery)
		}
	})

	t.Run("Should pass exact badges across every workspace", func(t *testing.T) {
		t.Parallel()

		var seenQuery SessionListQuery
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				seenQuery = query
				return SessionListPage{Page: contract.CountedCursorPagePayload{Limit: session.DefaultListLimit}}, nil
			},
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				t.Fatal("GetWorkspace() called for --all-workspaces")
				return WorkspaceDetailRecord{}, nil
			},
		})
		deps.getenv = func(key string) string {
			if key == workspaceEnvName {
				return "workspace-from-environment"
			}
			return ""
		}
		if _, _, err := executeRootCommand(
			t,
			deps,
			"session", "list", "--badge", "done", "--all-workspaces", "-o", "json",
		); err != nil {
			t.Fatalf("executeRootCommand(session list --badge done) error = %v", err)
		}
		if seenQuery.Workspace != "" || seenQuery.Sort != session.ListSortAttention ||
			!slices.Equal(seenQuery.Badges, []session.Badge{session.BadgeDone}) {
			t.Fatalf("ListSessions() query = %#v, want exact cross-workspace done filter", seenQuery)
		}
	})

	t.Run("Should reject an unknown badge with usage exit code", func(t *testing.T) {
		t.Parallel()

		_, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, &stubClient{}),
			"session", "list", "--badge", "sleeping",
		)
		if err == nil || cliExitCodeForError(err) != 65 {
			t.Fatalf("session list invalid badge error = %v, exit = %d, want exit 65", err, cliExitCodeForError(err))
		}
		if !strings.Contains(err.Error(), string(session.BadgeWaitingForInput)) ||
			!strings.Contains(err.Error(), string(session.BadgeDone)) {
			t.Fatalf("session list invalid badge error = %q, want canonical vocabulary", err)
		}
	})

	t.Run("Should render the exact operator-wide summary", func(t *testing.T) {
		t.Parallel()

		want := SessionAttentionSummaryRecord{
			NeedsYou: 7,
			Finished: 3,
			ByWorkspace: []contract.WorkspaceAttentionSummaryPayload{
				{WorkspaceID: "ws-a", NeedsYou: 4, Finished: 1},
				{WorkspaceID: "ws-b", NeedsYou: 3, Finished: 2},
			},
		}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionAttentionSummaryFn: func(context.Context) (SessionAttentionSummaryRecord, error) {
				return want, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "list", "--summary", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session list --summary) error = %v", err)
		}
		var got SessionAttentionSummaryRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("json.Unmarshal(session attention summary) error = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("session attention summary = %#v, want %#v", got, want)
		}
	})
}

func TestSessionInteractionsRendersSanitizedProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should request and render the canonical pending interactions", func(t *testing.T) {
		t.Parallel()

		createdAt := fixedTestNow.Add(-time.Minute)
		want := SessionInteractionsRecord{Interactions: []contract.PendingInteractionPayload{
			{
				InteractionID: "interaction-1", Kind: "clarify", ProviderRequestID: "request-1",
				Status: "pending", Title: "Choose a deployment", CreatedAt: createdAt,
			},
		}}
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionInteractionsFn: func(_ context.Context, id string, statuses []string) (SessionInteractionsRecord, error) {
				if id != "sess-1" || len(statuses) != 0 {
					t.Fatalf("ListSessionInteractions() id = %q statuses = %#v", id, statuses)
				}
				return want, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "interactions", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session interactions) error = %v", err)
		}
		var got SessionInteractionsRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("json.Unmarshal(session interactions) error = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("session interactions = %#v, want %#v", got, want)
		}

		bundle := sessionInteractionsBundle(want)
		human, humanErr := bundle.human()
		if humanErr != nil || !strings.Contains(human, "interaction-1") ||
			!strings.Contains(human, "Choose a deployment") {
			t.Fatalf("session interactions human = %q, error = %v", human, humanErr)
		}
		toon, toonErr := bundle.toon()
		if toonErr != nil || !strings.Contains(toon, "interaction-1") ||
			!strings.Contains(toon, "request-1") {
			t.Fatalf("session interactions toon = %q, error = %v", toon, toonErr)
		}
	})
}

func TestSessionListResolvesOptionalWorkspaceOverride(t *testing.T) {
	t.Parallel()

	t.Run("Should resolve COMPOZY_WORKSPACE before listing sessions", func(t *testing.T) {
		t.Parallel()

		var seenQuery SessionListQuery
		deps := newWorkspaceTestDeps(t, &stubClient{
			getWorkspaceFn: func(_ context.Context, ref string) (WorkspaceDetailRecord, error) {
				if ref != "project-alias" {
					t.Fatalf("GetWorkspace() ref = %q, want project-alias", ref)
				}
				return WorkspaceDetailRecord{
					Workspace: WorkspaceRecord{ID: "ws-project", RootDir: "/workspace/project"},
				}, nil
			},
			listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
				seenQuery = query
				return SessionListPage{}, nil
			},
		})
		deps.getenv = func(key string) string {
			if key == workspaceEnvName {
				return "project-alias"
			}
			return ""
		}

		if _, _, err := executeRootCommand(t, deps, "session", "list", "-o", "json"); err != nil {
			t.Fatalf("executeRootCommand(session list) error = %v", err)
		}
		if seenQuery.Workspace != "ws-project" {
			t.Fatalf("seenQuery.Workspace = %q, want ws-project", seenQuery.Workspace)
		}
	})
}

func TestSessionListJSONLIncludesContinuationRecord(t *testing.T) {
	t.Parallel()

	t.Run("Should retain session health and continuation after profile resolution", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionPageFn: func(_ context.Context, _ SessionListQuery) (SessionListPage, error) {
				return SessionListPage{
					Sessions: []SessionRecord{{
						ID:    "sess-1",
						State: session.StateActive,
						Health: &contract.SessionHealthPayload{
							State:  contract.SessionHealthStateIdle,
							Health: contract.SessionHealthHealthy,
						},
					}},
					Page: contract.CountedCursorPagePayload{
						NextCursor: "cursor-next",
						HasMore:    true,
						Total:      3,
						Limit:      1,
					},
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "list", "-o", "jsonl")
		if err != nil {
			t.Fatalf("executeRootCommand(session list jsonl) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 3 {
			t.Fatalf("session list jsonl lines = %d, want resolution + session + page; output=%q", len(lines), stdout)
		}
		var item SessionRecord
		if err := json.Unmarshal([]byte(lines[1]), &item); err != nil {
			t.Fatalf("json.Unmarshal(session jsonl item) error = %v", err)
		}
		if item.Health == nil || item.Health.State != contract.SessionHealthStateIdle ||
			item.Health.Health != contract.SessionHealthHealthy {
			t.Fatalf("session jsonl item = %#v, want nested health", item)
		}
		var continuation struct {
			Type string                            `json:"type"`
			Page contract.CountedCursorPagePayload `json:"page"`
		}
		if err := json.Unmarshal([]byte(lines[2]), &continuation); err != nil {
			t.Fatalf("json.Unmarshal(page continuation) error = %v", err)
		}
		if continuation.Type != "page" || continuation.Page.NextCursor != "cursor-next" ||
			!continuation.Page.HasMore || continuation.Page.Total != 3 || continuation.Page.Limit != 1 {
			t.Fatalf("continuation = %#v, want usable page metadata", continuation)
		}
	})
}

func TestSessionTraceIncludesPageCursors(t *testing.T) {
	t.Parallel()

	started := time.Date(2026, time.January, 15, 9, 0, 0, 0, time.UTC)
	deps := newWorkspaceTestDeps(t, &stubClient{
		getSessionTraceFn: func(
			context.Context, string, transcript.TraceQuery,
		) (contract.SessionTraceResponse, error) {
			return contract.SessionTraceResponse{
				SessionID:  "sess-1",
				Turns:      []transcript.TraceTurn{{TurnID: "turn-1", StartedAt: started}},
				NextBefore: "cursor-older",
				NextAfter:  "cursor-newer",
				HasMore:    true,
			}, nil
		},
	})
	for _, tt := range []struct {
		format string
		want   []string
	}{
		{format: "human", want: []string{"turn-1", "Older Cursor", "cursor-older", "cursor-newer", "Has More"}},
		{format: "toon", want: []string{"turn-1", "next_before", "cursor-older", "cursor-newer", "true"}},
		{format: "jsonl", want: []string{
			`"turn_id":"turn-1"`, `"type":"page"`, `"next_before":"cursor-older"`,
			`"next_after":"cursor-newer"`, `"has_more":true`,
		}},
	} {
		t.Run("Should show the cursors of the page as "+tt.format, func(t *testing.T) {
			t.Parallel()

			stdout, _, err := executeRootCommand(t, deps, "session", "trace", "sess-1", "-o", tt.format)
			if err != nil {
				t.Fatalf("executeRootCommand(session trace %s) error = %v", tt.format, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(stdout, want) {
					t.Fatalf("session trace %s = %q, want %q", tt.format, stdout, want)
				}
			}
		})
	}
}

func TestSessionListProfileReadScope(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name     string
		sessions []SessionRecord
	}{
		{name: "Should emit the selected profile before an empty page"},
		{
			name: "Should emit the selected profile before session rows and pagination",
			sessions: []SessionRecord{{
				ID: "sess-marketing", ProfileName: "marketing", State: session.StateActive,
			}},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			page := SessionListPage{
				Sessions: testCase.sessions,
				Page:     contract.CountedCursorPagePayload{Total: len(testCase.sessions), Limit: 50},
			}
			client := &profileTestDaemonClient{
				DaemonClient: &stubClient{
					listSessionPageFn: func(context.Context, SessionListQuery) (SessionListPage, error) {
						return page, nil
					},
				},
				profileClientAPI: &profileClientStub{profiles: []contract.Profile{{
					Name: "marketing", State: "active",
				}}},
			}
			deps := newTestDeps(t, client)
			deps.getenv = func(string) string { return "" }
			stdout, _, err := executeRootCommand(
				t, deps, "session", "list", "--profile", "marketing", "--all-workspaces", "-o", "jsonl",
			)
			if err != nil {
				t.Fatalf("executeRootCommand(session list) error = %v", err)
			}
			lines := strings.Split(strings.TrimSpace(stdout), "\n")
			if len(lines) != len(testCase.sessions)+2 {
				t.Fatalf("JSONL records = %d, want resolution, sessions, and page; output=%q", len(lines), stdout)
			}
			var resolution profileResolutionFrame
			decodeJSONOutput(t, lines[0], &resolution)
			if resolution != (profileResolutionFrame{
				Kind: "profile_resolution", Profile: "marketing", Source: profileResolutionFlag,
			}) {
				t.Fatalf("resolution = %#v, want the explicit marketing profile", resolution)
			}
			var continuation struct {
				Type string                            `json:"type"`
				Page contract.CountedCursorPagePayload `json:"page"`
			}
			decodeJSONOutput(t, lines[len(lines)-1], &continuation)
			if continuation.Type != listPageRecordType || continuation.Page != page.Page {
				t.Fatalf("continuation = %#v, want page %#v", continuation, page.Page)
			}
		})
	}

	t.Run("Should emit aggregate resolution before owner-labeled rows [UT-077]", func(t *testing.T) {
		t.Parallel()
		workspaceClient := &stubClient{
			getWorkspaceFn: func(context.Context, string) (WorkspaceDetailRecord, error) {
				return WorkspaceDetailRecord{Workspace: WorkspaceRecord{
					ID: "ws-1", Name: "my-saas", RootDir: "/workspace",
				}}, nil
			},
			listSessionPageFn: func(context.Context, SessionListQuery) (SessionListPage, error) {
				return SessionListPage{Sessions: []SessionRecord{{
					ID: "sess-marketing", ProfileName: "marketing", State: session.StateActive,
				}}}, nil
			},
		}
		client := &profileTestDaemonClient{
			DaemonClient: workspaceClient,
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{{
				Name: "default", State: "active",
			}}},
		}
		deps := newTestDeps(t, client)
		deps.getwd = func() (string, error) { return "/workspace", nil }
		deps.getenv = func(string) string { return "" }

		stdout, _, err := executeRootCommand(
			t, deps, "session", "list", "--workspace", "my-saas", "--all-profiles", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session list --all-profiles) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 3 {
			t.Fatalf("aggregate JSONL lines = %d, want frame + row + page; output=%q", len(lines), stdout)
		}
		if lines[0] != `{"kind":"workspace_resolution","workspace":"my-saas","source":"flag"}` {
			t.Fatalf("aggregate resolution frame = %s", lines[0])
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(lines[1]), &row); err != nil {
			t.Fatalf("json.Unmarshal(aggregate row) error = %v", err)
		}
		if row["profile_name"] != "marketing" {
			t.Fatalf("aggregate row profile_name = %#v, want marketing", row["profile_name"])
		}
	})

	t.Run("Should reject profile and aggregate selection together [UT-024]", func(t *testing.T) {
		t.Parallel()
		deps := profileTestDeps(t)
		_, _, err := executeRootCommand(
			t, deps, "session", "list", "--profile", "marketing", "--all-profiles", "-o", "json",
		)
		profileErr, profileErrOK := errors.AsType[*profileCommandError](err)
		if !profileErrOK || profileErr.payload.Error.Code != "profile_selection_conflict" {
			t.Fatalf("aggregate conflict error = %v, want profile_selection_conflict", err)
		}
	})
}

func TestSessionRepairPassesFlagsAndRendersJSON(t *testing.T) {
	t.Run("Should pass flags and render JSON", func(t *testing.T) {
		t.Parallel()

		var seenQuery SessionRepairQuery
		var seenID string
		deps := newWorkspaceTestDeps(t, &stubClient{
			repairSessionFn: func(_ context.Context, id string, query SessionRepairQuery) (SessionRepairRecord, error) {
				seenID = id
				seenQuery = query
				return SessionRepairRecord{
					SessionID: id,
					Issues: []SessionRepairIssueRecord{{
						Code:     session.RepairIssueStopReasonRequiresForce,
						Severity: session.RepairSeverityError,
						TurnID:   "turn-1",
					}},
					Actions: []SessionRepairActionRecord{{
						Code:      session.RepairActionAppendTerminalError,
						TurnID:    "turn-1",
						Persisted: false,
					}},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"repair",
			"sess-1",
			"--dry-run",
			"--force",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session repair) error = %v", err)
		}
		if seenID != "sess-1" || !seenQuery.DryRun || !seenQuery.Force {
			t.Fatalf("repair call = id %q query %#v, want dry-run force for sess-1", seenID, seenQuery)
		}

		var decoded SessionRepairRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session repair) error = %v", err)
		}
		if decoded.SessionID != "sess-1" || len(decoded.Issues) != 1 || len(decoded.Actions) != 1 {
			t.Fatalf("decoded repair = %#v, want one issue and one action for sess-1", decoded)
		}
	})
}

func TestSessionQuestionLanguage(t *testing.T) {
	t.Run("Should keep original questions, choices and identifiers in localized output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := sessionClarificationsBundle(ClarificationsRecord{Clarifications: []ClarificationPendingRecord{{
			RequestID: "ask-1", Mode: toolspkg.ClarifyModeNonblocking, Question: "running",
			Choices: []string{"yes", "no"}, Deadline: new(fixedTestNow),
		}}})
		text, err := bundle.human()
		if err != nil || !strings.Contains(text, "[Opcional] running") || !strings.Contains(text, "yes | no") ||
			!strings.Contains(text, fixedTestNow.UTC().Format("02/01/2006")) {
			t.Fatalf("pending questions = %q, %v", text, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "[Optional] running") ||
			!strings.Contains(toon, formatTime(fixedTestNow)) {
			t.Fatalf("TOON pending questions = %q, %v", toon, err)
		}
	})
	t.Run("Should keep the invalid choice and its parsing error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := parseClarifyChoiceSet("1,active")
		text, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(text, "use números em --choices") || !strings.Contains(text, "active") ||
			errors.Unwrap(err) == nil {
			t.Fatalf("invalid choice diagnostic = %q, %v", text, err)
		}
	})
}

func TestSessionClarifyPendingUsesLiveDaemonProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should show every question and associate choices with the correct item", func(t *testing.T) {
		t.Parallel()
		bundle := sessionClarificationsBundle(ClarificationsRecord{Clarifications: []ClarificationPendingRecord{{
			RequestID: "req-2", AgentName: "coder", Mode: toolspkg.ClarifyModeNonblocking,
			Question: "Where?", Questions: []toolspkg.ClarifyItem{
				{Question: "Where?", Description: "Enter a city."},
				{Question: "When?", Choices: []string{"Now", "Later"}},
			},
		}}})
		for _, render := range []func() (string, error){bundle.human, bundle.toon} {
			output, err := render()
			if err != nil || !strings.Contains(output, "[Optional] 1. Where?") ||
				!strings.Contains(output, "Enter a city.") || !strings.Contains(output, "2. When?") ||
				!strings.Contains(output, "2. Now | Later") {
				t.Fatalf("pending questionnaire = %q, error = %v", output, err)
			}
		}
	})

	want := ClarificationsRecord{Clarifications: []ClarificationPendingRecord{{
		RequestID: "req-1",
		SessionID: "sess-1",
		AgentName: "reviewer",
		Question:  "Which workspace should I use?",
		Choices:   []string{"staging", "production"},
		AskedAt:   fixedTestNow,
		Deadline:  new(fixedTestNow.Add(5 * time.Minute)),
	}}}
	deps := newWorkspaceTestDeps(t, &stubClient{
		listSessionClarificationsFn: func(_ context.Context, sessionID string) (ClarificationsRecord, error) {
			if sessionID != "sess-1" {
				t.Fatalf("session id = %q, want sess-1", sessionID)
			}
			return want, nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"session",
		sessionClarifyCommandUse,
		"pending",
		"sess-1",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(session clarify pending) error = %v", err)
	}
	var got ClarificationsRecord
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json.Unmarshal(session clarify pending) error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pending clarifications = %#v, want %#v", got, want)
	}
}

func TestSessionClarifyPendingRendersUnboundedDeadline(t *testing.T) {
	t.Parallel()

	t.Run("Should render the absent marker for an unbounded deadline", func(t *testing.T) {
		t.Parallel()

		want := ClarificationsRecord{Clarifications: []ClarificationPendingRecord{{
			RequestID: "req-1",
			SessionID: "sess-1",
			AgentName: "reviewer",
			Question:  "Which workspace should I use?",
			Choices:   []string{"staging", "production"},
			AskedAt:   fixedTestNow,
			Deadline:  nil,
		}}}
		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionClarificationsFn: func(_ context.Context, _ string) (ClarificationsRecord, error) {
				return want, nil
			},
		})

		human, _, err := executeRootCommand(
			t,
			deps,
			"session",
			sessionClarifyCommandUse,
			"pending",
			"sess-1",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session clarify pending) error = %v", err)
		}
		if !strings.Contains(human, "REQUEST ID") {
			t.Fatalf("human pending clarifications = %q, want the deadline table headers", human)
		}
		humanRow := pendingClarificationDataRow(t, human)
		humanFields := strings.Fields(humanRow)
		if len(humanFields) < 5 || humanFields[0] != "req-1" || humanFields[len(humanFields)-1] != "--" {
			t.Fatalf("human deadline row = %q, want req-1 with the exact -- unbounded deadline cell", humanRow)
		}

		tonesque, _, err := executeRootCommand(
			t,
			deps,
			"session",
			sessionClarifyCommandUse,
			"pending",
			"sess-1",
			"-o",
			"toon",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session clarify pending -o toon) error = %v", err)
		}
		if !strings.Contains(tonesque, "{request_id,agent_name,question,choices,deadline}") {
			t.Fatalf("toon pending clarifications = %q, want the deadline field in the TOON header", tonesque)
		}
		toonRow := strings.TrimPrefix(pendingClarificationDataRow(t, tonesque), "  ")
		toonFields := strings.Split(toonRow, ",")
		if len(toonFields) != 5 || toonFields[0] != "req-1" || toonFields[len(toonFields)-1] != `""` {
			t.Fatalf("toon deadline row = %q, want req-1 with an empty unbounded deadline field", toonRow)
		}
	})
}

func pendingClarificationDataRow(t *testing.T, output string) string {
	t.Helper()
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "req-1") {
			return line
		}
	}
	t.Fatalf("output = %q, want a data row for req-1", output)
	return ""
}

func TestSessionClarifyAnswerTranslatesOneBasedChoiceAtCLIBoundary(t *testing.T) {
	t.Parallel()

	wireChoice := 1
	deps := newWorkspaceTestDeps(t, &stubClient{
		answerSessionClarificationFn: func(
			_ context.Context,
			sessionID string,
			requestID string,
			request ClarificationAnswerRequest,
		) (ClarificationAnswerRecord, error) {
			if sessionID != "sess-1" || requestID != "req-1" {
				t.Fatalf("answer target = %q/%q, want sess-1/req-1", sessionID, requestID)
			}
			if request.ChoiceIndex == nil || *request.ChoiceIndex != wireChoice || request.Text != "" {
				t.Fatalf("answer request = %#v, want zero-based choice %d", request, wireChoice)
			}
			return ClarificationAnswerRecord{
				Choice:    &wireChoice,
				Outcome:   "answered",
				RequestID: requestID,
			}, nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"session",
		sessionClarifyCommandUse,
		"answer",
		"sess-1",
		"req-1",
		"--choice",
		"2",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(session clarify answer) error = %v", err)
	}
	var got ClarificationAnswerRecord
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json.Unmarshal(session clarify answer) error = %v", err)
	}
	if got.Choice == nil || *got.Choice != wireChoice || got.Text != "" || got.Fallback ||
		got.Outcome != "answered" || got.RequestID != "req-1" {
		t.Fatalf("clarification answer = %#v, want exact wire result", got)
	}
}

func TestSessionClarifyAnswerTranslatesOneBasedChoiceSetAtCLIBoundary(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		answerSessionClarificationFn: func(
			_ context.Context,
			sessionID string,
			requestID string,
			request ClarificationAnswerRequest,
		) (ClarificationAnswerRecord, error) {
			if sessionID != "sess-1" || requestID != "req-1" {
				t.Fatalf("answer target = %q/%q, want sess-1/req-1", sessionID, requestID)
			}
			if request.ChoiceIndex != nil || !slices.Equal(request.ChoiceIndices, []int{0, 2, 4}) {
				t.Fatalf("answer request = %#v, want zero-based indices [0 2 4]", request)
			}
			if request.Text != "" {
				t.Fatalf("answer text = %q, want empty", request.Text)
			}
			return ClarificationAnswerRecord{
				ChoiceIndices:  []int{0, 2, 4},
				Outcome:        "answered",
				RequestID:      requestID,
				ResolvedAnswer: "One, Three, Five",
			}, nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"session",
		sessionClarifyCommandUse,
		"answer",
		"sess-1",
		"req-1",
		"--choices",
		"1,3,5",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(session clarify answer) error = %v", err)
	}
	var got ClarificationAnswerRecord
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json.Unmarshal(session clarify answer) error = %v", err)
	}
	if !slices.Equal(got.ChoiceIndices, []int{0, 2, 4}) || got.Outcome != "answered" {
		t.Fatalf("clarification answer = %#v, want the marked set", got)
	}
}

func TestSessionClarifyAnswerRendersTheChoiceSet(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		answerSessionClarificationFn: func(
			_ context.Context,
			_ string,
			requestID string,
			_ ClarificationAnswerRequest,
		) (ClarificationAnswerRecord, error) {
			return ClarificationAnswerRecord{
				ChoiceIndices: []int{1, 3},
				Outcome:       "answered",
				RequestID:     requestID,
			}, nil
		},
	})
	stdout, _, err := executeRootCommand(
		t,
		deps,
		"session",
		sessionClarifyCommandUse,
		"answer",
		"sess-1",
		"req-1",
		"--choices",
		"2,4",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(session clarify answer) error = %v", err)
	}
	if !strings.Contains(stdout, "2, 4") {
		t.Fatalf("output = %q, want the rendered choice set", stdout)
	}
}

func TestSessionClarifyAnswerSendsAChoiceSetWithCompanionText(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		answerSessionClarificationFn: func(
			_ context.Context,
			sessionID string,
			requestID string,
			request ClarificationAnswerRequest,
		) (ClarificationAnswerRecord, error) {
			if sessionID != "sess-1" || requestID != "req-1" {
				t.Fatalf("answer target = %q/%q, want sess-1/req-1", sessionID, requestID)
			}
			if request.ChoiceIndex != nil || !slices.Equal(request.ChoiceIndices, []int{0, 2}) {
				t.Fatalf("answer request = %#v, want zero-based indices [0 2]", request)
			}
			if request.Text != "and the docs" {
				t.Fatalf("answer text = %q, want the companion text", request.Text)
			}
			return ClarificationAnswerRecord{
				ChoiceIndices:  []int{0, 2},
				Text:           "and the docs",
				Outcome:        "answered",
				RequestID:      requestID,
				ResolvedAnswer: "One, Three\nand the docs",
			}, nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"session",
		sessionClarifyCommandUse,
		"answer",
		"sess-1",
		"req-1",
		"--choices",
		"1,3",
		"--text",
		"and the docs",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand(session clarify answer) error = %v", err)
	}
	var got ClarificationAnswerRecord
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json.Unmarshal(session clarify answer) error = %v", err)
	}
	if !slices.Equal(got.ChoiceIndices, []int{0, 2}) || got.Text != "and the docs" {
		t.Fatalf("clarification answer = %#v, want the marked set with its companion", got)
	}
}

func TestSessionClarifyAnswerRequiresExactlyOneAnswerFlag(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "Should reject a missing answer",
			wantErr: "exactly one of --choice, --choices or --text is required",
		},
		{
			name:    "Should reject both answer forms",
			args:    []string{"--choice", "1", "--text", "staging"},
			wantErr: "--choice cannot be combined with --choices or --text",
		},
		{
			name:    "Should reject a choice set together with a single choice",
			args:    []string{"--choice", "1", "--choices", "1,2"},
			wantErr: "--choice cannot be combined with --choices or --text",
		},
		{
			name:    "Should reject a zero choice",
			args:    []string{"--choice", "0"},
			wantErr: "--choice must be at least 1",
		},
		{
			name:    "Should reject a non-numeric choice set",
			args:    []string{"--choices", "1,x"},
			wantErr: "--choices values must be numbers",
		},
		{
			name:    "Should reject a zero in the choice set",
			args:    []string{"--choices", "0,2"},
			wantErr: "--choices values are one-based",
		},
		{
			name:    "Should reject blank text",
			args:    []string{"--text", "   "},
			wantErr: "--text cannot be blank",
		},
		{
			name:    "Should reject blank companion text with a choice set",
			args:    []string{"--choices", "1,2", "--text", "   "},
			wantErr: "--text cannot be blank",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			args := []string{"session", sessionClarifyCommandUse, "answer", "sess-1", "req-1"}
			args = append(args, tt.args...)
			_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, &stubClient{}), args...)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf(
					"executeRootCommand(session clarify answer) error = %v, want %q",
					err,
					tt.wantErr,
				)
			}
		})
	}
}

func TestSessionEventsFollowUsesSSE(t *testing.T) {
	t.Parallel()

	var (
		streamCalled bool
		querySeen    SessionEventQuery
	)

	deps := newWorkspaceTestDeps(t, &stubClient{
		streamSessionFn: func(_ context.Context, id string, query SessionEventQuery, _ string, handler SSEHandler) error {
			streamCalled = true
			querySeen = query
			return handler(SSEEvent{
				ID:    "5",
				Event: session.EventTypeSessionStopped,
				Data: mustJSON(t, SessionEventRecord{
					ID:        "evt-5",
					SessionID: id,
					Sequence:  5,
					TurnID:    "turn-1",
					Type:      session.EventTypeSessionStopped,
					AgentName: "coder",
					Timestamp: fixedTestNow,
				}),
			})
		},
		sessionEventsFn: func(context.Context, string, SessionEventQuery) ([]SessionEventRecord, error) {
			t.Fatal("SessionEvents should not be called when --follow is set")
			return nil, nil
		},
	})

	stdout, _, err := executeRootCommand(
		t,
		deps,
		"session",
		"events",
		"sess-1",
		"--type",
		"tool_call",
		"--follow",
		"-o",
		"json",
	)
	if err != nil {
		t.Fatalf("executeRootCommand() error = %v", err)
	}
	if !streamCalled {
		t.Fatal("StreamSessionEvents was not called")
	}
	if querySeen.Type != "tool_call" {
		t.Fatalf("querySeen.Type = %q, want %q", querySeen.Type, "tool_call")
	}

	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 1 {
		t.Fatalf("follow stdout lines = %d, want 1", len(lines))
	}
	var decoded SessionEventRecord
	if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
		t.Fatalf("json.Unmarshal(stream line) error = %v", err)
	}
	if decoded.Type != session.EventTypeSessionStopped {
		t.Fatalf("decoded.Type = %q, want %q", decoded.Type, session.EventTypeSessionStopped)
	}
}

func TestSessionEventsJSONLOutput(t *testing.T) {
	t.Run("Should render one persisted session event per JSONL line", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			sessionEventsFn: func(_ context.Context, id string, query SessionEventQuery) ([]SessionEventRecord, error) {
				if id != "sess-1" {
					t.Fatalf("SessionEvents() id = %q, want sess-1", id)
				}
				if query.Type != "agent_message" {
					t.Fatalf("SessionEvents() query.Type = %q, want agent_message", query.Type)
				}
				if query.Last != 2 || query.AfterSequence != 7 {
					t.Fatalf("SessionEvents() query = %#v, want last 2 after 7", query)
				}
				return []SessionEventRecord{
					{
						ID:        "evt-1",
						SessionID: id,
						Sequence:  1,
						Type:      "agent_message",
						Timestamp: fixedTestNow,
					},
					{
						ID:        "evt-2",
						SessionID: id,
						Sequence:  2,
						Type:      "done",
						Timestamp: fixedTestNow,
					},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"events",
			"sess-1",
			"--type",
			"agent_message",
			"--last",
			"2",
			"--after",
			"7",
			"-o",
			"jsonl",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session events jsonl) error = %v", err)
		}

		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 2 {
			t.Fatalf("jsonl line count = %d, want 2; output=%q", len(lines), stdout)
		}
		var decoded SessionEventRecord
		if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(first session event line) error = %v", err)
		}
		if decoded.ID != "evt-1" || decoded.Sequence != 1 {
			t.Fatalf("decoded first event = %#v, want evt-1 sequence 1", decoded)
		}
	})
}

func TestSessionHistoryUsesCursorFlags(t *testing.T) {
	t.Run("Should use cursor flags for session history", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			sessionHistoryFn: func(_ context.Context, id string, query SessionEventQuery) ([]TurnHistoryRecord, error) {
				if id != "sess-1" {
					t.Fatalf("SessionHistory() id = %q, want sess-1", id)
				}
				if query.Last != 3 || query.AfterSequence != 11 {
					t.Fatalf("SessionHistory() query = %#v, want last 3 after 11", query)
				}
				return []TurnHistoryRecord{
					{
						TurnID: "turn-1",
						Events: []SessionEventRecord{
							{
								ID:        "evt-12",
								SessionID: id,
								Sequence:  12,
								TurnID:    "turn-1",
								Type:      "agent_message",
								Timestamp: fixedTestNow,
							},
						},
					},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"history",
			"sess-1",
			"--last",
			"3",
			"--after",
			"11",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session history) error = %v", err)
		}
		var decoded []TurnHistoryRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session history) error = %v", err)
		}
		if len(decoded) != 1 || decoded[0].TurnID != "turn-1" {
			t.Fatalf("decoded history = %#v, want one turn", decoded)
		}
	})
}

func TestSessionPanelReadLanguage(t *testing.T) {
	t.Run(
		"Should render host facts from typed blocks and keep authored text and machine output intact",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			tree := &protocol.Panel{Blocks: []protocol.PanelBlock{
				{
					Type: "stage_track", Title: "Failed",
					Stages: []protocol.PanelStage{{Label: "active", Status: "running", Progress: new(0.125)}},
				},
				{
					Type:   "branch_graph",
					Branch: "running",
					Commits: []protocol.PanelCommit{
						{Title: "pending", Status: "landed", Files: new(1), Added: new(1234)},
					},
				},
				{
					Type: "text", Text: "Session unavailable",
					Attention: &protocol.PanelAttention{
						Pending: []protocol.PanelAttentionItem{
							{Text: "active", Choices: []string{"user", "agent"}},
						},
						UnavailableSessions: 2,
					},
				},
			}}
			wire := sessionpanel.TextFormat{}.Render(tree)
			value := sessionpanel.PanelReadResponse{Text: wire, Tree: tree}
			text := humanSessionPanelText(value)
			for _, want := range []string{
				"Failed\nactive · em execução",
				"Progresso: 12,5%", //nolint:misspell // pt-BR catalog text
				"running\npending · integrado",
				"1 arquivo · 1.234 adições", "Session unavailable\nactive\nOpções: user, agent", "2 sessões estão indisponíveis.",
			} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q in %q", want, text)
				}
			}
			if value.Text != wire || (sessionpanel.TextFormat{}).Render(tree) != wire ||
				!strings.Contains(wire, "Progress: 12.5%") || !strings.Contains(wire, "1 files · 1234 added") {
				t.Fatalf("panel wire text changed to %q", value.Text)
			}
		},
	)

	t.Run("Should print the command of a graph pair in the active language", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		text := humanSessionPanelText(
			sessionpanel.PanelReadResponse{Tree: &protocol.Panel{Blocks: []protocol.PanelBlock{{
				Type:  "graph",
				Nodes: []protocol.PanelNode{{ID: "api", Title: "api"}, {ID: "lead", Title: "lead"}},
				Edges: []protocol.PanelEdge{{From: "api", To: "lead", Weight: 1, Part: "talk:sw_1:api:lead"}},
			}}}},
		)
		if want := "api\nlead\napi – lead\nMais: --part 'talk:sw_1:api:lead'"; text != want {
			t.Fatalf("graph text = %q, want %q", text, want)
		}
	})

	t.Run("Should keep text supplied without a typed tree", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		value := sessionpanel.PanelReadResponse{Text: "Session unavailable"}
		if got := humanSessionPanelText(value); got != value.Text {
			t.Fatalf("plain text changed to %q", got)
		}
	})
}

func TestSessionPanelLanguage(t *testing.T) {
	t.Run("Should keep extension titles and translate the human health flag", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		panel := sessionpanel.PanelDescriptor{ID: "ext.ops.active", Title: "active", Extension: "ops", Healthy: true}
		if row := OutputHuman.sessionPanelRow(
			panel,
		); !slices.Equal(
			row,
			[]string{"ext.ops.active", "active", "ops", "sim"},
		) {
			t.Fatalf("localized panel = %q", row)
		}
		if row := OutputToon.sessionPanelRow(panel); row[3] != "true" {
			t.Fatalf("TOON panel = %q", row)
		}
	})

	t.Run("Should keep the structured panel error and localize only host templates", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const body = `{"error":{"code":"panel_not_found","message":"session active has no panel \"ext.ops.active\""}}`
		err := readAPIErrorBody(404, "404 Not Found", []byte(body))
		message, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(message, "panel_not_found: a sessão active não tem o painel \"ext.ops.active\"") ||
			!strings.Contains(err.Error(), "has no panel") {
			t.Fatalf("panel error = %q, %v", message, err)
		}
		failure := sessionpanel.PanelError{Code: "panel_failed", Message: "active"}
		if got := sessionPanelMessage(failure); got != failure.Message {
			t.Fatalf("extension diagnostic changed to %q", got)
		}
	})
}

func TestSessionCommandsLanguage(t *testing.T) {
	t.Run("Should translate builtins and preserve matching external descriptions and IDs", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		const description = "Create a new session in a worktree."
		bundle := sessionCommandsBundle(SessionCommandsRecord{Commands: []contract.SessionCommandPayload{
			{
				CanonicalToken: "/worktree", Description: description, Lane: cliBuiltinKey,
				Source: contract.SessionCommandSource{Kind: cliBuiltinKey, Scope: "session"},
			},
			{
				CanonicalToken: "/ops:review", Description: description, Lane: "skill",
				Source: contract.SessionCommandSource{Kind: "extension", ID: "active", Scope: "profile"},
			},
		}})
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"/worktree", "Crie uma sessão em uma worktree.", "/ops:review", description, "extensão:active", "perfil",
		} {
			if !strings.Contains(human, want) {
				t.Fatalf("missing %q in %s", want, human)
			}
		}
		toon, err := bundle.toon()
		if err != nil || strings.Count(toon, description) != 2 || !strings.Contains(toon, "extension:active") {
			t.Fatalf("TOON commands = %q, %v", toon, err)
		}
	})
}

func TestSessionCommandsRendersUnifiedCatalog(t *testing.T) {
	t.Parallel()
	t.Run("Should render the unified command catalog", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			listSessionCommandsFn: func(_ context.Context, id string) (SessionCommandsRecord, error) {
				if id != "sess-1" {
					t.Fatalf("ListSessionCommands() id = %q, want sess-1", id)
				}
				return SessionCommandsRecord{
					Revision: "revision-1",
					Commands: []contract.SessionCommandPayload{{
						ID: "skill:extension:ops:review", CanonicalToken: "/ops:review",
						DisplayName: "/review", Description: "Review carefully", Lane: "skill",
						Source: contract.SessionCommandSource{
							Kind: "extension", ID: "ops", Key: "ops", Scope: "workspace",
						},
						Placements: []string{"standalone", "inline"},
					}},
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "commands", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session commands) error = %v", err)
		}
		var decoded SessionCommandsRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session commands) error = %v", err)
		}
		if decoded.Revision != "revision-1" || len(decoded.Commands) != 1 ||
			decoded.Commands[0].CanonicalToken != "/ops:review" ||
			decoded.Commands[0].Source.Key != "ops" {
			t.Fatalf("decoded commands = %#v", decoded)
		}
	})
}

func TestSessionLifecycleLanguage(t *testing.T) {
	t.Run("Should localize elapsed time and retain wait state identifiers in TOON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := sessionWaitBundle(SessionWaitRecord{State: "idle", WaitedMS: 1500, SessionID: "running"})
		text, err := bundle.human()
		if err != nil || !strings.Contains(text, "ociosa") || !strings.Contains(text, "1,5s") ||
			!strings.Contains(text, "running") {
			t.Fatalf("session wait output = %q, %v", text, err)
		}
		if toon, err := bundle.toon(); err != nil || !strings.Contains(toon, "idle") ||
			!strings.Contains(toon, "1500") {
			t.Fatalf("session wait TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should retain both wait errors and accepted values in localized diagnostics", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := normalizeSessionWaitUntil([]string{"sleeping"})
		if !errors.Is(err, session.ErrWaitValidation) || !errors.Is(err, session.ErrWaitStateInvalid) {
			t.Fatalf("wait state error = %v", err)
		}
		text, ok := renderHumanExecutionError(withCommandExitCode(sessionWaitExitInvalid, err))
		if !ok || !strings.Contains(text, "estado de sessão desconhecido") ||
			!strings.Contains(text, "sleeping") || !strings.Contains(text, "waiting-for-input") {
			t.Fatalf("invalid state diagnostic = %q", text)
		}
	})
}

func TestSessionWaitReturnsMatchingState(t *testing.T) {
	t.Parallel()
	t.Run("Should pass normalized predicates and render the reached state", func(t *testing.T) {
		t.Parallel()

		var captured SessionWaitRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{
					ID:              "sess-1",
					AgentName:       "coder",
					WorkspaceID:     "ws-1",
					WorkspacePath:   "/workspace/project",
					State:           session.StateActive,
					TranscriptEpoch: 8,
					CreatedAt:       fixedTestNow,
					UpdatedAt:       fixedTestNow,
				}, nil
			},
			waitSessionFn: func(
				_ context.Context,
				workspaceID string,
				sessionID string,
				request SessionWaitRequest,
			) (SessionWaitRecord, error) {
				if workspaceID != "ws-1" || sessionID != "sess-1" {
					t.Fatalf("WaitSession() scope = %q/%q, want ws-1/sess-1", workspaceID, sessionID)
				}
				captured = request
				return SessionWaitRecord{
					SessionID: sessionID,
					Outcome:   "state-reached",
					State:     "idle",
					WaitedMS:  38_000,
					Until:     []string{"waiting-for-input", "idle"},
					Revision:  11,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"wait",
			"sess-1",
			"--until",
			"waiting-for-input,idle,idle",
			"--timeout",
			"120s",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if captured.TimeoutMS != 120_000 || captured.Epoch != 8 || len(captured.Until) != 2 ||
			captured.Until[0] != "waiting-for-input" || captured.Until[1] != "idle" {
			t.Fatalf("WaitSession() request = %#v, want normalized flags and epoch pin", captured)
		}
		var decoded SessionWaitRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Outcome != "state-reached" || decoded.State != "idle" || decoded.WaitedMS != 38_000 ||
			decoded.Revision != 11 {
			t.Fatalf("decoded wait = %#v, want reached idle with revision fence", decoded)
		}
	})
}

func TestSessionWaitReturnsTimeoutExitAndPayload(t *testing.T) {
	t.Parallel()
	t.Run("Should return exit 75 with a structured timeout outcome", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{
					ID:            "sess-1",
					AgentName:     "coder",
					WorkspaceID:   "ws-1",
					WorkspacePath: "/workspace/project",
					State:         session.StateActive,
					CreatedAt:     fixedTestNow,
					UpdatedAt:     fixedTestNow,
				}, nil
			},
			waitSessionFn: func(
				_ context.Context,
				_ string,
				sessionID string,
				request SessionWaitRequest,
			) (SessionWaitRecord, error) {
				return SessionWaitRecord{
					SessionID: sessionID,
					Outcome:   "timeout",
					WaitedMS:  request.TimeoutMS,
					Until:     request.Until,
					ResumeID:  "wait-1",
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"wait",
			"sess-1",
			"--until",
			"idle",
			"--timeout",
			"5s",
			"-o",
			"json",
		)
		if err == nil || cliExitCodeForError(err) != 75 {
			t.Fatalf("session wait timeout error = %v, exit = %d, want 75", err, cliExitCodeForError(err))
		}
		var decoded SessionWaitRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Outcome != "timeout" || decoded.WaitedMS != 5_000 || decoded.ResumeID != "wait-1" ||
			len(decoded.Until) != 1 || decoded.Until[0] != "idle" {
			t.Fatalf("decoded wait timeout = %#v, want explicit timeout outcome", decoded)
		}
	})
}

func TestSessionWaitUnboundedResumesGaplesslyAndRecoversExpiredRegistration(t *testing.T) {
	t.Parallel()
	t.Run("Should resume gaplessly and replace an expired registration", func(t *testing.T) {
		t.Parallel()

		calls := 0
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{ID: "sess-1", WorkspaceID: "ws-1", TranscriptEpoch: 4}, nil
			},
			waitSessionFn: func(
				_ context.Context,
				_ string,
				sessionID string,
				request SessionWaitRequest,
			) (SessionWaitRecord, error) {
				calls++
				switch calls {
				case 1:
					if request.ResumeID != "" || request.TimeoutMS != 300_000 {
						t.Fatalf("first wait request = %#v, want fresh bounded wait", request)
					}
					return SessionWaitRecord{
						SessionID: sessionID, Outcome: "timeout", WaitedMS: 300_000, ResumeID: "wait-1",
					}, nil
				case 2:
					if request.ResumeID != "wait-1" {
						t.Fatalf("second wait resume_id = %q, want wait-1", request.ResumeID)
					}
					return SessionWaitRecord{}, &daemonAPIError{
						statusCode: http.StatusGone,
						status:     http.StatusText(http.StatusGone),
						payload:    contract.ErrorPayload{Error: "wait expired", Code: "wait_expired"},
					}
				case 3:
					if request.ResumeID != "" {
						t.Fatalf("third wait resume_id = %q, want fresh registration", request.ResumeID)
					}
					return SessionWaitRecord{
						SessionID: sessionID, Outcome: "state-reached", State: "idle", WaitedMS: 1_000,
					}, nil
				default:
					t.Fatalf("WaitSession() calls = %d, want 3", calls)
					return SessionWaitRecord{}, nil
				}
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"wait",
			"sess-1",
			"--unbounded",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if calls != 3 {
			t.Fatalf("WaitSession() calls = %d, want 3", calls)
		}
		var decoded SessionWaitRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.Outcome != "state-reached" || decoded.State != "idle" || decoded.WaitedMS != 301_000 {
			t.Fatalf("decoded unbounded wait = %#v, want accumulated state outcome", decoded)
		}
	})
}

func TestSessionWaitRejectsUnknownStateBeforeCallingDaemon(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an unknown state before contacting the daemon", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				t.Fatal("GetSession() called for invalid wait state")
				return SessionRecord{}, nil
			},
			waitSessionFn: func(context.Context, string, string, SessionWaitRequest) (SessionWaitRecord, error) {
				t.Fatal("WaitSession() called for invalid wait state")
				return SessionWaitRecord{}, nil
			},
		})

		_, _, err := executeRootCommand(t, deps, "session", "wait", "sess-1", "--until", "sleeping")
		if err == nil || cliExitCodeForError(err) != 65 || !strings.Contains(err.Error(), "unknown session state") {
			t.Fatalf("invalid wait error = %v, exit = %d, want vocabulary error/65", err, cliExitCodeForError(err))
		}
	})
}

// Invariant: stopping a session preserves the selected profile through the
// mutation and follow-up read. The canonical CLI session command suite owns
// this lifecycle boundary.
func TestSessionStopFetchesUpdatedSession(t *testing.T) {
	t.Parallel()

	t.Run("Should fetch the updated session through the selected profile", func(t *testing.T) {
		t.Parallel()

		var stoppedID string

		client := &profileTestDaemonClient{
			DaemonClient: withWorkspaceResolution(&stubClient{
				stopSessionFn: func(ctx context.Context, id string, wait, includeChildren bool, _ contract.SessionProcessPolicy) (SessionStopRecord, error) {
					if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "research" {
						t.Fatalf("StopSession() profile query = %q, want research", got)
					}
					if wait || includeChildren {
						t.Fatal("default stop must accept asynchronously")
					}
					stoppedID = id
					return SessionStopRecord{SessionID: id, State: session.StateStopping, Status: "stopping"}, nil
				},
				getSessionFn: func(ctx context.Context, id string) (SessionRecord, error) {
					if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "research" {
						t.Fatalf("GetSession() profile query = %q, want research", got)
					}
					return SessionRecord{
						ID:            id,
						AgentName:     "coder",
						WorkspaceID:   "ws-1",
						WorkspacePath: "/workspace/project",
						State:         session.StateStopped,
						CreatedAt:     fixedTestNow,
						UpdatedAt:     fixedTestNow,
					}, nil
				},
			}),
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "research", State: "active"},
			}},
		}
		deps := newWorkspaceTestDeps(t, client)

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"--profile",
			"research",
			"session",
			"stop",
			"sess-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if stoppedID != "sess-1" {
			t.Fatalf("StopSession() id = %q, want %q", stoppedID, "sess-1")
		}

		var decoded SessionRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.State != session.StateStopped {
			t.Fatalf("decoded.State = %q, want %q", decoded.State, session.StateStopped)
		}
	})
	t.Run("Should return the waited stop outcome without replacing it with a later session read", func(t *testing.T) {
		t.Parallel()
		for _, verified := range []bool{false, true} {
			t.Run(fmt.Sprintf("Should preserve verified %t", verified), func(t *testing.T) {
				t.Parallel()
				want := SessionStopRecord{SessionID: "sess-1", Status: "stopping", State: session.StateStopping,
					Escalated: true, Phase: session.StopPhaseKilled, StopCause: "user_requested", StoppedAfter: "4.2s",
					Attention: "stop_verification_failed"}
				if verified {
					want.Verified, want.State, want.Status, want.Attention = true, session.StateStopped, "stopped", ""
				}
				client := withWorkspaceResolution(&stubClient{
					stopSessionFn: func(_ context.Context, id string, wait, includeChildren bool, _ contract.SessionProcessPolicy) (SessionStopRecord, error) {
						if id != "sess-1" || !wait || !includeChildren {
							t.Fatalf("stop request = %s, wait=%t", id, wait)
						}
						return want, nil
					},
				})
				stdout, _, err := executeRootCommand(
					t,
					newWorkspaceTestDeps(t, client),
					"session",
					"stop",
					"sess-1",
					"--include-children",
					"--wait",
					"-o",
					"json",
				)
				if err != nil {
					t.Fatal(err)
				}
				var got SessionStopRecord
				if err := json.Unmarshal([]byte(stdout), &got); err != nil {
					t.Fatal(err)
				}
				if got != want {
					t.Fatalf("stop result = %#v, want %#v", got, want)
				}
			})
		}
	})
}

func TestSessionRemoveDeletesSession(t *testing.T) {
	t.Parallel()

	t.Run("Should delete session and return session record", func(t *testing.T) {
		t.Parallel()

		var deletedID string

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
				return SessionRecord{
					ID:            id,
					AgentName:     "coder",
					WorkspaceID:   "ws-1",
					WorkspacePath: "/workspace/project",
					State:         session.StateStopped,
					CreatedAt:     fixedTestNow,
					UpdatedAt:     fixedTestNow,
				}, nil
			},
			deleteSessionFn: func(_ context.Context, id string, _ bool, _ contract.SessionProcessPolicy) error {
				deletedID = id
				return nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "session", "remove", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if deletedID != "sess-1" {
			t.Fatalf("DeleteSession() id = %q, want %q", deletedID, "sess-1")
		}

		var decoded SessionRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.ID != "sess-1" {
			t.Fatalf("decoded.ID = %q, want %q", decoded.ID, "sess-1")
		}
	})
}

func TestSessionStatusReturnsHealthStatus(t *testing.T) {
	t.Parallel()

	t.Run("Should expose unverified stop attention in every output format", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionStatusFn: func(context.Context, string) (SessionStatusRecord, error) {
				return SessionStatusRecord{
					SessionID: "sess-1", Badge: session.BadgeNeedsAttention,
					Verified: new(false), Escalated: new(true), Attention: session.StopVerificationFailedCode,
				}, nil
			},
		})
		for _, format := range []string{"json", "human", "toon"} {
			output, _, err := executeRootCommand(t, deps, "session", "status", "sess-1", "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output, session.StopVerificationFailedCode) {
				t.Fatalf("%s omitted stop attention: %s", format, output)
			}
			if format == "json" {
				var result SessionStatusRecord
				if err := json.Unmarshal([]byte(output), &result); err != nil {
					t.Fatal(err)
				}
				if result.Verified == nil || *result.Verified || result.Escalated == nil || !*result.Escalated {
					t.Fatalf("unverified status = %#v", result)
				}
			}
		}
	})

	deps := newWorkspaceTestDeps(t, &stubClient{
		getSessionStatusFn: func(_ context.Context, id string) (SessionStatusRecord, error) {
			if id != "sess-1" {
				t.Fatalf("GetSessionStatus() id = %q, want sess-1", id)
			}
			return SessionStatusRecord{
				SessionID:       id,
				AgentName:       "coder",
				WorkspaceID:     "ws-1",
				State:           "idle",
				Badge:           session.BadgeWaitingForInput,
				Health:          "healthy",
				Attachable:      true,
				EligibleForWake: true,
				UpdatedAt:       fixedTestNow,
			}, nil
		},
	})

	stdout, _, err := executeRootCommand(t, deps, "session", "status", "sess-1", "-o", "json")
	if err != nil {
		t.Fatalf("executeRootCommand() error = %v", err)
	}

	var decoded SessionStatusRecord
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if decoded.SessionID != "sess-1" || decoded.State != "idle" ||
		decoded.Badge != session.BadgeWaitingForInput || !decoded.EligibleForWake {
		t.Fatalf("decoded = %#v, want sess-1 eligible idle health", decoded)
	}

	human, _, err := executeRootCommand(t, deps, "session", "status", "sess-1")
	if err != nil {
		t.Fatalf("executeRootCommand(human) error = %v", err)
	}
	if !strings.Contains(human, string(session.BadgeWaitingForInput)) {
		t.Fatalf("human status = %q, want badge %q", human, session.BadgeWaitingForInput)
	}
}

func TestSessionUsageLanguage(t *testing.T) {
	t.Run("Should preserve cost precision and currency while localizing token counts", func(t *testing.T) {
		record := SessionUsageRecord{
			TotalCost: new(0.000123), CostCurrency: "USD", CostStatus: "estimated", TotalTokens: new(int64(12345)),
			Context: contract.SessionContextPayload{
				State: contract.SessionContextStateReported, Used: new(int64(1250)), Size: new(int64(5000)),
				Injected: &contract.SessionContextInjectedPayload{Rows: []contract.SessionContextRowPayload{{
					Key: "attachment", Name: "active", Kind: "binary", Bytes: 1234, DeliveredTurnID: "turn-x",
				}}},
			},
		}
		t.Setenv("COMPOZY_LANG", "")
		bundle := sessionUsageBundle(record)
		before, err := bundle.toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		text, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"USD 0,000123 (estimativa)", "12.345", "1.250 / 5.000", "1.234 B", "active"} {
			if !strings.Contains(text, want) {
				t.Fatalf("session usage = %q, want %q", text, want)
			}
		}
		if got, err := bundle.toon(); err != nil || got != before {
			t.Fatalf("TOON usage = %q, %v, want %q", got, err, before)
		}
	})
}

func TestSessionUsageCommandPreservesCostProvenance(t *testing.T) {
	t.Parallel()
	t.Run("Should render reported context cache totals and byte-only attribution", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC)
		value := SessionUsageRecord{
			CacheReadTokens:  new(int64(4)),
			CacheWriteTokens: new(int64(5)),
			Context: contract.SessionContextPayload{
				State:          contract.SessionContextStateReported,
				Used:           new(int64(80)),
				Size:           new(int64(100)),
				Ratio:          new(0.8),
				SizeSource:     "agent",
				Sequence:       new(int64(10)),
				ReportedTurnID: "A",
				ReportedAt:     &at,
				Stale:          new(false),
				Injected: &contract.SessionContextInjectedPayload{
					Estimate: "bytes_div_4",
					Tokens:   20,
					Rows: []contract.SessionContextRowPayload{
						{
							Key:             "skills",
							Label:           "Skills catalog",
							OwnerKind:       "full",
							Kind:            "text",
							Tokens:          new(int64(20)),
							DeliveredTurnID: "A",
							LastSeenTurnID:  "B",
							Unchanged:       true,
						},
						{Key: "attachment", Kind: "binary", Name: "screenshot.png", Bytes: 1024, DeliveredTurnID: "A"},
						{Key: "memory", OwnerKind: "startup_opaque", DeliveredTurnID: "A"},
					},
				},
			},
		}
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				getSessionUsageFn: func(context.Context, string) (SessionUsageRecord, error) { return value, nil },
			},
		)
		stdout, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Cache Read", "Cache Write", "Context", "Skills catalog", "80 / 100 (80%)", "≈ 20", "unchanged since A (last seen B)", "1024 B", "screenshot.png", "binary, no estimate", "included in the startup prompt"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing %q in %s", want, stdout)
			}
		}
		stdout, _, err = executeRootCommand(t, deps, "session", "usage", "sess-1", "-o", "toon")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"cache_read_tokens", "cache_write_tokens", "context_state", "context_sequence", "context_reported_turn_id", "injected_tokens", "injected_stale", "context_reported_at", "2026-09-11T10:00:00Z", "context_rows[3]", "Skills catalog", "screenshot.png", "startup_opaque", "bytes_div_4"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing TOON field %q in %s", want, stdout)
			}
		}
	})
	t.Run("Should omit unknown context and expose unavailable reads", func(t *testing.T) {
		t.Parallel()
		for _, state := range []contract.SessionContextState{contract.SessionContextStateUnknown, contract.SessionContextStateUnavailable} {
			value := SessionUsageRecord{Context: contract.SessionContextPayload{State: state}}
			text, err := sessionUsageBundle(value).human()
			if err != nil {
				t.Fatal(err)
			}
			if state == contract.SessionContextStateUnknown && strings.Contains(text, "Context") {
				t.Fatalf("unknown context fabricated a section: %s", text)
			}
			if state == contract.SessionContextStateUnavailable &&
				(!strings.Contains(text, "Context") || !strings.Contains(text, "unavailable")) {
				t.Fatalf("missing unavailable state: %s", text)
			}
		}
	})
	t.Run("Should expose the compaction cause of unknown context without inventing occupancy", func(t *testing.T) {
		t.Parallel()
		value := SessionUsageRecord{Context: contract.SessionContextPayload{
			State:     contract.SessionContextStateUnknown,
			ClearedBy: &contract.SessionContextClearedByPayload{CompactionID: "c1", Sequence: 40},
		}}
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionUsageFn: func(context.Context, string) (SessionUsageRecord, error) { return value, nil },
		})
		for _, format := range []string{"human", "toon", "json"} {
			output, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1", "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output, "c1") || !strings.Contains(output, "40") ||
				!strings.Contains(output, "unknown") {
				t.Fatalf("%s omitted the compaction boundary: %s", format, output)
			}
			if format == "human" && strings.Contains(output, "Used") {
				t.Fatalf("unknown context invented occupancy: %s", output)
			}
			if format == "json" {
				var got SessionUsageRecord
				if err := json.Unmarshal([]byte(output), &got); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, value) {
					t.Fatalf("unknown context JSON = %s", output)
				}
			}
		}
	})
	t.Run("Should route turns and preserve the JSON union with ordered compaction markers", func(t *testing.T) {
		t.Parallel()
		at := time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC)
		value := contract.SessionUsageTurnsResponse{Turns: []contract.SessionUsageTurnPayload{
			{
				TurnID:   "A",
				Sequence: 9,
				Usage: &contract.TokenUsagePayload{
					ContextUsed: new(int64(80)),
					ContextSize: new(int64(100)),
					Timestamp:   at,
				},
			},
			{
				TurnID:   "C",
				Sequence: 58,
				Injected: &contract.SessionTurnInjectedPayload{
					Tokens: 8,
					SentAt: at,
					Spans:  []contract.SessionContextSpanPayload{{Key: "skills", Unchanged: true}},
				},
			},
			{TurnID: "D", Sequence: 77, Usage: &contract.TokenUsagePayload{InputTokens: new(int64(10)), Timestamp: at}},
		}, Compactions: []contract.SessionCompactionPayload{{TurnID: "B", Sequence: 40, At: at, CompactionID: "c1", Trigger: "agent", Status: "completed", ContextUsed: new(int64(85)), ContextSize: new(int64(100))}}}
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				getSessionUsageTurnsFn: func(_ context.Context, id string) (contract.SessionUsageTurnsResponse, error) {
					if id != "sess-1" {
						t.Fatalf("turns id=%s", id)
					}
					return value, nil
				},
			},
		)
		stdout, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1", "--turns", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got contract.SessionUsageTurnsResponse
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, value) {
			t.Fatalf("turns JSON=%s", stdout)
		}
		stdout, _, err = executeRootCommand(t, deps, "session", "usage", "sess-1", "--turns")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"80 / 100", "Agent compaction · c1 · agent · completed · 85 / 100", "≈ 8 (unchanged)", "CACHE R", "CACHE W"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing turns %q in %s", want, stdout)
			}
		}
		stdout, _, err = executeRootCommand(t, deps, "session", "usage", "sess-1", "--turns", "-o", "toon")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"session_usage_turns[3]{turn_id,sequence}", "usage[2]", "deliveries[1]", "spans[1]",
			"compactions[1]{turn_id,sequence,at,compaction_id,trigger,status,context_used,context_size,context_after_used,context_after_size,context_after_sequence}",
			"B,40,2026-09-11T10:00:00Z,c1,agent,completed,85,100",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing structured TOON %q in %s", want, stdout)
			}
		}
		rows := sessionUsageTurnRows(value)
		if len(rows) != 4 || rows[0][0] != "A" || rows[1][0] != "B" || rows[2][0] != "C" || rows[3][0] != "D" {
			t.Fatalf("turn/marker order=%#v", rows)
		}
		if strings.Contains(rows[1][3], "→") {
			t.Fatalf("marker without after observation invented a transition: %s", rows[1][3])
		}
		for _, size := range []*int64{nil, new(int64(100))} {
			value.Compactions[0].ContextAfter = &contract.SessionCompactionContextAfterPayload{
				Used: 0, Size: size, Sequence: 41,
			}
			rows = sessionUsageTurnRows(value)
			want := "85 / 100 → 0"
			if size != nil {
				want += " / 100"
			}
			if !strings.Contains(rows[1][3], want) {
				t.Fatalf("known after occupancy = %s, want %s", rows[1][3], want)
			}
			output, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1", "--turns", "-o", "json")
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(output), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, value) {
				t.Fatalf("marker after JSON = %s", output)
			}
			toon, err := sessionUsageTurnsToon(value)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(toon, ",85,100,0,"+toonValue(formatInt64Ptr(size))+",41") {
				t.Fatalf("missing explicit after occupancy in TOON: %s", toon)
			}
		}
	})

	t.Run("Should return the exact estimated usage contract as JSON", func(t *testing.T) {
		t.Parallel()

		input := int64(128_400)
		output := int64(24_900)
		total := input + output
		amount := 0.7587
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionUsageFn: func(_ context.Context, id string) (SessionUsageRecord, error) {
				if id != "sess-1" {
					t.Fatalf("GetSessionUsage() id = %q, want sess-1", id)
				}
				return SessionUsageRecord{
					InputTokens:  &input,
					OutputTokens: &output,
					TotalTokens:  &total,
					TotalCost:    &amount,
					CostCurrency: "USD",
					CostStatus:   "estimated",
					CostSource:   "catalog_config",
					TurnCount:    1,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		var decoded SessionUsageRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if decoded.TotalCost == nil || *decoded.TotalCost != amount || decoded.CostCurrency != "USD" ||
			decoded.CostStatus != "estimated" || decoded.CostSource != "catalog_config" {
			t.Fatalf("decoded usage = %#v, want estimated/catalog_config USD %.4f", decoded, amount)
		}
	})

	t.Run("Should render included usage without a monetary amount", func(t *testing.T) {
		t.Parallel()

		total := int64(42)
		contradictoryAmount := 99.0
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionUsageFn: func(context.Context, string) (SessionUsageRecord, error) {
				return SessionUsageRecord{
					TotalTokens:  &total,
					TotalCost:    &contradictoryAmount,
					CostCurrency: "USD",
					CostStatus:   "included",
					CostSource:   "none",
					TurnCount:    1,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if !strings.Contains(stdout, "Included") || strings.Contains(stdout, "USD 99") {
			t.Fatalf("session usage output = %q, want Included without monetary amount", stdout)
		}
	})

	t.Run("Should suppress an amount without authoritative status", func(t *testing.T) {
		t.Parallel()

		amount := 18.42
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionUsageFn: func(context.Context, string) (SessionUsageRecord, error) {
				return SessionUsageRecord{TotalCost: &amount, CostCurrency: "USD"}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "session", "usage", "sess-1")
		if err != nil {
			t.Fatalf("executeRootCommand() error = %v", err)
		}
		if strings.Contains(stdout, "USD 18.42") {
			t.Fatalf("session usage output = %q, want no amount without cost status", stdout)
		}
	})
}

func TestSessionResumeReturnsSessionRecord(t *testing.T) {
	t.Parallel()

	deps := newWorkspaceTestDeps(t, &stubClient{
		resumeSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
			return SessionRecord{
				ID:            id,
				AgentName:     "coder",
				WorkspaceID:   "ws-1",
				WorkspacePath: "/workspace/project",
				State:         session.StateActive,
				CreatedAt:     fixedTestNow,
				UpdatedAt:     fixedTestNow,
			}, nil
		},
	})

	stdout, _, err := executeRootCommand(t, deps, "session", "resume", "sess-1", "-o", "json")
	if err != nil {
		t.Fatalf("executeRootCommand() error = %v", err)
	}

	var decoded SessionRecord
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if decoded.ID != "sess-1" || decoded.State != session.StateActive {
		t.Fatalf("decoded = %#v, want sess-1 active", decoded)
	}
}

func TestSessionAttachmentLanguage(t *testing.T) {
	t.Run("Should keep the attachment name and machine dimensions intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := sessionAttachmentBundle(SessionAttachmentRecord{
			Name: "active", Kind: contract.PromptAttachmentKindImage, Bytes: 1536, Width: 1280, Height: 1024,
			CreatedAt: fixedTestNow,
		})
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"active", "imagem", "1.536", "1.280", "1.024", fixedTestNow.UTC().Format("02/01/2006")} {
			if !strings.Contains(human, want) {
				t.Fatalf("missing %q in attachment %q", want, human)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "image") || !strings.Contains(toon, "1280") ||
			!strings.Contains(toon, formatTime(fixedTestNow)) {
			t.Fatalf("TOON attachment = %q, %v", toon, err)
		}
	})

	t.Run("Should retain the read and close causes in a localized upload error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		cause := errors.New("failed")
		joined := errors.Join(
			wrapSessionAttachmentReadError("file", cause),
			wrapSessionAttachmentFileCloseError("file", io.EOF),
		)
		err := cleanupSessionAttachmentUpload("file", nil, joined, nil)
		message, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(message, "ler o anexo \"file\" da sessão: failed") ||
			!strings.Contains(message, "fechar o anexo \"file\" da sessão: EOF") ||
			!strings.Contains(
				err.Error(),
				"read session attachment",
			) || !errors.Is(err, cause) || !errors.Is(err, io.EOF) {
			t.Fatalf("upload error = %q, %v", message, err)
		}
	})
}

func TestSessionAttachmentsUploadRendersAttachmentPayload(t *testing.T) {
	t.Parallel()

	t.Run("Should print the direct attachment payload and forward arguments", func(t *testing.T) {
		t.Parallel()

		filePath := filepath.Join(t.TempDir(), "frame.png")
		if err := os.WriteFile(filePath, []byte("attachment"), 0o600); err != nil {
			t.Fatalf("os.WriteFile() error = %v", err)
		}
		var (
			gotSessionID string
			gotFilePath  string
		)
		deps := newWorkspaceTestDeps(t, &stubClient{
			uploadSessionAttachmentFn: func(_ context.Context, sessionID string, path string) (SessionAttachmentRecord, error) {
				gotSessionID = sessionID
				gotFilePath = path
				return SessionAttachmentRecord{
					ID:        "att-1",
					Name:      "frame.png",
					MIMEType:  "image/png",
					Bytes:     10,
					SHA256:    "sha256:abc",
					Kind:      contract.PromptAttachmentKindImage,
					Width:     4,
					Height:    3,
					CreatedAt: fixedTestNow,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "attachments", "upload", "sess-1", filePath, "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session attachments upload) error = %v", err)
		}
		if gotSessionID != "sess-1" || gotFilePath != filePath {
			t.Fatalf(
				"UploadSessionAttachment() = (%q, %q), want (%q, %q)",
				gotSessionID,
				gotFilePath,
				"sess-1",
				filePath,
			)
		}

		var decoded SessionAttachmentRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session attachment) error = %v", err)
		}
		if decoded.ID != "att-1" || decoded.Name != "frame.png" || decoded.MIMEType != "image/png" {
			t.Fatalf("decoded = %#v, want direct attachment payload", decoded)
		}
	})
}

func TestSessionResumeLatestUsesBoundedPage(t *testing.T) {
	t.Parallel()

	var seenQuery SessionListQuery
	deps := newWorkspaceTestDeps(t, &stubClient{
		listSessionPageFn: func(_ context.Context, query SessionListQuery) (SessionListPage, error) {
			seenQuery = query
			return SessionListPage{
				Sessions: []SessionRecord{{ID: "sess-latest", State: session.StateActive}},
				Page:     contract.CountedCursorPagePayload{Total: 4, Limit: 1},
			}, nil
		},
		resumeSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
			if id != "sess-latest" {
				t.Fatalf("ResumeSession() id = %q, want sess-latest", id)
			}
			return SessionRecord{ID: id, State: session.StateActive}, nil
		},
	})
	if _, _, err := executeRootCommand(
		t,
		deps,
		"session",
		"resume",
		"--latest",
		"--workspace",
		"ws-alpha",
		"-o",
		"json",
	); err != nil {
		t.Fatalf("executeRootCommand(session resume --latest) error = %v", err)
	}
	if seenQuery.Workspace != "ws-alpha" || !seenQuery.Resumable ||
		seenQuery.Sort != session.ListSortLastActivity || seenQuery.Limit != 1 {
		t.Fatalf("latest query = %#v, want one resumable last-activity page", seenQuery)
	}
}

func TestSessionPromptRendersReturnedEvents(t *testing.T) {
	t.Parallel()

	var (
		promptID  string
		promptMsg string
	)

	deps := newWorkspaceTestDeps(t, &stubClient{
		sendSessionPromptFn: func(_ context.Context, id string, request SessionPromptRequest) (SessionPromptRecord, error) {
			promptID = id
			promptMsg = request.Message
			return SessionPromptRecord{Events: []AgentEventRecord{{
				SessionID: id,
				TurnID:    "turn-1",
				Type:      acp.EventTypeAgentMessage,
				Timestamp: fixedTestNow,
				Text:      "hello back",
			}}}, nil
		},
	})

	stdout, _, err := executeRootCommand(t, deps, "session", "prompt", "sess-1", "hello", "-o", "json")
	if err != nil {
		t.Fatalf("executeRootCommand() error = %v", err)
	}
	if promptID != "sess-1" || promptMsg != "hello" {
		t.Fatalf("PromptSession() = (%q, %q), want (%q, %q)", promptID, promptMsg, "sess-1", "hello")
	}

	var decoded []AgentEventRecord
	if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if len(decoded) != 1 || decoded[0].Text != "hello back" {
		t.Fatalf("decoded = %#v, want one agent event", decoded)
	}
}

func TestSessionGoalLanguage(t *testing.T) {
	t.Run("Should localize Goal results from commands and prompts without modifying the objective", func(t *testing.T) {
		result := contract.GoalCommandResult{
			Outcome: contract.GoalOutcomePaused, ReasonCode: new(contract.GoalReasonWaitTimeout),
			Snapshot: &contract.GoalSnapshot{Status: "paused", Objective: "started", TurnsUsed: 2, TurnLimit: 1200},
		}
		for _, bundle := range []outputBundle{sessionGoalBundle(result), goalCommandBundle(SessionPromptResultRecord{}, result)} {
			t.Setenv("COMPOZY_LANG", "")
			before, err := bundle.toon()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			text, err := bundle.human()
			if err != nil || !strings.Contains(text, "pausada") || !strings.Contains(text, "started") ||
				!strings.Contains(text, "tempo de espera esgotado") || !strings.Contains(text, "2/1.200") {
				t.Fatalf("Goal output = %q, %v", text, err)
			}
			if got, err := bundle.toon(); err != nil || got != before {
				t.Fatalf("Goal TOON = %q, %v, want %q", got, err, before)
			}
		}
	})
}

func TestSessionPromptRendersStructuredGoalResult(t *testing.T) {
	t.Parallel()

	result := contract.GoalCommandResult{
		Outcome: contract.GoalOutcomeStatus,
		Snapshot: &contract.GoalSnapshot{
			RunID: "run-goal", NodeID: "goal", Objective: "ship safely",
			OriginSessionID: "sess-1", BoundSessionID: "sess-1",
			Status: "active", RunStatus: contract.LoopRunStatusRunning,
			TurnsUsed: 1, TurnLimit: 4, Live: true, ContractSummary: "objective satisfied",
			Context: contract.GoalContextSnapshot{State: contract.GoalContextUnknown, NudgeRatio: 0.8},
		},
	}

	t.Run("Should render a flat structured Goal status result", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(
				_ context.Context,
				id string,
				request SessionPromptRequest,
			) (SessionPromptRecord, error) {
				if id != "sess-1" || request.Message != "/goal status" {
					t.Fatalf("SendSessionPrompt() = %q/%q", id, request.Message)
				}
				return SessionPromptRecord{
					Prompt: SessionPromptResultRecord{
						MessageID: "msg-goal-status", IdempotencyKey: "idem-goal-status",
					},
					Goal: &result,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "prompt", "sess-1", "/goal status", "-o", "json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt Goal json) error = %v", err)
		}
		var decoded contract.GoalCommandResult
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(Goal command result) error = %v", err)
		}
		if decoded.Outcome != contract.GoalOutcomeStatus || decoded.Snapshot == nil ||
			decoded.Snapshot.RunID != "run-goal" {
			t.Fatalf("Goal command result = %#v", decoded)
		}
		var wrapped map[string]json.RawMessage
		if err := json.Unmarshal([]byte(stdout), &wrapped); err != nil {
			t.Fatalf("json.Unmarshal(Goal command object) error = %v", err)
		}
		if _, nested := wrapped["goal"]; nested {
			t.Fatalf("Goal command JSON was nested: %s", stdout)
		}
		if string(wrapped["message_id"]) != `"msg-goal-status"` ||
			string(wrapped["idempotency_key"]) != `"idem-goal-status"` {
			t.Fatalf("Goal command JSON identity = %s", stdout)
		}
	})

	t.Run("Should render durable Goal identities in human and TOON formats", func(t *testing.T) {
		t.Parallel()

		for _, tt := range []struct {
			name     string
			format   string
			wantKeys []string
		}{
			{
				name:     "Should render identities in human output",
				format:   "human",
				wantKeys: []string{"Message ID", "Idempotency Key", "msg-goal-status", "idem-goal-status"},
			},
			{
				name:     "Should render identities in TOON output",
				format:   "toon",
				wantKeys: []string{"message_id", "idempotency_key", "msg-goal-status", "idem-goal-status"},
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				deps := newWorkspaceTestDeps(t, &stubClient{
					sendSessionPromptFn: func(
						context.Context,
						string,
						SessionPromptRequest,
					) (SessionPromptRecord, error) {
						return SessionPromptRecord{
							Prompt: SessionPromptResultRecord{
								MessageID: "msg-goal-status", IdempotencyKey: "idem-goal-status",
							},
							Goal: &result,
						}, nil
					},
				})
				stdout, _, err := executeRootCommand(
					t,
					deps,
					"session", "prompt", "sess-1", "/goal status", "-o", tt.format,
				)
				if err != nil {
					t.Fatalf("executeRootCommand(session prompt Goal %s) error = %v", tt.format, err)
				}
				for _, want := range tt.wantKeys {
					if !strings.Contains(stdout, want) {
						t.Fatalf("Goal command %s = %q, want %q", tt.format, stdout, want)
					}
				}
			})
		}
	})

	t.Run("Should surface Goal conflicts in structured formats", func(t *testing.T) {
		t.Parallel()

		for _, format := range []string{"json", "jsonl"} {
			t.Run("Should render the conflict as "+format, func(t *testing.T) {
				t.Parallel()

				reason := contract.GoalReasonReplaceRequired
				goalConflict := func() error {
					return &goalCommandAPIError{
						statusCode: 409,
						status:     "Conflict",
						result: contract.GoalCommandResult{
							Outcome: contract.GoalOutcomeError, ReasonCode: &reason,
						},
					}
				}
				errorDeps := newWorkspaceTestDeps(t, &stubClient{
					sendSessionPromptFn: func(
						context.Context,
						string,
						SessionPromptRequest,
					) (SessionPromptRecord, error) {
						return SessionPromptRecord{}, goalConflict()
					},
					streamPromptSessionFn: func(
						context.Context,
						string,
						SessionPromptRequest,
						SSEHandler,
					) error {
						return goalConflict()
					},
				})
				exitCode, _, stderr := executeRootCommandWithExit(
					t,
					errorDeps,
					"session", "prompt", "sess-1", "/goal ship", "-o", format,
				)
				if exitCode == 0 {
					t.Fatalf("Goal conflict %s exit code = 0", format)
				}
				var errorResult contract.GoalCommandResult
				if err := json.Unmarshal([]byte(strings.TrimSpace(stderr)), &errorResult); err != nil {
					t.Fatalf("json.Unmarshal(Goal conflict %s) error = %v; output=%q", format, err, stderr)
				}
				if errorResult.Outcome != contract.GoalOutcomeError || errorResult.ReasonCode == nil ||
					*errorResult.ReasonCode != contract.GoalReasonReplaceRequired {
					t.Fatalf("Goal conflict %s = %#v", format, errorResult)
				}
			})
		}
	})
}

func TestSessionPromptBusyInputActions(t *testing.T) {
	t.Run("Should send explicit queue mode", func(t *testing.T) {
		t.Parallel()

		var gotRequest SessionPromptRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(_ context.Context, id string, request SessionPromptRequest) (SessionPromptRecord, error) {
				if id != "sess-1" {
					t.Fatalf("SendSessionPrompt() id = %q, want sess-1", id)
				}
				gotRequest = request
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status:          "queued",
					Mode:            contract.PromptModeQueue,
					Delivery:        contract.PromptDeliveryAfterTurn,
					QueueEntryID:    "queue-1",
					QueuePosition:   1,
					QueueGeneration: 7,
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(t, deps, "session", "prompt", "sess-1", "hello", "--queue", "-o", "json")
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt --queue) error = %v", err)
		}
		if gotRequest.Message != "hello" || gotRequest.Mode != contract.PromptModeQueue ||
			gotRequest.MessageID == "" || gotRequest.IdempotencyKey == "" {
			t.Fatalf("SendSessionPrompt() request = %#v, want queue hello", gotRequest)
		}
		var decoded SessionPromptRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(queue prompt) error = %v", err)
		}
		if decoded.Prompt.QueueEntryID != "queue-1" ||
			decoded.Prompt.Delivery != contract.PromptDeliveryAfterTurn {
			t.Fatalf("decoded = %#v, want queued prompt result", decoded)
		}
	})

	t.Run("Should send explicit interrupt mode", func(t *testing.T) {
		t.Parallel()

		var gotRequest SessionPromptRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(_ context.Context, id string, request SessionPromptRequest) (SessionPromptRecord, error) {
				if id != "sess-1" {
					t.Fatalf("SendSessionPrompt() id = %q, want sess-1", id)
				}
				gotRequest = request
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status:    "interrupting",
					Mode:      contract.PromptModeInterrupt,
					Delivery:  contract.PromptDeliveryInterruptThenPrompt,
					NewTurnID: "turn-2",
				}}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"prompt",
			"sess-1",
			"replace",
			"--interrupt",
			"--expected-turn",
			"turn-1",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt --interrupt) error = %v", err)
		}
		if gotRequest.Message != "replace" || gotRequest.Mode != contract.PromptModeInterrupt ||
			gotRequest.ExpectedTurnID != "turn-1" ||
			gotRequest.MessageID == "" || gotRequest.IdempotencyKey == "" {
			t.Fatalf("SendSessionPrompt() request = %#v, want interrupt replace", gotRequest)
		}
	})

	t.Run("Should delegate an omitted interrupt fence to the daemon", func(t *testing.T) {
		t.Parallel()
		called := false
		deps := newWorkspaceTestDeps(t, &stubClient{
			sendSessionPromptFn: func(_ context.Context, _ string, request SessionPromptRequest) (SessionPromptRecord, error) {
				called = true
				if request.ExpectedTurnID != "" {
					t.Fatalf("fence = %q, want automatic daemon resolution", request.ExpectedTurnID)
				}
				return SessionPromptRecord{}, nil
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "prompt", "sess-1", "change direction", "--interrupt")
		if err != nil || !called {
			t.Fatalf("automatic interrupt fence: called=%t, error=%v", called, err)
		}
	})

	for _, tc := range []struct {
		name, wantError string
		args            []string
	}{
		{
			name: "Should reject an empty attachment path", wantError: "--attachment path must not be blank",
			args: []string{"--attachment", ""},
		},
		{
			name:      "Should reject a blank later attachment before uploading any file",
			wantError: "--attachment path must not be blank",
			args:      []string{"--attachment", "screen.png", "--attachment", "  "},
		},
		{
			name:      "Should reject JSONL steer before uploading files",
			wantError: "busy-input prompt actions do not support jsonl output",
			args:      []string{"--steer", "-o", "jsonl", "--attachment", "screen.png"},
		},
		{
			name:      "Should reject JSONL queue before uploading files",
			wantError: "busy-input prompt actions do not support jsonl output",
			args:      []string{"--queue", "-o", "jsonl", "--attachment", "screen.png"},
		},
		{
			name:      "Should reject JSONL interrupt before uploading files",
			wantError: "busy-input prompt actions do not support jsonl output",
			args:      []string{"--interrupt", "-o", "jsonl", "--attachment", "screen.png"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			uploads := 0
			deps := newWorkspaceTestDeps(t, &stubClient{
				uploadSessionAttachmentFn: func(context.Context, string, string) (SessionAttachmentRecord, error) {
					uploads++
					return SessionAttachmentRecord{ID: "att-image"}, nil
				},
			})
			args := append([]string{"session", "prompt", "sess-1", "hello"}, tc.args...)
			_, _, err := executeRootCommand(t, deps, args...)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("prompt error = %v, want %q", err, tc.wantError)
			}
			if uploads != 0 {
				t.Fatalf("invalid prompt uploaded %d files", uploads)
			}
		})
	}

	t.Run("Should use steer endpoint", func(t *testing.T) {
		t.Parallel()

		var (
			gotID             string
			gotText           string
			gotMessageID      string
			gotIdempotencyKey string
			gotExpectedTurnID string
		)
		deps := newWorkspaceTestDeps(t, &stubClient{
			uploadSessionAttachmentFn: func(_ context.Context, id, path string) (SessionAttachmentRecord, error) {
				if id != "sess-1" || path != "screen.png" {
					t.Fatalf("unexpected upload %q/%q", id, path)
				}
				return SessionAttachmentRecord{
					ID:       "att-image",
					Name:     "screen.png",
					MIMEType: "image/png",
					Kind:     "image",
					Bytes:    42,
				}, nil
			},
			steerSessionPromptFn: func(
				_ context.Context,
				id string,
				request contract.SteerPromptRequest,
			) (SessionPromptRecord, error) {
				if len(request.Attachments) != 1 || request.Attachments[0].ID != "att-image" ||
					request.Attachments[0].Bytes != 42 {
					t.Fatalf("steer attachments = %#v", request.Attachments)
				}
				gotID = id
				gotText = request.Text
				gotMessageID = request.MessageID
				gotIdempotencyKey = request.IdempotencyKey
				gotExpectedTurnID = request.ExpectedTurnID
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status:          "steering",
					Mode:            contract.PromptModeSteer,
					Delivery:        contract.PromptDeliveryInterruptThenPrompt,
					QueueEntryID:    "steer-1",
					QueueGeneration: 3,
				}}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"prompt",
			"sess-1",
			"prefer small patch",
			"--steer", "--attachment", " screen.png ",
			"--expected-turn",
			"turn-1",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt --steer) error = %v", err)
		}
		if gotID != "sess-1" || gotText != "prefer small patch" || gotMessageID == "" || gotIdempotencyKey == "" {
			t.Fatalf("SteerSessionPrompt() = (%q, %q), want (sess-1, prefer small patch)", gotID, gotText)
		}
		if gotExpectedTurnID != "turn-1" {
			t.Fatalf("SteerSessionPrompt() expected turn = %q, want turn-1", gotExpectedTurnID)
		}
	})

	t.Run("Should delegate an omitted steer fence to the daemon", func(t *testing.T) {
		t.Parallel()
		called := false
		deps := newWorkspaceTestDeps(t, &stubClient{
			steerSessionPromptFn: func(_ context.Context, _ string, request contract.SteerPromptRequest) (SessionPromptRecord, error) {
				called = true
				if request.ExpectedTurnID != "" {
					t.Fatalf("fence = %q, want automatic daemon resolution", request.ExpectedTurnID)
				}
				return SessionPromptRecord{}, nil
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "prompt", "sess-1", "change direction", "--steer")
		if err != nil || !called {
			t.Fatalf("automatic steer fence: called=%t, error=%v", called, err)
		}
	})

	t.Run("Should reject mutually exclusive busy actions", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "session", "prompt", "sess-1", "hello", "--queue", "--steer")
		if err == nil || !strings.Contains(err.Error(), "choose only one") {
			t.Fatalf("executeRootCommand(mutually exclusive) error = %v, want choose only one", err)
		}
	})

	for _, tt := range []struct {
		name string
		args []string
	}{
		{
			name: "Should reject runtime selection with steer",
			args: []string{
				"session", "prompt", "sess-1", "hello", "--steer", "--expected-turn", "turn-1", "--provider", "codex",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deps := newWorkspaceTestDeps(t, &stubClient{})
			_, _, err := executeRootCommand(t, deps, tt.args...)
			if err == nil || !strings.Contains(err.Error(), "runtime selection applies only to submitted prompts") {
				t.Fatalf("executeRootCommand(%#v) error = %v, want runtime selection rejection", tt.args, err)
			}
		})
	}
}

func TestSessionInputLanguage(t *testing.T) {
	t.Run("Should translate queue status without changing user text or the sender title", func(t *testing.T) {
		bundle := sessionInputListBundle(SessionInputListRecord{Inputs: []SessionInputRecord{
			{ID: "input-1", Status: "queued", Text: "running", EnqueuedAt: fixedTestNow},
			{ID: "input-2", Origin: &contract.PromptOriginMeta{SessionID: "sess-1", TitleAtSend: "you"}},
		}})
		t.Setenv("COMPOZY_LANG", "")
		before, err := bundle.toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		text, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"você", "you (sess-1)", "running", "na fila", fixedTestNow.UTC().Format("02/01/2006")} {
			if !strings.Contains(text, want) {
				t.Fatalf("queue output = %q, want %q", text, want)
			}
		}
		if got, err := bundle.toon(); err != nil || got != before {
			t.Fatalf("TOON queue = %q, %v, want %q", got, err, before)
		}
	})
	t.Run("Should keep the original argument in a localized cursor error", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := validateSessionEventCursorFlags(0, -3)
		text, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(text, "Valor recebido: -3") ||
			err.Error() != "cli: --after must be zero or positive: -3" {
			t.Fatalf("cursor error = %q, %v", text, err)
		}
	})
}

func TestSessionInputCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should show operator and session authors in the input list", func(t *testing.T) {
		t.Parallel()
		client := &stubClient{listSessionInputsFn: func(context.Context, string) (SessionInputListRecord, error) {
			return SessionInputListRecord{Inputs: []SessionInputRecord{
				{ID: "operator", Text: "operator text"},
				{
					ID:   "agent",
					Text: "agent text",
					Origin: &contract.PromptOriginMeta{
						Kind:        "session",
						SessionID:   "sender",
						TitleAtSend: "Refactor billing",
					},
				},
			}}, nil
		}}
		stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), "session", "input", "list", "sess-1")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"FROM", "you", "Refactor billing (sender)"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing %q in %s", want, stdout)
			}
		}
	})
	t.Run("Should clear input and print complete per-entry JSON outcomes", func(t *testing.T) {
		t.Parallel()
		client := &stubClient{
			clearSessionInputsFn: func(_ context.Context, id string) (contract.SessionInputClearResponse, error) {
				if id != "sess-1" {
					t.Fatalf("clear target = %q", id)
				}
				return contract.SessionInputClearResponse{
					ClearedCount: 1, QueueGeneration: 4,
					Inputs: []contract.SessionInputPayload{{ID: "entry-1", Status: contract.SessionInputCanceled}},
				}, nil
			},
		}
		stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client),
			"session", "input", "clear", "sess-1", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var result contract.SessionInputClearResponse
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatal(err)
		}
		if result.ClearedCount != 1 || result.QueueGeneration != 4 || len(result.Inputs) != 1 ||
			result.Inputs[0].ID != "entry-1" {
			t.Fatalf("clear JSON = %#v", result)
		}
	})

	t.Run("Should list pending input with structured output", func(t *testing.T) {
		t.Parallel()

		client := &profileTestDaemonClient{
			DaemonClient: withWorkspaceResolution(&stubClient{
				listSessionInputsFn: func(ctx context.Context, sessionID string) (SessionInputListRecord, error) {
					if sessionID != "sess-1" {
						t.Fatalf("ListSessionInputs() session = %q, want sess-1", sessionID)
					}
					if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "marketing" {
						t.Fatalf("ListSessionInputs() profile query = %q, want marketing", got)
					}
					return SessionInputListRecord{Inputs: []SessionInputRecord{{
						ID: "queue-1", SessionID: "sess-1", Status: "queued", Mode: contract.PromptModeQueue,
						Delivery: contract.PromptDeliveryAfterTurn, Text: "Run the focused test first.",
					}}}, nil
				},
			}),
			profileClientAPI: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
		}
		deps := newWorkspaceTestDeps(t, client)

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"--profile",
			"marketing",
			"session",
			"input",
			"list",
			"sess-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session input list) error = %v", err)
		}
		var decoded SessionInputListRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session input list) error = %v", err)
		}
		if len(decoded.Inputs) != 1 || decoded.Inputs[0].ID != "queue-1" {
			t.Fatalf("session input list = %#v, want queue-1", decoded)
		}
	})

	t.Run("Should replace queued input with a durable identity", func(t *testing.T) {
		t.Parallel()

		var received ReplaceSessionInputRequest
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			replaceSessionInputFn: func(
				ctx context.Context,
				sessionID string,
				inputID string,
				request ReplaceSessionInputRequest,
			) (SessionInputRecord, error) {
				if sessionID != "sess-1" || inputID != "queue-1" {
					t.Fatalf("ReplaceSessionInput() target = %q/%q, want sess-1/queue-1", sessionID, inputID)
				}
				if got := profileQueryValues(ctx, nil).Get(profileFlagName); got != "default" {
					t.Fatalf("ReplaceSessionInput() profile query = %q, want default", got)
				}
				received = request
				return SessionInputRecord{
					ID:             inputID,
					SessionID:      sessionID,
					MessageID:      request.MessageID,
					IdempotencyKey: request.IdempotencyKey,
					Status:         "queued",
					Mode:           contract.PromptModeQueue,
					Delivery:       contract.PromptDeliveryAfterTurn,
					Text:           request.Text,
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"input",
			"edit",
			"sess-1",
			"queue-1",
			"Run the focused test first.",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session input edit) error = %v", err)
		}
		if received.MessageID == "" || received.IdempotencyKey == "" || received.Text != "Run the focused test first." {
			t.Fatalf("ReplaceSessionInput() request = %#v", received)
		}
		var decoded struct {
			Input SessionInputRecord `json:"input"`
		}
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session input edit) error = %v", err)
		}
		if decoded.Input.ID != "queue-1" || decoded.Input.Text != received.Text {
			t.Fatalf("session input edit = %#v", decoded)
		}
	})

	t.Run("Should promote queued input with an active turn fence", func(t *testing.T) {
		t.Parallel()

		var received PromoteSessionInputRequest
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			promoteSessionInputFn: func(
				_ context.Context,
				sessionID string,
				inputID string,
				request PromoteSessionInputRequest,
			) (SessionPromptRecord, error) {
				if sessionID != "sess-1" || inputID != "queue-1" {
					t.Fatalf("PromoteSessionInput() target = %q/%q, want sess-1/queue-1", sessionID, inputID)
				}
				received = request
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status: "steering", Mode: contract.PromptModeSteer,
					Delivery:     contract.PromptDeliveryInterruptThenPrompt,
					QueueEntryID: inputID,
				}}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"input",
			"steer",
			"sess-1",
			"queue-1",
			"Prefer the smaller patch.",
			"--expected-turn",
			"turn-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session input steer) error = %v", err)
		}
		if received.ExpectedTurnID != "turn-1" || received.MessageID == "" || received.IdempotencyKey == "" {
			t.Fatalf("PromoteSessionInput() request = %#v", received)
		}
		var decoded SessionPromptRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session input steer) error = %v", err)
		}
		if decoded.Prompt.Delivery != contract.PromptDeliveryInterruptThenPrompt {
			t.Fatalf(
				"session input steer delivery = %q, want %q",
				decoded.Prompt.Delivery,
				contract.PromptDeliveryInterruptThenPrompt,
			)
		}
	})

	t.Run("Should resolve an omitted active turn fence when promoting input", func(t *testing.T) {
		t.Parallel()

		called := false
		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			promoteSessionInputFn: func(
				_ context.Context,
				_ string,
				_ string,
				request PromoteSessionInputRequest,
			) (SessionPromptRecord, error) {
				called = true
				if request.ExpectedTurnID != "" {
					t.Fatalf("expected fence = %q, want automatic resolution", request.ExpectedTurnID)
				}
				return SessionPromptRecord{}, nil
			},
		})

		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"input",
			"steer",
			"sess-1",
			"queue-1",
			"Prefer the smaller patch.",
		)
		if err != nil || !called {
			t.Fatalf("automatic promotion called=%v, error=%v", called, err)
		}
	})

	t.Run("Should cancel queued input through the input surface", func(t *testing.T) {
		t.Parallel()

		deps := newDefaultProfileWorkspaceTestDeps(t, &stubClient{
			cancelSessionInputFn: func(_ context.Context, sessionID string, inputID string) (SessionPromptRecord, error) {
				if sessionID != "sess-1" || inputID != "queue-1" {
					t.Fatalf("CancelSessionInput() target = %q/%q, want sess-1/queue-1", sessionID, inputID)
				}
				return SessionPromptRecord{Prompt: SessionPromptResultRecord{
					Status: "canceled", QueueEntryID: inputID,
				}}, nil
			},
		})

		_, _, err := executeRootCommand(t, deps, "session", "input", "cancel", "sess-1", "queue-1")
		if err != nil {
			t.Fatalf("executeRootCommand(session input cancel) error = %v", err)
		}
	})

	t.Run("Should cancel the active prompt through the direct verb", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{ID: "sess-1", WorkspaceID: "ws-1"}, nil
			},
			cancelSessionPromptFn: func(
				_ context.Context,
				sessionID string,
			) (SessionPromptCancelRecord, error) {
				if sessionID != "sess-1" {
					t.Fatalf("CancelSessionPrompt() id = %q, want sess-1", sessionID)
				}
				return SessionPromptCancelRecord{
					SessionID: sessionID, Outcome: "canceled", TurnID: "turn-1",
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"prompt-cancel",
			"sess-1",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt-cancel) error = %v", err)
		}
		var decoded SessionPromptCancelRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(prompt cancel) error = %v", err)
		}
		if decoded.Outcome != "canceled" || decoded.TurnID != "turn-1" {
			t.Fatalf("prompt cancel payload = %#v, want canceled turn", decoded)
		}
	})

	t.Run("Should return exit 66 when no prompt is active", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{ID: "sess-1", WorkspaceID: "ws-1"}, nil
			},
			cancelSessionPromptFn: func(
				_ context.Context,
				sessionID string,
			) (SessionPromptCancelRecord, error) {
				return SessionPromptCancelRecord{
					SessionID: sessionID, Outcome: "nothing-in-flight",
				}, nil
			},
		})
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"prompt-cancel",
			"sess-1",
			"-o",
			"json",
		)
		if err == nil || cliExitCodeForError(err) != 66 {
			t.Fatalf("prompt cancel error = %v, exit = %d, want 66", err, cliExitCodeForError(err))
		}
		var decoded SessionPromptCancelRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(prompt cancel) error = %v", err)
		}
		if decoded.Outcome != "nothing-in-flight" {
			t.Fatalf("prompt cancel payload = %#v, want nothing-in-flight", decoded)
		}
	})
}

func TestSessionPromptJSONLOutput(t *testing.T) {
	t.Run("Should stream prompt events as JSONL without buffering the completed turn", func(t *testing.T) {
		t.Parallel()

		var streamCalled bool
		deps := newWorkspaceTestDeps(t, &stubClient{
			promptSessionFn: func(context.Context, string, string) ([]AgentEventRecord, error) {
				t.Fatal("PromptSession should not be called for prompt -o jsonl")
				return nil, nil
			},
			streamPromptSessionFn: func(
				_ context.Context,
				id string,
				request SessionPromptRequest,
				handler SSEHandler,
			) error {
				streamCalled = true
				if id != "sess-1" || request.Message != "hello" {
					t.Fatalf("StreamPromptSession() = (%q, %#v), want sess-1/hello", id, request)
				}
				if request.MessageID == "" || request.IdempotencyKey == "" {
					t.Fatalf(
						"StreamPromptSession() identity = %q/%q, want generated non-empty values",
						request.MessageID,
						request.IdempotencyKey,
					)
				}
				if request.Runtime == nil || request.Runtime.Provider != "codex" ||
					request.Runtime.Model != "gpt-5.6-sol" {
					t.Fatalf("StreamPromptSession() runtime = %#v, want codex/gpt-5.6-sol", request.Runtime)
				}
				events := []SSEEvent{
					{
						Data: mustJSON(t, map[string]any{
							"type":      "start",
							"messageId": "turn-1",
						}),
					},
					{
						Data: mustJSON(t, map[string]any{
							"type": "text-start",
							"id":   "turn-1-text",
						}),
					},
					{
						Data: mustJSON(t, map[string]any{
							"type":  "text-delta",
							"id":    "turn-1-text",
							"delta": "hello back",
						}),
					},
					{
						Data: mustJSON(t, map[string]any{
							"type": "text-end",
							"id":   "turn-1-text",
						}),
					},
					{
						Data: mustJSON(t, map[string]any{
							"type":         "finish",
							"finishReason": "stop",
						}),
					},
					{
						Data: []byte("[DONE]"),
					},
				}
				for _, event := range events {
					if err := handler(event); err != nil {
						return err
					}
				}
				return nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "prompt", "sess-1", "hello",
			"--provider", "codex", "--model", "gpt-5.6-sol",
			"-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt jsonl) error = %v", err)
		}
		if !streamCalled {
			t.Fatal("StreamPromptSession was not called")
		}

		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 5 {
			t.Fatalf("jsonl line count = %d, want 5; output=%q", len(lines), stdout)
		}
		partTypes := make([]string, 0, len(lines))
		for _, line := range lines {
			var payload map[string]any
			if err := json.Unmarshal([]byte(line), &payload); err != nil {
				t.Fatalf("json.Unmarshal(prompt jsonl line) error = %v; line=%s", err, line)
			}
			partType, ok := payload["type"].(string)
			if !ok {
				t.Fatalf("prompt jsonl line missing type: %#v", payload)
			}
			partTypes = append(partTypes, partType)
		}
		wantTypes := []string{"start", "text-start", "text-delta", "text-end", "finish"}
		if !reflect.DeepEqual(partTypes, wantTypes) {
			t.Fatalf("prompt jsonl part types = %#v, want %#v", partTypes, wantTypes)
		}
	})

	t.Run("Should keep emitted JSONL frames and return a nonzero command error", func(t *testing.T) {
		t.Parallel()

		streamErr := errors.New("peer disconnected before response")
		deps := newWorkspaceTestDeps(t, &stubClient{
			streamPromptSessionFn: func(
				_ context.Context,
				_ string,
				_ SessionPromptRequest,
				handler SSEHandler,
			) error {
				for _, event := range []SSEEvent{
					{Data: mustJSON(t, map[string]any{
						"type":  "text-delta",
						"id":    "turn-1-text",
						"delta": "partial before disconnect",
					})},
					{Data: mustJSON(t, map[string]any{
						"type":      "error",
						"errorText": streamErr.Error(),
					})},
				} {
					if err := handler(event); err != nil {
						return err
					}
				}
				return streamErr
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "prompt", "sess-1", "hello", "-o", "jsonl",
		)
		if !errors.Is(err, streamErr) {
			t.Fatalf("executeRootCommand(session prompt jsonl) error = %v, want %v", err, streamErr)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if got, want := len(lines), 2; got != want {
			t.Fatalf("session prompt jsonl lines = %d, want %d; output=%q", got, want, stdout)
		}
		if !strings.Contains(lines[0], "partial before disconnect") ||
			!strings.Contains(lines[1], "peer disconnected before response") {
			t.Fatalf("session prompt jsonl output = %q, want partial chunk and terminal error", stdout)
		}
	})

	t.Run("Should emit one direct line for a structured Goal result", func(t *testing.T) {
		t.Parallel()

		result := contract.SendPromptResultResponse{Prompt: contract.SendPromptResultPayload{
			Status: "accepted", MessageID: "msg-goal-clear", IdempotencyKey: "idem-goal-clear",
			Goal: &contract.GoalCommandResult{Outcome: contract.GoalOutcomeCleared},
		}}
		deps := newWorkspaceTestDeps(t, &stubClient{
			streamPromptSessionFn: func(
				_ context.Context,
				id string,
				request SessionPromptRequest,
				handler SSEHandler,
			) error {
				if id != "sess-1" || request.Message != "/goal clear" {
					t.Fatalf("StreamPromptSession() = %q/%#v", id, request)
				}
				return handler(SSEEvent{Event: promptResultEventName, Data: mustJSON(t, result)})
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session", "prompt", "sess-1", "/goal clear", "-o", "jsonl",
		)
		if err != nil {
			t.Fatalf("executeRootCommand(session prompt Goal jsonl) error = %v", err)
		}
		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 1 {
			t.Fatalf("Goal prompt jsonl lines = %d, output=%q", len(lines), stdout)
		}
		var decoded contract.SendPromptResultResponse
		if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(Goal prompt jsonl) error = %v", err)
		}
		if decoded.Prompt.Goal == nil || decoded.Prompt.Goal.Outcome != contract.GoalOutcomeCleared ||
			decoded.Prompt.MessageID != "msg-goal-clear" || decoded.Prompt.IdempotencyKey != "idem-goal-clear" {
			t.Fatalf("Goal prompt jsonl = %#v", decoded)
		}
	})
}

func TestSessionListBundleRendersHumanAndToon(t *testing.T) {
	t.Parallel()

	items := []SessionRecord{{
		ID:          "sess-1",
		ProfileName: "default",
		Name:        "demo",
		AgentName:   "coder",
		Runtime: contract.SessionRuntimePayload{Effective: &contract.RuntimeSelectionPayload{
			Provider: "fake",
		}},
		WorkspaceID:   "ws-1",
		WorkspacePath: "/workspace/project",

		State: session.StateActive,
		Health: &contract.SessionHealthPayload{
			State:  contract.SessionHealthStateIdle,
			Health: contract.SessionHealthHealthy,
		},
		UpdatedAt: fixedTestNow,
	}}

	bundle := sessionListBundle(SessionListPage{
		Sessions: items,
		Page: contract.CountedCursorPagePayload{
			NextCursor: "cursor-next",
			HasMore:    true,
			Total:      4,
			Limit:      len(items),
		},
	}, func() time.Time {
		return fixedTestNow.Add(time.Hour)
	})

	human, err := bundle.human()
	if err != nil {
		t.Fatalf("sessionListBundle().human() error = %v", err)
	}
	if !strings.Contains(human, "sess-1") ||
		!strings.Contains(human, "default") ||
		!strings.Contains(strings.ToLower(human), "provider") ||
		!strings.Contains(human, "fake") ||
		!strings.Contains(human, "/workspace/project") ||
		!strings.Contains(human, "idle") ||
		!strings.Contains(human, "healthy") || !strings.Contains(human, "cursor-next") {
		t.Fatalf("sessionListBundle().human() = %q, want session, workspace, provider, and health output", human)
	}

	toon, err := bundle.toon()
	if err != nil {
		t.Fatalf("sessionListBundle().toon() error = %v", err)
	}
	if !strings.Contains(toon, "sessions") ||
		!strings.Contains(toon, "sess-1") ||
		!strings.Contains(toon, "default") ||
		!strings.Contains(strings.ToLower(toon), "provider") ||
		!strings.Contains(toon, "fake") ||
		!strings.Contains(toon, "idle") ||
		!strings.Contains(toon, "healthy") || !strings.Contains(toon, "cursor-next") ||
		!strings.Contains(toon, "has_more") {
		t.Fatalf("sessionListBundle().toon() = %q, want sessions array output with provider and health", toon)
	}
}

func TestSessionBundleRendersProviderInHumanAndToon(t *testing.T) {
	t.Parallel()

	bundle := sessionBundle(&SessionRecord{
		ID:        "sess-1",
		Name:      "demo",
		AgentName: "coder",
		Runtime: contract.SessionRuntimePayload{Effective: &contract.RuntimeSelectionPayload{
			Provider: "fake",
			Speed:    contract.SpeedFast,
			SpeedResolution: &contract.SpeedResolution{
				Requested: contract.SpeedFast,
				Status:    contract.SpeedResolutionUnsupported,
				Reason:    contract.SpeedResolutionReasonCapabilityAbsent,
			},
		}},
		WorkspaceID:   "ws-1",
		WorkspacePath: "/workspace/project",
		State:         session.StateActive,
		CreatedAt:     fixedTestNow,
		UpdatedAt:     fixedTestNow,
	}, func() time.Time {
		return fixedTestNow.Add(time.Minute)
	})

	human, err := bundle.human()
	if err != nil {
		t.Fatalf("sessionBundle().human() error = %v", err)
	}
	if !strings.Contains(strings.ToLower(human), "provider") ||
		!strings.Contains(human, "fake") ||
		!strings.Contains(human, "fast") ||
		!strings.Contains(human, "unsupported:capability_absent") {
		t.Fatalf("sessionBundle().human() = %q, want provider and speed output", human)
	}

	toon, err := bundle.toon()
	if err != nil {
		t.Fatalf("sessionBundle().toon() error = %v", err)
	}
	if !strings.Contains(strings.ToLower(toon), "provider") ||
		!strings.Contains(toon, "fake") ||
		!strings.Contains(toon, "fast") ||
		!strings.Contains(toon, "unsupported:capability_absent") {
		t.Fatalf("sessionBundle().toon() = %q, want provider and speed output", toon)
	}
}

func TestSessionNavigationLanguage(t *testing.T) {
	t.Run("Should localize search roles and truncation without changing cursors or snippets", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := sessionSearchBundle(contract.SessionTranscriptSearchResponse{
			Matches: []transcript.SearchMatch{
				{Sequence: 1234, TurnID: "active", Role: "assistant", Snippet: "running"},
			},
			Truncated: true,
		})
		text, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Busca na sessão", "--limit", "1234", "active", "assistente", "running"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in %s", want, text)
			}
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "assistant") {
			t.Fatalf("TOON search = %q, %v", toon, err)
		}
	})

	t.Run("Should localize only the displayed time in the transcript outline", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		entry := transcript.OutlineEntry{
			Sequence:     1234,
			TurnID:       "active",
			At:           fixedTestNow,
			Preview:      "user",
			ReplyPreview: "assistant",
		}
		want := []string{"1234", "active", fixedTestNow.UTC().Format("02/01/2006 15:04:05 -07:00"), "user", "assistant"}
		if got := OutputHuman.sessionOutlineRow(entry); !slices.Equal(got, want) {
			t.Fatalf("outline row = %q", got)
		}
		want[2] = fixedTestNow.UTC().Format(time.RFC3339)
		if got := OutputToon.sessionOutlineRow(entry); !slices.Equal(got, want) {
			t.Fatalf("TOON outline = %q", got)
		}
	})
}

// Invariant IT-040: CLI navigation preserves query bounds and shared JSON envelopes.
// Owner: CLI session commands; canonical session_test.go suite.
func TestSessionNavigationCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should forward literal search and preserve truncation in JSON", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				searchSessionTranscriptFn: func(_ context.Context, id string, q transcript.SearchQuery) (contract.SessionTranscriptSearchResponse, error) {
					if id != "sess-1" || q.Query != "Café 100%" || q.Limit != 2 {
						t.Fatalf("search = %q %#v", id, q)
					}
					return contract.SessionTranscriptSearchResponse{
						Matches: []transcript.SearchMatch{
							{Sequence: 7, TurnID: "turn-1", Role: "assistant", Snippet: "Café 100%"},
						},
						Truncated: true,
					}, nil
				},
			},
		)
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"search",
			"sess-1",
			"Café 100%",
			"--limit",
			"2",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatal(err)
		}
		var result contract.SessionTranscriptSearchResponse
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatal(err)
		}
		if !result.Truncated || len(result.Matches) != 1 || result.Matches[0].Sequence != 7 {
			t.Fatalf("search JSON = %s", stdout)
		}
	})
	t.Run("Should return the complete outline envelope", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				getSessionOutlineFn: func(_ context.Context, id string) (contract.SessionTranscriptOutlineResponse, error) {
					if id != "sess-1" {
						t.Fatalf("outline id = %q", id)
					}
					return contract.SessionTranscriptOutlineResponse{
						Entries: []transcript.OutlineEntry{
							{
								Origin: &transcript.OutlineOrigin{
									Kind:       "extension",
									Provenance: "extension:swarm",
								},
								Sequence:     1,
								TurnID:       "turn-1",
								Preview:      "question",
								ReplyPreview: "reply",
								At:           fixedTestNow,
							},
						},
					}, nil
				},
			},
		)
		stdout, _, err := executeRootCommand(t, deps, "session", "outline", "sess-1", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var result contract.SessionTranscriptOutlineResponse
		if err := json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Entries) != 1 || result.Entries[0].ReplyPreview != "reply" ||
			!result.Entries[0].At.Equal(fixedTestNow) || result.Entries[0].Origin == nil ||
			result.Entries[0].Origin.Provenance != "extension:swarm" {
			t.Fatalf("outline JSON = %s", stdout)
		}
	})
	t.Run("Should print the state of the text index for status and rebuild", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionSearchIndexFn: func(context.Context) (contract.SessionSearchIndexStatus, error) {
				return contract.SessionSearchIndexStatus{
					State: contract.SessionSearchIndexReady, IndexedSessions: 4, TotalSessions: 4, SizeBytes: 2048,
				}, nil
			},
			rebuildSessionSearchIndexFn: func(context.Context) (contract.SessionSearchIndexStatus, error) {
				return contract.SessionSearchIndexStatus{
					State: contract.SessionSearchIndexBuilding, TotalSessions: 4,
				}, nil
			},
		})
		for action, want := range map[string]contract.SessionSearchIndexStatus{
			"status": {
				State: contract.SessionSearchIndexReady, IndexedSessions: 4, TotalSessions: 4, SizeBytes: 2048,
			},
			"rebuild": {State: contract.SessionSearchIndexBuilding, TotalSessions: 4},
		} {
			stdout, _, err := executeRootCommand(t, deps, "session", "search-index", action, "-o", "json")
			if err != nil {
				t.Fatalf("search-index %s error = %v", action, err)
			}
			var got contract.SessionSearchIndexStatus
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("search-index %s = %#v, want %#v", action, got, want)
			}
		}
	})
	t.Run("Should forward the match mode only when the person selects one", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			args []string
			want transcript.SearchMatchMode
		}{
			{args: nil, want: transcript.SearchMatchLiteral},
			{args: []string{"--match", "words"}, want: transcript.SearchMatchWords},
		} {
			var got transcript.SearchQuery
			deps := newWorkspaceTestDeps(t, &stubClient{
				searchSessionTranscriptFn: func(
					_ context.Context, _ string, query transcript.SearchQuery,
				) (contract.SessionTranscriptSearchResponse, error) {
					got = query
					return contract.SessionTranscriptSearchResponse{}, nil
				},
			})
			args := append([]string{"session", "search", "sess-1", "flaky playwright", "-o", "json"}, tc.args...)
			if _, _, err := executeRootCommand(t, deps, args...); err != nil {
				t.Fatalf("%v error = %v", args, err)
			}
			if got.Match != tc.want || got.Limit != 200 || got.Query != "flaky playwright" {
				t.Fatalf("%v query = %+v, want match %q and limit 200", args, got, tc.want)
			}
		}
	})
	t.Run("Should search every session and keep the answer in JSON", func(t *testing.T) {
		t.Parallel()
		answer := sessionSearchAnswer()
		for _, tc := range []struct {
			name string
			args []string
			want SessionSearchAllQuery
		}{
			{
				name: "defaults",
				want: SessionSearchAllQuery{Archive: "include", Later: "include", Limit: 20},
			},
			{
				name: "multiple badges",
				args: []string{"--badge", "idle,running", "--badge", "failed"},
				want: SessionSearchAllQuery{Archive: "include", Later: "include", Badge: "idle,running,failed", Limit: 20},
			},
			{
				name: "selected scope",
				args: []string{"--workspace", "ws-a", "--archive", "exclude", "--later", "only", "--limit", "50"},
				want: SessionSearchAllQuery{Workspace: "ws-a", Archive: "exclude", Later: "only", Limit: 50},
			},
			{
				name: "every project",
				args: []string{"--all-workspaces", "--limit", "1"},
				want: SessionSearchAllQuery{Archive: "include", Later: "include", Limit: 1},
			},
		} {
			var got SessionSearchAllQuery
			deps := newWorkspaceTestDeps(t, &stubClient{
				searchSessionsFn: func(
					_ context.Context, query SessionSearchAllQuery,
				) (contract.SessionSearchResponse, error) {
					got = query
					return answer, nil
				},
			})
			tc.want.Text = "flaky playwright"
			if tc.name == "defaults" || tc.name == "multiple badges" {
				current, err := deps.getwd()
				if err != nil {
					t.Fatal(err)
				}
				tc.want.Workspace = current
			}
			args := append([]string{"session", "search", "--all", "flaky playwright", "-o", "json"}, tc.args...)
			stdout, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("%s error = %v", tc.name, err)
			}
			if got != tc.want {
				t.Fatalf("%s query = %+v, want %+v", tc.name, got, tc.want)
			}
			var printed, want any
			encoded, err := json.Marshal(answer)
			if err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(
				json.Unmarshal([]byte(stdout), &printed),
				json.Unmarshal(encoded, &want),
			); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(printed, want) {
				t.Fatalf("%s JSON = %s, want the answer without changes: %s", tc.name, stdout, encoded)
			}
		}
	})
	t.Run("Should print the author, the date and the text of each match", func(t *testing.T) {
		t.Parallel()
		answer := sessionSearchAnswer()
		answer.Query.Filters = []contract.SessionSearchFilter{
			{Key: "before", Value: "yesterdayish", Status: contract.SessionSearchFilterInvalidValue},
			{Key: "project", Value: "nope", Status: contract.SessionSearchFilterUnknownValue},
		}
		answer.Index.State = contract.SessionSearchIndexBuilding
		deps := newWorkspaceTestDeps(t, &stubClient{
			searchSessionsFn: func(context.Context, SessionSearchAllQuery) (contract.SessionSearchResponse, error) {
				return answer, nil
			},
			listWorkspacesFn: func(context.Context) ([]WorkspaceRecord, error) {
				return []WorkspaceRecord{{ID: "ws-a", Name: "storefront"}}, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "search", "--all", "flaky playwright")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"3 sessions", "3 messages", "sess-title", "sess-text", "storefront", "archived",
			"reviewer · Apr 02 · flaky playwright again", "You · Apr 02 · the flaky playwright run", "2 of 5 sessions",
			"edit ×3 · Apr 02 · web/playwright.config.ts", "before:yesterdayish", "YYYY-MM-DD", "project:nope",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("output has no %q:\n%s", want, stdout)
			}
		}
	})
	t.Run("Should refuse the arguments of the other search form", func(t *testing.T) {
		t.Parallel()
		const usage = "session search --all <query>"
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"needle"}, usage},
			{[]string{"sess-1", "needle", "again"}, usage},
			{[]string{"--all"}, usage},
			{[]string{"--all", "sess-1", "needle"}, usage},
			{[]string{"--all", "needle", "--match", "words"}, "--match"},
			{[]string{"--all", "needle", "--limit", "51"}, "--limit"},
			{[]string{"--all", "needle", "--limit", "0"}, "--limit"},
			{[]string{"--all", "needle", "--archive", "all"}, "--archive"},
			{[]string{"sess-1", "needle", "--archive", "only"}, "--archive requires --all"},
			{[]string{"sess-1", "needle", "--later", "only"}, "--later requires --all"},
			{[]string{"sess-1", "needle", "--workspace", "ws-a"}, "--workspace requires --all"},
			{[]string{"sess-1", "needle", "--all-workspaces"}, "--all-workspaces requires --all"},
			{[]string{"sess-1", "needle", "--all-profiles"}, "--all-profiles requires --all"},
		} {
			args := append([]string{"session", "search"}, tc.args...)
			_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, &stubClient{}), args...)
			failure, ok := errors.AsType[*commandExitError](err)
			if !ok || failure.cliExitCode() != 2 || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%v error = %v, want a usage error with %q", args, err, tc.want)
			}
		}
	})
	t.Run("Should refuse invalid search bounds before calling the daemon", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{{"session", "search", "sess-1", " "}, {"session", "search", "sess-1", "x", "--limit", "1001"}, {"session", "search", "sess-1", "x", "--limit", "-1"}} {
			if _, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, &stubClient{}), args...); err == nil {
				t.Fatalf("invalid arguments accepted: %v", args)
			}
		}
	})
}

// sessionSearchAnswer has one session in each group.
func sessionSearchAnswer() contract.SessionSearchResponse {
	const snippet = "the flaky playwright run"
	return contract.SessionSearchResponse{
		Query: contract.SessionSearchQuery{
			Terms:   []contract.SessionSearchTerm{{Text: "flaky"}, {Text: "playwright"}},
			Filters: []contract.SessionSearchFilter{},
		},
		Sessions: []contract.SessionSearchSessionResult{{
			Session: contract.SessionPayload{
				ID: "sess-title", Name: "Flaky playwright", AgentName: "coder", WorkspaceID: "ws-a",
				State: session.StateStopped, ArchivedAt: new(fixedTestNow),
			},
			TitleSegments: []contract.SessionSearchSegment{{Text: "Flaky playwright", Hit: true}},
			Match: &contract.SessionSearchMatch{
				SessionID: "sess-child", SessionTitle: "Review", AgentName: "reviewer", Sequence: 3,
				Author: contract.SessionSearchAuthorAgent, At: fixedTestNow.Add(-24 * time.Hour),
				Snippet:  "flaky playwright again",
				Segments: []contract.SessionSearchSegment{{Text: "flaky playwright", Hit: true}, {Text: " again"}},
			},
			MatchCount: 1, Score: 3000,
		}},
		Messages: []contract.SessionSearchMessageResult{{
			Session: contract.SessionPayload{
				ID: "sess-text", Name: "Tests", AgentName: "coder", WorkspaceID: "ws-a", State: session.StateActive,
			},
			Match: contract.SessionSearchMatch{
				SessionID: "sess-text",
				Sequence:  7,
				Author:    contract.SessionSearchAuthorOperator,
				At:        fixedTestNow.Add(-24 * time.Hour),
				Snippet:   snippet,
				Segments: []contract.SessionSearchSegment{
					{Text: "the "},
					{Text: "flaky playwright", Hit: true},
					{Text: " run"},
				},
			},
			MatchCount: 2, Score: 203,
		}},
		Targets: []contract.SessionSearchTargetResult{{
			Session: contract.SessionPayload{
				ID: "sess-file", Name: "Config", AgentName: "coder", WorkspaceID: "ws-a", State: session.StateStopped,
			},
			Match: contract.SessionSearchTargetMatch{
				SessionID: "sess-file",
				Kind:      contract.SessionSearchTargetFile,
				Action:    contract.SessionSearchTargetEdit,
				Target:    "web/playwright.config.ts",
				Uses:      3,
				Sequence:  11,
				At:        fixedTestNow.Add(-24 * time.Hour),
			},
			MatchCount: 1, Score: 1.1,
		}},
		Index: contract.SessionSearchIndexSummary{
			State: contract.SessionSearchIndexReady, IndexedSessions: 2, TotalSessions: 5,
		},
	}
}

func continuedRecord(replayed bool) SessionDeriveRecord {
	count, size := 42, 62771
	return SessionDeriveRecord{
		Session: &contract.SessionPayload{ID: "sess-child", AgentName: "claude-code"},
		Derived: contract.SessionDerivedPayload{
			Kind: "continue", SourceSessionID: "sess-src", OriginAgentName: "codex",
			ThroughTurnID: "turn-9", Seed: "replay", ReplayMessageCount: &count, ReplayBytes: &size,
			FirstPrompt: "admitted", Replayed: replayed, ChildSessionID: "sess-child",
		},
	}
}

func deriveSourceSession(_ context.Context, id string) (SessionRecord, error) {
	return SessionRecord{ID: id, WorkspaceID: "ws-src"}, nil
}

func deriveSourceOwner(_ context.Context, id string) (contract.SessionOwner, error) {
	return contract.SessionOwner{SessionID: id, WorkspaceID: "ws-src"}, nil
}

// deriveSourcePreview answers the derive preview of sess-src in ws-src with its fences.
func deriveSourcePreview(t *testing.T) func(context.Context, SessionDeriveTarget) (SessionDerivePreviewRecord, error) {
	t.Helper()
	return func(_ context.Context, target SessionDeriveTarget) (SessionDerivePreviewRecord, error) {
		if target != (SessionDeriveTarget{SessionID: "sess-src", WorkspaceRef: "ws-src"}) {
			t.Errorf("PreviewSessionDerive() target = %#v, want sess-src in ws-src", target)
		}
		return SessionDerivePreviewRecord{
			Transcript: contract.SessionTranscriptFences{Epoch: 3, Generation: 12, MaxSequence: 418},
		}, nil
	}
}

// repairingSourceReads fail the test when a derive reads its source through the
// session detail or transcript routes, which repair an inactive source's metadata.
func repairingSourceReads(t *testing.T, client *stubClient) *stubClient {
	t.Helper()
	client.getSessionFn = func(context.Context, string) (SessionRecord, error) {
		t.Error("GetSession() called: a derive must not read its source through the repairing detail route")
		return SessionRecord{}, errors.New("repairing read")
	}
	client.getSessionTranscriptFn = func(context.Context, string) (SessionTranscriptRecord, error) {
		t.Error(
			"GetSessionTranscript() called: a derive must not read its source through the repairing transcript route",
		)
		return SessionTranscriptRecord{}, errors.New("repairing read")
	}
	return client
}

func TestSessionDeriveLanguage(t *testing.T) {
	t.Run("Should localize replay counts and preserve source metadata and TOON", func(t *testing.T) {
		record := continuedRecord(true)
		record.Derived.OriginAgentName = "deleted"
		record.Derived.ReplayMessageCount = new(1)
		record.Derived.ReplayBytes = new(1536)
		record.Derived.OmittedCount = 1234
		bundle := sessionDeriveBundle(&record)
		t.Setenv("COMPOZY_LANG", "")
		before, err := bundle.toon()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		text, err := bundle.human()
		if err != nil || !strings.Contains(text, "sess-src (deleted)") ||
			!strings.Contains(text, "1 mensagem · 1,5 KiB · 1.234 mensagens anteriores omitidas") {
			t.Fatalf("human continuation = %q, %v", text, err)
		}
		if got, err := bundle.toon(); err != nil || got != before {
			t.Fatalf("TOON continuation = %q, %v, want %q", got, err, before)
		}
	})
}

func TestSessionContinueCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should send the _dx request body and read fences from the transcript", func(t *testing.T) {
		t.Parallel()

		var captured SessionContinueRequest
		deps := newWorkspaceTestDeps(t, repairingSourceReads(t, &stubClient{
			getSessionOwnerFn:      deriveSourceOwner,
			previewSessionDeriveFn: deriveSourcePreview(t),
			continueSessionFn: func(_ context.Context, target SessionDeriveTarget, request SessionContinueRequest) (SessionDeriveRecord, error) {
				if target != (SessionDeriveTarget{SessionID: "sess-src", WorkspaceRef: "ws-src"}) {
					t.Fatalf("ContinueSession() target = %#v, want sess-src in ws-src", target)
				}
				captured = request
				return continuedRecord(false), nil
			},
		}))
		stdout, _, err := executeRootCommand(t, deps,
			"session", "continue", "sess-src", "--agent", "b", "--message", "go", "-o", "json")
		if err != nil {
			t.Fatalf("session continue error = %v", err)
		}
		if captured.AgentName != "b" || captured.Message != "go" || captured.Runtime != nil || captured.Route != 0 ||
			captured.ReplaceSource ||
			!strings.HasPrefix(captured.IdempotencyKey, "idem") || captured.ExpectedEpoch == nil ||
			*captured.ExpectedEpoch != 3 || *captured.ExpectedGeneration != 12 || *captured.ExpectedMaxSequence != 418 {
			t.Fatalf("ContinueSession() request = %#v", captured)
		}
		var decoded SessionDeriveRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(session continue) error = %v", err)
		}
		if decoded.Derived.FirstPrompt != "admitted" || decoded.Session == nil || decoded.Session.ID != "sess-child" {
			t.Fatalf("session continue output = %#v", decoded)
		}
	})

	// Invariant: the CLI forwards the explicit replacement flag. Suite: session continue command.
	t.Run("Should send replacement and a route without a runtime", func(t *testing.T) {
		t.Parallel()

		var captured SessionContinueRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: deriveSourceOwner,
			continueSessionFn: func(_ context.Context, _ SessionDeriveTarget, request SessionContinueRequest) (SessionDeriveRecord, error) {
				captured = request
				return continuedRecord(false), nil
			},
		})
		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"continue",
			"sess-src",
			"--agent",
			"b",
			"--route",
			"2",
			"--replace-source",
			"--expected-epoch",
			"1",
			"--expected-generation",
			"2",
			"--expected-max-sequence",
			"3",
			"-o",
			"json",
		)
		if err != nil || !captured.ReplaceSource || captured.Route != 2 || captured.Runtime != nil ||
			*captured.ExpectedMaxSequence != 3 {
			t.Fatalf("session continue --route error = %v request = %#v", err, captured)
		}
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"Should require --agent", []string{}, "cli: --agent is required"},
		{
			"Should reject --route with a runtime flag", []string{"--agent", "b", "--route", "2", "--speed", "fast"},
			"cli: --route cannot be combined with runtime flags " +
				"(--provider, --model, --reasoning-effort, --speed, --acp-option)",
		},
		{
			"Should reject partial fences", []string{"--agent", "b", "--expected-epoch", "3"},
			"cli: set all transcript fence flags together or omit all three",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			deps := newWorkspaceTestDeps(t, &stubClient{})
			args := append([]string{"session", "continue", "sess-src"}, tc.args...)
			_, _, err := executeRootCommand(t, deps, args...)
			if err == nil || err.Error() != tc.want || cliExitCodeForError(err) != 2 {
				t.Fatalf("session continue error = %v (exit %d), want %q with exit 2",
					err, cliExitCodeForError(err), tc.want)
			}
		})
	}

	t.Run("Should print the golden path block and Replayed yes on a replay", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: deriveSourceOwner,
			continueSessionFn: func(context.Context, SessionDeriveTarget, SessionContinueRequest) (SessionDeriveRecord, error) {
				return continuedRecord(true), nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "continue", "sess-src", "--agent", "b",
			"--idempotency-key", "idem-1", "--expected-epoch", "1", "--expected-generation", "2",
			"--expected-max-sequence", "3")
		if err != nil {
			t.Fatalf("session continue error = %v", err)
		}
		for _, want := range []string{
			"Continued sess-src (codex) into sess-child (claude-code)",
			"Origin        continue · from sess-src · codex · through turn turn-9",
			"Context       42 messages · 61.3 KiB · nothing omitted",
			"Seed          replay",
			"First prompt  admitted",
			"Replayed      yes",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("session continue output missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("Should print Origin and Derivation lines in session status", func(t *testing.T) {
		t.Parallel()

		record := &SessionRecord{
			ID: "sess-child", AgentName: "claude-code",
			Lineage: &contract.SessionLineagePayload{
				ParentSessionID: "sess-src", Kind: "continue", OriginAgentName: "codex",
			},
			Derivation: &contract.SessionDerivationPayload{
				Kind: "continue", SourceSessionID: "sess-src", Seed: "replay", FirstPrompt: "admitted",
			},
		}
		rendered, err := renderSessionHuman(record, time.Now)
		if err != nil {
			t.Fatalf("renderSessionHuman() error = %v", err)
		}
		for _, want := range []string{"continue · from sess-src · codex", "seed replay · first prompt admitted"} {
			if !strings.Contains(rendered, want) {
				t.Fatalf("session status output missing %q:\n%s", want, rendered)
			}
		}
	})
}

func forkedRecord() SessionDeriveRecord {
	count, size := 17, 23347
	return SessionDeriveRecord{
		Session: &contract.SessionPayload{ID: "sess-fork", AgentName: "codex"},
		Derived: contract.SessionDerivedPayload{
			Kind: "fork", SourceSessionID: "sess-src", OriginAgentName: "codex", OriginMessageID: "msg_3",
			ThroughTurnID: "turn-3", Seed: "replay", ReplayMessageCount: &count, ReplayBytes: &size,
			FirstPrompt: "staged", ChildSessionID: "sess-fork",
		},
	}
}

func TestSessionForkCommand(t *testing.T) {
	t.Parallel()

	t.Run("Should send the _dx fork body with transcript fences and print the fork block", func(t *testing.T) {
		t.Parallel()

		var captured SessionForkRequest
		deps := newWorkspaceTestDeps(t, repairingSourceReads(t, &stubClient{
			getSessionOwnerFn:      deriveSourceOwner,
			previewSessionDeriveFn: deriveSourcePreview(t),
			forkSessionFn: func(_ context.Context, target SessionDeriveTarget, request SessionForkRequest) (SessionDeriveRecord, error) {
				if target != (SessionDeriveTarget{SessionID: "sess-src", WorkspaceRef: "ws-src"}) {
					t.Fatalf("ForkSession() target = %#v, want sess-src in ws-src", target)
				}
				captured = request
				return forkedRecord(), nil
			},
		}))
		stdout, _, err := executeRootCommand(t, deps, "session", "fork", "sess-src", "--message-id", "msg_3")
		if err != nil {
			t.Fatalf("session fork error = %v", err)
		}
		if captured.MessageID != "msg_3" || !strings.HasPrefix(captured.IdempotencyKey, "idem") ||
			captured.ExpectedEpoch == nil || *captured.ExpectedEpoch != 3 || *captured.ExpectedMaxSequence != 418 {
			t.Fatalf("ForkSession() request = %#v", captured)
		}
		for _, want := range []string{
			"Forked sess-src into sess-fork (codex)",
			"Origin        fork · from sess-src · through msg_3 (turn turn-3)",
			"Context       17 messages · 22.8 KiB · nothing omitted",
			"Seed          replay",
			"First prompt  staged",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("session fork output missing %q:\n%s", want, stdout)
			}
		}
	})

	t.Run("Should print the JSON outcome of a whole-session fork", func(t *testing.T) {
		t.Parallel()

		var captured SessionForkRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: deriveSourceOwner,
			forkSessionFn: func(_ context.Context, _ SessionDeriveTarget, request SessionForkRequest) (SessionDeriveRecord, error) {
				captured = request
				record := forkedRecord()
				record.Derived.OriginMessageID = ""
				return record, nil
			},
		})
		stdout, _, err := executeRootCommand(t, deps, "session", "fork", "sess-src", "--idempotency-key", "idem-f",
			"--expected-epoch", "1", "--expected-generation", "2", "--expected-max-sequence", "3", "-o", "json")
		if err != nil || captured.MessageID != "" || captured.IdempotencyKey != "idem-f" ||
			*captured.ExpectedGeneration != 2 {
			t.Fatalf("session fork error = %v request = %#v", err, captured)
		}
		var decoded SessionDeriveRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil || decoded.Derived.Kind != "fork" {
			t.Fatalf("session fork -o json = %s (%v), want the fork outcome", stdout, err)
		}
	})

	t.Run("Should reject partial fences with exit 2", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{})
		_, _, err := executeRootCommand(t, deps, "session", "fork", "sess-src", "--expected-epoch", "3")
		if err == nil || err.Error() != "cli: set all transcript fence flags together or omit all three" ||
			cliExitCodeForError(err) != 2 {
			t.Fatalf("session fork error = %v (exit %d), want the fence rule with exit 2",
				err, cliExitCodeForError(err))
		}
	})

	t.Run("Should print the Origin and native Derivation lines in session status", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			derivation contract.SessionDerivationPayload
			want       string
		}{
			{
				derivation: contract.SessionDerivationPayload{
					Kind: "fork", SourceSessionID: "sess-src", Seed: "native_fork", NativeState: "loaded",
				},
				want: "seed native_fork · loaded",
			},
			{
				derivation: contract.SessionDerivationPayload{
					Kind: "fork", SourceSessionID: "sess-src", Seed: "native_fork", NativeState: "failed",
					NativeForkError: "session/load: resource not found",
				},
				want: "seed native_fork · failed: session/load: resource not found (replayed the carried context)",
			},
		} {
			derivation := tc.derivation
			deps := newWorkspaceTestDeps(t, &stubClient{
				getSessionFn: deriveSourceSession,
				getSessionStatusFn: func(context.Context, string) (SessionStatusRecord, error) {
					return SessionStatusRecord{
						SessionID: "sess-fork", AgentName: "codex", Derivation: &derivation,
						Lineage: &contract.SessionLineagePayload{
							ParentSessionID: "sess-src", Kind: "fork", OriginAgentName: "codex",
						},
					}, nil
				},
			})
			stdout, _, err := executeRootCommand(t, deps, "session", "status", "sess-fork")
			if err != nil || !strings.Contains(stdout, "fork · from sess-src · codex") ||
				!strings.Contains(stdout, tc.want) {
				t.Fatalf("session status output = %q (%v), want Origin and %q", stdout, err, tc.want)
			}
		}
	})
}

func TestSessionDeriveCommandDaemonFailures(t *testing.T) {
	t.Parallel()

	t.Run("Should print code: message with exit 1 for a daemon derive error", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: deriveSourceOwner,
			continueSessionFn: func(context.Context, SessionDeriveTarget, SessionContinueRequest) (SessionDeriveRecord, error) {
				return SessionDeriveRecord{}, &daemonAPIError{
					statusCode: http.StatusNotFound, status: "404 Not Found",
					payload: contract.ErrorPayload{Error: `no agent named "nope"`, Code: "agent_not_found"},
				}
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "continue", "sess-src", "--agent", "nope",
			"--expected-epoch", "1", "--expected-generation", "2", "--expected-max-sequence", "3")
		if err == nil || err.Error() != `agent_not_found: no agent named "nope"` || cliExitCodeForError(err) != 1 {
			t.Fatalf("session continue error = %v (exit %d), want agent_not_found with exit 1",
				err, cliExitCodeForError(err))
		}
	})

	t.Run("Should name the committed child when the fork failed after creating it", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: deriveSourceOwner,
			forkSessionFn: func(context.Context, SessionDeriveTarget, SessionForkRequest) (SessionDeriveRecord, error) {
				_, err := parseSessionDeriveAPIError(http.StatusUnprocessableEntity, "422 Unprocessable Entity",
					[]byte(`{"error":"provider not authenticated","child_session_id":"sess-child"}`))
				return SessionDeriveRecord{}, err
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "fork", "sess-src", "--idempotency-key", "idem-f",
			"--expected-epoch", "1", "--expected-generation", "2", "--expected-max-sequence", "3")
		if err == nil || !strings.Contains(err.Error(), "provider not authenticated") ||
			!strings.Contains(err.Error(), "session sess-child was already created") ||
			!strings.Contains(err.Error(), "--idempotency-key idem-f") || cliExitCodeForError(err) != 1 {
			t.Fatalf("session fork error = %v (exit %d), want the committed child and retry key",
				err, cliExitCodeForError(err))
		}
		payload, ok := marshalStructuredExecutionError([]string{"session", "fork", "-o", "json"}, err)
		if !ok || !strings.Contains(string(payload), `"child_session_id":"sess-child"`) {
			t.Fatalf("structured error = %s (%t), want child_session_id", payload, ok)
		}
	})

	t.Run("Should reach the daemon for a replay after the source was deleted", func(t *testing.T) {
		t.Parallel()

		var captured SessionForkRequest
		var target SessionDeriveTarget
		deps := newWorkspaceTestDeps(t, repairingSourceReads(t, &stubClient{
			getSessionOwnerFn: func(context.Context, string) (contract.SessionOwner, error) {
				return contract.SessionOwner{}, &daemonAPIError{
					statusCode: http.StatusNotFound, status: "404 Not Found",
					payload: contract.ErrorPayload{Error: "session sess-gone not found"},
				}
			},
			previewSessionDeriveFn: func(context.Context, SessionDeriveTarget) (SessionDerivePreviewRecord, error) {
				t.Error("PreviewSessionDerive() called for a deleted source")
				return SessionDerivePreviewRecord{}, errors.New("unexpected preview")
			},
			forkSessionFn: func(_ context.Context, got SessionDeriveTarget, request SessionForkRequest) (SessionDeriveRecord, error) {
				target, captured = got, request
				record := forkedRecord()
				record.Session = nil
				record.Derived.Replayed, record.Derived.ChildDeleted = true, true
				return record, nil
			},
		}))
		stdout, _, err := executeRootCommand(t, deps, "session", "fork", "sess-gone",
			"--idempotency-key", "idem-f", "-o", "json")
		if err != nil {
			t.Fatalf("session fork replay error = %v", err)
		}
		if target.SessionID != "sess-gone" || target.WorkspaceRef != "/workspace/project" ||
			captured.ExpectedEpoch != nil || captured.IdempotencyKey != "idem-f" {
			t.Fatalf("ForkSession() target = %#v request = %#v, want cwd workspace without fences", target, captured)
		}
		if !strings.Contains(stdout, `"child_deleted": true`) {
			t.Fatalf("session fork replay output = %s, want child_deleted", stdout)
		}
	})

	t.Run("Should reach the daemon receipt lookup for a same-key retry when the source reads fail", func(t *testing.T) {
		t.Parallel()

		ownerFailure := &daemonAPIError{
			statusCode: http.StatusInternalServerError, status: "500 Internal Server Error",
			payload: contract.ErrorPayload{Error: "session: recover source: catalog unavailable"},
		}
		for _, tc := range []struct {
			name          string
			owner         func(context.Context, string) (contract.SessionOwner, error)
			wantWorkspace string
		}{
			{
				name: "owner read fails",
				owner: func(context.Context, string) (contract.SessionOwner, error) {
					return contract.SessionOwner{}, ownerFailure
				},
				wantWorkspace: "/workspace/project",
			},
			{name: "preview read fails", owner: deriveSourceOwner, wantWorkspace: "ws-src"},
		} {
			var target SessionDeriveTarget
			var captured SessionContinueRequest
			deps := newWorkspaceTestDeps(t, repairingSourceReads(t, &stubClient{
				getSessionOwnerFn: tc.owner,
				previewSessionDeriveFn: func(context.Context, SessionDeriveTarget) (SessionDerivePreviewRecord, error) {
					return SessionDerivePreviewRecord{}, ownerFailure
				},
				continueSessionFn: func(
					_ context.Context, got SessionDeriveTarget, request SessionContinueRequest,
				) (SessionDeriveRecord, error) {
					target, captured = got, request
					return continuedRecord(true), nil
				},
			}))
			stdout, _, err := executeRootCommand(t, deps, "session", "continue", "sess-src", "--agent", "b",
				"--idempotency-key", "idem-retry", "-o", "json")
			if err != nil {
				t.Fatalf("%s: session continue retry error = %v", tc.name, err)
			}
			if target != (SessionDeriveTarget{SessionID: "sess-src", WorkspaceRef: tc.wantWorkspace}) ||
				captured.IdempotencyKey != "idem-retry" || captured.ExpectedEpoch != nil {
				t.Fatalf("%s: ContinueSession() target = %#v request = %#v, want %s without fences",
					tc.name, target, captured, tc.wantWorkspace)
			}
			if !strings.Contains(stdout, `"replayed": true`) {
				t.Fatalf("%s: session continue retry output = %s, want the replayed outcome", tc.name, stdout)
			}
		}
	})

	t.Run("Should report a failing source owner read when no retry key was given", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, repairingSourceReads(t, &stubClient{
			getSessionOwnerFn: func(context.Context, string) (contract.SessionOwner, error) {
				return contract.SessionOwner{}, errors.New("catalog unavailable")
			},
		}))
		_, _, err := executeRootCommand(t, deps, "session", "continue", "sess-src", "--agent", "b")
		if err == nil || !strings.Contains(err.Error(), "catalog unavailable") {
			t.Fatalf("session continue error = %v, want the owner read failure", err)
		}
	})

	t.Run("Should print the promoted model code with the committed child", func(t *testing.T) {
		t.Parallel()

		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: deriveSourceOwner,
			continueSessionFn: func(context.Context, SessionDeriveTarget, SessionContinueRequest) (SessionDeriveRecord, error) {
				_, err := parseSessionDeriveAPIError(http.StatusUnprocessableEntity, "422 Unprocessable Entity",
					[]byte(`{"error":"Provider configuration is unavailable: acp: model \"gone\" is unavailable",`+
						`"code":"model_unavailable",`+
						`"diagnostic":{"code":"model_unavailable"},"child_session_id":"sess-child"}`))
				return SessionDeriveRecord{}, err
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "continue", "sess-src", "--agent", "b",
			"--message", "go", "--idempotency-key", "idem-m",
			"--expected-epoch", "1", "--expected-generation", "2", "--expected-max-sequence", "3")
		if err == nil || !strings.HasPrefix(err.Error(),
			`model_unavailable: Provider configuration is unavailable: acp: model "gone" is unavailable`) ||
			!strings.Contains(err.Error(), "session sess-child was already created") || cliExitCodeForError(err) != 1 {
			t.Fatalf("session continue error = %v (exit %d), want model_unavailable with the committed child",
				err, cliExitCodeForError(err))
		}
	})
}

type compactEventStreamClient struct {
	stream func(context.Context, string, SessionEventQuery, string, SSEHandler) error
}

func (c compactEventStreamClient) StreamSessionEvents(
	ctx context.Context,
	id string,
	query SessionEventQuery,
	lastID string,
	handler SSEHandler,
) error {
	return c.stream(ctx, id, query, lastID, handler)
}

func TestSessionCompactLanguage(t *testing.T) {
	t.Run("Should distinguish the turn outcome from the compaction outcome", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		bundle := sessionCompactBundle(sessionCompactOutcome{Command: "compact", Outcome: "turn_failed"})
		text, err := bundle.human()
		if err != nil || text != "Falha no turno de compactação" {
			t.Fatalf("compaction message = %q, %v", text, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "turn_failed") || !strings.Contains(toon, "compact") {
			t.Fatalf("compaction TOON = %q, %v", toon, err)
		}
	})
}

// The CLI waits for its own turn's terminal event even after observing compaction completion.
func TestWaitSessionCompaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ status, correction, terminal, outcome string }{
		{"completed", "", acp.EventTypeDone, "completed"},
		{"failed", "", acp.EventTypeDone, "failed"},
		{"cancelled", "", acp.EventTypeDone, "cancelled"}, //nolint:misspell // ACP wire spelling.
		{"", "", acp.EventTypeDone, "turn_completed"},
		{"", "", acp.EventTypeError, "turn_failed"},
		{"completed", "failed", acp.EventTypeDone, "failed"},
		{"failed", "completed", acp.EventTypeDone, "completed"},
	} {
		t.Run("Should report "+test.outcome+" after "+test.status+" then "+test.correction, func(t *testing.T) {
			t.Parallel()
			terminalSeen := false
			client := compactEventStreamClient{
				stream: func(_ context.Context, id string, query SessionEventQuery, _ string, handler SSEHandler) error {
					if id != "sess-1" || query.TurnID != "turn-1" || !query.Forward {
						t.Fatalf("stream scope: %s %#v", id, query)
					}
					send := func(turnID, kind, status string) error {
						event := acp.AgentEvent{Type: kind}
						if status != "" {
							event.Compaction = &acp.CompactionObservation{
								CompactionID: "c1",
								Status:       status,
								Terminal:     status == test.status,
							}
						}
						content, err := transcript.MarshalAgentEvent(event)
						if err != nil {
							t.Fatal(err)
						}
						frame, err := json.Marshal(
							SessionEventRecord{TurnID: turnID, Type: kind, Content: json.RawMessage(content)},
						)
						if err != nil {
							t.Fatal(err)
						}
						return handler(SSEEvent{Data: frame})
					}
					if err := send("other-turn", acp.EventTypeError, ""); err != nil {
						t.Fatalf("unrelated turn ended wait: %v", err)
					}
					if test.status != "" {
						if err := send("turn-1", acp.EventTypeCompaction, test.status); err != nil {
							t.Fatalf("compaction frame ended turn wait: %v", err)
						}
					}
					if test.correction != "" {
						if err := send("turn-1", acp.EventTypeCompaction, test.correction); err != nil {
							t.Fatalf("corrective snapshot ended turn wait: %v", err)
						}
					}
					terminalSeen = true
					return send("turn-1", test.terminal, "")
				},
			}
			outcome, err := waitSessionCompaction(
				t.Context(),
				client,
				contract.SessionCompactResponse{SessionID: "sess-1", PromptID: "turn-1"},
			)
			if err != nil || outcome != test.outcome || !terminalSeen {
				t.Fatalf("wait = %q, %v, terminal=%v", outcome, err, terminalSeen)
			}
		})
	}
}

// UT-046/UT-047: session subagent commands preserve documented output and errors.
func TestSubagentLanguage(t *testing.T) {
	t.Run("Should show a failed code return and its accepted retry in both languages", func(t *testing.T) {
		for _, tc := range []struct{ lang, failed, pending, files, absent, layout string }{
			{"en", "failed", "pending", "4 files", "Absent        MCP servers: linear", time.DateTime},
			{cliPortuguese, "falhou", "pendente", "4 arquivos", "Ausentes      servidores MCP: linear", "02/01/2006 15:04:05"},
		} {
			t.Setenv("COMPOZY_LANG", tc.lang)
			row := subagentCLIRecord()
			row.ParentSessionID = "parent"
			row.Computer = &hooks.SubagentComputerPayload{
				Name:       "lab",
				Connection: "connected",
				Absent:     &hooks.SubagentAbsentPayload{MCPServers: []string{"linear"}},
			}
			row.CodeReturn = &hooks.SubagentCodeReturnPayload{
				State:             "failed",
				Commits:           1,
				ChangedFilesTotal: 4,
				Merge:             "unknown",
				ExpiresAt:         new(fixedTestNow),
			}
			client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(&stubClient{}), remote: &row}
			for _, step := range []struct{ cmd, state string }{{"show", tc.failed}, {"return", tc.pending}} {
				code, out, stderr := executeRootCommandWithExit(
					t,
					newTestDeps(t, client),
					"session",
					"subagents",
					step.cmd,
					"parent",
					"sub-1",
				)
				if code != 0 || !strings.Contains(out, step.state+" · 1 commit · "+tc.files) ||
					!strings.Contains(out, fixedTestNow.Local().Format(tc.layout)) ||
					!strings.HasSuffix(strings.TrimSpace(out), tc.absent) || strings.Contains(out, "skills:") {
					t.Fatalf("%s %s: exit=%d stdout=%q stderr=%q", tc.lang, step.cmd, code, out, stderr)
				}
			}
		}
	})
	t.Run("Should translate file return details and preserve the folder UT-036", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		row := subagentCLIRecord()
		row.FileReturn = &hooks.SubagentFileReturnPayload{
			State:      "returned",
			Path:       "/home/returned",
			FilesTotal: 1,
			Bytes:      5,
		}
		got := subagentDetails(&row, fixedTestNow)
		for _, want := range []string{"Arquivos", "recebidos", "1 arquivo", "/home/returned"} {
			if !strings.Contains(got, want) {
				t.Fatalf("details = %q, missing %q", got, want)
			}
		}
	})
	t.Run("Should translate the child activity and preserve titles, branches and result text", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		row := subagentCLIRecord()
		row.Title, row.Status, row.WorkState = "active", "completed", "result_available"
		row.ChildSessionID, row.ChildActivity, row.Result = new("child-1"), "idle", new("running")
		row.Worktree = &contract.SubagentWorktreePayload{Branch: "waiting", CommitsAhead: new(1)}
		text := subagentDetails(&row, fixedTestNow)
		for _, want := range []string{"active", "concluído", "resultado disponível", "child-1 (ociosa)",
			"waiting · 1 commit à frente", "running"} {
			if !strings.Contains(text, want) {
				t.Fatalf("subagent = %q, want %q", text, want)
			}
		}
		if toon := subagentToon(row); !strings.Contains(toon, "completed") || !strings.Contains(toon, "running") {
			t.Fatalf("subagent TOON = %q", toon)
		}
	})
}

func TestSubagentCommands(t *testing.T) {
	t.Run("Should request placement messages in the human language for show and return", func(t *testing.T) {
		const (
			en   = "This computer is at its automatic limit."
			pt   = "Este computador atingiu o limite automático."
			path = "/api/workspaces/ws-subagents/subagents/sub-1"
		)
		for _, tc := range []struct{ lang, format, header, message string }{
			{"en", "human", "", en},
			{cliPortuguese, "human", cliPortuguese, pt},
			{cliPortuguese, "json", "", en},
		} {
			t.Setenv("COMPOZY_LANG", tc.lang)
			var requests []string
			transport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/profiles":
					return newHTTPResponse(http.StatusOK, `[{"name":"default","state":"active"}]`), nil
				case "/api/profiles/selection":
					return newHTTPResponse(http.StatusOK, "[]"), nil
				case "/api/workspaces/project":
					return newHTTPResponse(http.StatusOK, `{"workspace":{"id":"ws-subagents"}}`), nil
				case path, path + "/return":
					requests = append(requests, r.Method+" "+r.URL.Path)
					language := r.Header.Get("Accept-Language")
					if language != tc.header {
						return nil, fmt.Errorf("%s: Accept-Language %q, want %q", r.URL.Path, language, tc.header)
					}
					row := subagentCLIRecord()
					row.ParentSessionID = "parent"
					row.Placement = &hooks.SubagentPlacementPayload{Reason: "local_full", Message: en}
					if language == cliPortuguese {
						row.Placement.Message = pt
					}
					body, err := json.Marshal(row)
					return newHTTPResponse(http.StatusOK, string(body)), err
				default:
					return nil, fmt.Errorf("unexpected URL %s", r.URL)
				}
			})
			deps := newTestDeps(t, nil)
			deps.newClient = func(target ClientTarget) (DaemonClient, error) {
				return &daemonClient{target: target, httpClient: &http.Client{Transport: transport}}, nil
			}
			for _, verb := range []string{"show", "return"} {
				out, stderr, err := executeRootCommand(t, deps, "session", "subagents", verb,
					"parent", "sub-1", "--workspace", "project", "-o", tc.format)
				if err != nil || !strings.Contains(out, tc.message) || tc.format == "json" && !json.Valid([]byte(out)) {
					t.Fatalf("%s, %s, %s: %q, %q, %v", tc.lang, tc.format, verb, out, stderr, err)
				}
			}
			if !slices.Equal(requests, []string{"GET " + path, "GET " + path, "POST " + path + "/return"}) {
				t.Fatalf("subagent requests: %v", requests)
			}
		}
	})
	t.Run("Should preserve a remote failure in JSON output", func(t *testing.T) {
		t.Parallel()
		row := subagentCLIRecord()
		row.Status = "failed"
		row.Error = new("The requested agent reviewer is unavailable on lab.")
		row.Computer = &hooks.SubagentComputerPayload{
			Name: "lab", Failure: &hooks.SubagentFailurePayload{Code: "agent_unavailable", Name: "reviewer"},
		}
		client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(&stubClient{}), remote: &row}
		code, out, stderr := executeRootCommandWithExit(t, newTestDeps(t, client),
			"session", "subagents", "show", "sub-1", "--json")
		var got contract.SubagentPayload
		if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil || got.Computer == nil ||
			got.Computer.Failure == nil || *got.Computer.Failure != *row.Computer.Failure ||
			got.Error == nil || *got.Error != *row.Error {
			t.Fatalf("exit %d, output %s, stderr %s, error %v", code, out, stderr, err)
		}
	})
	t.Parallel()
	t.Run("Should render isolated checkout facts and unknown pull request UT-036", func(t *testing.T) {
		t.Parallel()
		row := subagentCLIRecord()
		row.Isolation = "worktree"
		row.Worktree = &contract.SubagentWorktreePayload{
			ID:                "wt",
			Name:              "test",
			Branch:            "run/test",
			BaseRef:           "main",
			BaseSHA:           "base",
			Path:              "/checkout",
			CommitsAhead:      new(2),
			DirtyFiles:        new(0),
			PullRequestStatus: "unknown",
		}
		got := subagentDetails(&row, fixedTestNow)
		for _, text := range []string{"Isolation     worktree", "Branch        run/test ← base · 2 ahead · clean", "Pull request  status unknown"} {
			if !strings.Contains(got, text) {
				t.Fatalf("missing %q in %s", text, got)
			}
		}
		row.Worktree.BaseSHA = ""
		row.Worktree.CommitsAhead = nil
		row.Worktree.DirtyFiles = nil
		got = subagentDetails(&row, fixedTestNow)
		if !strings.Contains(got, "Branch        run/test\n") || strings.Contains(got, "Base          ") ||
			strings.Contains(got, "ahead") ||
			strings.Contains(got, "clean") {
			t.Fatal(got)
		}
		row.Worktree.PullRequest = &contract.SubagentPullRequestPayload{
			Number: 731,
			State:  "open",
			URL:    "https://example.test/pull/731",
		}
		row.Worktree.ObservedAt = new(fixedTestNow)
		got = subagentDetails(&row, fixedTestNow)
		if !strings.Contains(got, "Pull request  #731 open · https://example.test/pull/731") ||
			!strings.Contains(got, "Observed      "+fixedTestNow.Format("2006-01-02 15:04:05")) {
			t.Fatal(got)
		}
	})
	t.Run("Should render the child session activity beside the child id", func(t *testing.T) {
		t.Parallel()
		row := subagentCLIRecord()
		row.ChildSessionID = new("child-1")
		row.ChildActivity = "working"
		if got := subagentDetails(&row, fixedTestNow); !strings.Contains(got, "Child         child-1 (working)\n") {
			t.Fatal(got)
		}
		row.ChildActivity = ""
		if got := subagentDetails(&row, fixedTestNow); !strings.Contains(got, "Child         child-1\n") {
			t.Fatal(got)
		}
	})
	t.Run("Should show a subagent without resolving the current directory", func(t *testing.T) {
		t.Parallel()
		client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(&stubClient{})}
		deps := newTestDeps(t, client)
		deps.getenv = func(string) string { return "" }
		code, stdout, stderr := executeRootCommandWithExit(t, deps, "session", "subagents", "show", "sub-1")
		if code != 0 || !strings.Contains(stdout, "Recommendation") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
	t.Run("Should format hours and omit missing runtime separators", func(t *testing.T) {
		t.Parallel()
		row := subagentCLIRecord()
		row.StartedAt = new(fixedTestNow.Add(-63 * time.Minute))
		if got := subagentElapsed(&row, fixedTestNow); got != "1h 03m" {
			t.Fatal(got)
		}
		if got := subagentDetails(&row, fixedTestNow); !strings.Contains(got, "Runtime       codex · gpt-6.1-sol\n") {
			t.Fatal(got)
		}
	})
	for _, tc := range []struct {
		name    string
		args    []string
		want    string
		failure bool
	}{
		{"list table", []string{"parent"}, "ID", false},
		{"list JSON", []string{"parent", "--json"}, `"next_cursor":null`, false},
		{"show workspace help", []string{"show", "--help"}, "fast path for show/cancel/delete that avoids searching across workspaces", false},
		{"cancel workspace help", []string{"cancel", "--help"}, "fast path for show/cancel/delete that avoids searching across workspaces", false},
		{"show result", []string{"show", "sub-1"}, "Result\nRecommendation", false},
		{"show JSON", []string{"show", "sub-1", "--json"}, `"subagent_id":"sub-1"`, false},
		{"cancel", []string{"cancel", "sub-1", "--reason", "done"}, "Cancel requested for sub-1 (Review).", false},
		{"cancel JSON", []string{"cancel", "sub-1", "--json"}, `"status":"cancel_requested"`, false},
		{"delete", []string{"delete", "sub-1"}, "Deleted subagent sub-1 (Review).", false},
		{"delete JSON", []string{"delete", "sub-1", "--json"}, `"subagent_id":"sub-1"`, false},
		{"rename JSON", []string{"rename", "sub-1", "New title", "-o", "json"}, `"title":"New title"`, false},
		{"archive JSON", []string{"archive", "sub-1", "-o", "json"}, `"archived_at":"`, false},
		{"unarchive JSON", []string{"unarchive", "sub-1", "-o", "json"}, `"archived_at":null`, false},
		{"delete native", []string{"delete", "native"}, "subagent_not_deletable", true},
		{"delete missing", []string{"delete", "missing"}, "subagent_not_found: subagent missing not found", true},
		{"invalid limit", []string{"parent", "--limit", "0"}, "--limit must be between 1 and 200", true},
		{"missing session", []string{"missing"}, "session_not_found", true},
		{"missing subagent", []string{"show", "missing"}, "subagent_not_found: subagent missing not found", true},
	} {
		t.Run("Should render "+tc.name, func(t *testing.T) {
			t.Parallel()
			base := &stubClient{}
			withWorkspaceResolution(base)
			client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(base)}
			deps := newTestDeps(t, client)
			exitCode, stdout, stderr := executeRootCommandWithExit(
				t,
				deps,
				append([]string{"session", "subagents"}, tc.args...)...)
			if tc.failure {
				if exitCode != 1 || !strings.Contains(stderr, tc.want) {
					t.Fatalf("exit=%d stderr=%q, want exit 1 and %q", exitCode, stderr, tc.want)
				}
				return
			}
			if exitCode != 0 || !strings.Contains(stdout, tc.want) {
				t.Fatalf("output=%s exit=%d stderr=%s, want %q", stdout, exitCode, stderr, tc.want)
			}
			if strings.HasPrefix(tc.name, "delete") {
				if len(client.deleted) != 1 || client.deleted[0].WorkspaceID != "ws-subagents" ||
					client.deleted[0].ID != "sub-1" {
					t.Fatalf("deleted calls = %+v", client.deleted)
				}
			}
			if tc.name == "list table" {
				for _, column := range []string{"TITLE", "RUNTIME", "STATUS", "ELAPSED", "codex/gpt-6.1-sol", "7s"} {
					if !strings.Contains(stdout, column) {
						t.Fatalf("missing %s in %s", column, stdout)
					}
				}
			}
			if strings.Contains(tc.name, "JSON") && strings.Contains(stdout, "workspace_resolution") {
				t.Fatalf("unexpected JSON envelope: %s", stdout)
			}
		})
	}
	t.Run("Should report each batch result in argument order and continue after an error", func(t *testing.T) {
		t.Parallel()
		for _, verb := range []string{"cancel", "delete", "archive", "unarchive"} {
			t.Run("Should process the "+verb+" batch", func(t *testing.T) {
				t.Parallel()
				base := &stubClient{}
				withWorkspaceResolution(base)
				client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(base)}
				exit, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, client),
					"session", "subagents", verb, "first", "missing", "last", "-o", "json")
				if exit != 1 || !strings.Contains(stderr, "subagent_not_found") {
					t.Fatalf("exit=%d stderr=%q", exit, stderr)
				}
				var receipts []subagentCommandReceipt
				if err := json.Unmarshal([]byte(stdout), &receipts); err != nil {
					t.Fatal(err)
				}
				if len(receipts) != 3 || receipts[0].SubagentID != "first" || receipts[0].Result == nil ||
					receipts[1].SubagentID != "missing" || receipts[1].Error == "" ||
					receipts[2].SubagentID != "last" || receipts[2].Result == nil {
					t.Fatalf("receipts = %#v", receipts)
				}
			})
		}
	})
	t.Run("Should render every batch result in TOON", func(t *testing.T) {
		t.Parallel()
		client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(&stubClient{})}
		code, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, client),
			"session", "subagents", "cancel", "sub-1", "missing", "-o", "toon")
		if code != 1 || !strings.Contains(stdout, "subagents[2]{subagent_id,status,error}:") ||
			!strings.Contains(stdout, "sub-1,cancel_requested,") || !strings.Contains(stdout, "missing,failed,") {
			t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
	t.Run("Should forward tree and process flags for each deletion", func(t *testing.T) {
		t.Parallel()
		client := &subagentCommandStub{DaemonClient: newDefaultProfileTestClient(&stubClient{})}
		code, _, stderr := executeRootCommandWithExit(t, newTestDeps(t, client),
			"session", "subagents", "delete", "sub-1", "sub-2", "--with-children", "--terminate-processes")
		if code != 0 || len(client.deleted) != 2 {
			t.Fatalf("exit=%d stderr=%q calls=%+v", code, stderr, client.deleted)
		}
		for _, call := range client.deleted {
			if !call.WithChildren || call.Processes != contract.SessionProcessesTerminate {
				t.Fatalf("delete options = %+v", call)
			}
		}
	})
	t.Run("Should forward session list visibility", func(t *testing.T) {
		t.Parallel()
		flags := sessionListFlags{subagents: "exclude"}
		query := buildSessionListQuery(flags, nil, "ws")
		if sessionListValues(query).Get("subagents") != "exclude" {
			t.Fatalf("query=%+v", query)
		}
	})
}

type subagentDeleteCall struct {
	WorkspaceID  string
	ID           string
	WithChildren bool
	Processes    contract.SessionProcessPolicy
}

type subagentCommandStub struct {
	DaemonClient
	remote  *contract.SubagentPayload
	deleted []subagentDeleteCall
}

var _ sessionSubagentsClient = (*subagentCommandStub)(nil)

func (s *subagentCommandStub) ListSessionSubagents(
	_ context.Context,
	id string,
	_ SubagentListQuery,
) (contract.SubagentListPayload, error) {
	if id == "missing" {
		return contract.SubagentListPayload{}, &session.SubagentError{
			Code: "session_not_found", Message: "session_not_found: Session missing not found.",
		}
	}
	return contract.SubagentListPayload{Subagents: []contract.SubagentPayload{subagentCLIRecord()}}, nil
}
func (s *subagentCommandStub) ReturnSubagent(ctx context.Context, ws, id string) (contract.SubagentPayload, error) {
	row, err := s.GetSubagent(ctx, ws, id)
	if err == nil && row.CodeReturn != nil {
		code := *row.CodeReturn
		code.State = "pending"
		row.CodeReturn = &code
	}
	return row, err
}

func (s *subagentCommandStub) GetSubagent(_ context.Context, _ string, id string) (contract.SubagentPayload, error) {
	if s.remote != nil && id == s.remote.SubagentID {
		return *s.remote, nil
	}
	if id == "missing" {
		return contract.SubagentPayload{}, errors.New("subagent_not_found: subagent missing not found")
	}
	row := subagentCLIRecord()
	row.SubagentID = id
	return row, nil
}

func (s *subagentCommandStub) CancelSubagent(
	_ context.Context,
	_ string,
	id, _ string,
) (contract.SubagentCancelPayload, error) {
	return contract.SubagentCancelPayload{SubagentID: id, Status: "cancel_requested"}, nil
}

func (s *subagentCommandStub) DeleteSubagent(
	_ context.Context, workspaceID, id string, withChildren bool, policy contract.SessionProcessPolicy,
) error {
	if id == "native" {
		return errors.New(
			"subagent_not_deletable: provider-native subagents cannot be deleted; stop the parent turn instead",
		)
	}
	s.deleted = append(s.deleted, subagentDeleteCall{
		WorkspaceID: workspaceID, ID: id, WithChildren: withChildren, Processes: policy,
	})
	return nil
}
func (s *subagentCommandStub) SetSubagentArchived(
	_ context.Context, _ string, id string, archived bool,
) (contract.SubagentPayload, error) {
	row := subagentCLIRecord()
	row.SubagentID = id
	if archived {
		row.ArchivedAt = new(fixedTestNow)
	}
	return row, nil
}

func (s *subagentCommandStub) RenameSubagent(
	_ context.Context, _ string, id, title string,
) (contract.SubagentPayload, error) {
	row := subagentCLIRecord()
	row.SubagentID, row.Title = id, title
	return row, nil
}

func subagentCLIRecord() contract.SubagentPayload {
	return contract.SubagentPayload{
		SubagentID:  "sub-1",
		WorkspaceID: "ws-subagents",
		Title:       "Review",
		Status:      "running",
		Runtime:     contract.SubagentRuntimePayload{Provider: "codex", Model: "gpt-6.1-sol"},
		StartedAt:   new(fixedTestNow.Add(-7 * time.Second)),
		Result:      new("Recommendation"),
	}
}

func TestSessionReplyWatchOutput(t *testing.T) {
	t.Run("Should expose waiting replies in every status format UT-047", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{getSessionStatusFn: func(context.Context, string) (SessionStatusRecord, error) {
				return SessionStatusRecord{
					SessionID: "sender",
					ReplyWatches: []contract.ReplyWatchPayload{
						{
							ID:              "rw-123",
							TargetSessionID: "target",
							MessageID:       "message",
							State:           "armed",
							CreatedAt:       time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC),
						},
					},
				}, nil
			}},
		)
		for _, format := range []string{"human", "json", "toon"} {
			output, _, err := executeRootCommand(t, deps, "session", "status", "sender", "-o", format)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{"rw-123", "target", "message", "armed"} {
				if !strings.Contains(output, value) {
					t.Fatalf("%s omits %s: %s", format, value, output)
				}
			}
			if format == "human" && !strings.Contains(output, "Waiting for replies") {
				t.Fatal(output)
			}
		}
	})
}

type sessionLayoutStubClient struct {
	*stubClient
	calls []string
}

func (s *sessionLayoutStubClient) record(call string) contract.SessionFoldersResponse {
	s.calls = append(s.calls, call)
	return contract.SessionFoldersResponse{Folders: []contract.SessionFolderPayload{
		{ID: "sfold-1", Name: "Release", SessionCount: 1},
	}}
}

func (s *sessionLayoutStubClient) ListSessionFolders(
	_ context.Context,
	workspace string,
) (contract.SessionFoldersResponse, error) {
	return s.record("list " + workspace), nil
}

func (s *sessionLayoutStubClient) CreateSessionFolder(
	_ context.Context,
	workspace string,
	name string,
) (contract.SessionFolderResponse, error) {
	s.record("create " + workspace + " " + name)
	return contract.SessionFolderResponse{Folder: contract.SessionFolderPayload{ID: "sfold-1", Name: name}}, nil
}

func (s *sessionLayoutStubClient) RenameSessionFolder(
	_ context.Context,
	workspace string,
	folderID string,
	name string,
) (contract.SessionFolderResponse, error) {
	s.record("rename " + workspace + " " + folderID + " " + name)
	return contract.SessionFolderResponse{Folder: contract.SessionFolderPayload{ID: folderID, Name: name}}, nil
}

func (s *sessionLayoutStubClient) DeleteSessionFolder(
	_ context.Context,
	workspace string,
	folderID string,
) (contract.SessionFoldersResponse, error) {
	return s.record("delete " + workspace + " " + folderID), nil
}

func (s *sessionLayoutStubClient) ReorderSessionFolders(
	_ context.Context,
	workspace string,
	folderIDs []string,
) (contract.SessionFoldersResponse, error) {
	return s.record("reorder-folders " + workspace + " " + strings.Join(folderIDs, ",")), nil
}

func (s *sessionLayoutStubClient) MoveSession(
	_ context.Context,
	sessionID string,
	folderID string,
) (contract.SessionFoldersResponse, error) {
	return s.record("move " + sessionID + " " + folderID), nil
}

func (s *sessionLayoutStubClient) ReorderSessions(
	_ context.Context,
	workspace string,
	request contract.ReorderSessionsRequest,
) (contract.SessionFoldersResponse, error) {
	return s.record(
		"reorder-sessions " + workspace + " " + request.FolderID + " " + strings.Join(request.SessionIDs, ","),
	), nil
}

func TestSessionOrganizationLanguage(t *testing.T) {
	t.Run("Should keep label names, group names and cursors intact in localized rows", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		catalog := store.SessionLabelCatalog{
			Revision: "rev",
			Groups:   []store.SessionLabelGroup{{ID: "group", Name: "single", Mode: "multiple"}},
			Labels:   []store.SessionLabel{{ID: "id", Name: "active", Color: "blue"}},
			Page:     &store.SessionLabelPage{HasMore: true, NextCursor: "unknown"},
		}
		want := []string{
			"rev",
			"single  seleção múltipla  group",
			"Sem grupo  active  blue  id",
			"Próximo cursor  unknown",
		}
		if got := OutputHuman.sessionLabelCatalogLines(catalog); !slices.Equal(got, want) {
			t.Fatalf("localized catalog = %q", got)
		}
		want = []string{"rev", "single  multiple  group", "Ungrouped  active  blue  id", "Next cursor  unknown"}
		if got := OutputToon.sessionLabelCatalogLines(catalog); !slices.Equal(got, want) {
			t.Fatalf("TOON catalog = %q", got)
		}
	})

	t.Run("Should group folder counts only in human output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		folder := contract.SessionFolderPayload{ID: "1234", Name: "single", Position: 1, SessionCount: 1234}
		if got := OutputHuman.sessionFolderRow(folder); !slices.Equal(got, []string{"1234", "single", "1", "1.234"}) {
			t.Fatalf("localized folder = %q", got)
		}
		if got := OutputToon.sessionFolderRow(folder); got[3] != "1234" {
			t.Fatalf("TOON folder = %q", got)
		}
	})
}

func TestSessionLayoutCommands(t *testing.T) {
	t.Parallel()

	t.Run("Should route folder, move, and reorder commands to the workspace layout API", func(t *testing.T) {
		t.Parallel()
		stub := &stubClient{}
		withWorkspaceResolution(stub)
		client := &sessionLayoutStubClient{stubClient: stub}
		deps := newTestDeps(t, client)
		commands := [][]string{
			{"session", "folder", "create", "Release", "--workspace", "ws-1"},
			{"session", "folder", "rename", "sfold-1", "Shipped", "--workspace", "ws-1"},
			{"session", "folder", "reorder", "sfold-2", "sfold-1", "--workspace", "ws-1"},
			{"session", "move", "sess-1", "--folder", "sfold-1"},
			{"session", "move", "sess-1"},
			{"session", "reorder", "sess-2", "sess-1", "--folder", "sfold-1", "--workspace", "ws-1"},
			{"session", "folder", "delete", "sfold-1", "--workspace", "ws-1"},
			{"session", "folder", "list", "--workspace", "ws-1", "-o", "json"},
		}
		var stdout string
		for _, args := range commands {
			out, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatalf("%v error = %v", args, err)
			}
			stdout = out
		}
		want := []string{
			"create ws-1 Release",
			"rename ws-1 sfold-1 Shipped",
			"reorder-folders ws-1 sfold-2,sfold-1",
			"move sess-1 sfold-1",
			"move sess-1 ",
			"reorder-sessions ws-1 sfold-1 sess-2,sess-1",
			"delete ws-1 sfold-1",
			"list ws-1",
		}
		if !slices.Equal(client.calls, want) {
			t.Fatalf("layout calls = %#v, want %#v", client.calls, want)
		}
		var listed contract.SessionFoldersResponse
		if err := json.Unmarshal([]byte(stdout), &listed); err != nil {
			t.Fatalf("json.Unmarshal(folder list) error = %v; stdout=%s", err, stdout)
		}
		if len(listed.Folders) != 1 || listed.Folders[0].SessionCount != 1 {
			t.Fatalf("folder list output = %#v", listed)
		}
	})
}

func TestSessionListAllProjectsColumn(t *testing.T) {
	t.Parallel()
	t.Run("Should retain session columns and name project and User rows", func(t *testing.T) {
		t.Parallel()
		page := SessionListPage{Sessions: []SessionRecord{
			{ID: "sess-user", WorkspaceID: ""},
			{ID: "sess-project", WorkspaceID: "ws-1", WorkspacePath: "/project"},
		}}
		bundle := sessionListBundle(
			page,
			func() time.Time { return fixedTestNow },
			map[string]string{"": "User", "ws-1": "Example"},
		)
		human, err := bundle.human()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"PROJECT", "User", "Example", "sess-user", "sess-project", "/project", "Workspace"} {
			if !strings.Contains(human, want) {
				t.Fatalf("output %q lacks %q", human, want)
			}
		}
	})
}

func TestSessionListTerminalColumns(t *testing.T) {
	t.Parallel()
	for _, wide := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should select the columns of a terminal with wide %t", wide), func(t *testing.T) {
			t.Parallel()
			cmd := &cobra.Command{}
			addWideTableFlag(cmd)
			if err := cmd.Flags().Set(wideTableFlagName, strconv.FormatBool(wide)); err != nil {
				t.Fatal(err)
			}
			bundle := sessionListBundle(
				SessionListPage{
					Sessions: []SessionRecord{
						{ID: "sess-child", Name: "Fix the build", ProfileName: "work", Branch: "main"},
					},
					Ancestors: []SessionRecord{{ID: "sess-parent", ProfileName: "work"}},
				},
				func() time.Time { return fixedTestNow },
			)
			bundle.fitTable(cmd, 100)
			human, err := bundle.human()
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"sess-child", "Fix the build", "sess-parent"} {
				if !strings.Contains(human, want) {
					t.Fatalf("output lacks %q:\n%s", want, human)
				}
			}
			for _, column := range []string{"Profile", "BRANCH", "REVIEW"} {
				if strings.Contains(human, column) != wide {
					t.Fatalf("output shows column %q = %t, want %t:\n%s", column, !wide, wide, human)
				}
			}
		})
	}
}

// Invariant: PR reads use the cached session projection and refresh explicitly invokes the forge route.
// Owner: CLI session commands; canonical session suite.
func TestSessionPullRequestCommand(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"human", "json"} {
		t.Run("Should reject a branchless cached read in "+format, func(t *testing.T) {
			t.Parallel()
			client := &stubClient{
				getSessionFn: func(_ context.Context, id string) (SessionRecord, error) { return SessionRecord{ID: id}, nil },
			}
			withWorkspaceResolution(client)
			args := []string{"session", "pr", "sess-1"}
			if format == "json" {
				args = append(args, "-o", "json")
			}
			stdout, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
			if err == nil || !strings.Contains(err.Error(), "session_branch_unavailable") ||
				cliExitCodeForError(err) != 1 ||
				stdout != "" {
				t.Fatalf("branchless output=%q error=%v exit=%d", stdout, err, cliExitCodeForError(err))
			}
		})
	}

	t.Run("Should distinguish cached and explicit refresh output", func(t *testing.T) {
		t.Parallel()
		client := &pullRequestCLIStub{
			stubClient: &stubClient{getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
				return SessionRecord{
					ID:          id,
					Branch:      "topic",
					PullRequest: &contract.SessionPullRequestPayload{Number: 42, State: session.PullRequestOpen},
				}, nil
			}},
		}
		withWorkspaceResolution(client.stubClient)
		deps := newWorkspaceTestDeps(t, client)
		stdout, _, err := executeRootCommand(t, deps, "session", "pr", "sess-1", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var result contract.SessionPullRequestResponse
		if err = json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatal(err)
		}
		if result.Branch != "topic" || result.PullRequest == nil || result.PullRequest.Number != 42 ||
			client.refreshed {
			t.Fatalf("cached=%#v refreshed=%t", result, client.refreshed)
		}
		stdout, _, err = executeRootCommand(t, deps, "session", "pr", "sess-1", "--refresh", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal([]byte(stdout), &result); err != nil {
			t.Fatal(err)
		}
		if !client.refreshed || result.PullRequest.Number != 43 {
			t.Fatalf("refresh=%#v", result)
		}
	})
}

type pullRequestCLIStub struct {
	*stubClient
	refreshed bool
}

func (c *pullRequestCLIStub) RefreshSessionPullRequest(
	_ context.Context,
	id string,
) (contract.SessionPullRequestResponse, error) {
	c.refreshed = true
	return contract.SessionPullRequestResponse{
		SessionID:   id,
		Branch:      "topic",
		PullRequest: &contract.SessionPullRequestPayload{Number: 43},
	}, nil
}

// Invariant: session worktree commands preserve identity and forward an explicit
// or observed binding fence. Owner: CLI boundary; canonical session command suite.
func TestSessionWorktreeCommands(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name             string
		args             []string
		target, expected string
		reads            int
	}{
		{name: "bind with observed fence", args: []string{"bind", "sess-1", "wt-next"}, target: "wt-next", expected: "wt-current", reads: 1},
		{name: "unbind with observed fence", args: []string{"unbind", "sess-1"}, expected: "wt-current", reads: 1},
		{name: "bind with explicit root fence", args: []string{"bind", "sess-1", "wt-next", "--expected-worktree="}, target: "wt-next"},
	} {
		t.Run("Should "+tc.name, func(t *testing.T) {
			t.Parallel()
			reads, calls := 0, 0
			deps := newWorkspaceTestDeps(t, &stubClient{
				getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
					reads++
					return SessionRecord{ID: id, WorktreeID: "wt-current"}, nil
				},
				changeSessionWorktreeFn: func(_ context.Context, id, ref, expected string) (SessionRecord, error) {
					calls++
					if id != "sess-1" || ref != tc.target || expected != tc.expected {
						t.Fatalf("mutation=%q,%q,%q", id, ref, expected)
					}
					return SessionRecord{ID: id, WorktreeID: ref}, nil
				},
			})
			args := append([]string{"session", "worktree"}, tc.args...)
			args = append(args, "-o", "json")
			output, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			var result SessionRecord
			if err := json.Unmarshal([]byte(output), &result); err != nil {
				t.Fatal(err)
			}
			if result.ID != "sess-1" || result.WorktreeID != tc.target || reads != tc.reads || calls != 1 {
				t.Fatalf("result=%#v reads=%d calls=%d", result, reads, calls)
			}
		})
	}
}

// Invariant: lifecycle CLI choices reach the daemon without changing the default keep policy.
// Owning layer/canonical suite: CLI session commands; transport encoding has separate client coverage.
func TestSessionLifecycleProcessPolicy(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"stop", "archive", "remove"} {
		for _, policy := range []contract.SessionProcessPolicy{"", "keep", "terminate"} {
			t.Run("Should forward "+operation+" process policy "+string(policy), func(t *testing.T) {
				t.Parallel()
				var got contract.SessionProcessPolicy
				called := false
				record := SessionRecord{ID: "sess-1", State: session.StateStopped}
				client := &stubClient{
					getSessionFn: func(context.Context, string) (SessionRecord, error) { return record, nil },
					stopSessionFn: func(_ context.Context, _ string, _, _ bool, p contract.SessionProcessPolicy) (SessionStopRecord, error) {
						got, called = p, true
						return SessionStopRecord{Verified: true, State: session.StateStopped}, nil
					},
					archiveSessionFn: func(
						_ context.Context, _ string, _ bool, _ bool, p contract.SessionProcessPolicy,
					) (SessionRecord, error) {
						got, called = p, true
						return record, nil
					},
					deleteSessionFn: func(_ context.Context, _ string, _ bool, p contract.SessionProcessPolicy) error {
						got, called = p, true
						return nil
					},
				}
				args := []string{"session", operation, "sess-1", "-o", "json"}
				if policy != "" {
					args = append(args, "--"+string(policy)+"-processes")
				}
				_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
				if err != nil || !called || got != policy {
					t.Fatalf("policy=%q called=%t error=%v, want %q", got, called, err, policy)
				}
			})
		}
	}
}

func TestSessionProcessLanguage(t *testing.T) {
	t.Run("Should keep the exact stop arguments and command in localized process lists", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		process := contract.SessionProcessPayload{
			PID: 12345, StartedAt: fixedTestNow.Add(321 * time.Nanosecond), Kind: "background",
			Command: "running", Ports: []int{12345},
		}
		row := OutputHuman.sessionProcessRow(process)
		if row[0] != "12345" || row[1] != "em segundo plano" || row[2] != process.Command ||
			row[3] != "12345" || row[4] != process.StartedAt.Format(time.RFC3339Nano) {
			t.Fatalf("process row = %q", row)
		}
		if toon := OutputToon.sessionProcessRow(process); toon[1] != "background" || toon[4] != row[4] {
			t.Fatalf("TOON process row = %q", toon)
		}
	})
}

// Invariant: an unsupported host cannot report successful CLI termination.
// Owning layer/canonical suite: CLI session command exit status.
func TestSessionProcessStopUnsupported(t *testing.T) {
	t.Parallel()
	t.Run("Should report unsupported termination with a failing exit status", func(t *testing.T) {
		t.Parallel()
		client := &unsupportedProcessClient{DaemonClient: withWorkspaceResolution(&stubClient{})}
		output, _, err := executeRootCommand(
			t,
			newWorkspaceTestDeps(t, client),
			"session",
			"processes",
			"stop",
			"sess-1",
			"--all",
			"-o",
			"json",
		)
		if err == nil || !strings.Contains(err.Error(), "unsupported") ||
			!strings.Contains(output, `"supported": false`) {
			t.Fatalf("output=%s error=%v", output, err)
		}
	})
}

type unsupportedProcessClient struct {
	DaemonClient
	sessionProcessesClient
}

func (*unsupportedProcessClient) TerminateSessionProcesses(
	context.Context,
	string,
	contract.TerminateSessionProcessesRequest,
) (contract.TerminateSessionProcessesResponse, error) {
	return contract.TerminateSessionProcessesResponse{Supported: false, Results: []contract.SessionProcessResult{}}, nil
}

func TestSessionPendingDescendants(t *testing.T) {
	t.Parallel()
	t.Run("Should forward descendants and preserve the original session identity", func(t *testing.T) {
		t.Parallel()
		expiresAt := fixedTestNow.Add(12 * time.Hour)
		want := SessionInteractionsRecord{
			Interactions: []contract.PendingInteractionPayload{
				{SessionID: "child", InteractionID: "interaction", ProviderRequestID: "request", ExpiresAt: &expiresAt},
			},
		}
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				listSessionPendingInteractionsFn: func(_ context.Context, id string, descendants bool) (SessionInteractionsRecord, error) {
					if id != "parent" || !descendants {
						t.Fatalf("query = %q/%v", id, descendants)
					}
					return want, nil
				},
			},
		)
		stdout, _, err := executeRootCommand(t, deps, "session", "pending", "parent", "--descendants", "-o", "json")
		if err != nil {
			t.Fatal(err)
		}
		var got SessionInteractionsRecord
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("pending = %#v", got)
		}
		bundle := sessionInteractionsBundle(want)
		human, err := bundle.human()
		if err != nil || !strings.Contains(human, "child") ||
			!strings.Contains(human, expiresAt.UTC().Format(time.RFC3339)) {
			t.Fatalf("pending human = %q, %v", human, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "child") ||
			!strings.Contains(toon, expiresAt.UTC().Format(time.RFC3339)) {
			t.Fatalf("pending toon = %q, %v", toon, err)
		}
	})
}

func TestSessionChangesLanguage(t *testing.T) {
	t.Run("Should localize the summary and keep paths and patches intact", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		record := sessionChangesRecord{
			Truncated: true, Totals: contract.ChangeTotalsPayload{Files: 1, Additions: 1234, Partial: true},
			Files: []contract.FileChangePayload{{Path: "active", Status: "modified", Generated: true}},
			Patches: []contract.ChangePatchPayload{
				{Path: "active", Patch: "diff --git a/active b/active\n+running\n"},
				{Path: "unknown"},
			},
		}
		report := sessionChangesTable(record)
		for _, want := range []string{
			"active (gerado)", "Resumo limitado a 1 arquivo.", "Os totais indicam os valores mínimos.",
			"1 arquivo alterado, +1.234 −0", record.Patches[0].Patch, "unknown (patch indisponível)",
		} {
			if !strings.Contains(report, want) {
				t.Fatalf("missing %q in %s", want, report)
			}
		}
	})
}

func TestSessionChanges(t *testing.T) {
	t.Run("Should disclose incomplete reports and unavailable patches", func(t *testing.T) {
		t.Parallel()
		record := sessionChangesRecord{
			Truncated: true, Totals: contract.ChangeTotalsPayload{Files: 3, Additions: 5, Partial: true},
			Files: []contract.FileChangePayload{{Path: "a.go", Status: "modified"}},
			Patches: []contract.ChangePatchPayload{
				{Path: "large.go", TooLarge: true},
				{Path: "missing.go"},
				{Path: "secret.env", Sensitive: true},
				{Path: "a.go", Patch: "diff --git a/a.go b/a.go\n"},
			},
		}
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				sessionChangesFn: func(context.Context, string, sessionChangesOptions) (sessionChangesRecord, error) { return record, nil },
			},
		)
		stdout, _, err := executeRootCommand(t, deps, "session", "changes", "sess-1")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Summary truncated at 1 file.", "Totals are a lower bound.", "large.go (patch too large to display)", "missing.go (patch unavailable)", "secret.env (sensitive)", "diff --git a/a.go b/a.go"} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("missing %q in %s", want, stdout)
			}
		}
		for _, flags := range [][]string{{"--json"}, {"-o", "jsonl"}} {
			args := append([]string{"session", "changes", "sess-1"}, flags...)
			stdout, _, err = executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			var got sessionChangesRecord
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, record) {
				t.Fatalf("structured report changed for %v: %+v", flags, got)
			}
		}
	})

	t.Run("Should return requested patches beyond the capped summary", func(t *testing.T) {
		t.Parallel()
		calls := 0
		client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock")}
		client.httpClient = &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			body := `{"id":"sess-1","workspace_id":"ws-1"}`
			if strings.HasSuffix(req.URL.Path, "/changes") {
				calls++
				body = `{"revision":"same","truncated":true,"files":[{"path":"a.go","fingerprint":"visible"}]}`
			}
			if strings.HasSuffix(req.URL.Path, "/patches") {
				body = `{"revision":"same","patches":[{"path":"zz-last.go","fingerprint":"stable","patch":"diff"}]}`
			}
			return &http.Response{
				StatusCode: 200,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})}
		result, err := client.SessionChanges(
			t.Context(),
			"sess-1",
			sessionChangesOptions{Scope: "uncommitted", Paths: []string{"zz-last.go"}},
		)
		if err != nil || calls != 1 || len(result.Patches) != 1 || result.Patches[0].Path != "zz-last.go" {
			t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
		}
	})

	t.Run("Should retain unavailable items alongside fenced patches", func(t *testing.T) {
		t.Parallel()
		calls := 0
		client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock")}
		client.httpClient = &http.Client{Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			body := `{"id":"sess-1","workspace_id":"ws-1"}`
			if strings.HasSuffix(req.URL.Path, "/changes") {
				calls++
				body = `{"revision":"same","files":[{"path":"a.go","fingerprint":"visible"}]}`
			}
			if strings.HasSuffix(req.URL.Path, "/patches") {
				body = `{"revision":"same","patches":[{"path":"a.go","fingerprint":"visible","patch":"diff"},{"path":"foo","fingerprint":"","patch":""}]}`
			}
			return &http.Response{
				StatusCode: 200,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})}
		result, err := client.SessionChanges(
			t.Context(),
			"sess-1",
			sessionChangesOptions{Scope: "uncommitted", Paths: []string{"a.go", "foo"}},
		)
		if err != nil || calls != 1 || len(result.Patches) != 2 || result.Patches[0].Path != "a.go" ||
			result.Patches[1].Path != "foo" {
			t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
		}
	})

	for _, continuous := range []bool{false, true} {
		t.Run(fmt.Sprintf("Should retry mixed fingerprints continuous=%v", continuous), func(t *testing.T) {
			t.Parallel()
			summaries, patches := 0, 0
			client := &daemonClient{target: LocalClientTarget("/tmp/compozy.sock")}
			client.httpClient = &http.Client{
				Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
					body := `{"id":"sess-1","workspace_id":"ws-1"}`
					switch {
					case strings.HasSuffix(req.URL.Path, "/patches"):
						patches++
						fingerprint := fmt.Sprint(summaries)
						if continuous || summaries == 1 {
							fingerprint = "newer"
						}
						body = fmt.Sprintf(
							`{"revision":"same","patches":[{"path":"a.go","fingerprint":%q}]}`,
							fingerprint,
						)
					case strings.HasSuffix(req.URL.Path, "/changes"):
						summaries++
						body = fmt.Sprintf(
							`{"revision":"same","files":[{"path":"a.go","fingerprint":%q}]}`,
							fmt.Sprint(summaries),
						)
					}
					return &http.Response{
						StatusCode: 200,
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(body)),
					}, nil
				}),
			}
			result, err := client.SessionChanges(
				t.Context(),
				"sess-1",
				sessionChangesOptions{Scope: "uncommitted", Paths: []string{"a.go"}},
			)
			if summaries != 2 || patches != 2 {
				t.Fatalf("requests summary=%d patches=%d", summaries, patches)
			}
			if continuous {
				api, ok := errors.AsType[*daemonAPIError](err)
				if !ok || api.payload.Code != "changes_stale" {
					t.Fatalf("error=%v", err)
				}
				deps := newWorkspaceTestDeps(
					t,
					&stubClient{
						sessionChangesFn: func(context.Context, string, sessionChangesOptions) (sessionChangesRecord, error) { return result, err },
					},
				)
				_, _, commandErr := executeRootCommand(t, deps, "session", "changes", "sess-1")
				if commandErr == nil || !strings.Contains(commandErr.Error(), "changes_stale") {
					t.Fatalf("command error=%v", commandErr)
				}
				exit, ok := errors.AsType[*commandExitError](commandErr)
				if !ok || exit.cliExitCode() != 1 {
					t.Fatalf("exit error=%v", commandErr)
				}
			} else if err != nil || result.Files[0].Fingerprint != result.Patches[0].Fingerprint {
				t.Fatalf("mixed result: %+v %v", result, err)
			}
		})
	}

	t.Parallel()
	t.Run("Should render summary and forward patch options", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				sessionChangesFn: func(_ context.Context, id string, options sessionChangesOptions) (sessionChangesRecord, error) {
					if id != "sess-1" || options.Scope != "uncommitted" || len(options.Paths) != 1 ||
						options.Paths[0] != "c.go" ||
						!options.Reveal {
						t.Fatalf("request: %s %+v", id, options)
					}
					return sessionChangesRecord{
						Scope:  "uncommitted",
						Files:  []contract.FileChangePayload{{Path: "c.go", Status: "M", Additions: 3}},
						Totals: contract.ChangeTotalsPayload{Files: 1, Additions: 3},
					}, nil
				},
			},
		)
		stdout, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"changes",
			"sess-1",
			"--scope",
			"uncommitted",
			"--patch",
			" c.go ",
			"--reveal",
		)
		if err != nil || !strings.Contains(stdout, "c.go") || !strings.Contains(stdout, "1 files changed, +3") {
			t.Fatalf("output %s error %v", stdout, err)
		}
	})
	t.Run("Should preserve structured output and errors", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				sessionChangesFn: func(_ context.Context, _ string, options sessionChangesOptions) (sessionChangesRecord, error) {
					if options.Base != "" {
						return sessionChangesRecord{}, errors.New("base ref not found (base_not_found)")
					}
					return sessionChangesRecord{Revision: "sha256:test"}, nil
				},
			},
		)
		stdout, _, err := executeRootCommand(t, deps, "session", "changes", "sess-1", "--json")
		if err != nil || !strings.Contains(stdout, `"revision": "sha256:test"`) {
			t.Fatalf("output %s error %v", stdout, err)
		}
		_, _, err = executeRootCommand(t, deps, "session", "changes", "sess-1", "--base", "missing")
		if err == nil || !strings.Contains(err.Error(), "base_not_found") {
			t.Fatalf("error %v", err)
		}
	})
}

func TestSessionSideLanguage(t *testing.T) {
	t.Run("Should preserve names and identifiers in side chat output", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		opened := sideOpenedText("active", "idle", "replay", true)
		if !strings.Contains(opened, "active aberta em idle") ||
			!strings.Contains(opened, "turno principal em andamento") {
			t.Fatalf("opened side chat = %q", opened)
		}
		bundle := sessionSidesBundle("source", contract.SessionSidesResponse{
			Sides: []contract.SessionSideItemPayload{{ID: "id", Name: "running", State: "active"}},
		}, nil)
		text, err := bundle.human()
		if err != nil || !strings.Contains(text, "running") || !strings.Contains(text, "ativa") {
			t.Fatalf("side list = %q, %v", text, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "active") || strings.Contains(toon, "ativa") {
			t.Fatalf("side TOON = %q, %v", toon, err)
		}
	})
	t.Run("Should translate the CLI context without changing the cause", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := sideReplayAttachmentID(ctx, "file")
		text, ok := renderHumanExecutionError(err)
		if !ok || !errors.Is(err, context.Canceled) || !strings.Contains(text, "anexo da conversa paralela") ||
			!strings.HasSuffix(text, ": operação cancelada") ||
			err.Error() != "cli: replay side attachment: "+context.Canceled.Error() {
			t.Fatalf("attachment error = %q, %v", text, err)
		}
	})
}

func TestSessionSideCommands(t *testing.T) {
	t.Parallel()
	// UT-016 and IT-007 cover the routing read, local stale-target refusal and both typed errors.
	for _, phase := range []string{"success", "root", "missing", "stale", "rolled_back", "post_commit_cleanup"} {
		t.Run("Should route side deletion and decode "+phase, func(t *testing.T) {
			t.Parallel()
			calls := 0
			c := daemonClient{target: ClientTarget{computerID: "peer"}, httpClient: &http.Client{
				Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					code := http.StatusOK
					var body string
					switch r.Method + " " + r.URL.Path {
					case "GET /c/peer/api/sessions/side":
						body = `{"session":{"id":"side","workspace_id":"ws","lineage":{"kind":"side","parent_session_id":"main"}}}`
						if phase == "root" {
							body = `{"session":{"id":"side","workspace_id":"ws"}}`
						}
					case "GET /c/peer/api/workspaces/ws/sessions/main/sides":
						if r.URL.Query().Get("archived") != "true" {
							t.Fatal("side deletion must include closed side chats")
						}
						body = `{"sides":[{"id":"other","delete_family_revision":"wrong"},{"id":"side","delete_family_revision":"rev+1"}]}`
						if phase == "missing" {
							body = `{"sides":[{"id":"other","delete_family_revision":"wrong"}]}`
						}
					case "DELETE /c/peer/api/workspaces/ws/sessions/main/sides/side":
						if got := r.URL.Query().Get("expected_family_revision"); got != "rev+1" {
							t.Fatalf("expected_family_revision = %q", got)
						}
						if phase == "stale" {
							code = http.StatusConflict
							body = `{"code":"session_side_family_changed","error":"Family changed."}`
							break
						}
						body = `{"deleted_session_id":"side","deleted_predecessor_ids":["old"],"deleted_subagent_ids":["child"]}`
						if phase != "success" {
							code = http.StatusInternalServerError
							ids := "[]"
							if phase == "post_commit_cleanup" {
								ids = `["side","old","child"]`
							}
							body = fmt.Sprintf(
								`{"code":"session_delete_partial","phase":%q,"message":"failed","failed_id":"side","deleted_ids":%s}`,
								phase,
								ids,
							)
						}
					case "POST /c/peer/api/workspaces/ws/sessions/side/promote":
						body = `{"session":{"id":"side"},"former_parent_session_id":"main"}`
					default:
						t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
					}
					return &http.Response{
						StatusCode: code,
						Status:     http.StatusText(code),
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(body)),
					}, nil
				}),
			}}
			result, err := c.DeleteSessionSide(t.Context(), "", "side")
			switch phase {
			case "root":
				if api, ok := errors.AsType[*daemonAPIError](
					err,
				); !ok || api.payload.Code != "session_not_side" ||
					calls != 1 {
					t.Fatalf("root = %v, calls = %d", err, calls)
				}
			case "missing", "stale":
				wantCalls := 2
				if phase == "stale" {
					wantCalls = 3
				}
				api, ok := errors.AsType[*daemonAPIError](err)
				if !ok || api.payload.Code != "session_side_family_changed" || calls != wantCalls {
					t.Fatalf("%s = %v, calls = %d", phase, err, calls)
				}
			case "success":
				if err != nil || result.DeletedSessionID != "side" ||
					!slices.Equal(result.DeletedPredecessorIDs, []string{"old"}) ||
					!slices.Equal(result.DeletedSubagentIDs, []string{"child"}) {
					t.Fatalf("delete = %+v, %v", result, err)
				}
				promoted, err := c.PromoteSessionSide(t.Context(), "", "side")
				if err != nil || promoted.Session.ID != "side" || promoted.FormerParentSessionID != "main" {
					t.Fatalf("promote = %+v, %v", promoted, err)
				}
			default:
				partial, ok := errors.AsType[*sideDeleteAPIError](err)
				if !ok || partial.payload.Phase != phase || partial.payload.FailedID != "side" ||
					(len(partial.payload.DeletedIDs) == 0) != (phase == "rolled_back") {
					t.Fatalf("partial = %v", err)
				}
				data, ok := marshalStructuredExecutionError(
					[]string{"session", "side", "delete", "side", "--json"},
					err,
				)
				var wire contract.DeleteSideFamilyPartialErrorPayload
				if !ok || json.Unmarshal(data, &wire) != nil || !reflect.DeepEqual(wire, partial.payload) {
					t.Fatalf("structured error = %s", data)
				}
			}
		})
	}

	// UT-014 verifies the complete CLI request, including an attachment-only question.
	t.Run("Should forward runtime options and ordered source and uploaded attachments", func(t *testing.T) {
		t.Parallel()
		var got contract.OpenSessionSideRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: func(context.Context, string) (contract.SessionOwner, error) {
				return contract.SessionOwner{WorkspaceID: "ws-test"}, nil
			},
			uploadSessionAttachmentFn: func(_ context.Context, id, path string) (SessionAttachmentRecord, error) {
				if id != "source" || path != "file.txt" {
					t.Fatalf("upload = %q, %q", id, path)
				}
				return SessionAttachmentRecord{ID: "att-uploaded"}, nil
			},
			openSessionSideFn: func(_ context.Context, _ SessionDeriveTarget, request contract.OpenSessionSideRequest) (SessionDeriveRecord, error) {
				got = request
				return SessionDeriveRecord{}, nil
			},
		})
		id := "att_" + strings.Repeat("a", 64)
		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"side",
			"open",
			"source",
			"--agent",
			"b",
			"--provider",
			"codex",
			"--model",
			"gpt-6-astra",
			"--reasoning-effort",
			"high",
			"--speed",
			"fast",
			"--acp-option",
			"context=large",
			"--acp-option",
			"budget=expanded",
			"--attachment",
			id,
			"--attachment",
			"file.txt",
		)
		if err != nil ||
			got.AgentName != "b" ||
			got.Message != "" ||
			got.Runtime == nil ||
			got.Runtime.Provider != "codex" ||
			got.Runtime.Model != "gpt-6-astra" ||
			got.Runtime.ReasoningEffort != "high" ||
			got.Runtime.Speed != "fast" ||
			len(got.Runtime.ACPOptions) != 2 ||
			got.Runtime.ACPOptions[0].ID != "context" ||
			got.Runtime.ACPOptions[1].ValueID != "expanded" ||
			len(got.Attachments) != 2 ||
			got.Attachments[0] != id ||
			got.Attachments[1] != "att-uploaded" {
			t.Fatalf("side request = %+v, %v", got, err)
		}
	})

	// Invariant: automation receives every side record and a recoverable generated retry identity.
	// Owner: CLI output; canonical suite: TestSessionSideCommands.
	t.Run("Should render side records and an explicit empty TOON list", func(t *testing.T) {
		t.Parallel()
		response := contract.SessionSidesResponse{Sides: []contract.SessionSideItemPayload{
			{ID: "side-one", Name: "First side", State: "active"},
			{ID: "side-two", Name: "Second side", State: "stopped"},
		}}
		output, err := sessionSidesBundle("source", response, time.Now).toon()
		if err != nil || !strings.Contains(output, "sides[2]{id,name,state}:") ||
			!strings.Contains(
				output,
				"side-one,First side,active",
			) || !strings.Contains(output, "side-two,Second side,stopped") {
			t.Fatalf("side TOON = %q, %v", output, err)
		}
		empty, err := sessionSidesBundle("source", contract.SessionSidesResponse{}, time.Now).toon()
		if err != nil || !strings.Contains(empty, "sides[0]{id,name,state}:") || !strings.Contains(empty, "(empty)") {
			t.Fatalf("empty side TOON = %q, %v", empty, err)
		}
	})
	t.Run("Should cancel side attachment replay before opening or reading the file", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := sideReplayAttachmentID(ctx, filepath.Join(t.TempDir(), "missing"))
		if !errors.Is(err, context.Canceled) || !strings.HasPrefix(err.Error(), "cli: replay side attachment: ") {
			t.Fatalf("canceled open = %v", err)
		}
		reader := sideReplayReader{ctx: ctx, file: strings.NewReader("body")}
		if n, err := reader.Read(make([]byte, 4)); n != 0 || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled read = %d, %v", n, err)
		}
	})
	t.Run("Should replay a local attachment by content ID after source replacement", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "question.txt")
		content := []byte("question")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		var got contract.OpenSessionSideRequest
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: func(context.Context, string) (contract.SessionOwner, error) {
				return contract.SessionOwner{WorkspaceID: "ws-test"}, nil
			},
			getSessionFn: func(context.Context, string) (SessionRecord, error) {
				return SessionRecord{ID: "source", ReplacedBySessionID: "successor"}, nil
			},
			openSessionSideFn: func(_ context.Context, _ SessionDeriveTarget, request contract.OpenSessionSideRequest) (SessionDeriveRecord, error) {
				got = request
				return SessionDeriveRecord{}, nil
			},
		})
		_, _, err := executeRootCommand(
			t,
			deps,
			"session",
			"side",
			"open",
			"source",
			"--idempotency-key",
			"existing",
			"--attachment",
			path,
		)
		if err != nil || got.IdempotencyKey != "existing" ||
			!slices.Equal(got.Attachments, []string{fmt.Sprintf("att_%x", sha256.Sum256(content))}) {
			t.Fatalf("retry = %+v, %v", got, err)
		}
	})
	t.Run("Should expose the generated retry key after a transport failure", func(t *testing.T) {
		t.Parallel()
		transportFailure := errors.New("connection closed before response")
		key := ""
		deps := newWorkspaceTestDeps(t, &stubClient{
			getSessionOwnerFn: func(context.Context, string) (contract.SessionOwner, error) {
				return contract.SessionOwner{WorkspaceID: "ws-test"}, nil
			},
			openSessionSideFn: func(_ context.Context, _ SessionDeriveTarget, request contract.OpenSessionSideRequest) (SessionDeriveRecord, error) {
				key = request.IdempotencyKey
				return SessionDeriveRecord{}, transportFailure
			},
		})
		_, _, err := executeRootCommand(t, deps, "session", "side", "open", "source", "why?")
		if key == "" || !errors.Is(err, transportFailure) ||
			!strings.Contains(err.Error(), "retry with --idempotency-key "+key) {
			t.Fatalf("generated retry key = %q, %v", key, err)
		}
	})
	t.Run("Should print a useful empty side list and an empty JSON array", func(t *testing.T) {
		t.Parallel()
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				listSessionSidesFn: func(_ context.Context, id string, archived bool) (contract.SessionSidesResponse, error) {
					if id != "sess-source" || archived {
						t.Fatalf("side list args=%s/%t", id, archived)
					}
					return contract.SessionSidesResponse{Sides: []contract.SessionSideItemPayload{}}, nil
				},
			},
		)
		// UT-036
		output, _, err := executeRootCommand(t, deps, "session", "side", "list", "sess-source")
		if err != nil || !strings.Contains(output, "No side chats on sess-source.") {
			t.Fatalf("empty side list=%q %v", output, err)
		}
		output, _, err = executeRootCommand(t, deps, "session", "side", "list", "sess-source", "--json")
		if err != nil {
			t.Fatal(err)
		}
		var payload contract.SessionSidesResponse
		if err := json.Unmarshal(
			[]byte(output),
			&payload,
		); err != nil || payload.Sides == nil ||
			len(payload.Sides) != 0 {
			t.Fatalf("empty JSON=%q %v", output, err)
		}
	})
	t.Run("Should generate fresh prompt identities for independent human side submissions", func(t *testing.T) {
		t.Parallel()
		requests := []SessionPromptRequest{}
		deps := newWorkspaceTestDeps(
			t,
			&stubClient{
				sendSessionPromptFn: func(_ context.Context, _ string, req SessionPromptRequest) (SessionPromptRecord, error) {
					requests = append(requests, req)
					return SessionPromptRecord{
						Prompt: SessionPromptResultRecord{
							Status:   "side_opened",
							Delivery: contract.PromptDeliveryNone,
							Side: &contract.SessionSideCommandResult{
								SessionID: fmt.Sprintf("side-%d", len(requests)),
								Seed:      "replay",
							},
						},
					}, nil
				},
			},
		)
		// UT-075
		for range 2 {
			if _, _, err := executeRootCommand(t, deps, "session", "prompt", "sess-source", "/side q"); err != nil {
				t.Fatal(err)
			}
		}
		if len(requests) != 2 {
			t.Fatalf("side requests=%+v", requests)
		}
		for _, request := range requests {
			if request.IdempotencyKey == "" || request.MessageID == "" {
				t.Fatalf("empty side identity=%+v", request)
			}
		}
		if requests[0].IdempotencyKey == requests[1].IdempotencyKey ||
			requests[0].MessageID == requests[1].MessageID {
			t.Fatalf("side identities=%+v", requests)
		}
	})
}

func TestSessionQuestionnaireAnswerPayloads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		flags    []string
		wantErr  string
		cancel   bool
		wantSent func([]toolspkg.ClarifyItemAnswerRequest) bool
	}{
		{"Should preserve ordered answers", []string{"--answers", `[{"choice_index":0},{"text":"second"}]`}, "", false,
			func(answers []toolspkg.ClarifyItemAnswerRequest) bool {
				return len(answers) == 2 &&
					answers[0].ChoiceIndex != nil && *answers[0].ChoiceIndex == 0 &&
					answers[1].Text == "second"
			},
		},
		{"Should cancel", []string{"--cancel"}, "", true, nil},
		{"Should accept a marked set", []string{"--answers", `[{"choice_indices":[0,2]}]`}, "", false,
			func(answers []toolspkg.ClarifyItemAnswerRequest) bool {
				return len(answers) == 1 && len(answers[0].ChoiceIndices) == 2 &&
					answers[0].ChoiceIndices[0] == 0 && answers[0].ChoiceIndices[1] == 2
			},
		},
		{"Should accept a marked set with a note", []string{"--answers", `[{"choice_indices":[0,2],"text":"and more"}]`}, "", false,
			func(answers []toolspkg.ClarifyItemAnswerRequest) bool {
				return len(answers) == 1 && len(answers[0].ChoiceIndices) == 2 &&
					answers[0].ChoiceIndices[0] == 0 && answers[0].ChoiceIndices[1] == 2 &&
					answers[0].Text == "and more"
			},
		},
		{"Should reject a choice and a marked set together", []string{"--answers", `[{"choice_index":0,"choice_indices":[1]}]`}, "not both", false, nil},
		{"Should reject a negative marked index", []string{"--answers", `[{"choice_indices":[-1]}]`}, "nonnegative choice_indices", false, nil},
		{"Should reject ambiguous item", []string{"--answers", `[{"choice_index":0,"text":"x"}]`}, "nonnegative choice_index, a choice_indices set or nonblank text", false, nil},
		{"Should reject negative item", []string{"--answers", `[{"choice_index":-1}]`}, "nonnegative choice_index", false, nil},
		{"Should reject blank item", []string{"--answers", `[{"text":" " }]`}, "nonnegative choice_index, a choice_indices set or nonblank text", false, nil},
		{"Should identify an empty answers flag", []string{"--answers", ""}, "decode --answers: EOF", false, nil},
		{"Should reject empty batch", []string{"--answers", "[]"}, "--answers requires 1 to 20 answers", false, nil},
		{"Should reject unknown fields", []string{"--answers", `[{"extra":1}]`}, "decode --answers: json: unknown field", false, nil},
		{"Should reject trailing JSON", []string{"--answers", `[{"text":"x"}] {}`}, "--answers must contain one JSON array", false, nil},
		{"Should reject mixed forms", []string{"--cancel", "--text", "x"}, "answer forms are mutually exclusive", false, nil},
		{"Should reject a marked set beside a cancellation", []string{"--cancel", "--choices", "1,3"}, "answer forms are mutually exclusive", false, nil},
		{"Should reject a marked set beside ordered answers", []string{"--answers", `[{"text":"x"}]`, "--choices", "1"}, "answer forms are mutually exclusive", false, nil},
		{"Should reject false cancellation", []string{"--cancel=false"}, "--cancel must be true", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			deps := newWorkspaceTestDeps(
				t,
				&stubClient{
					answerSessionClarificationFn: func(_ context.Context, sid, rid string, request ClarificationAnswerRequest) (ClarificationAnswerRecord, error) {
						calls++
						if sid != "sess-1" || rid != "req-1" || request.Cancel != tc.cancel {
							t.Fatalf("unexpected request: %#v", request)
						}
						if !tc.cancel && tc.wantSent != nil && !tc.wantSent(request.Answers) {
							t.Fatalf("order lost: %#v", request)
						}
						return ClarificationAnswerRecord{Outcome: "answered", RequestID: rid}, nil
					},
				},
			)
			args := append([]string{"session", "clarify", "answer", "sess-1", "req-1"}, tc.flags...)
			_, _, err := executeRootCommand(t, deps, args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				if calls != 0 {
					t.Fatalf("invalid input reached client %d times", calls)
				}
				return
			}
			if err != nil || calls != 1 {
				t.Fatalf("submission calls = %d, error = %v, want one successful call", calls, err)
			}
		})
	}
}

func TestSessionLabelRemotePages(t *testing.T) {
	t.Parallel()
	t.Run("Should reject an unfiltered legacy page and distinguish a missing route from denial", func(t *testing.T) {
		t.Parallel()
		for _, status := range []int{200, 403, 404, 503} {
			calls := 0
			c := daemonClient{
				target: ClientTarget{computerID: "peer"},
				httpClient: &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					code, body := status, `{"error":"unavailable"}`
					switch r.URL.Path {
					case "/c/peer/api/session-labels":
						if status == 200 {
							body = `{"revision":"c1","labels":[],"groups":[]}`
						}
					case "/c/peer/api/sessions":
						body = `{"sessions":[],"page":{"limit":1,"has_more":false,"total":0}}`
						if got := r.URL.Query()["label_sort_order"]; !slices.Equal(got, []string{"urgent", "high"}) {
							t.Fatalf("order %v", got)
						}
					default:
						t.Fatalf("unexpected route %s", r.URL.Path)
					}
					return &http.Response{
						StatusCode: code,
						Status:     http.StatusText(code),
						Header:     make(http.Header),
						Body:       io.NopCloser(strings.NewReader(body)),
					}, nil
				})},
			}
			_, err := c.ListSessions(
				t.Context(),
				SessionListQuery{
					Workspace: "project",
					Sort:      "label",
					Labels: &store.LabelQuery{
						View:      "threads",
						SortGroup: "priority",
						GroupBy:   "priority",
						Revision:  "c1",
						Order:     []string{"urgent", "high"},
					},
				},
			)
			if err == nil {
				t.Fatal("accepted incomplete page")
			}
			if status == 200 {
				if calls != 2 || !strings.Contains(err.Error(), "incomplete session label page") {
					t.Fatalf("legacy %d %v", calls, err)
				}
			} else if e, ok := errors.AsType[*daemonAPIError](err); !ok || e.statusCode != status || calls != 1 {
				t.Fatalf("catalog %d got %d %v", status, calls, err)
			}
		}
	})
}

func TestSessionPullRequestErrorLanguage(t *testing.T) {
	t.Run("Should explain a missing branch while keeping the cached error code and JSON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &stubClient{getSessionFn: func(_ context.Context, id string) (SessionRecord, error) {
			return SessionRecord{ID: id}, nil
		}}
		withWorkspaceResolution(client)
		args := []string{"session", "pr", "sess-1", "-o", "json"}
		_, _, err := executeRootCommand(t, newWorkspaceTestDeps(t, client), args...)
		assertErrorContains(t, err, "session_branch_unavailable: session has no branch")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "session_branch_unavailable: a sessão não tem uma branch vinculada") {
			t.Fatalf("human missing branch = %q", got)
		}
		data, ok := marshalStructuredExecutionError(args, err)
		var payload contract.ErrorPayload
		if !ok || json.Unmarshal(data, &payload) != nil || payload.Code != "session_branch_unavailable" ||
			payload.Error != err.Error() {
			t.Fatalf("missing branch JSON = %s", data)
		}
	})

	t.Run("Should translate only the known refresh failure", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := &daemonAPIError{
			payload: contract.ErrorPayload{Code: "forge_unavailable", Error: "pull request refresh failed"},
		}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "falha ao atualizar o pull request") {
			t.Fatalf("human refresh failure = %q", got)
		}
		err.payload.Error = "active"
		if got, ok := renderSessionExecutionError(err); ok {
			t.Fatalf("unexpected translation for forge text = %q", got)
		}
	})
}

func TestSessionGoalErrorLanguage(t *testing.T) {
	t.Run("Should keep the operation and field names in Goal validation", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		request := contract.SessionGoalCommandRequest{
			Operation: contract.SessionGoalOperationReplace, Objective: "active",
		}
		err := runSessionGoalMutation(&cobra.Command{}, commandDeps{}, "sess-1", request)
		assertErrorContains(t, err, "objective and expected_run_id are required for \"replace\"")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "informe objective e expected_run_id para \"replace\"") {
			t.Fatalf("human validation = %q", got)
		}
	})

	t.Run("Should add a human explanation without changing the Goal reason code", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		result := contract.GoalCommandResult{
			Outcome:    contract.GoalOutcomeError,
			ReasonCode: new(contract.GoalReasonWaitTimeout),
		}
		err := &goalCommandAPIError{result: result}
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "goal_wait_timeout: tempo de espera esgotado") {
			t.Fatalf("human Goal error = %q", got)
		}
		data, ok := marshalStructuredExecutionError([]string{"session", "goal", "status", "sess-1", "-o", "json"}, err)
		var payload contract.GoalCommandResult
		if !ok || json.Unmarshal(data, &payload) != nil || payload.ReasonCode == nil ||
			*payload.ReasonCode != contract.GoalReasonWaitTimeout {
			t.Fatalf("Goal JSON = %s", data)
		}
	})
}

func TestSessionMessages(t *testing.T) {
	t.Parallel()
	t.Run("Should reject a duration over seven days with exit status two", func(t *testing.T) {
		t.Parallel()
		_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), "session", "messages", "--since", "30d")
		if usage, ok := errors.AsType[*cliUsageError](err); !ok || usage.cliExitCode() != 2 {
			t.Fatalf("usage error = %v", err)
		}
	})
	t.Run("Should accept a whole week or an RFC 3339 timestamp", func(t *testing.T) {
		t.Parallel()
		now := func() time.Time { return fixedTestNow }
		for _, value := range []string{"7d", "168h", fixedTestNow.Add(-store.SessionMessageRetention).Format(time.RFC3339Nano)} {
			got, err := messageStart(value, now)
			if err != nil || !got.Equal(fixedTestNow.Add(-store.SessionMessageRetention)) {
				t.Fatalf("since %s = %v, %v", value, got, err)
			}
		}
	})
}
