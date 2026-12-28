// Package logger configures Compozy structured logging.
package logger

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	loggerInfoKey = "info"
)

const mirrorToStderrEnvKey = "COMPOZY_INTERNAL_LOG_MIRROR_STDERR"

type options struct {
	level          string
	levelVar       *slog.LevelVar
	filePath       string
	rotation       FileRotationConfig
	rotationActive bool
	mirrorStderr   bool
}

// FileRotationConfig configures the daemon log sink's file rotation policy.
type FileRotationConfig struct {
	MaxSizeMB       int
	MaxBackups      int
	MaxAgeDays      int
	CompressBackups bool
}

// Option customizes logger construction.
type Option func(*options)

// WithLevel sets the slog level using the project config value.
func WithLevel(level string) Option {
	return func(opts *options) {
		opts.level = level
	}
}

// WithLevelVar binds this logger and its children to a live threshold.
// New initializes the threshold from WithLevel.
func WithLevelVar(level *slog.LevelVar) Option {
	return func(opts *options) { opts.levelVar = level }
}

// WithFile enables JSON log output to the supplied file path.
func WithFile(path string) Option {
	return func(opts *options) {
		opts.filePath = path
	}
}

// WithFileRotation enables lumberjack-backed rotation for the structured file sink.
func WithFileRotation(rotation FileRotationConfig) Option {
	return func(opts *options) {
		opts.rotation = rotation
		opts.rotationActive = true
	}
}

// WithMirrorToStderr mirrors logs to stderr in addition to any file target.
func WithMirrorToStderr(enabled bool) Option {
	return func(opts *options) {
		opts.mirrorStderr = enabled
	}
}

// New constructs a structured logger and returns a close function for any opened file handle.
// The logger limits a message that repeats too often and reports the number of dropped lines.
func New(opts ...Option) (*slog.Logger, func() error, error) {
	options := options{
		level:        loggerInfoKey,
		mirrorStderr: true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}

	level, err := ParseLevel(options.level)
	if err != nil {
		return nil, nil, err
	}

	writers := make([]io.Writer, 0, 2)
	closeFn := func() error { return nil }

	if strings.TrimSpace(options.filePath) != "" {
		if err := os.MkdirAll(filepath.Dir(options.filePath), 0o755); err != nil {
			return nil, nil, fmt.Errorf("create log directory for %q: %w", options.filePath, err)
		}

		fileSink, err := openFileSink(options.filePath, options.rotation, options.rotationActive)
		if err != nil {
			return nil, nil, err
		}
		writers = append(writers, fileSink)
		closeFn = fileSink.Close
	}

	if options.mirrorStderr || len(writers) == 0 {
		writers = append(writers, os.Stderr)
	}

	output := writers[0]
	if len(writers) > 1 {
		output = io.MultiWriter(writers...)
	}

	var threshold slog.Leveler = level
	if options.levelVar != nil {
		options.levelVar.Set(level)
		threshold = options.levelVar
	}
	handler := slog.NewJSONHandler(output, &slog.HandlerOptions{
		Level: threshold,
	})

	limited := newRepeatLimitHandler(newRedactingHandler(handler))
	return slog.New(limited), func() error {
		return errors.Join(limited.limiter.flush(), closeFn())
	}, nil
}

// WithRedaction wraps an injected logger with the process redaction engine, resolved per record
// so the snapshot taken after the active profile layer is applied still governs later logs.
func WithRedaction(log *slog.Logger) *slog.Logger {
	if log == nil {
		return nil
	}
	switch log.Handler().(type) {
	case *redactingHandler, *repeatLimitHandler:
		return log
	}
	return slog.New(newRedactingHandler(log.Handler()))
}

func openFileSink(path string, rotation FileRotationConfig, enabled bool) (io.WriteCloser, error) {
	if enabled {
		return &lumberjack.Logger{
			Filename:   path,
			MaxSize:    rotation.MaxSizeMB,
			MaxBackups: rotation.MaxBackups,
			MaxAge:     rotation.MaxAgeDays,
			Compress:   rotation.CompressBackups,
		}, nil
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open log file %q: %w", path, err)
	}
	return file, nil
}

// MirrorToStderrEnabled reports whether process-local logging should still be mirrored to stderr.
func MirrorToStderrEnabled(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}

	switch strings.ToLower(strings.TrimSpace(getenv(mirrorToStderrEnvKey))) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// DisableStderrMirror stops the copy of the log to stderr for a logger that this process creates later.
func DisableStderrMirror() error {
	if err := os.Setenv(mirrorToStderrEnvKey, "0"); err != nil {
		return fmt.Errorf("disable the stderr copy of the log: %w", err)
	}
	return nil
}

// WithMirrorToStderrEnv sets the detached-process env override controlling stderr mirroring.
func WithMirrorToStderrEnv(sandbox []string, enabled bool) []string {
	value := "1"
	if !enabled {
		value = "0"
	}

	prefix := mirrorToStderrEnvKey + "="
	result := make([]string, 0, len(sandbox)+1)
	replaced := false
	for _, entry := range sandbox {
		if strings.HasPrefix(entry, prefix) {
			result = append(result, prefix+value)
			replaced = true
			continue
		}
		result = append(result, entry)
	}
	if !replaced {
		result = append(result, prefix+value)
	}

	return result
}

// ParseLevel converts the configured string level into slog's level type.
func ParseLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case loggerInfoKey, "":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("unsupported log level %q", raw)
	}
}
