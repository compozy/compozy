package extfixture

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

const defaultActivationBinaryBuildTimeout = 45 * time.Second

// ActivationBinaryOption configures building the test-only activation extension fixture binary.
type ActivationBinaryOption func(*activationBinaryConfig)

type activationBinaryConfig struct {
	buildTimeout time.Duration
}

// WithActivationBuildTimeout overrides the default go build timeout for the activation fixture binary.
func WithActivationBuildTimeout(timeout time.Duration) ActivationBinaryOption {
	return func(cfg *activationBinaryConfig) {
		if timeout > 0 {
			cfg.buildTimeout = timeout
		}
	}
}

var (
	activationBinaryMu   sync.Mutex
	activationBinaryDir  string
	activationBinaryPath string
)

// DefaultActivationBinaryPath builds once and returns the test-only activation extension fixture binary.
func DefaultActivationBinaryPath(ctx context.Context, opts ...ActivationBinaryOption) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("extfixture: build activation binary: %w", err)
	}
	cfg := activationBinaryConfig{buildTimeout: defaultActivationBinaryBuildTimeout}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	activationBinaryMu.Lock()
	defer activationBinaryMu.Unlock()

	if strings.TrimSpace(activationBinaryPath) != "" {
		return activationBinaryPath, nil
	}

	repoRoot, err := repoRootFromCaller()
	if err != nil {
		return "", err
	}

	outputDir, err := os.MkdirTemp("", "compozy-extfixture-activation-")
	if err != nil {
		return "", fmt.Errorf("extfixture: create activation helper directory: %w", err)
	}
	outputPath := filepath.Join(outputDir, activationBinaryName())

	buildCtx, cancel := context.WithTimeout(ctx, cfg.buildTimeout)
	defer cancel()
	if err := buildActivationBinary(buildCtx, repoRoot, outputPath); err != nil {
		var cleanupErr error
		if removeErr := os.RemoveAll(outputDir); removeErr != nil {
			cleanupErr = fmt.Errorf(
				"extfixture: remove failed activation helper directory %q: %w",
				outputDir,
				removeErr,
			)
		}
		return "", errors.Join(err, cleanupErr)
	}

	activationBinaryDir = outputDir
	activationBinaryPath = outputPath
	return outputPath, nil
}

// CleanupActivationBinary removes the temporary directory holding this process's cached fixture binary.
func CleanupActivationBinary(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("extfixture: cleanup activation binary: %w", err)
	}
	activationBinaryMu.Lock()
	dir := activationBinaryDir
	activationBinaryDir = ""
	activationBinaryPath = ""
	activationBinaryMu.Unlock()
	if dir == "" {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("extfixture: remove activation helper directory %q: %w", dir, err)
	}
	return nil
}

// RequireActivationBinary resolves the activation extension fixture binary or fails the current test.
func RequireActivationBinary(ctx context.Context, t testing.TB, opts ...ActivationBinaryOption) string {
	t.Helper()

	binaryPath, err := DefaultActivationBinaryPath(ctx, opts...)
	if err != nil {
		t.Fatalf("extfixture.DefaultActivationBinaryPath() error = %v", err)
	}
	return binaryPath
}

func buildActivationBinary(ctx context.Context, repoRoot, outputPath string) error {
	cmd := exec.CommandContext(
		ctx,
		"go",
		"build",
		"-o",
		outputPath,
		"./internal/testutil/extfixture/cmd/extfixture-activation",
	)
	cmd.Dir = repoRoot
	cmd.Env = os.Environ()
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf(
			"extfixture: build activation binary: %w: %s",
			err,
			strings.TrimSpace(string(output)),
		)
	}
	return nil
}

func activationBinaryName() string {
	if runtime.GOOS == "windows" {
		return "extfixture-activation.exe"
	}
	return "extfixture-activation"
}

func repoRootFromCaller() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("extfixture: runtime.Caller(0) failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..")), nil
}
