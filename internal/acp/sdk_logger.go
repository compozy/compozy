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
}

func newSDKLogger(process *AgentProcess, logger *slog.Logger) *slog.Logger {
	return slog.New(sdkLogHandler{Handler: logger.Handler()}).With(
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
	return h.Handler.Handle(ctx, record)
}

func (h sdkLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return sdkLogHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h sdkLogHandler) WithGroup(name string) slog.Handler {
	return sdkLogHandler{Handler: h.Handler.WithGroup(name)}
}
