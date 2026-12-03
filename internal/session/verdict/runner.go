// Package verdict runs isolated, single-turn verdict sessions.
package verdict

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session"
)

type Manager interface {
	Create(context.Context, *session.CreateOpts) (*session.Session, error)
	PromptWithOpts(context.Context, string, session.PromptOpts) (<-chan acp.AgentEvent, error)
	CancelPrompt(context.Context, string) (session.PromptCancelResult, error)
	StopWithCause(context.Context, string, session.StopCause, string) error
	Archive(context.Context, string, string) (*session.Info, error)
}

type Request struct {
	Create     session.CreateOpts
	Prompt     session.PromptOpts
	TokenLimit int64
	OnCreated  func(string) error
	// ArchiveOnTeardown hides the session from normal listings after it stops.
	// The host-visible verdict path needs it; the Loop gate keeps its stopped
	// judge record, so its callers leave this false.
	ArchiveOnTeardown bool
}

type Result struct {
	Text           string
	TokensUsed     int64
	TokensReported bool
	Status         string
	StopReason     string
	// StopErr and ArchiveErr keep teardown failures visible without turning a
	// completed verdict into a lost one. Status becomes completed_degraded.
	StopErr    error
	ArchiveErr error
	CleanupErr error
}

const (
	// StatusCompleted is the happy-path verdict status.
	StatusCompleted = "completed"
	// StatusCompletedDegraded marks a verdict whose text survived a teardown failure.
	StatusCompletedDegraded = "completed_degraded"
	// StatusBudgetExceeded marks a verdict canceled by the token ceiling.
	StatusBudgetExceeded = "budget_exceeded"
	// HostVisibleStopDetailPrefix marks sessions the extension verdict path owns,
	// so the boot reaper can retry an archive the teardown could not finish.
	HostVisibleStopDetailPrefix = "host-visible verdict"
)

type Runner struct {
	Sessions Manager
	// CleanupTimeout bounds stopping and archiving; zero or negative uses 10 seconds.
	CleanupTimeout time.Duration
}

func (r Runner) Run(ctx context.Context, req *Request) (result Result, err error) {
	if err := r.validate(ctx, req); err != nil {
		return result, err
	}
	created, createErr := r.Sessions.Create(ctx, &req.Create)
	if created == nil {
		if createErr != nil {
			return result, fmt.Errorf("verdict: create session: %w", createErr)
		}
		return result, errors.New("verdict: create returned nil session")
	}
	id := strings.TrimSpace(created.ID)
	if id == "" {
		if createErr != nil {
			createErr = fmt.Errorf("verdict: create session: %w", createErr)
		}
		return result, errors.Join(createErr, errors.New("verdict: create returned empty session id"))
	}
	info := created.Info()
	workspace := req.Create.Workspace
	if info != nil {
		workspace = info.WorkspaceID
	}
	defer func() { err = r.finish(ctx, req, id, workspace, &result, err) }()
	if req.OnCreated != nil {
		if bindErr := req.OnCreated(id); bindErr != nil {
			return result, fmt.Errorf("verdict: bind session: %w", bindErr)
		}
	}
	if createErr != nil {
		return result, fmt.Errorf("verdict: create session: %w", createErr)
	}
	if info == nil {
		return result, errors.New("verdict: create returned nil info")
	}
	req.Prompt.TurnSource = session.TurnSourceUser
	events, promptErr := r.Sessions.PromptWithOpts(ctx, id, req.Prompt)
	if promptErr != nil {
		return result, fmt.Errorf("verdict: prompt session: %w", promptErr)
	}
	return r.consume(ctx, id, events, req.TokenLimit)
}

