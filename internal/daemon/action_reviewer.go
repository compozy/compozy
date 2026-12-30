package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/telemetry"
)

type actionReviewer struct {
	state *bootState
	model *actiongate.ModelReviewer
}

var _ actiongate.Reviewer = (*actionReviewer)(nil)

func newActionReviewer(state *bootState) *actionReviewer {
	r := &actionReviewer{state: state}
	r.model = actiongate.NewReviewer(r.run)
	return r
}

// Doctor resolves the same route without a model call or a budget charge.
// A disabled role needs no reviewer. An enabled provider can choose its own model.
func reviewerAvailable(ctx context.Context, prepare backgroundmodel.Prepare, req backgroundmodel.Request) bool {
	call, err := prepare(ctx, req)
	return errors.Is(err, backgroundmodel.ErrDisabled) || err == nil && call.Choice.Provider != ""
}

func (r *actionReviewer) Ready(ctx context.Context, info *session.Info) bool {
	if r == nil || r.state == nil || r.state.backgroundModel == nil || !r.model.Ready(info.ID) {
		return false
	}
	definitions := instanceDefinitions{workspaces: r.state.workspaceResolver, profiles: r.state.profiles}
	if definitions.workspaces == nil || info.WorkspaceID != "" && r.state.profiles == nil {
		return false
	}
	workspace, err := definitions.resolveWorkspace(ctx, info.ProfileID, info.WorkspaceID)
	return err == nil && workspace.Config.Roles.ActionReview.Enabled
}

func (r *actionReviewer) run(
	ctx context.Context,
	req actiongate.ReviewRequest,
	prompt string,
	schema json.RawMessage,
) (json.RawMessage, string, error) {
	if r.state.backgroundModel == nil {
		return nil, "", errors.New("daemon: action reviewer is unavailable")
	}
	response, err := r.state.backgroundModel.Run(ctx, backgroundmodel.Request{
		Role: backgroundmodel.RoleActionReview, InstanceID: req.InstanceID, SessionID: req.SessionID,
		Prompt: prompt, Schema: schema, Timeout: actiongate.ReviewTimeout, OperatorTurn: req.OperatorTurn,
		Selected: func(choice backgroundmodel.Choice) {
			if req.ModelSelected != nil {
				req.ModelSelected(reviewModelLabel(choice))
			}
		},
	})
	return response.JSON, reviewModelLabel(response.Choice), err
}

// This label is receipt provenance only. Never send it to a provider or price it.
func reviewModelLabel(choice backgroundmodel.Choice) string {
	if choice.Model == "" && choice.Provider != "" {
		return choice.Provider + ":default"
	}
	return choice.Model
}

func (r *actionReviewer) Review(ctx context.Context, req actiongate.ReviewRequest) (actiongate.ReviewResult, error) {
	sessions, ok := r.state.sessions.(*session.Manager)
	if !ok || r.state.backgroundModel == nil || !r.model.Ready(req.SessionID) {
		return actiongate.ReviewResult{
			Decision:    actiongate.ReviewAsk,
			Risk:        "high",
			Reason:      "The reviewer is unavailable.",
			InputDigest: req.InputDigest,
		}, nil
	}
	started := time.Now()
	stop := make(chan struct{})
	go func() {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-stop:
			return
		case <-ctx.Done():
			return
		}
		r.progress(ctx, sessions, req, true)
		select {
		case <-stop:
		case <-ctx.Done():
		}
		r.progress(context.WithoutCancel(ctx), sessions, req, false)
	}()
	result, err := r.model.Review(ctx, req)
	close(stop)
	recordReviewMetrics(ctx, time.Since(started), err)
	active, ok := sessions.Get(req.SessionID)
	if !ok || active.CurrentTurnID() != req.TurnID || req.TurnID == "" {
		result.Decision = actiongate.ReviewAsk
		result.Reason = "The active turn changed during the review."
		return result, session.ErrActiveTurnMismatch
	}
	return result, err
}

func (r *actionReviewer) progress(
	ctx context.Context,
	sessions *session.Manager,
	req actiongate.ReviewRequest,
	active bool,
) {
	activityCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := sessions.PublishReviewActivity(
		activityCtx,
		req.SessionID,
		req.TurnID,
		active,
	); err != nil &&
		r.state.logger != nil {
		r.state.logger.Warn("daemon: cannot publish review activity", "session_id", req.SessionID)
	}
}

func recordReviewMetrics(ctx context.Context, duration time.Duration, err error) {
	meter := telemetry.Meter(telemetry.ScopeObserve)
	if elapsed, ok := telemetry.DurationHistogram(ctx, telemetry.ScopeObserve, telemetry.MetricActionReview); ok {
		elapsed.Record(ctx, duration.Seconds())
	}
	if err != nil {
		if failures, createErr := meter.Int64Counter(telemetry.MetricActionReviewFailures); createErr == nil {
			failures.Add(ctx, 1)
		}
	}
}
