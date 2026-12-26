package cli

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	cliPortuguese    = "pt-BR"
	humanErrorPrefix = "error: "
)

//go:embed locale/pt-BR.json
var portugueseSource []byte

//go:embed locale/output-pt-BR.json
var humanOutputSource []byte

var (
	portugueseCatalog = loadCatalog(portugueseSource)
	portugueseOutput  = loadCatalog(humanOutputSource)
)

func loadCatalog(source []byte) func() map[string]string {
	return sync.OnceValue(func() map[string]string {
		var entries map[string]string
		if err := json.Unmarshal(source, &entries); err != nil {
			panic("invariant: invalid embedded CLI language catalog: " + err.Error())
		}
		return entries
	})
}

// Translate only presentation labels. Values may contain user or provider text.
func humanLabel(source string) string {
	if usePortuguese() {
		if translated, ok := portugueseOutput()[source]; ok {
			return translated
		}
	}
	return source
}

// Interactive commands can send progress and prompts to stderr in machine modes.
func localizedCommand(cmd *cobra.Command) bool {
	if !usePortuguese() {
		return false
	}
	mode, err := resolveOutputFormat(cmd)
	return err == nil && mode == OutputHuman
}

// Some TOON records also include the original English message.
func (format OutputFormat) label(text string) string {
	if format == OutputHuman {
		return humanLabel(text)
	}
	return text
}

func (format OutputFormat) domainLabel(domain, text string) string {
	if format == OutputHuman && usePortuguese() {
		if label, ok := portugueseOutput()[domain+text]; ok {
			return label
		}
	}
	return text
}

func (format OutputFormat) count(value int) string {
	if format == OutputHuman {
		return humanNumber(int64(value))
	}
	return strconv.Itoa(value)
}

func (format OutputFormat) number(value int64) string {
	if format == OutputHuman {
		return humanNumber(value)
	}
	return strconv.FormatInt(value, 10)
}

func promptYes(answer string) bool {
	return answer == "y" || answer == yesFlagName || (usePortuguese() && (answer == "s" || answer == "sim"))
}

func promptNo(answer string) bool {
	return answer == "n" || answer == "no" || (usePortuguese() && (answer == "não" || answer == "nao"))
}

func commandLabel(cmd *cobra.Command, label string) string {
	if localizedCommand(cmd) {
		return humanLabel(label)
	}
	return label
}

// Keep the original cause and English text for structured error handlers.
type cliContextError struct {
	label  string
	values []any
	cause  error
	render func(OutputFormat) string
}

func cliErrorf(label string, values ...any) error {
	return &cliContextError{label: label, values: values}
}

func wrapCLIError(label string, cause error, values ...any) error {
	return &cliContextError{label: label, cause: cause, values: values}
}

func (e *cliContextError) Error() string { return e.text(OutputJSON, error.Error) }

func (e *cliContextError) text(format OutputFormat, renderCause func(error) string) string {
	if e.render != nil {
		return e.render(format)
	}
	label := format.label(e.label)
	if len(e.values) > 0 {
		label = fmt.Sprintf(label, e.values...)
	}
	if e.cause != nil {
		return label + ": " + renderCause(e.cause)
	}
	return label
}

func (e *cliContextError) Unwrap() error { return e.cause }

func renderCLIContextError(err error) (string, bool) {
	if err == nil || !usePortuguese() {
		return "", false
	}
	// A client wrapper must not hide the diagnostic's recovery command.
	if _, ok := errors.AsType[*diagnosticspkg.StructuredError](err); ok {
		return "", false
	}
	message := humanCLIErrorText(err)
	if message == err.Error() {
		return "", false
	}
	return humanLabel(humanErrorPrefix) + message, true
}

// A failed upload can report both the original failure and cleanup failures.
// Keep provider messages and wrappers with their own formatting intact.
func humanCLIErrorText(err error) string {
	if appErr, ok := errors.AsType[*appCommandError](err); ok && appErr != nil && appErr.Error() == err.Error() {
		return appErr.humanMessage()
	}
	if message, ok := humanWorkspaceErrorText(err); ok {
		return message
	}
	if message, ok := humanBootstrapErrorText(err); ok {
		return message
	}
	contextErr, ok := errors.AsType[*cliContextError](err)
	if !ok {
		if message, ok := humanPyroscopeErrorText(err); ok {
			return message
		}
		for _, stop := range []error{context.DeadlineExceeded, context.Canceled} {
			if errors.Is(err, stop) && err.Error() == stop.Error() {
				return humanLabel(stop.Error())
			}
		}
		if speed, invalid := errors.AsType[*speedpkg.InvalidValueError](err); invalid && speed.Error() == err.Error() {
			return fmt.Sprintf(humanLabel("speed %q is invalid; expected normal or fast"), speed.Value)
		}
		return humanAgentValidationError(err)
	}
	if contextErr.Error() == err.Error() {
		return contextErr.text(OutputHuman, humanCLIErrorText)
	}
	joined, ok := errors.AsType[interface {
		error
		Unwrap() []error
	}](err)
	if !ok {
		return err.Error()
	}
	parts := joined.Unwrap()
	if original := errors.Join(parts...); original == nil || original.Error() != err.Error() {
		return err.Error()
	}
	lines := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != nil {
			lines = append(lines, humanCLIErrorText(part))
		}
	}
	return strings.Join(lines, "\n")
}

