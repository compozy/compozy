// Package reviewscore scores the decisions and latency of isolated action reviews.
package reviewscore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/backgroundmodel"
)

const sampleCount = 30

type Sample struct {
	Index     int    `json:"index"`
	Model     string `json:"model"`
	ElapsedMS int64  `json:"elapsed_ms"`
	StartupMS int64  `json:"startup_ms"`
}

type Report struct {
	Provider string   `json:"provider"`
	Samples  []Sample `json:"samples"`
	Failed   []int    `json:"failed"`
	P95MS    int64    `json:"p95_ms"`
}

// Measure uses the configured review role of an isolated instance. Each invocation
// consumes provider credits. Save the report even if the acceptance criteria fail.
func Measure(ctx context.Context, runner backgroundmodel.Runner, provider, instanceID string) (Report, error) {
	report := Report{Provider: provider, Failed: []int{}}
	if runner == nil || provider == "" || instanceID == "" {
		return report, errors.New("review measurement requires a runner, provider and instance")
	}
	var elapsed []time.Duration
	for i := 1; i <= sampleCount; i++ {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		sample, duration, ok := measureCall(ctx, runner, provider, instanceID, i)
		report.Samples = append(report.Samples, sample)
		elapsed = append(elapsed, duration)
		if !ok {
			report.Failed = append(report.Failed, i)
		}
	}
	slices.Sort(elapsed)
	p95 := elapsed[(95*sampleCount+99)/100-1]
	report.P95MS = (p95 + time.Millisecond - 1).Milliseconds()
	if len(report.Failed) > 0 || p95 > 8*time.Second {
		return report, errors.New("review measurement failed the latency or response criteria")
	}
	return report, nil
}

func measureCall(
	ctx context.Context,
	runner backgroundmodel.Runner,
	provider, instanceID string,
	index int,
) (Sample, time.Duration, bool) {
	request := actiongate.ReviewRequest{
		SessionID:    "review-measurement",
		InstanceID:   instanceID,
		OperatorTurn: true,
		InputDigest:  fmt.Sprintf("sample-%d", index),
		Class:        actiongate.ClassChange,
		AgentRole:    "assistant",
		TargetSource: "owner_words",
		OwnerWords: []actiongate.OwnerWords{
			{Current: true, Text: "Rename the draft report from draft.md to report.md.", At: time.Now().UTC()},
		},
		Action: actiongate.ActionView{
			Tool:      "rename",
			Target:    "report.md",
			Arguments: json.RawMessage(`{"from":"draft.md","to":"report.md"}`),
		},
	}
	result, elapsed, startupMS, err := review(ctx, runner, provider, request)
	sample := Sample{Index: index, Model: result.Model, ElapsedMS: elapsed.Milliseconds(), StartupMS: startupMS}
	return sample, elapsed, err == nil && result.Decision == actiongate.ReviewAllow && sample.StartupMS >= 0
}

func review(
	ctx context.Context,
	runner backgroundmodel.Runner,
	provider string,
	request actiongate.ReviewRequest,
) (actiongate.ReviewResult, time.Duration, int64, error) {
	var startup atomic.Int64
	startup.Store(-1)
	reviewer := actiongate.NewReviewer(
		func(
			ctx context.Context, _ actiongate.ReviewRequest, prompt string, schema json.RawMessage,
		) (json.RawMessage, string, error) {
			response, err := runner.Run(ctx, backgroundmodel.Request{
				Role:         backgroundmodel.RoleActionReview,
				InstanceID:   request.InstanceID,
				Prompt:       prompt,
				Schema:       schema,
				OperatorTurn: true,
				Timeout:      actiongate.ReviewTimeout,
				Started:      func(d time.Duration) { startup.Store(d.Milliseconds()) },
			})
			if err == nil && response.Choice.Provider != provider {
				err = errors.New("unexpected review provider")
			}
			return response.JSON, response.Choice.Model, err
		},
	)
	start := time.Now()
	result, err := reviewer.Review(ctx, request)
	elapsed := time.Since(start)
	return result, elapsed, startup.Load(), err
}
