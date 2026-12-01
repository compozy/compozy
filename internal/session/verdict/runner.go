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
}

type Result struct {
	Text           string
	TokensUsed     int64
	TokensReported bool
	Status         string
	StopReason     string
	CleanupErr     error
}

type Runner struct{ Sessions Manager }

func (r Runner) Run(ctx context.Context, req Request) (result Result, err error) {
	if ctx == nil || r.Sessions == nil {
		return result, errors.New("verdict: context and session manager are required")
	}
	created, createErr := r.Sessions.Create(ctx, &req.Create)
	if created == nil {
		if createErr != nil {
			return result, createErr
		}
		return result, errors.New("verdict: create returned nil session")
	}
	id := strings.TrimSpace(created.ID)
	if id == "" {
		return result, errors.Join(createErr, errors.New("verdict: create returned empty session id"))
	}
	info := created.Info()
	workspace := req.Create.Workspace
	if info != nil {
		workspace = info.WorkspaceID
	}
	defer func() {
		terminal := err
		if terminal == nil {
			terminal = ctx.Err()
		}
		cause, detail := stopCause(terminal)
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		stopErr := r.Sessions.StopWithCause(cleanupCtx, id, cause, detail)
		if errors.Is(stopErr, session.ErrSessionNotActive) || errors.Is(stopErr, session.ErrSessionNotFound) {
			stopErr = nil
		}
		_, archiveErr := r.Sessions.Archive(cleanupCtx, workspace, id)
		result.CleanupErr = errors.Join(stopErr, archiveErr)
		err = errors.Join(err, result.CleanupErr)
	}()
	if req.OnCreated != nil {
		if bindErr := req.OnCreated(id); bindErr != nil {
			return result, bindErr
		}
	}
	if createErr != nil {
		return result, createErr
	}
	if info == nil {
		return result, errors.New("verdict: create returned nil info")
	}
	req.Prompt.TurnSource = session.TurnSourceUser
	events, promptErr := r.Sessions.PromptWithOpts(ctx, id, req.Prompt)
	if promptErr != nil {
		return result, promptErr
	}
	var text strings.Builder
	for {
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case event, ok := <-events:
			if !ok {
				result.Text = text.String()
				result.Status = "completed"
				return result, nil
			}
			if event.Type == acp.EventTypeToolCall || event.Type == acp.EventTypeToolResult {
				activityErr := fmt.Errorf("verdict: verdict-only judge attempted tool activity %q", strings.TrimSpace(event.ToolCallID))
				_, cancelErr := r.Sessions.CancelPrompt(ctx, id)
				return result, errors.Join(activityErr, cancelErr)
			}
			if event.Type == acp.EventTypeAgentMessage {
				text.WriteString(event.Text)
			}
			if tokens, ok := tokensUsed(event.Usage); ok {
				result.TokensUsed, result.TokensReported = tokens, true
				if req.TokenLimit > 0 && tokens > req.TokenLimit {
					result.Status, result.StopReason = "budget_exceeded", "budget"
					_, cancelErr := r.Sessions.CancelPrompt(ctx, id)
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
