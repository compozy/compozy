package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	// ClientRequestTimeoutEnv overrides the unary request budget without persisting it.
	ClientRequestTimeoutEnv = "COMPOZY_CLIENT_TIMEOUT"
)

// resolveClientRequestTimeout resolves the unary request budget of the daemon
// client. The environment override wins over the config key; both are bounded so
// a typo cannot remove the bound or hang a command forever. Streams keep their
// untimed client.
func resolveClientRequestTimeout(
	getenv func(string) string,
	loadConfig func() (compozyconfig.Config, error),
) (time.Duration, error) {
	// The environment outranks the config key, so a rejected config value only
	// applies when no override was supplied.
	override, overridden, err := clientRequestTimeoutFromEnvironment(getenv)
	if err != nil {
		return 0, err
	}
	if overridden {
		if override < compozyconfig.MinClientRequestTimeout || override > compozyconfig.MaxClientRequestTimeout {
			// Both sources reject an out-of-range value: silently clamping would change
			// what the operator asked for.
			return 0, clientTimeoutRangeError("cli: ", ClientRequestTimeoutEnv, override, nil)
		}
		return override, nil
	}

	timeout := defaultUnixSocketClientTimeout
	if loadConfig != nil {
		cfg, err := loadConfig()
		if err == nil && cfg.Client.RequestTimeout > 0 {
			timeout = cfg.Client.RequestTimeout
		} else if invalid, ok := errors.AsType[*compozyconfig.ClientRequestTimeoutError](err); ok {
			prefix, matched := strings.CutSuffix(err.Error(), invalid.Error())
			if !matched {
				return 0, err
			}
			return 0, clientTimeoutRangeError(prefix, "client.request_timeout", invalid.Value, err)
		}
	}
	return timeout, nil
}

func clientRequestTimeoutFromEnvironment(getenv func(string) string) (time.Duration, bool, error) {
	if getenv == nil {
		return 0, false, nil
	}
	raw := strings.TrimSpace(getenv(ClientRequestTimeoutEnv))
	if raw == "" {
		return 0, false, nil
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil {
		return 0, false, wrapCLIError("cli: parse %s", err, ClientRequestTimeoutEnv)
	}
	if parsed <= 0 {
		return 0, false, cliErrorf("cli: %s must be positive, got %q", ClientRequestTimeoutEnv, raw)
	}
	return parsed, true, nil
}

func clientTimeoutRangeError(prefix, key string, value time.Duration, cause error) error {
	return &cliContextError{cause: cause, render: func(format OutputFormat) string {
		got := value.String()
		if format == OutputHuman {
			got = humanDuration(got)
		}
		return format.label(prefix) + fmt.Sprintf(
			format.label("%s must be between %s and %s, got %s"),
			key, compozyconfig.MinClientRequestTimeout, compozyconfig.MaxClientRequestTimeout, got,
		)
	}}
}
