package cli

import (
	"errors"
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func prepareConfigMutationTarget(target compozyconfig.WriteTarget, path []string) error {
	if !compozyconfig.IsRetiredConfigPath(path) {
		if err := validateConfigMutationScope(target.Scope(), path); err != nil {
			return err
		}
	}
	return ensureWriteTargetParent(target)
}

func validateConfigMutationScope(scope compozyconfig.WriteScope, path []string) error {
	err := compozyconfig.ValidateConfigWriteScope(scope, path)
	if err == nil {
		return nil
	}
	return &cliContextError{cause: err, render: func(format OutputFormat) string {
		if format == OutputHuman && usePortuguese() {
			return "cli: " + configScopeMessage(err, strings.Join(path, "."))
		}
		return "cli: " + err.Error()
	}}
}

func configScopeMessage(err error, key string) string {
	for _, pattern := range []string{
		"config: path %q is global-only; write this key with --scope user",
		"config: path %q is global-only and cannot be written at workspace scope",
		"config: path %q is global-only and cannot be written at workspace scope; write this key with --scope user",
	} {
		if fmt.Sprintf(pattern, key) == err.Error() {
			return fmt.Sprintf(humanLabel(pattern), key)
		}
	}
	if invalid, ok := errors.AsType[compozyconfig.ValidationError](
		err,
	); ok &&
		invalid.Code == "profile_config_key_denied" {
		guidance, match := strings.CutPrefix(invalid.Message, "is machine-only; profile overlays deny: ")
		if denied, found := strings.CutSuffix(guidance, "; write this key with --scope user"); match && found {
			const message = "%s is machine-only; profile overlays deny: %s; write this key with --scope user"
			return fmt.Sprintf(humanLabel(message), invalid.Path, denied)
		}
	}
	return err.Error()
}