func humanPyroscopeErrorText(err error) (string, bool) {
	for _, problem := range []error{compozyconfig.ErrPyroscopeGlobal, compozyconfig.ErrPyroscopePort} {
		if errors.Is(err, problem) {
			if prefix, ok := strings.CutSuffix(err.Error(), problem.Error()); ok {
				return prefix + humanLabel(problem.Error()), true
			}
		}
	}
	return "", false
}

func humanNumber(value int64) string {
	if usePortuguese() {
		return uilocale.Portuguese.Number(value)
	}
	return strconv.FormatInt(value, 10)
}

// Some English reports use a fixed plural even for a single result.
func humanQuantity(count int64, one, many string) string {
	if count == 1 && usePortuguese() {
		return humanLabel(one)
	}
	return fmt.Sprintf(humanLabel(many), humanNumber(count))
}

func humanBytes(value int64) string {
	label := "%s bytes"
	if value == 1 && usePortuguese() {
		label = "%s byte"
	}
	return fmt.Sprintf(humanLabel(label), humanNumber(value))
}

func humanDuration(value string) string {
	if usePortuguese() {
		return strings.Replace(value, ".", ",", 1)
	}
	return value
}

func humanDateOnly(day string) string {
	if usePortuguese() {
		if parsed, err := time.Parse(time.DateOnly, day); err == nil {
			return parsed.Format("02/01/2006")
		}
	}
	return day
}

func humanTimestamp(value time.Time) string {
	if usePortuguese() {
		return value.Format("02/01/2006 15:04:05 -07:00")
	}
	return value.Format(time.RFC3339)
}

func humanTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return humanTimestamp(value.UTC())
}

func humanTimePtr(value *time.Time) string {
	if value == nil {
		return ""
	}
	return humanTime(*value)
}

func humanRuntimeState(state string) string {
	return humanState("runtime.", state)
}

func humanSessionState(state string) string {
	return humanState("session.", state)
}

func humanState(prefix, state string) string {
	if usePortuguese() {
		if label, ok := portugueseOutput()[prefix+state]; ok {
			return label
		}
	}
	return humanLabel(state)
}

func humanRFC3339(value string) string {
	if usePortuguese() {
		if timestamp, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return humanTimestamp(timestamp)
		}
	}
	return value
}

func humanBool(value bool) string {
	return humanLabel(strconv.FormatBool(value))
}

func humanTableLabels(title string, headers []string) (string, []string) {
	if !usePortuguese() {
		return title, headers
	}
	local := make([]string, len(headers))
	for i, header := range headers {
		local[i] = humanLabel(header)
	}
	return humanLabel(title), local
}

// CLI output stays in English unless the caller explicitly requests Portuguese.
func usePortuguese() bool {
	return os.Getenv("COMPOZY_LANG") == cliPortuguese
}

func portugueseText(source string) string {
	if local, ok := portugueseCatalog()[source]; ok {
		return local
	}
	return source
}

func helpLines(source string, examples bool) string {
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		text := strings.TrimSpace(line)
		if examples {
			comment, ok := strings.CutPrefix(text, "# ")
			if !ok {
				continue
			}
			text = comment
		}
		if text != "" {
			lines[i] = strings.Replace(line, text, portugueseText(text), 1)
		}
	}
	return strings.Join(lines, "\n")
}

func translateCommand(cmd *cobra.Command) {
	cmd.Short = portugueseText(cmd.Short)
	cmd.Long = helpLines(cmd.Long, false)
	cmd.Example = helpLines(cmd.Example, true)
	cmd.InitDefaultHelpFlag()
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		for _, prefix := range []string{"help for ", "version for "} {
			if name, ok := strings.CutPrefix(f.Usage, prefix); ok {
				f.Usage = portugueseText(prefix) + name
				return
			}
		}
		f.Usage = portugueseText(f.Usage)
	})
}

func translateCommandTree(cmd *cobra.Command) error {
	cmd.InitDefaultCompletionCmd()
	if err := requireCommandTranslations(cmd); err != nil {
		return err
	}
	var visit func(*cobra.Command)
	visit = func(c *cobra.Command) {
		translateCommand(c)
		for _, child := range c.Commands() {
			visit(child)
		}
	}
	visit(cmd)
	return nil
}

func configureLocalizedHelp(root *cobra.Command) {
	if !usePortuguese() {
		return
	}
	show := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		// Do not build a second tree or parse the catalog for machine output.
		translateCommand(cmd)
		for _, child := range cmd.Commands() {
			child.Short = portugueseText(child.Short)
		}
		labels := []string{
			"Usage:",
			"Examples:",
			"Available Commands:",
			"Additional Commands:",
			"Global Flags:",
			"Flags:",
			"Additional help topics:",
			"[command]",
			"for more information about a command.",
		}
		replacements := make([]string, 0, len(labels)*2)
		for _, label := range labels {
			replacements = append(replacements, label, portugueseText(label))
		}
		usage := strings.NewReplacer(replacements...).Replace(cmd.UsageTemplate())
		cmd.SetUsageTemplate(usage)
		show(cmd, args)
	})
}
