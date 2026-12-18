package account

import (
	"cmp"
	"errors"
	"os"
)

const TokenEnv = "COMPOZY_ACCOUNT_TOKEN" // #nosec G101 -- environment variable name.

// TakeLauncherToken consumes the one-shot credential before the daemon can
// start providers, terminals, hooks, or extensions.
func TakeLauncherToken(internal string) (string, error) {
	internalToken, hasInternal := os.LookupEnv(internal)
	envToken, hasEnv := os.LookupEnv(TokenEnv)
	token := cmp.Or(internalToken, envToken)
	var unsetErr error
	if hasInternal {
		unsetErr = errors.Join(unsetErr, os.Unsetenv(internal))
	}
	if hasEnv {
		unsetErr = errors.Join(unsetErr, os.Unsetenv(TokenEnv))
	}
	if unsetErr != nil {
		return "", unsetErr
	}
	return token, nil
}
