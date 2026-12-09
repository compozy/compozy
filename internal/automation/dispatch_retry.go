package automation

import (
	"context"
	"errors"
	"fmt"
	"math"

	"strings"

	"text/template"
	"time"

	"github.com/compozy/compozy/internal/acp"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func renderTriggerPrompt(raw string, envelope *ActivationEnvelope) (string, error) {
	if envelope == nil {
		return "", errors.New("automation: activation envelope is required")
	}
	if !strings.Contains(raw, "{{") && !strings.Contains(raw, "}}") {
		return strings.TrimSpace(raw), nil
	}

	tmpl, err := ParseTriggerPromptTemplate(raw)
	if err != nil {
		return "", err
	}

	var builder strings.Builder
	if execErr := executePromptTemplate(&builder, tmpl, envelope); execErr != nil {
		return "", execErr
	}
	return strings.TrimSpace(builder.String()), nil
}

func executePromptTemplate(builder *strings.Builder, tmpl *template.Template, envelope *ActivationEnvelope) error {
	if builder == nil {
		return errors.New("automation: prompt builder is required")
	}
	if tmpl == nil {
		return errors.New("automation: prompt template is required")
	}
	if envelope == nil {
		return errors.New("automation: activation envelope is required")
	}

	if err := tmpl.Execute(builder, envelope); err != nil {
		return fmt.Errorf("automation: execute trigger prompt template: %w", err)
	}
	return nil
}

func automationOriginRef(runID string) string {
	return "run:" + strings.TrimSpace(runID)
}

func classifyDispatchError(err error) RunStatus {
	if err == nil {
		return RunCompleted
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return RunCancelled
	}
	return RunFailed
}

func dispatchStopCause(status RunStatus, runErr error) (session.StopCause, string) {
	switch status {
	case RunCompleted:
		return session.CauseCompleted, ""
	case RunCancelled:
		return session.CauseUserRequested, strings.TrimSpace(errorText(runErr))
	default:
		return session.CauseFailed, strings.TrimSpace(errorText(runErr))
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func shouldRetry(cfg RetryConfig, run *Run, attempt int, dispatchErr error) bool {
	if dispatchErr == nil || run == nil || run.Status != RunFailed {
		return false
	}
	if cfg.Strategy != RetryStrategyBackoff {
		return false
	}
	if startup, ok := errors.AsType[*sessionStartupError](dispatchErr); ok && !retryableSessionStartup(startup.err) {
		return false
	}
	return attempt <= cfg.MaxRetries
}

type sessionStartupError struct{ err error }

func (e *sessionStartupError) Error() string { return e.err.Error() }

func (e *sessionStartupError) Unwrap() error { return e.err }

func retryableSessionStartup(err error) bool {
	if errors.Is(err, session.ErrRecoveryPersistence) ||
		errors.Is(err, context.Canceled) ||
		acp.IsAuthRequiredError(err) {
		return false
	}
	if _, accepted := acp.AcceptedSessionID(err); accepted {
		return false
	}
	failure, ok := errors.AsType[*acp.FailureError](err)
	if !ok || failure == nil {
		return false
	}
	switch failure.Kind {
	case store.FailureStartup, store.FailureHandshake, store.FailureProcess, store.FailureProtocol:
		return true
	default:
		return false
	}
}

func retryDelay(cfg RetryConfig, attempt int) (time.Duration, error) {
	if cfg.Strategy != RetryStrategyBackoff {
		return 0, nil
	}

	baseDelay, err := time.ParseDuration(strings.TrimSpace(cfg.BaseDelay))
	if err != nil {
		return 0, fmt.Errorf("automation: parse retry base delay: %w", err)
	}
	if attempt <= 1 {
		return baseDelay, nil
	}
	shift := attempt - 1
	if shift >= 63 || baseDelay > time.Duration(math.MaxInt64>>shift) {
		return 0, fmt.Errorf("automation: retry delay overflows at attempt %d", attempt)
	}
	return baseDelay << shift, nil
}

func collectPromptError(ctx context.Context, events <-chan acp.AgentEvent) error {
	if events == nil {
		return errors.New("automation: prompt event stream is required")
	}

	var errs []error
	for {
		select {
		case <-ctx.Done():
			if len(errs) > 0 {
				errs = append(errs, ctx.Err())
				return errors.Join(errs...)
			}
			return ctx.Err()
		case event, ok := <-events:
			if !ok {
				if len(errs) > 0 {
					return errors.Join(errs...)
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				return nil
			}
			if trimmed := strings.TrimSpace(event.Error); trimmed != "" {
				errs = append(errs, errors.New(trimmed))
			}
		}
	}
}

func (d *Dispatcher) logHookDispatchError(message string, err error, attrs ...any) {
	if d == nil || err == nil || d.logger == nil {
		return
	}
	fields := append([]any{}, attrs...)
	fields = append(fields, "error", err)
	d.logger.Warn(message, fields...)
}

func sleepWithContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
