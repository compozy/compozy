package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/testutil/mcpfixture"
)

func main() {
	profile := flag.String("profile", string(mcpfixture.ProfileModern2026), "fixture profile")
	startMarker := flag.String("start-marker", "", "optional file path appended with a start line on launch")
	flag.Parse()

	ctx := context.Background()
	if err := run(ctx, strings.TrimSpace(*profile), strings.TrimSpace(*startMarker)); err != nil {
		// Best-effort stderr diagnostic before exiting with failure status.
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run(ctx context.Context, profileName, startMarker string) error {
	if startMarker != "" {
		if err := appendStartMarker(ctx, startMarker); err != nil {
			return fmt.Errorf("mcpfixture-stdio: record start marker: %w", err)
		}
	}
	fixture, err := mcpfixture.New(mcpfixture.Profile(profileName))
	if err != nil {
		return fmt.Errorf("mcpfixture-stdio: create fixture %q: %w", profileName, err)
	}
	if err := fixture.RunStdio(ctx, os.Stdin, os.Stdout); err != nil {
		return fmt.Errorf("mcpfixture-stdio: serve stdio: %w", err)
	}
	return nil
}

func appendStartMarker(ctx context.Context, path string) (err error) {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("mcpfixture-stdio: append start marker %q: %w", path, err)
	}
	cleaned := filepath.Clean(path)
	dir := filepath.Dir(cleaned)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("mcpfixture-stdio: open marker directory %q: %w", dir, err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("mcpfixture-stdio: close marker directory %q: %w", dir, closeErr))
		}
	}()
	file, err := root.OpenFile(filepath.Base(cleaned), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("mcpfixture-stdio: open marker file %q: %w", cleaned, err)
	}
	var writeErr error
	if _, err := file.WriteString("start\n"); err != nil {
		writeErr = fmt.Errorf("mcpfixture-stdio: write marker file %q: %w", cleaned, err)
	}
	var closeErr error
	if err := file.Close(); err != nil {
		closeErr = fmt.Errorf("mcpfixture-stdio: close marker file %q: %w", cleaned, err)
	}
	return errors.Join(writeErr, closeErr)
}
