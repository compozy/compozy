package acp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// resumeHookCall captures the process and rendered answer the resume hook got.
type resumeHookCall struct {
	proc   *AgentProcess
	answer string
}

// asyncClarifyParams is a minimal Codex-style async clarify form with one
// choice field and the _meta.codex.delivery=async marker.
func asyncClarifyParams(t *testing.T, async bool) json.RawMessage {
	t.Helper()
	meta := ""
	if async {
		meta = `,"_meta":{"codex":{"delivery":"async"}}`
	}
	return json.RawMessage(`{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"How should I proceed?",
		` + `"requestedSchema":{"type":"object","properties":{
			"question_0":{
				"type":"string",
				"description":"How should I proceed?",
				"oneOf":[
					{"const":"Sync now","title":"Sync now"},
					{"const":"Archive","title":"Archive"}
				]
			}
		}}` + meta + `}`)
}

func TestHandleCreateElicitationAsyncNotifiesResume(t *testing.T) {
	t.Parallel()

	t.Run("async answer invokes resume callback before response", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		notified := make(chan resumeHookCall, 1)
		proc.asyncElicitationResolved = func(_ context.Context, got *AgentProcess, answer string) error {
			notified <- resumeHookCall{proc: got, answer: answer}
			return nil
		}
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{Choice: new(int)}, nil
		}

		result, reqErr := proc.handleCreateElicitation(t.Context(), asyncClarifyParams(t, true))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.UnstableCreateElicitationResponse)
		if response.Accept == nil || response.Accept.Action != elicitationOutcomeAccept {
			t.Fatalf("response = %+v, want accept", response)
		}
		select {
		case got := <-notified:
			if got.proc != proc {
				t.Fatalf("resume callback process = %p, want the elicitation owner %p", got.proc, proc)
			}
			if got.answer != "Sync now" {
				t.Fatalf("resume callback answer = %q, want the rendered choice %q", got.answer, "Sync now")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("async resume callback was not invoked after the answer")
		}
	})

	t.Run("synchronous elicitation does not invoke resume callback", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		called := false
		proc.asyncElicitationResolved = func(context.Context, *AgentProcess, string) error {
			called = true
			return nil
		}
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{Choice: new(int)}, nil
		}

		result, reqErr := proc.handleCreateElicitation(t.Context(), asyncClarifyParams(t, false))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.UnstableCreateElicitationResponse)
		if response.Accept == nil {
			t.Fatalf("response = %+v, want accept", response)
		}
		if called {
			t.Fatal("resume callback must not fire for a synchronous elicitation")
		}
	})

	t.Run("resume callback failure does not drop the answer", func(t *testing.T) {
		t.Parallel()

		proc := newElicitationTestProcess(t)
		proc.asyncElicitationResolved = func(context.Context, *AgentProcess, string) error {
			return errors.New("resume turn setup failed")
		}
		proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			return toolspkg.ClarifyAnswer{Choice: new(int)}, nil
		}

		result, reqErr := proc.handleCreateElicitation(t.Context(), asyncClarifyParams(t, true))
		if reqErr != nil {
			t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
		}
		response := result.(acpsdk.UnstableCreateElicitationResponse)
		if response.Accept == nil || response.Accept.Content["question_0"] != "Sync now" {
			t.Fatalf("response = %+v, want the chosen answer delivered despite callback failure", response)
		}
	})
}

func TestElicitationCanceledBatch(t *testing.T) {
	t.Run("Should never resume a canceled async form", func(t *testing.T) {
		t.Parallel()
		proc := newElicitationTestProcess(t)
		proc.elicitationAsker = func(_ context.Context, q toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
			if q.Mode != toolspkg.ClarifyModeNonblocking || len(q.Questions) != 2 {
				t.Fatalf("question = %+v", q)
			}
			return toolspkg.ClarifyAnswer{Canceled: true}, nil
		}
		answers, outcome, _, _ := proc.askElicitationQuestions(t.Context(), []elicitationQuestion{
			{question: toolspkg.ClarifyQuestion{Question: "First"}},
			{question: toolspkg.ClarifyQuestion{Question: "Second"}},
		}, true)
		if outcome != elicitationOutcomeCancel || len(answers) != 0 {
			t.Fatalf("answers = %+v outcome = %q", answers, outcome)
		}
	})
}
