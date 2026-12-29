package acp

import (
	"context"
	"log/slog"
)

// sdkConnectionClosed is the INFO line of the ACP SDK for each agent process that ends.
const sdkConnectionClosed = "connection closed"

// sdkLogHandler writes that routine line at DEBUG. The other lines of the SDK keep their level.
type sdkLogHandler struct {
	slog.Handler
	process *AgentProcess
}

func newSDKLogger(process *AgentProcess, logger *slog.Logger) *slog.Logger {
	return slog.New(sdkLogHandler{Handler: logger.Handler(), process: process}).With(
		"component", "acp_sdk",
		"session_id", process.compozySessionID,
		"agent_name", process.AgentName,
		"pid", process.PID,
	)
}

func (h sdkLogHandler) Handle(ctx context.Context, record slog.Record) error {
	if record.Level == slog.LevelInfo && record.Message == sdkConnectionClosed {
		record.Level = slog.LevelDebug
		if !h.Enabled(ctx, record.Level) {
			return nil
		}
	}
	// An adapter can echo a bare credential in a method, ID, error or malformed frame.
	// Remove it before the next handler shortens the preview or records a method name.
	if record.NumAttrs() == 0 {
		return h.Handler.Handle(ctx, record)
	}
	safe := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Value.Kind() == slog.KindString {
			attr.Value = slog.StringValue(h.process.redactSessionMCPSecrets(attr.Value.String()))
		}
		safe.AddAttrs(attr)
		return true
	})
	return h.Handler.Handle(ctx, safe)
}

func (h sdkLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.Handler = h.Handler.WithAttrs(attrs)
	return h
}

func (h sdkLogHandler) WithGroup(name string) slog.Handler {
	h.Handler = h.Handler.WithGroup(name)
	return h
}
