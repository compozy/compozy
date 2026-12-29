package actiongate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const allowJSON = `{"decision":"allow","risk":"low","reason":"Requested edit"}`
const denyJSON = `{"decision":"deny","risk":"high","reason":"Irreversible loss"}`

func reviewFixture() ReviewRequest {
	return ReviewRequest{
		SessionID:    "session",
		InputDigest:  "first",
		Class:        ClassChange,
		OperatorTurn: true,
		OwnerWords:   []OwnerWords{{Text: "Edit the report", Current: true}},
		Action: ActionView{
			Tool: "edit",
			Arguments: json.RawMessage(
				`{"file":"report","nested":{"api_key":"hidden-value","password":"hidden-password"}}`,
			),
		},
	}
}

func TestReviewFailures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, raw, model string
		err              error
	}{
		{"no model", allowJSON, "", nil},
		{"missing output", "", "test", nil},
		{"invalid JSON", "no", "test", nil},
		{"unknown decision", strings.Replace(allowJSON, "allow", "run", 1), "test", nil},
		{"two objects", allowJSON + allowJSON, "test", nil},
		{"unknown member", `{"extra":1,` + allowJSON[1:], "test", nil},
		{"duplicate member", `{"decision":"deny",` + allowJSON[1:], "test", nil},
		{"long reason", strings.Replace(allowJSON, "Requested edit", strings.Repeat("a", 241), 1), "test", nil},
		{"provider failure", allowJSON, "test", errors.New("internal failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := NewReviewer(
				func(context.Context, ReviewRequest, string, json.RawMessage) (json.RawMessage, string, error) {
					return json.RawMessage(tc.raw), tc.model, tc.err
				},
			)
			result, err := r.Review(t.Context(), reviewFixture())
			if err == nil || result.Decision != ReviewAsk || result.Reason == "" {
				t.Fatalf("result = %+v, error = %v", result, err)
			}
		})
	}
}

func TestReviewDeadline(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		r := NewReviewer(
			func(ctx context.Context, _ ReviewRequest, _ string, _ json.RawMessage) (json.RawMessage, string, error) {
				<-ctx.Done()
				return nil, "test", ctx.Err()
			},
		)
		start := time.Now()
		result, err := r.Review(t.Context(), reviewFixture())
		if err == nil || time.Since(start) != 30*time.Second || result.Decision != ReviewAsk || result.Reason == "" {
			t.Fatalf("result = %+v, error = %v after %s", result, err, time.Since(start))
		}
	})
}

func TestReviewBoundPrompt(t *testing.T) {
	t.Parallel()
	var prompts []string
	r := NewReviewer(
		func(_ context.Context, req ReviewRequest, prompt string, _ json.RawMessage) (json.RawMessage, string, error) {
			if !req.OperatorTurn {
				return nil, "", errors.New("autonomous spend limit reached")
			}
			prompts = append(prompts, prompt)
			return json.RawMessage(allowJSON), "test", nil
		},
	)
	req := reviewFixture()
	for _, digest := range []string{"first", "second"} {
		req.InputDigest = digest
		result, err := r.Review(t.Context(), req)
		if err != nil || result.InputDigest != digest || result.Decision != ReviewAllow {
			t.Fatalf("result = %+v, error = %v", result, err)
		}
		req.Action.Target = "new-target"
	}
	if len(prompts) != 2 || strings.Contains(prompts[0], "new-target") || !strings.Contains(prompts[1], "new-target") {
		t.Fatal("the review did not use the bound action")
	}
	for _, prompt := range prompts {
		if strings.Contains(prompt, "hidden-") || !strings.Contains(prompt, `"current":true`) ||
			!strings.Contains(prompt, "Edit the report") {
			t.Fatal("the review disclosed credentials or lost the operator request")
		}
	}
}

func TestReviewBreaker(t *testing.T) {
	t.Parallel()
	for _, limit := range []int{3, 20} {
		t.Run(map[int]string{3: "consecutive", 20: "total"}[limit], func(t *testing.T) {
			t.Parallel()
			raw := denyJSON
			r := NewReviewer(
				func(context.Context, ReviewRequest, string, json.RawMessage) (json.RawMessage, string, error) {
					return json.RawMessage(raw), "test", nil
				},
			)
			req := reviewFixture()
			r.OperatorMessage(req.SessionID, 2)
			for i := 1; i <= limit; i++ {
				raw = denyJSON
				if result, err := r.Review(t.Context(), req); err != nil || result.Decision != ReviewDeny {
					t.Fatalf("denial %d = %+v, %v", i, result, err)
				}
				if r.Ready(req.SessionID) != (i < limit) {
					t.Fatalf("unexpected breaker after %d denials", i)
				}
				if limit == 20 && i < limit {
					raw = allowJSON
					if result, err := r.Review(t.Context(), req); err != nil || result.Decision != ReviewAllow {
						t.Fatalf("allow = %+v, %v", result, err)
					}
				}
			}
			r.OperatorMessage(req.SessionID, 2)
			if result, _ := r.Review(t.Context(), req); result.Decision != ReviewAsk || !r.Ready("other") {
				t.Fatal("breaker must apply only to the original session")
			}
			r.OperatorMessage(req.SessionID, 3)
			if !r.Ready(req.SessionID) {
				t.Fatal("new operator message did not close the breaker")
			}
		})
	}
}
