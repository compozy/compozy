package cli

import (
	"errors"
	"fmt"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/spf13/cobra"
)

const configValidateCommand = "compozy config validate"

// configNotLoadedError marks a configuration that does not load, so a repair command can continue.
type configNotLoadedError struct{ cause error }

func (e *configNotLoadedError) Error() string { return e.cause.Error() }

func (e *configNotLoadedError) Unwrap() error { return e.cause }

// configLoadError adds the command that explains a configuration that does not load.
func configLoadError(err error) error {
	return &cliContextError{cause: &configNotLoadedError{cause: err}, render: func(format OutputFormat) string {
		detail := err.Error()
		if format == OutputHuman {
			detail = humanCLIErrorText(err)
		}
		return fmt.Sprintf(format.label("%s; run `%s`"), detail, configValidateCommand)
	}}
}

// configLoadWarningOutput prints one line for each command, although a command can load the
// configuration more than one time.
func configLoadWarningOutput(cmd *cobra.Command) func(error) {
	var once sync.Once
	return func(err error) {
		once.Do(func() {
			const message = "warning: the configuration does not load, so defaults apply: %s; run `%s`\n"
			cmd.PrintErrf(
				commandLabel(cmd, message),
				diagnosticspkg.Redact(humanCLIErrorText(err)),
				configValidateCommand,
			)
		})
	}
}

func (d commandDeps) warnConfigNotLoaded(err error) {
	if d.configLoadWarning != nil {
		d.configLoadWarning(err)
	}
}

// newClientForTarget keeps the default request budget when the configuration rejects its own budget.
// The caller already reported that configuration.
func newClientForTarget(deps commandDeps, target ClientTarget) (DaemonClient, error) {
	client, err := deps.newClient(target)
	if _, rejected := errors.AsType[*compozyconfig.ClientRequestTimeoutError](err); rejected {
		return newClientWithTimeout(target, defaultUnixSocketClientTimeout)
	}
	return client, err
}
