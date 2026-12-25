package terminal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

// Keep BROWSER a single executable path. Do not pass a URL as a CLI option.
const browserOpenScript = "#!/bin/sh\nunset BROWSER\nexec compozy browser open -- \"$1\"\n"

func setBrowserEnvironment(spec *ProcSpec, home string) error {
	if !filepath.IsAbs(home) {
		return errors.New("terminal: browser wrapper requires an absolute Compozy home")
	}
	dir := filepath.Join(home, "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("terminal: create browser wrapper directory: %w", err)
	}
	path := filepath.Join(dir, "compozy-browser-open")
	if err := fileutil.AtomicWriteFile(path, []byte(browserOpenScript), 0o700); err != nil {
		return fmt.Errorf("terminal: install browser wrapper: %w", err)
	}
	if spec.Env == nil {
		spec.Env = make(map[string]string)
	}
	browserKey := func(key string) bool {
		return key == "BROWSER" || (runtime.GOOS == "windows" && strings.EqualFold(key, "BROWSER"))
	}
	for key := range spec.Env {
		if browserKey(key) {
			delete(spec.Env, key)
		}
	}
	spec.UnsetEnv = slices.DeleteFunc(slices.Clone(spec.UnsetEnv), browserKey)
	spec.Env["BROWSER"] = path
	return nil
}
