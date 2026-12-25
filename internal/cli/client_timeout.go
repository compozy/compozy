package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
)

const (
	clientMethodKey           = "method"
	clientTimeoutDiagnosticID = "cli.request_timeout"
	clientTimeoutTitle        = "Daemon did not answer in time"
	clientTimeoutReadMessage  = "%s %s got no answer in %s. " +
		"To wait longer, set client.request_timeout in config.toml or COMPOZY_CLIENT_TIMEOUT."
	clientTimeoutChangeMessage = "%s %s got no answer in %s. The daemon can still complete the change, " +
		"so check the result before you send it again. " +
		"To wait longer, set client.request_timeout in config.toml or COMPOZY_CLIENT_TIMEOUT."
)

// clientTimeoutError explains the time limit of one request. The limit ends only the wait of this
// command, so the error must not say that the daemon refused the change.
func clientTimeoutError(ctx context.Context, client *http.Client, method string, path string, err error) error {
	if err == nil || client == nil || client.Timeout <= 0 || ctx.Err() != nil ||
		!errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	evidence := map[string]any{
		clientMethodKey: method, automationPathKey: path, cliTimeoutKey: client.Timeout.String(),
	}
	return diagnosticspkg.NewStructuredError(diagnosticspkg.NewItem(diagnosticspkg.ItemSpec{
		ID:            clientTimeoutDiagnosticID,
		Code:          contract.CodeDaemonRequestTimeout,
		Category:      contract.CategoryDaemon,
		Title:         clientTimeoutTitle,
		Message:       OutputJSON.clientTimeoutMessage(evidence),
		Severity:      contract.SeverityError,
		DataFreshness: contract.FreshnessOffline,
	}, diagnosticspkg.WithSuggestedCommand("compozy status"), diagnosticspkg.WithEvidence(evidence)), err)
}

func (format OutputFormat) clientTimeoutMessage(evidence map[string]any) string {
	pattern := clientTimeoutChangeMessage
	if evidence[clientMethodKey] == http.MethodGet {
		pattern = clientTimeoutReadMessage
	}
	return fmt.Sprintf(
		format.label(pattern), evidence[clientMethodKey], evidence[automationPathKey], evidence[cliTimeoutKey],
	)
}
