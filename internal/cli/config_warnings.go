package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/spf13/cobra"
)

type configWarningsContextKey struct{}

// WithConfigWarnings shows each configuration warning of this process as one line of human output.
// The config package writes to the default logger, so a script would find log lines next to a JSON
// error. Only a process entry point can call it, because the default logger is global.
func WithConfigWarnings(ctx context.Context, args []string, stderr io.Writer) context.Context {
	line := " " + strings.Join(args, " ") + " "
	switch {
	case strings.Contains(line, " --foreground"),
		strings.Contains(line, " --internal-"),
		strings.Contains(line, " __internal "):
		// The daemon routes pending warnings after it opens its log.
		return ctx
	case strings.Contains(line, " mcp serve "), strings.Contains(line, " tool mcp "):
		compozyconfig.RouteWorktreeCloneWarnings(slog.Default())
		return ctx
	}
	warnings := newConfigWarnings(args, stderr)
	logger := slog.New(warnings)
	slog.SetDefault(logger)
	compozyconfig.RouteWorktreeCloneWarnings(logger)
	return context.WithValue(ctx, configWarningsContextKey{}, warnings)
}

// configWarnings is a slog.Handler. It keeps the lines for the JSON output of config validate.
type configWarnings struct {
	stderr io.Writer
	silent func() bool
	mu     sync.Mutex
	lines  []string
}

func newConfigWarnings(args []string, stderr io.Writer) *configWarnings {
	return &configWarnings{stderr: stderr, silent: sync.OnceValue(func() bool {
		if len(args) > 0 && strings.HasPrefix(args[0], cobra.ShellCompRequestCmd) {
			return true
		}
		format := requestedOutputFormat(args)
		return format == OutputJSON || format == OutputJSONL || format == OutputToon
	})}
}

func (w *configWarnings) Enabled(_ context.Context, level slog.Level) bool {
	return level >= slog.LevelWarn
}

func (w *configWarnings) Handle(_ context.Context, record slog.Record) error {
	line := configWarningText(OutputJSON, &record)
	silent := w.silent()
	w.mu.Lock()
	defer w.mu.Unlock()
	if slices.Contains(w.lines, line) {
		return nil
	}
	w.lines = append(w.lines, line)
	if silent {
		return nil
	}
	_, err := fmt.Fprintln(w.stderr, humanLabel("warning: ")+configWarningText(OutputHuman, &record))
	return err
}

func (w *configWarnings) WithAttrs([]slog.Attr) slog.Handler { return w }

func (w *configWarnings) WithGroup(string) slog.Handler { return w }

func recordedConfigWarnings(ctx context.Context) []string {
	warnings, ok := ctx.Value(configWarningsContextKey{}).(*configWarnings)
	if !ok {
		return nil
	}
	warnings.mu.Lock()
	defer warnings.mu.Unlock()
	return slices.Clone(warnings.lines)
}

// configWarningText turns the event names and the attributes of a log record into one sentence.
func configWarningText(format OutputFormat, record *slog.Record) string {
	values := make(map[string]string, record.NumAttrs())
	details := make([]string, 0, record.NumAttrs())
	record.Attrs(func(attr slog.Attr) bool {
		value := attr.Value.String()
		if names, ok := attr.Value.Any().([]string); ok {
			value = strings.Join(names, ", ")
		}
		values[attr.Key] = value
		details = append(details, attr.Key+"="+value)
		return true
	})
	var text string
	switch {
	case record.Message == "provider.retired_builtin":
		const pattern = "built-in provider %q is retired (removal release %s); the daemon log has the replacement entry"
		text = fmt.Sprintf(format.label(pattern), values["provider"], values["removed_in"])
	case record.Message == "retired.reference_ignored" && values["keys"] != "":
		const pattern = "ignoring retired config keys: %s (remove with `compozy config unset <key>`)"
		text = fmt.Sprintf(format.label(pattern), values["keys"])
	default:
		text = format.label(cmp.Or(configEventSentence(record.Message), strings.TrimPrefix(record.Message, "config: ")))
		if len(details) > 0 {
			text += " (" + strings.Join(details, ", ") + ")"
		}
	}
	return diagnosticspkg.Redact(strings.Join(strings.Fields(text), " "))
}

func configEventSentence(event string) string {
	switch event {
	case "agent.retired_entries_ignored", "retired.reference_ignored":
		return "ignoring retired entries"
	case "config.retired_keys_archived":
		return "retired config keys moved to an archive"
	case "config.retired_keys_archive_failed":
		return "retired config keys could not move to an archive"
	case "config.retired_keys_removed":
		return "retired config keys removed; a backup keeps the original file"
	case "config.retired_keys_removal_skipped":
		return "retired config keys could not be removed"
	default:
		return ""
	}
}
