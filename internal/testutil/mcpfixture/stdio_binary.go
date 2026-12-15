package mcpfixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

const defaultStdioBinaryBuildTimeout = 45 * time.Second

// StdioBinaryOption configures building the test-only stdio MCP fixture binary.
type StdioBinaryOption func(*stdioBinaryConfig)

type stdioBinaryConfig struct {
	buildTimeout time.Duration
}

// WithStdioBuildTimeout overrides the default go build timeout for the stdio fixture binary.
func WithStdioBuildTimeout(timeout time.Duration) StdioBinaryOption {
	return func(cfg *stdioBinaryConfig) {
		if timeout > 0 {
			cfg.buildTimeout = timeout
		}
	}
}

var (
	stdioBinaryMu   sync.Mutex
	stdioBinaryDir  string
	stdioBinaryPath string
)

// DefaultStdioBinaryPath builds once and returns the test-only stdio MCP fixture binary.
func DefaultStdioBinaryPath(ctx context.Context, opts ...StdioBinaryOption) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("mcpfixture: build stdio binary: %w", err)
	}
	cfg := stdioBinaryConfig{buildTimeout: defaultStdioBinaryBuildTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	stdioBinaryMu.Lock()
	defer stdioBinaryMu.Unlock()

	if strings.TrimSpace(stdioBinaryPath) != "" {
		return stdioBinaryPath, nil
	}

	repoRoot, err := repoRootFromCaller()
	if err != nil {
		return "", err
	}

	outputDir, err := os.MkdirTemp("", "compozy-mcpfixture-stdio-")
	if err != nil {
		return "", fmt.Errorf("mcpfixture: create stdio helper directory: %w", err)
	}
	outputPath := filepath.Join(outputDir, stdioBinaryName())

	buildCtx, cancel := context.WithTimeout(ctx, cfg.buildTimeout)
	defer cancel()
	if err := buildStdioBinary(buildCtx, repoRoot, outputPath); err != nil {
		var cleanupErr error
		if removeErr := os.RemoveAll(outputDir); removeErr != nil {
			cleanupErr = fmt.Errorf("mcpfixture: remove failed stdio helper directory %q: %w", outputDir, removeErr)
		}
		return "", errors.Join(err, cleanupErr)
	}

	stdioBinaryDir = outputDir
	stdioBinaryPath = outputPath
	return outputPath, nil
}

// CleanupStdioBinary removes the temporary directory holding this process's cached stdio fixture binary.
func CleanupStdioBinary(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("mcpfixture: cleanup stdio binary: %w", err)
	}
	stdioBinaryMu.Lock()
	dir := stdioBinaryDir
	stdioBinaryDir = ""
	stdioBinaryPath = ""
	stdioBinaryMu.Unlock()
	if dir == "" {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("mcpfixture: remove stdio helper directory %q: %w", dir, err)
	}
	return nil
}

// RequireStdioBinary resolves the stdio MCP fixture binary or fails the current test.
func RequireStdioBinary(ctx context.Context, t testing.TB, opts ...StdioBinaryOption) string {
	t.Helper()

	binaryPath, err := DefaultStdioBinaryPath(ctx, opts...)
	if err != nil {
		t.Fatalf("mcpfixture.DefaultStdioBinaryPath() error = %v", err)
	}
	return binaryPath
}

func buildStdioBinary(ctx context.Context, repoRoot, outputPath string) error {
	cmd := exec.CommandContext(
		ctx,
		"go",
		"build",
		"-o",
		outputPath,
		"./internal/testutil/mcpfixture/cmd/mcpfixture-stdio",
	)
	cmd.Dir = repoRoot
	cmd.Env = os.Environ()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf(
			"mcpfixture: build stdio binary: %w: %s",
			err,
			strings.TrimSpace(string(output)),
		)
	}
	return nil
}

func stdioBinaryName() string {
	if runtime.GOOS == "windows" {
		return "mcpfixture-stdio.exe"
	}
	return "mcpfixture-stdio"
}

func repoRootFromCaller() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("mcpfixture: runtime.Caller(0) failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..")), nil
}
