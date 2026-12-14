package acp

import (
	"context"
	"encoding/json"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// An async resume restates the operator's answer when the transport fails.
// A marked choice set carries the provider values the provider received, so the
// recovery message must not lose the selection.
func TestAsyncClarifyAnswerTextRendersTheMarkedChoiceSet(t *testing.T) {
	t.Parallel()

	questions := []elicitationQuestion{
		{key: "question_0", values: []string{"Sync now", "Archive"}},
	}
	answers := []toolspkg.ClarifyAnswer{
		{ChoiceIndices: []int{1}},
	}
	if got := asyncClarifyAnswerText(questions, answers); got != "Archive" {
		t.Fatalf("resume text = %q, want the selected provider value", got)
	}

	answers = []toolspkg.ClarifyAnswer{
		{ChoiceIndices: []int{1, 0}},
	}
	if got := asyncClarifyAnswerText(questions, answers); got != "Sync now, Archive" {
		t.Fatalf("resume text = %q, want the selected provider values in order", got)
	}

	answers = []toolspkg.ClarifyAnswer{
		{ChoiceIndices: []int{0}, Text: "and the docs"},
	}
	if got := asyncClarifyAnswerText(questions, answers); got != "Sync now and the docs" {
		t.Fatalf("resume text = %q, want the selected value with its companion", got)
	}
}

// A single-choice answer keeps the behavior it had: the chosen value and its
// companion note.
func TestAsyncClarifyAnswerTextKeepsTheSingleChoice(t *testing.T) {
	t.Parallel()

	questions := []elicitationQuestion{
		{key: "question_0", values: []string{"Sync now", "Archive"}},
	}
	answers := []toolspkg.ClarifyAnswer{
		{Choice: new(0)},
	}
	if got := asyncClarifyAnswerText(questions, answers); got != "Sync now" {
		t.Fatalf("resume text = %q, want the chosen provider value", got)
	}
}

// The recovery message of an async multi-select form must carry the marked
// choices, so a transport failure does not lose the operator's selection.
func TestAsyncMultiSelectElicitationCarriesTheMarkedChoices(t *testing.T) {
	t.Parallel()

	params := json.RawMessage(`{
		"sessionId":"sess-direct",
		"mode":"form",
		"message":"Which checks?",
		"_meta":{"codex":{"delivery":"async"}},
		"requestedSchema":{"type":"object","properties":{
			"question_0":{
				"type":"array",
				"description":"Which checks?",
				"items":{"anyOf":[
					{"const":"Lint","title":"Lint"},
					{"const":"Unit","title":"Unit"}
				]}
			}
		}}
	}`)
	proc := newElicitationTestProcess(t)
	notified := make(chan resumeHookCall, 1)
	proc.asyncElicitationResolved = func(_ context.Context, got *AgentProcess, answer string) error {
		notified <- resumeHookCall{proc: got, answer: answer}
		return nil
	}
	proc.elicitationAsker = func(context.Context, toolspkg.ClarifyQuestion) (toolspkg.ClarifyAnswer, error) {
		return toolspkg.ClarifyAnswer{ChoiceIndices: []int{1}}, nil
	}

	result, reqErr := proc.handleCreateElicitation(t.Context(), params)
	if reqErr != nil {
		t.Fatalf("handleCreateElicitation() error = %+v", reqErr)
	}
	response := result.(acpsdk.UnstableCreateElicitationResponse)
	if response.Accept == nil || response.Accept.Action != elicitationOutcomeAccept {
		t.Fatalf("response = %+v, want accept", response)
	}
	select {
	case got := <-notified:
		if got.answer != "Unit" {
			t.Fatalf("resume callback answer = %q, want the selected provider value", got.answer)
		}
	case <-t.Context().Done():
		t.Fatal("async resume callback was not invoked after the answer")
	}
}
