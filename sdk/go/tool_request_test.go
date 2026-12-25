package compozysdk

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

func TestToolRequestAskClarificationCarriesOnlyBoundInvocationAndQuestion(t *testing.T) {
	t.Parallel()

	t.Run("Should send a text question and return the exact answer", func(t *testing.T) {
		t.Parallel()

		transport := &clarifyRecordingTransport{
			answer: ClarifyAnswer{Text: "Use staging"},
		}
		request := ToolRequest[struct{}]{
			Host:         NewHostAPI(transport, func() bool { return true }),
			InvocationID: " inv-1 ",
		}
		answer, err := request.AskClarification(t.Context(), ClarifyQuestion{
			Question: "Which workspace should I use?",
			Choices:  []string{"staging", "production"},
		})
		if err != nil {
			t.Fatalf("AskClarification() error = %v", err)
		}
		if answer.Text != "Use staging" || answer.Choice != nil || answer.Fallback {
			t.Fatalf("AskClarification() = %#v, want exact text answer", answer)
		}
		if transport.method != string(HostAPIMethodClarifyAsk) {
			t.Fatalf("host method = %q, want %q", transport.method, HostAPIMethodClarifyAsk)
		}
		want := map[string]any{
			"invocation_id": " inv-1 ",
			"question":      "Which workspace should I use?",
			"choices":       []any{"staging", "production"},
		}
		if !reflect.DeepEqual(transport.params, want) {
			t.Fatalf("host params = %#v, want %#v", transport.params, want)
		}
	})

	t.Run("Should carry the multiple mode and return the marked set", func(t *testing.T) {
		t.Parallel()

		transport := &clarifyRecordingTransport{
			answer: ClarifyAnswer{ChoiceIndices: []int{1, 0}},
		}
		request := ToolRequest[struct{}]{
			Host:         NewHostAPI(transport, func() bool { return true }),
			InvocationID: "inv-2",
		}
		answer, err := request.AskClarification(t.Context(), ClarifyQuestion{
			Question: "Which checks block the release?",
			Choices:  []string{"Lint", "Unit"},
			Multiple: true,
		})
		if err != nil {
			t.Fatalf("AskClarification() error = %v", err)
		}
		if !reflect.DeepEqual(answer.ChoiceIndices, []int{1, 0}) {
			t.Fatalf("AskClarification() = %#v, want the marked set", answer)
		}
		multiple, ok := transport.params["multiple"].(bool)
		if !ok || !multiple {
			t.Fatalf("host params = %#v, want multiple true", transport.params)
		}
	})
}

type clarifyRecordingTransport struct {
	method string
	params map[string]any
	answer ClarifyAnswer
}

func (*clarifyRecordingTransport) Handle(string, TransportHandler) {}

func (t *clarifyRecordingTransport) Call(_ context.Context, method string, params any, result any) error {
	t.method = method
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &t.params); err != nil {
		return err
	}
	encoded, err := json.Marshal(t.answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}

func (*clarifyRecordingTransport) Run(context.Context) error { return nil }
func (*clarifyRecordingTransport) Close() error              { return nil }
func TestToolRequestQuestionnaire(t *testing.T) {
	t.Parallel()
	t.Run("Should carry form metadata under the bound invocation and return cancellation", func(t *testing.T) {
		t.Parallel()
		transport := &clarifyRecordingTransport{answer: ClarifyAnswer{Canceled: true}}
		request := ToolRequest[struct{}]{
			Host:         NewHostAPI(transport, func() bool { return true }),
			InvocationID: "inv-form",
		}
		result, err := request.AskClarification(t.Context(), ClarifyQuestion{Questions: []ClarifyItem{
			{Question: "Where?", Description: "Target", Choices: []string{"A", "B"}, Recommended: new(0)},
			{Question: "When?"},
		}})
		if err != nil || !result.Canceled || result.Fallback {
			t.Fatalf("answer = %#v, %v", result, err)
		}
		want := map[string]any{"invocation_id": "inv-form", "questions": []any{
			map[string]any{
				"question":    "Where?",
				"description": "Target",
				"choices":     []any{"A", "B"},
				"recommended": float64(0),
			},
			map[string]any{"question": "When?"},
		}}
		if !reflect.DeepEqual(transport.params, want) {
			t.Fatalf("wire form = %#v", transport.params)
		}
	})
}
