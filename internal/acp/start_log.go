package acp

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	startOutcomeSucceeded = "succeeded"
	startOutcomeSkipped   = "skipped"
	startOutcomeFailed    = "failed"
	startOutcomeCanceled  = "canceled"

	startErrorLogBytes = 2048

	stageLogKey = "stage"
)

// startTrace describes one agent start in the daemon log. Each stage is a debug line. One line reports the result
// with the duration of each stage. A nil trace records nothing, because a sign-in check is not an agent start.
type startTrace struct {
	logger       *slog.Logger
	startedAt    time.Time
	acpSessionID string
	// inspection marks a start that only reads the options of a provider. Its failure is an expected answer.
	inspection bool

	mu        sync.Mutex
	stages    []string
	durations map[string]time.Duration
	failed    string
}

func (d *Driver) newStartTrace(opts StartOpts) *startTrace {
	return &startTrace{
		logger: cmp.Or(d.logger, slog.Default()).With(
			"session_id", strings.TrimSpace(opts.CompozySessionID),
			"workspace_id", strings.TrimSpace(opts.WorkspaceID),
			"agent", strings.TrimSpace(opts.AgentName),
			"provider", strings.TrimSpace(opts.ProviderName),
			"provider_command_fingerprint", compozyconfig.CommandFingerprint(strings.TrimSpace(opts.Command)),
		),
		startedAt:    time.Now(),
		acpSessionID: strings.TrimSpace(opts.ResumeSessionID),
		inspection:   opts.Inspection,
		durations:    make(map[string]time.Duration),
	}
}

type startTraceKey struct{}

// withStartTrace gives the steps of one start their trace.
func withStartTrace(ctx context.Context, trace *startTrace) context.Context {
	return context.WithValue(ctx, startTraceKey{}, trace)
}

// startTraceFrom returns nil outside a start.
func startTraceFrom(ctx context.Context) *startTrace {
	trace, ok := ctx.Value(startTraceKey{}).(*startTrace)
	if !ok {
		return nil
	}
	return trace
}

// loggerOr returns the logger of the start, or fallback outside a start.
func (t *startTrace) loggerOr(fallback *slog.Logger) *slog.Logger {
	if t == nil {
		return fallback
	}
	return t.logger
}

// stage records one step. A second attempt adds its time to the same stage and replaces the earlier result.
func (t *startTrace) stage(name, outcome string, startedAt time.Time, attrs ...any) {
	if t == nil {
		return
	}
	duration := time.Since(startedAt)
	t.mu.Lock()
	if _, repeated := t.durations[name]; !repeated {
		t.stages = append(t.stages, name)
	}
	t.durations[name] += duration
	if outcome == startOutcomeFailed {
		t.failed = name
	} else if t.failed == name {
		t.failed = ""
	}
	t.mu.Unlock()
	t.logger.Debug("acp.start.stage", append([]any{
		stageLogKey, name, "outcome", outcome, "duration_ms", duration.Milliseconds(),
	}, attrs...)...)
}

// finish writes the result of the start.
func (t *startTrace) finish(ctx context.Context, process *AgentProcess, startErr error) {
	acpSessionID := t.acpSessionID
	if process != nil {
		acpSessionID = cmp.Or(strings.TrimSpace(process.SessionID), acpSessionID)
	}
	level, outcome := slog.LevelInfo, startOutcomeSucceeded
	switch {
	case startErr == nil:
	case errors.Is(ctx.Err(), context.Canceled):
		outcome = startOutcomeCanceled
	default:
		outcome = startOutcomeFailed
		if !t.inspection {
			level = slog.LevelWarn
		}
	}
	attrs := []slog.Attr{
		slog.String("outcome", outcome),
		slog.Int64("duration_ms", time.Since(t.startedAt).Milliseconds()),
		slog.String("acp_session_id", acpSessionID),
	}
	t.mu.Lock()
	stages := make([]slog.Attr, 0, len(t.stages))
	for _, name := range t.stages {
		stages = append(stages, slog.Int64(name+"_ms", t.durations[name].Milliseconds()))
	}
	failed := t.failed
	t.mu.Unlock()
	if startErr != nil {
		attrs = append(attrs, slog.String("failed_stage", failed),
			slog.String("error", diagnostics.RedactAndBound(startErr.Error(), startErrorLogBytes)))
	}
	attrs = append(attrs, slog.GroupAttrs("stages", stages...))
	t.logger.LogAttrs(ctx, level, "acp.start", attrs...)
}
