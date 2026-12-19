package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func ensureEditableConfigFile(target compozyconfig.WriteTarget) (err error) {
	switch target.Kind() {
	case compozyconfig.WriteTargetGlobalConfig, compozyconfig.WriteTargetWorkspaceConfig:
	default:
		return cliErrorf("cli: write target %q is not a config overlay", target.Kind())
	}

	path := strings.TrimSpace(target.Path())
	if path == "" {
		return cliErrorf("cli: config write target path is required")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return wrapCLIError("cli: open config write target directory %q", err, filepath.Dir(path))
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, wrapCLIError("cli: close config write target directory", closeErr))
		}
	}()

	file, err := root.OpenFile(filepath.Base(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return wrapCLIError("cli: create editable config file %q", err, path)
	}
	if err := file.Close(); err != nil {
		return wrapCLIError("cli: close editable config file %q", err, path)
	}
	return nil
}
