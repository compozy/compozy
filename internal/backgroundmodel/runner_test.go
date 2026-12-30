package backgroundmodel

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
)

func TestRun(t *testing.T) {
	t.Parallel()
	for _, turn := range []string{"", "accepted"} {
		t.Run("Should record missing usage only after prompt acceptance "+turn, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			charges := 0
			runner := New(func(context.Context, Request) (Invocation, error) {
				return Invocation{
					Choice: Choice{Model: "review-model"},
					Execute: func(context.Context, string) ([]byte, acp.AgentEvent, error) {
						cancel()
						return nil, acp.AgentEvent{TurnID: turn}, context.Canceled
					},
					Charge: func(chargeCtx context.Context, event acp.AgentEvent) error {
						charges++
						if chargeCtx.Err() != nil || !event.HasProviderUsageMissing() || event.TurnID != turn ||
							event.Usage != nil {
							t.Fatalf("interrupted charge = %+v, error %v", event, chargeCtx.Err())
						}
						return nil
					},
				}, nil
			})
			got, err := runner.Run(
				ctx,
				Request{
					Role:       RoleActionReview,
					InstanceID: "agent",
					Prompt:     "Review",
					Schema:     json.RawMessage("{}"),
					Timeout:    time.Minute,
				},
			)
			want := 0
			if turn != "" {
				want = 1
			}
			if !errors.Is(err, context.Canceled) || charges != want || got.Choice.Model != "review-model" {
				t.Fatalf("review = %+v, error %v, charges %d, want %d", got, err, charges, want)
			}
		})
	}
	for _, tc := range []struct {
		name, output    string
		failure, charge error
		wantOK          bool
	}{
		{name: "Should return validated JSON", output: `{"ok":true}`, wantOK: true},
		{name: "Should charge malformed JSON", output: `{"ok":`},
		{name: "Should reject unexpected fields", output: `{"ok":true,"extra":1}`},
		{name: "Should reject duplicate fields", output: `{"ok":false,"ok":true}`},
		{name: "Should reject missing fields", output: `{}`},
		{name: "Should reject a second document", output: `{"ok":true} {}`},
		{name: "Should charge a completion after a process failure", output: `{"ok":true}`, failure: errors.New("stop failed")},
		{name: "Should propagate accounting errors", output: `{"ok":true}`, charge: errors.New("receipt failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			charges := 0
			runner := New(func(context.Context, Request) (Invocation, error) {
				return Invocation{
					Choice: Choice{Model: "review-model"},
					Execute: func(context.Context, string) ([]byte, acp.AgentEvent, error) {
						return []byte(tc.output), acp.AgentEvent{Type: acp.EventTypeDone, TurnID: "turn"}, tc.failure
					},
					Charge: func(_ context.Context, event acp.AgentEvent) error {
						if event.TurnID != "turn" {
							t.Fatalf("charged turn %q", event.TurnID)
						}
						charges++
						return tc.charge
					},
				}, nil
			})
			result, err := runner.Run(t.Context(), Request{
				Role:       RoleActionReview,
				InstanceID: "agent",
				Prompt:     "Review",
				Timeout:    time.Minute,
				Schema: json.RawMessage(
					`{"type":"object","properties":{"ok":{"type":"boolean"}},"required":["ok"],"additionalProperties":false}`,
				),
			})
			if result.Choice.Model != "review-model" {
				t.Fatalf("review model = %q", result.Choice.Model)
			}
			invalid := !tc.wantOK && tc.failure == nil && tc.charge == nil
			if errors.Is(err, ErrInvalidResponse) != invalid {
				t.Fatalf("invalid response = %t, error = %v", invalid, err)
			}
			if charges != 1 || (err == nil) != tc.wantOK || tc.wantOK && string(result.JSON) != tc.output ||
				!tc.wantOK && result.JSON != nil {
				t.Fatalf("Run() = %+v, %v with %d charges", result, err, charges)
			}
		})
	}
}
