package tools

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/compozy/compozy/internal/operations"
)

type operationRecorderProbe struct {
	operations.Recorder
	receipt operations.Receipt
}

func (p *operationRecorderProbe) Finish(_ context.Context, _ string, r operations.Receipt) error {
	p.receipt = r
	return nil
}

func TestOperationResponse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, structured string
		semantic         bool
		err              error
		state            operations.State
	}{
		{"confirmed", `{"receipt":"442"}`, false, nil, operations.Confirmed},
		{"error answer", `{"error":"rejected"}`, true, nil, operations.Failed},
		{"failed archive", `{"message_id":"442","archive":false}`, true, nil, operations.Uncertain},
		{"successful send", `{"sent":true}`, true, nil, operations.Uncertain},
		{"lost connection", "", false, io.ErrUnexpectedEOF, operations.Uncertain},
		{"timeout", "", false, ErrToolTimedOut, operations.Uncertain},
		{"rejected arguments", "", false, ErrToolInvalidInput, operations.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &operationRecorderProbe{}
			op := operationCall{op: operations.Operation{ID: "op", ToolID: "send"}, store: recorder, effect: true}
			answer := ToolResult{Structured: json.RawMessage(tc.structured)}
			if tc.semantic {
				answer.Metadata = map[string]json.RawMessage{"is_error": []byte("true")}
			}
			_, err := op.finish(t.Context(), answer, tc.err)
			if recorder.receipt.State != tc.state ||
				errors.Is(err, operations.ErrUncertain) != (tc.state == operations.Uncertain) {
				t.Fatalf("receipt %s error %v", recorder.receipt.State, err)
			}
			if tc.semantic && tc.state == operations.Uncertain {
				partial, ok := partialResultFromError(err)
				if !ok || string(partial.Structured) != tc.structured ||
					!operations.PartialEffect(recorder.receipt.Result) {
					t.Fatalf("lost the completed step: %s %v", recorder.receipt.Result, err)
				}
			}
		})
	}
}
