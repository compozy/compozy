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

var (
	stdioBinaryMu   sync.Mutex
	stdioBinaryDir  string
	stdioBinaryPath string
)

// DefaultStdioBinaryPath builds once and returns the test-only stdio MCP fixture binary.
func DefaultStdioBinaryPath() (string, error) {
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

	buildCtx, cancel := context.WithTimeout(context.Background(), defaultStdioBinaryBuildTimeout)
	defer cancel()
	if err := buildStdioBinary(buildCtx, repoRoot, outputPath); err != nil {
		return "", errors.Join(err, os.RemoveAll(outputDir))
	}

	stdioBinaryDir = outputDir
	stdioBinaryPath = outputPath
	return outputPath, nil
}

// CleanupStdioBinary removes the temporary directory holding this process's cached stdio fixture binary.
func CleanupStdioBinary() error {
	stdioBinaryMu.Lock()
	dir := stdioBinaryDir
	stdioBinaryDir = ""
	stdioBinaryPath = ""
	stdioBinaryMu.Unlock()
	if dir == "" {
		return nil
	}
	return os.RemoveAll(dir)
}

// RequireStdioBinary resolves the stdio MCP fixture binary or fails the current test.
func RequireStdioBinary(t testing.TB) string {
	t.Helper()

	binaryPath, err := DefaultStdioBinaryPath()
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