// finish derives the terminal cause and performs teardown, keeping the branchy
// cleanup out of Run so its cyclomatic complexity stays inside the lint budget.
func (r Runner) finish(
	ctx context.Context,
	req *Request,
	id string,
	workspace string,
	result *Result,
	runErr error,
) error {
	terminal := runErr
	if terminal == nil {
		terminal = ctx.Err()
	}
	cause, detail := stopCause(terminal)
	if result.Status == StatusBudgetExceeded {
		cause, detail = session.CauseFailed, "verdict budget exceeded"
	}
	if req.ArchiveOnTeardown {
		detail = HostVisibleStopDetailPrefix + ": " + detail
	}
	timeout := r.CleanupTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	stopErr := r.Sessions.StopWithCause(cleanupCtx, id, cause, detail)
	if errors.Is(stopErr, session.ErrSessionNotActive) || errors.Is(stopErr, session.ErrSessionNotFound) {
		stopErr = nil
	}
	var archiveErr error
	if req.ArchiveOnTeardown {
		_, archiveErr = r.Sessions.Archive(cleanupCtx, workspace, id)
	}
	if stopErr != nil {
		stopErr = fmt.Errorf("verdict: stop session: %w", stopErr)
	}
	if archiveErr != nil {
		archiveErr = fmt.Errorf("verdict: archive session: %w", archiveErr)
	}
	result.StopErr = stopErr
	result.ArchiveErr = archiveErr
	result.CleanupErr = errors.Join(stopErr, archiveErr)
	if result.CleanupErr != nil && (result.Status == "" || result.Status == StatusCompleted) {
		result.Status = StatusCompletedDegraded
	}
	// A failed teardown no longer replaces the terminal cause: the caller keeps
	// the text and decides whether the verdict is usable. Only the run's own
	// failure is returned.
	return runErr
}

// validate keeps the guards out of Run so its cyclomatic complexity stays bounded.
func (r Runner) validate(ctx context.Context, req *Request) error {
	if ctx == nil || r.Sessions == nil || req == nil {
		return errors.New("verdict: context, session manager and request are required")
	}
	return nil
}

func (r Runner) consume(
	ctx context.Context,
	id string,
	events <-chan acp.AgentEvent,
	limit int64,
) (result Result, err error) {
	var text strings.Builder
	for {
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case event, ok := <-events:
			if !ok {
				result.Text, result.Status = text.String(), StatusCompleted
				return result, nil
			}
			switch event.Type {
			case acp.EventTypeError:
				return result, fmt.Errorf("verdict: prompt stream failed: %s", event.Error)
			case acp.EventTypeDone:
				reason := event.PromptStopReason
				if reason == "" {
					reason = acp.PromptStopReason(event.StopReason)
				}
				if reason != acp.PromptStopReasonEndTurn {
					return result, fmt.Errorf("verdict: prompt stopped with reason %q", reason)
				}
			case acp.EventTypeToolCall, acp.EventTypeToolResult:
				activityErr := fmt.Errorf(
					"verdict: verdict-only judge attempted tool activity %q",
					strings.TrimSpace(event.ToolCallID),
				)
				_, cancelErr := r.Sessions.CancelPrompt(ctx, id)
				if cancelErr != nil {
					cancelErr = fmt.Errorf("verdict: cancel prompt: %w", cancelErr)
				}
				return result, errors.Join(activityErr, cancelErr)
			case acp.EventTypeAgentMessage:
				text.WriteString(event.Text)
			}
			if tokens, ok := tokensUsed(event.Usage); ok {
				result.TokensUsed, result.TokensReported = tokens, true
				if limit > 0 && tokens >= limit {
					result.Text = text.String()
					result.Status, result.StopReason = StatusBudgetExceeded, "budget"
					_, cancelErr := r.Sessions.CancelPrompt(ctx, id)
					if cancelErr != nil {
						cancelErr = fmt.Errorf("verdict: cancel prompt: %w", cancelErr)
					}
					return result, cancelErr
				}
			}
		}
	}
}

func tokensUsed(usage *acp.TokenUsage) (int64, bool) {
	if usage == nil {
		return 0, false
	}
	if usage.TotalTokens != nil {
		return max(*usage.TotalTokens, 0), true
	}
	if usage.InputTokens == nil && usage.OutputTokens == nil {
		return 0, false
	}
	var total int64
	if usage.InputTokens != nil {
		total += max(*usage.InputTokens, 0)
	}
	if usage.OutputTokens != nil {
		total += max(*usage.OutputTokens, 0)
	}
	return total, true
}

func stopCause(err error) (session.StopCause, string) {
	switch {
	case err == nil:
		return session.CauseCompleted, "verdict completed"
	case errors.Is(err, context.Canceled):
		return session.CauseUserRequested, "verdict canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return session.CauseTimeout, "verdict timed out"
	default:
		return session.CauseFailed, "verdict failed"
	}
}
