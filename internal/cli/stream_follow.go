package cli

import (
	"errors"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	diagnosticspkg "github.com/compozy/compozy/internal/diagnostics"
	"github.com/spf13/cobra"
)

const (
	// followRetryFactor makes the first wait one second with the default poll interval.
	followRetryFactor = 10
	// followStableConnection ends an outage: a connection that lived so long was not refused.
	followStableConnection = 30 * time.Second
)

// followRetryWaits limits one outage to about two minutes.
var followRetryWaits = [...]int{1, 2, 4, 8, 16, 30, 30, 30}

// followStream keeps a --follow command alive while the daemon restarts. Each call of open starts
// one connection after the last event that handle received. The command ends when handle stops it,
// when the daemon reports an error or refuses the first connection, or after the last retry wait.
func followStream(
	cmd *cobra.Command,
	pollInterval time.Duration,
	open func(SSEHandler) error,
	handle SSEHandler,
) error {
	attempt := 0
	connected, stopped := false, false
	var handleErr error
	receive := func(event SSEEvent) error {
		attempt = 0
		connected = true
		err := handle(event)
		if stopped = errors.Is(err, errStopSSE); !stopped {
			handleErr = err
		}
		return err
	}
	for {
		opened := time.Now()
		err := open(receive)
		switch {
		case stopped || errors.Is(err, errStopSSE):
			return nil
		case cmd.Context().Err() != nil:
			return stoppedByUserError(cmd.Context().Err())
		case handleErr != nil || !resumableStreamError(err) || (err != nil && !connected):
			return err
		}
		connected = true
		if time.Since(opened) >= followStableConnection {
			attempt = 0
		}
		if attempt == len(followRetryWaits) {
			return lostStreamError(err)
		}
		if attempt == 0 && humanOutput(cmd) {
			cmd.PrintErrln(humanLabel("The stream closed. The command connects again after the last event."))
		}
		wait := time.Duration(followRetryWaits[attempt]*followRetryFactor) * pollInterval
		attempt++
		if err := waitBootstrapBackoff(cmd.Context(), wait); err != nil {
			return stoppedByUserError(err)
		}
	}
}

// resumableStreamError reports an end of the stream that a restart of the daemon can cause. A stream
// that closes without an error is one of them, because the daemon has no last frame for it.
func resumableStreamError(err error) bool {
	if err == nil {
		return true
	}
	if item, ok := diagnosticspkg.ItemFromError(err); ok {
		return item.Code == contract.CodeDaemonUnavailable
	}
	if apiErr, ok := errors.AsType[*daemonAPIError](err); ok {
		return apiErr.statusCode == http.StatusBadGateway || apiErr.statusCode == http.StatusServiceUnavailable
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return true
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
		isDaemonUnavailableTransportError(err)
}

func lostStreamError(cause error) error {
	const message = "cli: the stream did not come back; run `compozy status`"
	if cause == nil {
		return withCommandExitCode(agentidentity.ExitUnavailable, cliErrorf(message))
	}
	return withCommandExitCode(agentidentity.ExitUnavailable, wrapCLIError(message, cause))
}

func humanOutput(cmd *cobra.Command) bool {
	mode, err := resolveOutputFormat(cmd)
	return err == nil && mode == OutputHuman
}
